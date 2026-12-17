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
)

const plateReadProfile = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "https://example.org/profiles/plate-read/0.1.0",
  "$ref": "https://github.com/ImperialCollegeLondon/lbf-cli/tree/main/profiles/bronze/0.9.0",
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
  "$ref": "https://github.com/ImperialCollegeLondon/lbf-cli/tree/main/profiles/bronze/0.9.0",
  "required": ["a", "b"],
  "properties": {
    "a": {"title": "A", "description": "a", "examples": ["x"]},
    "b": {"type": "string", "default": "x", "minLength": 3, "examples": ["xy"]},
    "c": {"title": "C", "description": "c", "properties": {"value": {"type": "number", "examples": [1]}, "unitCode": {"const": "nm"}}},
    "d": {"type": "object", "title": "D", "description": "d", "examples": [{}]},
    "f": {"$ref": "#/$defs/count", "title": "F", "description": "f", "examples": [2]},
    "g": {"$ref": "#/$defs/length"},
    "h": {"$ref": "#/$defs/strict"}
  },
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

func profileWith(t *testing.T, body string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "profiles", "p", "0.1.0")
	writeFile(t, filepath.Join(dir, "profile.json"), `{"$id": "https://example.org/profiles/p/0.1.0", "title": "P"`+body+`}`)
	return dir
}

