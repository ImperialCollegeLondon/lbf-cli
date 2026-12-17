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

const bronzeForTests = "https://raw.githubusercontent.com/ImperialCollegeLondon/lbf-cli/main/profiles/bronze/0.10.0/ro-crate-metadata.json#profile"

// A MASP profile crate: the rules every profile needs to find the root, then those given.
func maspCrate(id, name string, parents []string, rules ...string) string {
	rules = append([]string{
		`{"@id": "#Descriptor", "@type": "rdfs:Class", "name": "Descriptor", "prov:specializationOf": {"@id": "http://schema.org/CreativeWork"}, "sh:minCount": 1, "sh:maxCount": 1}`,
		propRule("#Descriptor", "@id", `"sh:minCount": 1`, "#descriptor-id"),
		valueOf("#descriptor-id", `"ro-crate-metadata.json"`),
		propRule("#Descriptor", "about", `"sh:minCount": 1`, "#Root"),
		`{"@id": "#Root", "@type": "rdfs:Class", "name": "Dataset", "prov:specializationOf": {"@id": "http://schema.org/Dataset"}, "sh:minCount": 1}`,
	}, rules...)
	var listed []any
	for _, r := range rules {
		var e map[string]any
		if err := json.Unmarshal([]byte(r), &e); err != nil {
			panic(err.Error() + ": " + r)
		}
		listed = append(listed, map[string]any{"@id": e["@id"]})
	}
	of := []any{map[string]any{"@id": "https://w3id.org/ro/crate/1.3"}}
	for _, parent := range parents {
		of = append(of, map[string]any{"@id": parent})
	}
	head, _ := json.Marshal([]any{
		map[string]any{"@id": crateName, "@type": "CreativeWork", "about": map[string]any{"@id": id}},
		map[string]any{"@id": id, "@type": []string{"Dataset", "Profile"}, "name": name, "isProfileOf": of, "hasResource": map[string]any{"@id": "#rules"}},
		map[string]any{"@id": "#rules", "@type": "ResourceDescriptor", "hasRole": map[string]any{"@id": roleSchema}, "hasPart": listed},
	})
	return `{"@context": ["https://w3id.org/ro/crate/1.3/context", {"sh": "http://www.w3.org/ns/shacl#"}], "@graph": ` +
		strings.TrimSuffix(string(head), "]") + ",\n" + strings.Join(rules, ",\n") + "]}"
}

func propRule(class, label, more string, ranges ...string) string {
	if more != "" {
		more = ", " + more
	}
	var to []string
	for _, r := range ranges {
		to = append(to, `{"@id": "`+r+`"}`)
	}
	if len(to) > 0 {
		more += `, "rangeIncludes": [` + strings.Join(to, ", ") + `]`
	}
	return `{"@id": "` + class + "-" + strings.TrimPrefix(label, "@") + `", "@type": "rdf:Property", "rdfs:label": "` + label + `", "domainIncludes": {"@id": "` + class + `"}` + more + `}`
}

func valueOf(id, value string) string {
	return `{"@id": "` + id + `", "@type": "PropertyValue", "name": "` + strings.TrimPrefix(id, "#") + `", "value": ` + value + `, "sh:minCount": 1}`
}

// A class of files whose path matches a pattern.
func fileClass(id, description, pattern, more string) []string {
	if more != "" {
		more = ", " + more
	}
	return []string{
		`{"@id": "` + id + `", "@type": "rdfs:Class", "name": "` + description + `", "prov:specializationOf": {"@id": "http://schema.org/MediaObject"}` + more + `}`,
		propRule(id, "@id", "", id+"-path"), valueOf(id+"-path", `"`+pattern+`"`),
	}
}

var keptProfiles = fileClass("#Kept", "Kept profiles", `/^ro-crate-profiles\\//`, "")

