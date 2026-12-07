package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ImperialCollegeLondon/lbf-cli/profiles"
)

const plateReadProfile = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "https://example.org/profiles/plate-read/0.1.0",
  "$ref": "https://github.com/ImperialCollegeLondon/lbf-cli/tree/main/profiles/bronze/0.8.0",
  "title": "Plate read",
  "required": ["plate_id"],
  "properties": {
    "hasPart": {"description": "The reader's export, saved as readings.csv", "contains": {"properties": {"@id": {"pattern": "(^|/)readings\\.csv$"}}}},
    "additionalProperty": {"description": "Only lbf's own, so every property is one this profile declares", "additionalProperties": false,
      "properties": {"subscription_name": true, "subscription_id": true, "source_path": true}},
    "plate_id": {"type": "string", "title": "Plate barcode", "description": "On the side of the plate", "examples": ["P-0001"], "pattern": "^P-[0-9]{4}$"},
    "wavelength_nm": {"title": "Wavelength", "description": "In nanometres",
      "properties": {
        "value": {"type": "integer", "examples": [450], "minimum": 200, "maximum": 1000},
        "unitCode": {"const": "http://qudt.org/vocab/unit/NanoM"}, "unitText": {"const": "nm"}
      }},
    "lidded": {"type": "boolean", "title": "Lidded", "description": "Whether the plate was read with its lid on", "examples": [true]}
  }
}`

const roughProfile = `{
  "$id": "https://example.org/profiles/rough/0.1.0",
  "$ref": "https://github.com/ImperialCollegeLondon/lbf-cli/tree/main/profiles/bronze/0.8.0",
  "titel": "Rough",
  "required": ["a", "b", "e"],
  "properties": {
    "a": {"title": "A", "description": "a", "examples": ["x"]},
    "b": {"type": "string", "default": "x", "minLength": 3, "examples": ["xy"]},
    "c": {"title": "C", "description": "c", "properties": {"value": {"type": "number", "examples": [1]}, "unitCode": {"const": "nm"}}},
    "d": {"type": "object", "title": "D", "description": "d", "examples": [{}]},
    "f": {"$ref": "#/$defs/count"},
    "g": {"$ref": "#/$defs/length"},
    "h": {"$ref": "#/$defs/strict"}
  },
  "allOf": [{"properties": {"f": {"title": "F", "description": "f", "examples": [2]}}}],
  "$defs": {"count": {"type": "integer"}, "length": {"title": "G", "description": "g", "properties": {"value": {"type": "integer", "minimum": 200, "examples": [5]}}},
    "strict": {"title": "H", "description": "h", "required": ["@type", "value"], "additionalProperties": false,
      "properties": {"@id": true, "@type": {"const": "QuantitativeValue"}, "value": {"type": "integer", "examples": [450]}}}}
}`

func plateRead(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "profiles", "plate-read", "0.1.0")
	writeFile(t, filepath.Join(dir, "profile.json"), plateReadProfile)
	return dir
}

func plateFlags(props ...string) provenanceFlags { return provenanceFlags{props: props} }

func crateGraph(t *testing.T, raw []byte) map[string]map[string]any {
	t.Helper()
	var doc struct {
		Graph []map[string]any `json:"@graph"`
	}
	must(t, json.Unmarshal(raw, &doc))
	byID := map[string]map[string]any{}
	for _, e := range doc.Graph {
		byID[e["@id"].(string)] = e
	}
	return byID
}

func TestDeclaredPropertiesAreCheckedInTheCrate(t *testing.T) {
	data := dataset(t, map[string]string{"readings.csv": "a,b"})
	tgt := target{User: "u@example.org"}
	for name, c := range map[string]struct {
		props []string
		want  []string
	}{
		"pattern":      {[]string{"plate_id=X1"}, []string{"--property plate_id: 'X1' is not in the form the profile asks for", "Plate barcode; On the side of the plate; e.g. P-0001"}},
		"range":        {[]string{"plate_id=P-0001", "wavelength_nm=9000"}, []string{"--property wavelength_nm: is 9000, but must be at most 1000", "Wavelength; In nanometres; e.g. 450"}},
		"not a number": {[]string{"plate_id=P-0001", "wavelength_nm=blue"}, []string{"--property wavelength_nm: is text, but must be a whole number"}},
		"not true":     {[]string{"plate_id=P-0001", "lidded=yes"}, []string{"--property lidded: is text, but must be true or false"}},
		"missing":      {nil, []string{"missing --property plate_id=...", "Plate barcode"}},
		"unasked":      {[]string{"plate_id=P-0001", "colour=red"}, []string{"--property colour: not a property the profile asks for"}},
	} {
		pub, err := preparePublication(data, plateFlags(c.props...), []string{plateRead(t)}, "")
		must(t, err)
		_, err = pub.crate(tgt)
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if !strings.HasPrefix(err.Error(), "dataset does not meet profile Plate read (https://example.org/profiles/plate-read/0.1.0):") {
			t.Errorf("%s: heading %v", name, err)
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %q not in\n%v", name, w, err)
			}
		}
	}

	pub, err := preparePublication(dataset(t, map[string]string{"other.csv": "a"}), plateFlags("plate_id=P-0001"), []string{plateRead(t)}, "")
	must(t, err)
	if _, err := pub.crate(tgt); err == nil || !strings.Contains(err.Error(), "files: no file is what the profile asks for\n      The reader's export, saved as readings.csv") {
		t.Errorf("files: %v", err)
	}
}

func TestTypedPropertiesCarryTheirUnits(t *testing.T) {
	pub, err := preparePublication(dataset(t, map[string]string{"readings.csv": "a,b"}), plateFlags("plate_id=P-0001", "wavelength_nm=450", "lidded=false"), []string{plateRead(t)}, "")
	must(t, err)
	raw, err := pub.crate(target{User: "u@example.org"})
	must(t, err)
	g := crateGraph(t, raw)
	root := g["./"]
	if q := g[refID(root["wavelength_nm"])]; q["@type"] != "QuantitativeValue" || q["value"] != float64(450) || q["unitCode"] != "http://qudt.org/vocab/unit/NanoM" || q["unitText"] != "nm" {
		t.Errorf("wavelength_nm: %v", q)
	}
	if root["lidded"] != false || root["plate_id"] != "P-0001" {
		t.Errorf("lidded %v, plate_id %v", root["lidded"], root["plate_id"])
	}
	if term := g[propertyTerms+"plate_id"]; term["@type"] != "rdf:Property" || term["name"] != "Plate barcode" || term["description"] != "On the side of the plate" {
		t.Errorf("plate_id's term: %v", term)
	}
	var doc struct {
		Context []any `json:"@context"`
	}
	must(t, json.Unmarshal(raw, &doc))
	if local, _ := doc.Context[1].(map[string]any); doc.Context[0] != roCrateContext || local["plate_id"] != propertyTerms+"plate_id" || len(local) != 3 {
		t.Errorf("context %v", doc.Context)
	}
	if len(asList(root["additionalProperty"])) != 3 {
		t.Errorf("a declared property is also an additionalProperty: %v", root["additionalProperty"])
	}
	c, err := readCrate(raw)
	must(t, err)
	stated, _, err := c.statement()
	must(t, err)
	if stated.Properties["wavelength_nm"] != "450" || stated.Properties["lidded"] != "false" {
		t.Errorf("read back as %v", stated.Properties)
	}
}

func TestDeclaredFollowsRefsWithinTheProfileOnce(t *testing.T) {
	got := declared([]byte(`{"allOf": [{"$ref": "#/$defs/a"}], "$defs": {"a": {"required": ["plate_id"], "$ref": "#/$defs/b"}, "b": {"properties": {"well": {"type": "string"}}, "$ref": "#/$defs/a"}}}`))
	if len(got) != 2 || got["plate_id"] == nil || got["well"]["type"] != "string" {
		t.Fatalf("declared %v", got)
	}
}

func TestBronzeFrameReadsPropertyTerms(t *testing.T) {
	var frame struct {
		Context []any `json:"@context"`
	}
	must(t, json.Unmarshal(profiles.BronzeFrame, &frame))
	if local, _ := frame.Context[1].(map[string]any); local["@vocab"] != propertyTerms {
		t.Fatalf("frame.json's @vocab is %v, but crates define properties under %s", local["@vocab"], propertyTerms)
	}
}

func TestDatasetKeepsEachSchemaItMet(t *testing.T) {
	pub, err := preparePublication(dataset(t, map[string]string{"readings.csv": "a,b"}), plateFlags("plate_id=P-0001"), []string{plateRead(t)}, "")
	must(t, err)
	raw, err := pub.crate(target{User: "u@example.org"})
	must(t, err)
	g := crateGraph(t, raw)
	var parts []string
	for _, p := range asList(g["./"]["hasPart"]) {
		parts = append(parts, refID(p))
	}
	want := []string{"run1/readings.csv", "ro-crate-profiles/bronze/0.8.0/profile.json", "ro-crate-profiles/plate-read/0.1.0/profile.json"}
	if !slices.Equal(parts, want) {
		t.Fatalf("hasPart %v", parts)
	}
	file := g["ro-crate-profiles/plate-read/0.1.0/profile.json"]
	if file["encodingFormat"] != "application/schema+json" || refID(file["conformsTo"]) != "https://json-schema.org/draft/2020-12/schema" || file["sha256"] == nil {
		t.Errorf("schema file %v", file)
	}
	prof := g["https://example.org/profiles/plate-read/0.1.0"]
	desc := g[refID(prof["hasResource"])]
	if refID(prof["isProfileOf"]) != bronzeProfileID(t) || !slices.Contains(typesOf(desc), "ResourceDescriptor") || refID(desc["hasArtifact"]) != "ro-crate-profiles/plate-read/0.1.0/profile.json" || refID(desc["hasRole"]) != roleSchema {
		t.Errorf("profile %v, descriptor %v", prof, desc)
	}
	if !strings.Contains(g["./"]["description"].(string), "Dataset of 1 file from run1") {
		t.Errorf("description counts the schemas: %v", g["./"]["description"])
	}
}

func TestPublishedSchemasAreFetchedBesideTheData(t *testing.T) {
	tg := emulator(t, uploadPerms)
	ctx := context.Background()
	id := newID()
	pub, err := preparePublication(dataset(t, map[string]string{"readings.csv": "a,b"}), plateFlags("plate_id=P-0001"), []string{plateRead(t)}, id)
	must(t, err)
	must(t, upload(ctx, tg, pub))
	stored := storedNow(t, tg, id)
	if _, ok := stored["ro-crate-profiles/plate-read/0.1.0/profile.json"]; !ok {
		t.Fatalf("stored %v", stored)
	}
	got, err := download(ctx, tg, id, t.TempDir())
	must(t, err)
	if got.dataPath != filepath.Join(got.path, "run1") {
		t.Errorf("data_path %s", got.dataPath)
	}
	body, err := os.ReadFile(filepath.Join(got.path, profilesDir, "plate-read", "0.1.0", "profile.json"))
	if err != nil || string(body) != plateReadProfile {
		t.Errorf("fetched schema %q %v", body, err)
	}

	again, err := preparePublication(dataset(t, map[string]string{"readings.csv": "a,b"}), plateFlags("plate_id=P-0001"), []string{plateRead(t)}, id)
	must(t, err)
	must(t, upload(ctx, tg, again))

	changed := filepath.Join(t.TempDir(), "profiles", "plate-read", "0.1.0")
	writeFile(t, filepath.Join(changed, "profile.json"), strings.Replace(plateReadProfile, `"Plate read"`, `"Plate reading"`, 1))
	other, err := preparePublication(dataset(t, map[string]string{"readings.csv": "a,b"}), plateFlags("plate_id=P-0001"), []string{changed}, id)
	must(t, err)
	err = upload(ctx, tg, other)
	if _, ok := errors.AsType[idTaken](err); !ok || !strings.Contains(err.Error(), "ro-crate-profiles/plate-read/0.1.0/profile.json") {
		t.Fatalf("another schema under the same ID: %v", err)
	}
}

func TestSeveralProfiles(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "profiles", "minimal-silver", "0.1.0", "profile.json"), minimalSilverProfile)
	writeFile(t, filepath.Join(root, "profiles", "cell-painting", "0.1.0", "profile.json"), cellPaintingProfile)
	writeFile(t, filepath.Join(root, "profiles", "plate-read", "0.1.0", "profile.json"), plateReadProfile)
	dir := func(name string) string { return filepath.Join(root, "profiles", name, "0.1.0") }
	prof, err := loadProfiles([]string{dir("cell-painting"), dir("plate-read"), dir("minimal-silver")})
	must(t, err)
	want := []string{bronzeProfileID(t), "https://example.org/profiles/minimal-silver/0.1.0", "https://example.org/profiles/cell-painting/0.1.0", "https://example.org/profiles/plate-read/0.1.0"}
	if got := prof.ids(); !slices.Equal(got, want) {
		t.Fatalf("chain %v", got)
	}

	elsewhere := filepath.Join(t.TempDir(), "profiles", "plate-read", "0.1.0")
	writeFile(t, filepath.Join(elsewhere, "profile.json"), strings.Replace(plateReadProfile, `"Plate read"`, `"Plate"`, 1))
	if _, err := loadProfiles([]string{dir("plate-read"), elsewhere}); err == nil || !strings.Contains(err.Error(), "two copies of https://example.org/profiles/plate-read/0.1.0 differ") {
		t.Errorf("differing copies: %v", err)
	}
	clash := filepath.Join(t.TempDir(), "profiles", "plate-read", "0.1.0")
	writeFile(t, filepath.Join(clash, "profile.json"), strings.Replace(plateReadProfile, "https://example.org/profiles/plate-read", "https://example.com/plate-read", 1))
	if _, err := loadProfiles([]string{dir("plate-read"), clash}); err == nil || !strings.Contains(err.Error(), "are both plate-read 0.1.0") {
		t.Errorf("same name and version: %v", err)
	}
}

func TestAFolderNamedLikeTheSchemasIsRefused(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Ro-Crate-Profiles")
	writeFile(t, filepath.Join(dir, "a.txt"), "a")
	if _, err := preparePublication(dir, provenanceFlags{}, nil, ""); err == nil || !strings.Contains(err.Error(), "which lbf keeps for the schemas") {
		t.Fatalf("got %v", err)
	}
}

func TestAProfileOnAnotherBronzeSaysWhatToChange(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "silver", "0.1.0")
	writeFile(t, filepath.Join(dir, "profile.json"), `{"$id": "https://example.org/profiles/silver/0.1.0", "$ref": "https://github.com/ImperialCollegeLondon/lbf-data-tools/tree/main/profiles/bronze/0.4.0"}`)
	_, err := loadProfile(dir)
	if err == nil || !strings.Contains(err.Error(), "builds on bronze 0.4.0, but this lbf checks bronze 0.8.0") || !strings.Contains(err.Error(), "whose $ref is "+bronzeProfileID(t)) {
		t.Fatalf("got %v", err)
	}
}

func TestProfilesCheck(t *testing.T) {
	_, problems, err := checkProfile(plateRead(t))
	must(t, err)
	if len(problems) > 0 {
		t.Fatalf("a ready profile: %v", problems)
	}

	child := filepath.Join(filepath.Dir(filepath.Dir(plateRead(t))), "plate-read-strict", "0.1.0")
	writeFile(t, filepath.Join(child, "profile.json"), `{"$id": "https://example.org/profiles/plate-read-strict/0.1.0", "$ref": "https://example.org/profiles/plate-read/0.1.0",
  "required": ["lidded"], "properties": {"plate_id": {"maxLength": 6}}}`)
	_, problems, err = checkProfile(child)
	must(t, err)
	if len(problems) > 0 {
		t.Fatalf("a profile refining what it builds on: %v", problems)
	}

	dir := filepath.Join(t.TempDir(), "profiles", "rough", "0.1.0")
	writeFile(t, filepath.Join(dir, "profile.json"), roughProfile)
	_, problems, err = checkProfile(dir)
	must(t, err)
	if slices.ContainsFunc(problems, func(p string) bool { return strings.HasPrefix(p, "property f") || strings.HasPrefix(p, "property h") }) {
		t.Errorf("a property described across schemas is reported:\n%s", strings.Join(problems, "\n"))
	}
	for _, want := range []string{
		"/: titel is not a JSON Schema keyword, so nothing checks it; did you mean title?",
		`property a has no type; give "string", "integer", "number" or "boolean", or a list of choices`,
		"property b has no title, which a form shows as its label",
		"property b is required, so a default would answer for whoever publishes; leave it out",
		"property b: example xy does not meet the property's own rules",
		"property c gives only one of unitCode and unitText",
		"property c has unitCode nm, but it must be a unit's URL",
		"property e has no type",
		"property g: example 5 does not meet the property's own rules",
		"property d has type object, but a property's value is text, a number or true/false",
	} {
		if !slices.Contains(problems, want) && !slices.ContainsFunc(problems, func(p string) bool { return strings.HasPrefix(p, want) }) {
			t.Errorf("missing %q in\n%s", want, strings.Join(problems, "\n"))
		}
	}
}