func TestAProfileNothingWouldCheckIsRefused(t *testing.T) {
	bronze := `, "$ref": "` + bronzeProfileID(t) + `"`
	file := func(body string) string { return `, "properties": {"hasPart": {"contains": ` + body + `}}` }
	table := func(schema string) string {
		return file(`{"properties": {"text": {"contentMediaType": "text/csv", "contentSchema": ` + schema + `}}}`)
	}
	for name, c := range map[string]struct{ body, want string }{
		"misspelt keyword":         {`, "titel": "x"`, "/: titel is not a JSON Schema keyword, so nothing checks it"},
		"misspelt keyword, deep":   {file(`{"propertise": {}}`), "/properties/hasPart/contains: propertise is not a JSON Schema keyword"},
		"earlier draft":            {bronze + `, "$schema": "http://json-schema.org/draft-07/schema#"`, "/$schema: must be https://json-schema.org/draft/2020-12/schema"},
		"closed root":              {`, "additionalProperties": false`, "/additionalProperties: false would refuse the crate's own terms"},
		"misspelt file term":       {file(`{"properties": {"@idd": {"pattern": "x"}}}`), "/properties/hasPart/contains/properties: @idd names something lbf does not record of a file"},
		"undeclared, required":     {`, "required": ["plate_id"]`, "it asks for plate_id without declaring it; list plate_id under the profile's own properties"},
		"undeclared, in condition": {`, "if": {"properties": {"plate_id": {"const": "P"}}}`, "it asks for plate_id without declaring it"},
		"undeclared, behind $ref":  {`, "allOf": [{"$ref": "#/$defs/a"}], "$defs": {"a": {"required": ["well"], "$ref": "#/$defs/b"}, "b": {"$ref": "#/$defs/a"}}`, "it asks for well without declaring it"},
		"text without a schema":    {file(`{"properties": {"text": {"minLength": 5}}}`), "/properties/hasPart/contains/properties/text: "},
		"text of another type":     {file(`{"properties": {"text": {"contentMediaType": "image/png", "contentSchema": {}}}}`), "/properties/hasPart/contains/properties/text"},
		"check across rows":        {table(`{"items": {}, "uniqueItems": true}`), "uniqueItems must be an array whose items describe one row"},
	} {
		_, err := loadProfile(profileWith(t, c.body))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %q not in\n%v", name, c.want, err)
		}
	}
	for name, body := range map[string]string{
		"x- annotation":                  `, "x-form": {"a": 1}`,
		"a declared property, required":  `, "required": ["a"], "properties": {"a": {"type": "string"}}`,
		"a column named as a file isn't": table(`{"type": "array", "items": {"properties": {"text": {"type": "string"}, "sha": {}}}}`),
	} {
		if _, err := loadProfile(profileWith(t, body)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestProfilesOnAnEarlierBronzeStillWork(t *testing.T) {
	const earlier = "https://github.com/ImperialCollegeLondon/lbf-cli/tree/main/profiles/bronze/0.8.0"
	pub, err := preparePublication(dataset(t, map[string]string{"a.csv": "a"}), provenanceFlags{}, []string{profileWith(t, `, "$ref": "`+earlier+`"`)}, "")
	must(t, err)
	if want := []string{bronzeProfileID(t), earlier, "https://example.org/profiles/p/0.1.0"}; !slices.Equal(pub.Profile.ids(), want) {
		t.Fatalf("chain %v", pub.Profile.ids())
	}
	_, err = pub.crate(target{User: "u"})
	must(t, err)
}

func crateError(t *testing.T, files map[string]string, profile string) string {
	t.Helper()
	pub, err := preparePublication(dataset(t, files), provenanceFlags{}, []string{profileWith(t, profile)}, "")
	must(t, err)
	if _, err = pub.crate(target{User: "u"}); err != nil {
		_, problems, _ := strings.Cut(err.Error(), "\n")
		return problems
	}
	return ""
}

func TestLayoutNamesEachFileOnce(t *testing.T) {
	layout := `, "properties": {"hasPart": {"allOf": [
	  {"description": "The reader's export", "contains": {"required": ["@id"], "properties": {"@id": {"pattern": "/readings\\.csv$"}}}},
	  {"description": "Both photos", "minContains": 2, "contains": {"required": ["@id"], "properties": {"@id": {"pattern": "\\.tif$"}}}},
	  {"description": "Notes, if any", "minContains": 0, "contains": {"required": ["@id"], "properties": {"@id": {"pattern": "/notes\\.txt$"}}}}
	], "unevaluatedItems": false}}`
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"as asked":       {map[string]string{"readings.csv": "a", "a.tif": "a", "b.tif": "b"}, ""},
		"with the extra": {map[string]string{"readings.csv": "a", "a.tif": "a", "b.tif": "b", "notes.txt": "n"}, ""},
		"a stray":        {map[string]string{"readings.csv": "a", "a.tif": "a", "b.tif": "b", "my junk.tmp": "j"}, "  file run1/my junk.tmp: is not a file the profile asks for"},
		"none":           {map[string]string{"a.tif": "a", "b.tif": "b"}, "  files: no file is what the profile asks for\n      The reader's export"},
		"too few":        {map[string]string{"readings.csv": "a", "a.tif": "a"}, "  files: 1 of the files are what the profile asks for, but at least 2 must be\n      Both photos"},
	} {
		if got := crateError(t, c.files, layout); got != c.want {
			t.Errorf("%s: got\n%s\nwant\n%s", name, got, c.want)
		}
	}
}

func TestProfilesCheckWhatFilesHold(t *testing.T) {
	contents := `, "properties": {"hasPart": {"allOf": [
	  {"contains": {"required": ["@id"], "properties": {"@id": {"pattern": "_cells\\.csv$"}, "text": {"contentMediaType": "text/csv", "contentSchema": {
	    "type": "array", "minItems": 1, "items": {"$ref": "#/$defs/cell"}}}}}},
	  {"minContains": 0, "contains": {"required": ["@id"], "properties": {"@id": {"pattern": "/settings\\.json$"}, "text": {"contentMediaType": "application/json", "contentSchema": {
	    "required": ["gain"], "properties": {"gain": {"type": "integer"}}}}}}}
	]}}, "$defs": {"cell": {"required": ["well", "od"], "properties": {
	  "well": {"type": "string"}, "od": {"title": "Optical density", "type": "number", "minimum": 0}, "kept": {"type": "boolean"}}}}`
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"good":            {map[string]string{"1_cells.csv": "\ufeffwell,od,kept,more\n0012,0.5,true,x\nA2,1e3,,\n", "settings.json": `{"gain": 3}`}, ""},
		"not a number":    {map[string]string{"1_cells.csv": "well,od\nA1,1\nA2,banana\n"}, "  run1/1_cells.csv, row 3: od \"banana\": is text, but must be a number\n      Optical density"},
		"out of range":    {map[string]string{"1_cells.csv": "well,od\nA1,-1\n"}, "  run1/1_cells.csv, row 2: od \"-1\": is -1, but must be at least 0\n      Optical density"},
		"every match":     {map[string]string{"1_cells.csv": "well,od\nA1,1\n", "2_cells.csv": "well\nA1\n"}, "  run1/2_cells.csv: has no column od\n      Optical density"},
		"empty cell":      {map[string]string{"1_cells.csv": "well,od\nA1,\n"}, "  run1/1_cells.csv, row 2: od is empty"},
		"no rows":         {map[string]string{"1_cells.csv": "well,od\n"}, "  run1/1_cells.csv: has 0 rows under its header, but must have at least 1"},
		"empty file":      {map[string]string{"1_cells.csv": ""}, "  run1/1_cells.csv: is empty, but must have a header row"},
		"repeated column": {map[string]string{"1_cells.csv": "od,od\n"}, "  run1/1_cells.csv: has two columns named \"od\""},
		"ragged":          {map[string]string{"1_cells.csv": "well,od\nA1\n"}, "  run1/1_cells.csv, row 2: cannot be read"},
		"JSON value":      {map[string]string{"1_cells.csv": "well,od\nA1,1\n", "settings.json": `{"gain": "high"}`}, "  run1/settings.json, gain: is text, but must be a whole number"},
		"not JSON":        {map[string]string{"1_cells.csv": "well,od\nA1,1\n", "settings.json": `{`}, "  run1/settings.json: is not JSON"},
	} {
		got := crateError(t, c.files, contents)
		if c.want == "" && got != "" || !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: got\n%s\nwant\n%s", name, got, c.want)
		}
	}
	if got := crateError(t, map[string]string{"1_cells.csv": "well,od\n" + strings.Repeat("A1,x\n", 50)}, contents); strings.Count(got, "must be a number") != contentProblems || !strings.Contains(got, "stopped reading") {
		t.Errorf("a file wrong throughout: %s", got)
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
	want := []string{"run1/readings.csv", "ro-crate-profiles/bronze/0.9.0/profile.json", "ro-crate-profiles/plate-read/0.1.0/profile.json"}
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
	if err == nil || !strings.Contains(err.Error(), "builds on bronze 0.4.0, but this lbf checks bronze 0.9.0") || !strings.Contains(err.Error(), "whose $ref is "+bronzeProfileID(t)) {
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
		`property a has no type; give "string", "integer", "number" or "boolean", or a list of choices`,
		"property b has no title, which a form shows as its label",
		"property b is required, so a default would answer for whoever publishes; leave it out",
		"property b: example xy does not meet the property's own rules",
		"property c gives only one of unitCode and unitText",
		"property c has unitCode nm, but it must be a unit's URL",
		"property g: example 5 does not meet the property's own rules",
		"property d has type object, but a property's value is text, a number or true/false",
	} {
		if !slices.Contains(problems, want) && !slices.ContainsFunc(problems, func(p string) bool { return strings.HasPrefix(p, want) }) {
			t.Errorf("missing %q in\n%s", want, strings.Join(problems, "\n"))
		}
	}
}