var plateReadProfile = maspCrate("https://example.org/profiles/plate-read/0.1.0", "Plate read", []string{bronzeForTests},
	propRule("#Root", "hasPart", "", "#readings"),
	`{"@id": "#readings", "@type": "PropertyValue", "name": "The reader's export", "description": "Saved as readings.csv", "value": "/(^|\\/)readings\\.csv$/", "sh:minCount": 1}`,
	propRule("#Root", "additionalProperty", "", "#Own"),
	`{"@id": "#Own", "@type": "rdfs:Class", "name": "lbf's own", "prov:specializationOf": {"@id": "http://schema.org/PropertyValue"}}`,
	propRule("#Own", "name", "", "#own-names"), valueOf("#own-names", `"nothing else"`),
	propRule("#Root", "plate_id", `"name": "Plate barcode", "description": "On the side of the plate, e.g. P-0001", "sh:minCount": 1, "sh:maxCount": 1`, "#plate-id"),
	valueOf("#plate-id", `"/^P-[0-9]{4}$/"`),
	propRule("#Root", "wavelength_nm", `"name": "Wavelength", "description": "In nanometres, e.g. 450", "sh:maxCount": 1`, "#Wavelength"),
	`{"@id": "#Wavelength", "@type": "rdfs:Class", "name": "Wavelength", "prov:specializationOf": {"@id": "http://schema.org/QuantitativeValue"}}`,
	propRule("#Wavelength", "value", `"sh:minCount": 1, "sh:minInclusive": 200, "sh:maxInclusive": 1000`, "Integer"),
	propRule("#Wavelength", "unitCode", `"sh:minCount": 1`, "#nm-code"), valueOf("#nm-code", `"http://qudt.org/vocab/unit/NanoM"`),
	propRule("#Wavelength", "unitText", `"sh:minCount": 1`, "#nm"), valueOf("#nm", `"nm"`),
	propRule("#Root", "lidded", `"name": "Lidded with", "description": "Whether the plate was read with its lid on", "sh:maxCount": 1`, "Boolean"),
)