func TestANewProfileAcceptsItsExample(t *testing.T) {
	t.Chdir(t.TempDir())
	example := dataset(t, map[string]string{"plate reads/1.csv": "well,od,note,id\nA1,0.5,,0012\nB1,2,x,0013\n", "plate reads/2.csv": "well,od,note,id\nA1,1,,0014\n", "settings (1).json": "{}"})
	file, err := writeNewProfile("plate-read", example, []string{"plate_id"})
	must(t, err)
	dir := filepath.Dir(file)
	publish := func(data string, props ...string) error {
		pub, err := preparePublication(data, plateFlags(props...), []string{dir}, "")
		must(t, err)
		_, err = pub.crate(target{User: "u"})
		return err
	}
	must(t, publish(example, "plate_id=P1"))
	if err := publish(example); err == nil || !strings.Contains(err.Error(), "missing --property plate_id") {
		t.Errorf("without the property: %v", err)
	}
	for _, c := range []struct{ table, want string }{
		{"well,od,id\nA1,high,0012\n", `od "high": is text, but must be a number`},
		{"well,od,id\nA1,1,0012\n", ""},
	} {
		err := publish(dataset(t, map[string]string{"plate reads/9.csv": c.table, "settings (1).json": "{}"}), "plate_id=P1")
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%q: %v", c.table, err)
		}
	}
	if _, err := writeNewProfile("plate-read", example, nil); err == nil || !strings.Contains(err.Error(), "already there") {
		t.Errorf("replaced a profile: %v", err)
	}
	if _, err := writeNewProfile("other", example, []string{"version"}); err == nil || !strings.Contains(err.Error(), "RO-Crate's own word") {
		t.Errorf("a property RO-Crate defines: %v", err)
	}
	if _, err := os.Stat(filepath.Join("profiles", "other", "0.1.0", "profile.json")); !os.IsNotExist(err) {
		t.Errorf("a profile lbf cannot load was left behind: %v", err)
	}
}