func plateRead(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "profiles", "plate-read", "0.1.0")
	writeFile(t, filepath.Join(dir, crateName), plateReadProfile)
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
		"pattern":      {[]string{"plate_id=X1"}, []string{"--property plate_id: 'X1' is not in the form the profile asks for", "Plate barcode; On the side of the plate, e.g. P-0001"}},
		"range":        {[]string{"plate_id=P-0001", "wavelength_nm=9000"}, []string{"--property wavelength_nm: is 9000, but must be at most 1000", "Wavelength; In nanometres, e.g. 450"}},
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
	if _, err := pub.crate(tgt); err == nil || !strings.Contains(err.Error(), "files: no file is what the profile asks for\n      The reader's export; Saved as readings.csv") {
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
	if q := g[refID(root["wavelength_nm"])]; q["@type"] != "QuantitativeValue" || q["name"] != "Wavelength" || q["value"] != float64(450) || q["unitCode"] != "http://qudt.org/vocab/unit/NanoM" || q["unitText"] != "nm" {
		t.Errorf("wavelength_nm: %v", q)
	}
	if root["lidded"] != false || root["plate_id"] != "P-0001" {
		t.Errorf("lidded %v, plate_id %v", root["lidded"], root["plate_id"])
	}
	if term := g[propertyTerms+"plate_id"]; term["@type"] != "rdf:Property" || term["name"] != "Plate barcode" || term["description"] != "On the side of the plate, e.g. P-0001" {
		t.Errorf("plate_id's term: %v", term)
	}
	var doc struct {
		Context []any `json:"@context"`
	}
	must(t, json.Unmarshal(raw, &doc))
	if local, _ := doc.Context[1].(map[string]any); doc.Context[0] != roCrateContext || local["plate_id"] != propertyTerms+"plate_id" || len(local) != 3 {
		t.Errorf("context %v", doc.Context)
	}
	if root["additionalProperty"] != nil {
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

func profileWith(t *testing.T, rules ...string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "profiles", "p", "0.1.0")
	writeFile(t, filepath.Join(dir, crateName), maspCrate("https://example.org/profiles/p/0.1.0", "P", []string{bronzeForTests}, rules...))
	return dir
}

func TestAProfileNothingWouldCheckIsRefused(t *testing.T) {
	class := func(id, more string) string {
		return `{"@id": "` + id + `", "@type": "rdfs:Class", "name": "c", "prov:specializationOf": {"@id": "http://schema.org/CreativeWork"}` + more + `}`
	}
	for name, c := range map[string]struct {
		rules []string
		want  string
	}{
		"misspelt term":           {[]string{propRule("#Root", "a", `"sh:mincount": 1`, "Text")}, "#Root-a: sh:mincount is not part of a MASP rule, so nothing checks it"},
		"a SHACL word MASP lacks": {[]string{propRule("#Root", "a", `"sh:pattern": "x"`, "Text")}, "#Root-a: sh:pattern is not part of a MASP rule"},
		"a kind of no rule":       {[]string{`{"@id": "#x", "@type": "Thing"}`}, "#x: is a Thing, which is not a kind of MASP rule"},
		"no such class":           {[]string{propRule("#Nowhere", "a", "", "Text")}, "#Nowhere-a: domainIncludes #Nowhere, which is not a class the profile lists"},
		"no such range":           {[]string{propRule("#Root", "a", "", "Txet")}, "#Root-a: rangeIncludes Txet, which is neither a rule the profile lists nor one of Text"},
		"a value not required":    {[]string{propRule("#Root", "a", "", "#v"), `{"@id": "#v", "@type": "PropertyValue", "value": "x"}`}, "#v: has no sh:minCount, so a may hold anything"},
		"a class out of reach":    {[]string{class("#Lost", "")}, "#Lost: no rule leads to it from the root"},
		"a pattern Go cannot run": {[]string{propRule("#Root", "a", "", "#v"), valueOf("#v", `"/^(?!x)/"`)}, "lookaheads and backreferences are not supported"},
		"another term":            {[]string{propRule("#Root", "a", `"sh:minInclusive": "one"`, "Integer")}, "#Root-a: sh:minInclusive must be a number"},
		"RO-Crate's word":         {[]string{propRule("#Root", "version", "", "Text")}, "version is RO-Crate's own word"},
		"a file's unknown term":   {append(fileClass("#F", "f", "/x/", `"sh:minCount": 1`), propRule("#F", "author", "", "Text")), "#F-author checks a file's author, which lbf does not record"},
		"no room for profiles":    {append(fileClass("#F", "f", "/x/", ""), propRule("#Root", "hasPart", "", "#F")), "#Root-hasPart: refuses the profiles every dataset keeps in ro-crate-profiles/"},
		"one format for any file": {append(fileClass("#F", "f", "/x/", `"sh:minCount": 1`), propRule("#F", "encodingFormat", `"sh:maxCount": 1`, "Text")), "#F-encodingFormat: has sh:maxCount 1, which MASP applies to every file"},
		"a schema elsewhere": {append(fileClass("#F", "f", "/x/", `"sh:minCount": 1`), propRule("#F", "conformsTo", "", "#s"), valueOf("#s", `{"@id": "https://example.com/s.json"}`)),
			"conforms to https://example.com/s.json, which lbf cannot check"},
	} {
		_, err := loadProfile(profileWith(t, c.rules...))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %q not in\n%v", name, c.want, err)
		}
	}

	replaced := func(old, new string) string {
		dir := filepath.Join(t.TempDir(), "p", "0.1.0")
		body := maspCrate("https://example.org/profiles/p/0.1.0", "P", nil)
		if !strings.Contains(body, old) {
			t.Fatalf("%s is not in the profile", old)
		}
		writeFile(t, filepath.Join(dir, crateName), strings.Replace(body, old, new, 1))
		return dir
	}
	for _, c := range []struct{ old, new, want string }{
		{`{"sh": "http://www.w3.org/ns/shacl#"}`, `{}`, `its @context must have "sh"`},
		{`"http://schema.org/Dataset"}, "sh:minCount": 1`, `"http://schema.org/Dataset"}`, "#Root: has no sh:minCount 1"},
		{`"http://schema.org/Dataset"}, "sh:minCount": 1`, `"http://schema.org/Dataset"}, "sh:minCount": 1, "sh:maxCount": 1`, "also describes a derived dataset's parent"},
		{`"rdfs:label": "@id"`, `"rdfs:label": "identifier"`, "nothing says which class is the crate's root"},
		{`"@graph": [`, `"@graph": [{"@id": "#extra", "@type": "rdfs:Class"}, `, "#extra: is a rule the schema's hasPart does not list"},
	} {
		if _, err := loadProfile(replaced(c.old, c.new)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q not in\n%v", c.want, err)
		}
	}
}

func TestAJSONSchemaProfileSaysWhatToDo(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "silver", "0.4.0")
	writeFile(t, filepath.Join(dir, "profile.json"), `{"$id": "https://example.org/profiles/silver/0.4.0"}`)
	for _, path := range []string{dir, filepath.Join(dir, "profile.json")} {
		if _, err := loadProfile(path); err == nil || !strings.Contains(err.Error(), "is a JSON Schema profile, which lbf checked before bronze 0.10.0; give the profile a new version written as a MASP profile crate") {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func crateError(t *testing.T, files map[string]string, profile string) string {
	t.Helper()
	pub, err := preparePublication(dataset(t, files), provenanceFlags{}, []string{profile}, "")
	must(t, err)
	if _, err = pub.crate(target{User: "u"}); err != nil {
		_, problems, _ := strings.Cut(err.Error(), "\n")
		return problems
	}
	return ""
}

func TestLayoutNamesEachFileOnce(t *testing.T) {
	layout := profileWith(t, slices.Concat(
		fileClass("#Export", "The reader's export", `/\\/readings\\.csv$/`, `"sh:minCount": 1`),
		fileClass("#Photo", "Both photos", `/\\.tif$/`, `"sh:minCount": 2`),
		fileClass("#Notes", "Notes, if any", `/\\/notes\\.txt$/`, ""), keptProfiles,
		[]string{propRule("#Root", "hasPart", "", "#Export", "#Photo", "#Notes", "#Kept")})...)
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"as asked":       {map[string]string{"readings.csv": "a", "a.tif": "a", "b.tif": "b"}, ""},
		"with the extra": {map[string]string{"readings.csv": "a", "a.tif": "a", "b.tif": "b", "notes.txt": "n"}, ""},
		"a stray":        {map[string]string{"readings.csv": "a", "a.tif": "a", "b.tif": "b", "my junk.tmp": "j"}, "  file run1/my junk.tmp: is not a file the profile asks for"},
		"none":           {map[string]string{"a.tif": "a", "b.tif": "b"}, "  files: no file is what the profile asks for\n      The reader's export"},
		"too few":        {map[string]string{"readings.csv": "a", "a.tif": "a"}, "  files: 1 of the files are what the profile asks for, but there must be at least 2\n      Both photos"},
	} {
		if got := crateError(t, c.files, layout); got != c.want {
			t.Errorf("%s: got\n%s\nwant\n%s", name, got, c.want)
		}
	}
}

// A profile whose files of one kind hold what a schema beside it says.
func contentsProfile(t *testing.T, schemas map[string][3]string) string {
	t.Helper()
	var rules []string
	for id, s := range schemas {
		rules = append(rules, fileClass(id, id, s[0], `"sh:minCount": 0, "sh:maxCount": 9`)...)
		rules = append(rules, propRule(id, "encodingFormat", `"sh:minCount": 1`, id+"-type"), valueOf(id+"-type", `"`+s[1]+`"`),
			propRule(id, "conformsTo", `"sh:minCount": 1`, id+"-schema"), valueOf(id+"-schema", `{"@id": "https://example.org/profiles/p/0.1.0/`+id[1:]+`.json"}`))
	}
	dir := profileWith(t, rules...)
	for id, s := range schemas {
		writeFile(t, filepath.Join(dir, id[1:]+".json"), s[2])
	}
	return dir
}

func TestProfilesCheckWhatFilesHold(t *testing.T) {
	contents := contentsProfile(t, map[string][3]string{
		"#Cells": {`/_cells\\.csv$/`, "text/csv", `{"type": "array", "minItems": 1, "items": {"$ref": "#/$defs/cell"}, "$defs": {"cell": {"required": ["well", "od"], "properties": {
		  "well": {"type": "string"}, "od": {"title": "Optical density", "type": "number", "minimum": 0}, "kept": {"type": "boolean"}}}}}`},
		"#Settings": {`/\\/settings\\.json$/`, "application/json", `{"required": ["gain"], "properties": {"gain": {"type": "integer"}}}`},
	})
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
		"another file":    {map[string]string{"notes.csv": "whatever\n"}, ""},
	} {
		got := crateError(t, c.files, contents)
		if c.want == "" && got != "" || !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: got\n%s\nwant\n%s", name, got, c.want)
		}
	}
	byPattern := contentsProfile(t, map[string][3]string{"#Any": {`/\\.csv$/`, "text/csv", `{"items": {
	  "properties": {"well": {"type": "string"}}, "patternProperties": {"_fraction$": {"type": "number", "maximum": 1}}, "additionalProperties": {"type": "integer"}}}`}})
	if got := crateError(t, map[string]string{"a.csv": "well,DNA_fraction,count\n01,0.5,3\n"}, byPattern); got != "" {
		t.Errorf("columns named by pattern: %s", got)
	}
	if got := crateError(t, map[string]string{"a.csv": "well,DNA_fraction,count\n01,1.5,x\n"}, byPattern); !strings.Contains(got, `DNA_fraction "1.5": is 1.5, but must be at most 1`) || !strings.Contains(got, `count "x": is text, but must be a whole number`) {
		t.Errorf("columns named by pattern, out of range: %s", got)
	}
	if got := crateError(t, map[string]string{"1_cells.csv": "well,od\n" + strings.Repeat("A1,x\n", 50)}, contents); strings.Count(got, "must be a number") != contentProblems || !strings.Contains(got, "stopped reading") {
		t.Errorf("a file wrong throughout: %s", got)
	}
}

func TestAFileSchemaNothingWouldCheckIsRefused(t *testing.T) {
	for name, c := range map[string]struct{ mediaType, schema, want string }{
		"misspelt keyword":  {"application/json", `{"propertise": {}}`, "Any.json /: propertise is not a JSON Schema keyword lbf checks"},
		"deep, in a table":  {"text/csv", `{"items": {"titel": "x"}}`, "Any.json /items: titel is not a JSON Schema keyword"},
		"earlier draft":     {"application/json", `{"$schema": "http://json-schema.org/draft-07/schema#"}`, "/$schema: must be https://json-schema.org/draft/2020-12/schema"},
		"check across rows": {"text/csv", `{"items": {}, "uniqueItems": true}`, "must be an array whose items describe one row"},
		"a kind not read":   {"image/png", `{}`, "lbf reads only text/csv, text/tab-separated-values, application/json"},
	} {
		_, err := loadProfile(contentsProfile(t, map[string][3]string{"#Any": {"/x/", c.mediaType, c.schema}}))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %q not in\n%v", name, c.want, err)
		}
	}
}

func TestDatasetKeepsTheSchemasItsFilesMet(t *testing.T) {
	prof := contentsProfile(t, map[string][3]string{"#Cells": {`/cells\\.csv$/`, "text/csv", `{"title": "Cells", "items": {"required": ["od"]}}`}})
	pub, err := preparePublication(dataset(t, map[string]string{"cells.csv": "od\n1\n", "other.csv": "x\n"}), provenanceFlags{}, []string{prof}, "")
	must(t, err)
	raw, err := pub.crate(target{User: "u"})
	must(t, err)
	must(t, checkTerms(raw))
	g := crateGraph(t, raw)
	const schema, kept = "https://example.org/profiles/p/0.1.0/Cells.json", "ro-crate-profiles/p/0.1.0/Cells.json"
	if got := refID(g["run1/cells.csv"]["conformsTo"]); got != schema {
		t.Errorf("cells.csv conforms to %q", got)
	}
	if got := g["run1/other.csv"]["conformsTo"]; got != nil {
		t.Errorf("a file lbf did not check says it conforms to %v", got)
	}
	if !slices.Contains(typesOf(g[schema]), "Profile") || g[kept]["url"] != schema || len(asList(g[kept]["encodingFormat"])) != 2 || refID(asList(g[kept]["encodingFormat"])[1]) != jsonSchema || g[kept]["conformsTo"] != nil || g[kept]["sha256"] == nil {
		t.Errorf("schema %v, kept as %v", g[schema], g[kept])
	}
}

func TestDatasetKeepsEachProfileItMet(t *testing.T) {
	pub, err := preparePublication(dataset(t, map[string]string{"readings.csv": "a,b"}), plateFlags("plate_id=P-0001"), []string{plateRead(t)}, "")
	must(t, err)
	raw, err := pub.crate(target{User: "u@example.org"})
	must(t, err)
	g := crateGraph(t, raw)
	var parts []string
	for _, p := range asList(g["./"]["hasPart"]) {
		parts = append(parts, refID(p))
	}
	want := []string{"run1/readings.csv", "ro-crate-profiles/bronze/0.10.0/ro-crate-metadata.json", "ro-crate-profiles/plate-read/0.1.0/ro-crate-metadata.json"}
	if !slices.Equal(parts, want) {
		t.Fatalf("hasPart %v", parts)
	}
	file := g["ro-crate-profiles/plate-read/0.1.0/ro-crate-metadata.json"]
	if file["encodingFormat"] != "application/ld+json" || refID(file["conformsTo"]) != maspProfile || file["sha256"] == nil {
		t.Errorf("schema file %v", file)
	}
	prof := g["https://example.org/profiles/plate-read/0.1.0"]
	desc := g[refID(prof["hasResource"])]
	if refID(prof["isProfileOf"]) != bronzeProfileID(t) || !slices.Contains(typesOf(desc), "ResourceDescriptor") || refID(desc["hasArtifact"]) != "ro-crate-profiles/plate-read/0.1.0/ro-crate-metadata.json" || refID(desc["hasRole"]) != roleSchema {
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
	if _, ok := stored["ro-crate-profiles/plate-read/0.1.0/ro-crate-metadata.json"]; !ok {
		t.Fatalf("stored %v", stored)
	}
	got, err := download(ctx, tg, id, t.TempDir())
	must(t, err)
	if got.dataPath != filepath.Join(got.path, "run1") {
		t.Errorf("data_path %s", got.dataPath)
	}
	body, err := os.ReadFile(filepath.Join(got.path, profilesDir, "plate-read", "0.1.0", crateName))
	if err != nil || string(body) != plateReadProfile {
		t.Errorf("fetched schema %q %v", body, err)
	}

	again, err := preparePublication(dataset(t, map[string]string{"readings.csv": "a,b"}), plateFlags("plate_id=P-0001"), []string{plateRead(t)}, id)
	must(t, err)
	must(t, upload(ctx, tg, again))

	changed := filepath.Join(t.TempDir(), "profiles", "plate-read", "0.1.0")
	writeFile(t, filepath.Join(changed, crateName), strings.Replace(plateReadProfile, `"Plate read"`, `"Plate reading"`, 1))
	other, err := preparePublication(dataset(t, map[string]string{"readings.csv": "a,b"}), plateFlags("plate_id=P-0001"), []string{changed}, id)
	must(t, err)
	err = upload(ctx, tg, other)
	if _, ok := errors.AsType[idTaken](err); !ok || !strings.Contains(err.Error(), "ro-crate-profiles/plate-read/0.1.0/ro-crate-metadata.json") {
		t.Fatalf("another schema under the same ID: %v", err)
	}
}

func TestSeveralProfiles(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "profiles", "minimal-silver", "0.1.0", crateName), minimalSilverProfile)
	writeFile(t, filepath.Join(root, "profiles", "cell-painting", "0.1.0", crateName), cellPaintingProfile)
	writeFile(t, filepath.Join(root, "profiles", "plate-read", "0.1.0", crateName), plateReadProfile)
	dir := func(name string) string { return filepath.Join(root, "profiles", name, "0.1.0") }
	prof, err := loadProfiles([]string{dir("cell-painting"), dir("plate-read"), dir("minimal-silver")})
	must(t, err)
	want := []string{bronzeProfileID(t), "https://example.org/profiles/minimal-silver/0.1.0", "https://example.org/profiles/cell-painting/0.1.0", "https://example.org/profiles/plate-read/0.1.0"}
	if got := prof.ids(); !slices.Equal(got, want) {
		t.Fatalf("chain %v", got)
	}

	elsewhere := filepath.Join(t.TempDir(), "profiles", "plate-read", "0.1.0")
	writeFile(t, filepath.Join(elsewhere, crateName), strings.Replace(plateReadProfile, `"Plate read"`, `"Plate"`, 1))
	if _, err := loadProfiles([]string{dir("plate-read"), elsewhere}); err == nil || !strings.Contains(err.Error(), "two copies of https://example.org/profiles/plate-read/0.1.0 differ") {
		t.Errorf("differing copies: %v", err)
	}
	clash := filepath.Join(t.TempDir(), "profiles", "plate-read", "0.1.0")
	writeFile(t, filepath.Join(clash, crateName), strings.ReplaceAll(plateReadProfile, "https://example.org/profiles/plate-read", "https://example.com/plate-read"))
	if _, err := loadProfiles([]string{dir("plate-read"), clash}); err == nil || !strings.Contains(err.Error(), "are both plate-read 0.1.0") {
		t.Errorf("same name and version: %v", err)
	}
}

func TestAFolderNamedLikeTheSchemasIsRefused(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Ro-Crate-Profiles")
	writeFile(t, filepath.Join(dir, "a.txt"), "a")
	if _, err := preparePublication(dir, provenanceFlags{}, nil, ""); err == nil || !strings.Contains(err.Error(), "which lbf keeps for the profiles") {
		t.Fatalf("got %v", err)
	}
}

func TestAProfileOnAnotherBronzeSaysWhatToChange(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "silver", "0.1.0")
	writeFile(t, filepath.Join(dir, crateName), maspCrate("https://example.org/profiles/silver/0.1.0", "S", []string{"https://github.com/ImperialCollegeLondon/lbf-cli/tree/main/profiles/bronze/0.9.0"}))
	_, err := loadProfile(dir)
	if err == nil || !strings.Contains(err.Error(), "builds on bronze 0.9.0, but this lbf checks bronze 0.10.0") || !strings.Contains(err.Error(), "whose isProfileOf is "+bronzeProfileID(t)) {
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
	writeFile(t, filepath.Join(child, crateName), maspCrate("https://example.org/profiles/plate-read-strict/0.1.0", "Strict", []string{"https://example.org/profiles/plate-read/0.1.0"},
		propRule("#Root", "lidded", `"sh:minCount": 1`)))
	_, problems, err = checkProfile(child)
	must(t, err)
	if len(problems) > 0 {
		t.Fatalf("a profile refining what it builds on: %v", problems)
	}

	quantity := func(id string, rules ...string) []string {
		return append(rules, `{"@id": "`+id+`", "@type": "rdfs:Class", "name": "q", "prov:specializationOf": {"@id": "http://schema.org/QuantitativeValue"}}`, propRule(id, "value", "", "Number"))
	}
	_, problems, err = checkProfile(profileWith(t, append(quantity("#C", propRule("#C", "unitCode", "", "#nm"), valueOf("#nm", `"nm"`)),
		propRule("#Root", "a", `"name": "A letter", "description": "a"`),
		propRule("#Root", "b", "", "Text"),
		propRule("#Root", "c", `"name": "C", "description": "c"`, "#C"))...))
	must(t, err)
	want := []string{"property a has no one type", "property b has no name other than its rdfs:label", "property b has no description", "property c has unitCode nm, but it must be a unit's URL", "property c gives only one of unitCode and unitText"}
	if len(problems) != len(want) {
		t.Errorf("got\n%s", strings.Join(problems, "\n"))
	}
	for i, w := range want {
		if i < len(problems) && !strings.HasPrefix(problems[i], w) {
			t.Errorf("%q is not %q", problems[i], w)
		}
	}
}
