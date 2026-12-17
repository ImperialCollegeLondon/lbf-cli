package main

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

const maspValidator = "@crate-works/ro-crate-masp-validator@0.1.0"

// Each change to a crate breaks, or leaves met, plate-read 0.5.0 or bronze 0.10.0.
var crateChanges = map[string]func(g map[string]map[string]any, add func(map[string]any)){
	"as published":    func(map[string]map[string]any, func(map[string]any)) {},
	"another form":    func(g map[string]map[string]any, _ func(map[string]any)) { g["./"]["plate_id"] = "X" },
	"a missing value": func(g map[string]map[string]any, _ func(map[string]any)) { delete(g["./"], "operator") },
	"two values":      func(g map[string]map[string]any, _ func(map[string]any)) { g["./"]["operator"] = []any{"A", "B"} },
	"text for true":   func(g map[string]map[string]any, _ func(map[string]any)) { g["./"]["lidded"] = "yes" },
	"another unit": func(g map[string]map[string]any, _ func(map[string]any)) {
		g["#property-wavelength_nm"]["unitText"] = "um"
	},
	"half a number": func(g map[string]map[string]any, _ func(map[string]any)) {
		g["#property-wavelength_nm"]["value"] = 450.5
	},
	"a number as text": func(g map[string]map[string]any, _ func(map[string]any)) {
		g["#property-wavelength_nm"]["value"] = "450"
	},
	"no licence name":        func(g map[string]map[string]any, _ func(map[string]any)) { delete(g[licenseURL], "name") },
	"no licence description": func(g map[string]map[string]any, _ func(map[string]any)) { delete(g[licenseURL], "description") },
	"no profile version": func(g map[string]map[string]any, _ func(map[string]any)) {
		for _, p := range asList(g["./"]["conformsTo"]) {
			delete(g[refID(p)], "version")
		}
	},
	"no such creator": func(g map[string]map[string]any, _ func(map[string]any)) {
		g["./"]["creator"] = map[string]any{"@id": "#nobody"}
	},
	"not a date": func(g map[string]map[string]any, _ func(map[string]any)) { g["./"]["datePublished"] = "yesterday" },
	"unchecked contents": func(g map[string]map[string]any, _ func(map[string]any)) {
		delete(g["plate1/readings.csv"], "conformsTo")
	},
	"a photo": func(g map[string]map[string]any, add func(map[string]any)) {
		add(map[string]any{"@id": "plate1/photos/a.jpg", "@type": "File", "name": "a.jpg", "contentSize": "1"})
	},
	"a stray file": func(g map[string]map[string]any, add func(map[string]any)) {
		add(map[string]any{"@id": "plate1/x.tmp", "@type": "File", "name": "x.tmp", "contentSize": "1"})
	},
	"a second export": func(g map[string]map[string]any, add func(map[string]any)) {
		again := maps.Clone(g["plate1/readings.csv"])
		again["@id"] = "plate2/readings.csv"
		add(again)
	},
}

func exampleCrate(t *testing.T) (*profile, []byte) {
	t.Helper()
	skeleton := filepath.Join("..", "..", "examples", "profile-skeleton")
	pub, err := preparePublication(filepath.Join(skeleton, "example", "plate1"),
		provenanceFlags{properties: filepath.Join(skeleton, "example", "plate1.properties.json")},
		[]string{filepath.Join(skeleton, "profiles", "plate-read", "0.5.0")}, "")
	must(t, err)
	raw, err := pub.crate(target{User: "u@example.org"})
	must(t, err)
	return pub.Profile, raw
}

func changedCrate(t *testing.T, raw []byte, change func(map[string]map[string]any, func(map[string]any))) []byte {
	t.Helper()
	var doc map[string]any
	must(t, json.Unmarshal(raw, &doc))
	byID := map[string]map[string]any{}
	for _, e := range doc["@graph"].([]any) {
		byID[refID(e)] = e.(map[string]any)
	}
	change(byID, func(file map[string]any) {
		doc["@graph"] = append(doc["@graph"].([]any), file)
		byID["./"]["hasPart"] = append(asList(byID["./"]["hasPart"]), map[string]any{"@id": file["@id"]})
	})
	out, err := json.Marshal(doc)
	must(t, err)
	return out
}

// lbf's verdicts are those of MASP's own validator, which LBF_MASP=1 runs with npx.
func TestLbfAgreesWithMASPsOwnValidator(t *testing.T) {
	if os.Getenv("LBF_MASP") == "" {
		t.Skip("LBF_MASP is not set")
	}
	prof, raw := exampleCrate(t)
	dir := t.TempDir()
	// The validator calls a good crate bad when it cannot fetch the context, so it is given lbf's copy.
	context := filepath.Join(dir, "context.cjs")
	writeFile(t, context, "globalThis.fetch = async () => new Response(JSON.stringify("+string(roCrateContextJSON)+"))")
	t.Setenv("NODE_OPTIONS", "--require "+context)
	accepted := 0
	for name, change := range crateChanges {
		changed := changedCrate(t, raw, change)
		crate := filepath.Join(dir, "crate.json")
		writeFile(t, crate, string(changed))
		g, err := readGraph(changed)
		must(t, err)
		for _, r := range prof.rules {
			rules := filepath.Join(dir, r.name+".json")
			writeFile(t, rules, string(r.raw))
			out, err := exec.Command("npx", "-y", "-p", maspValidator, "masp-validate", crate, rules).CombinedOutput()
			if exit, ok := errors.AsType[*exec.ExitError](err); err != nil && (!ok || exit.ExitCode() != 2) {
				t.Fatalf("%s: %v\n%s", name, err, out)
			}
			problems := r.problems(g)
			if (err == nil) != (len(problems) == 0) {
				t.Errorf("%s, %s: MASP's validator says\n%s\nbut lbf finds %q", name, r.name, out, problems)
			}
			if err == nil {
				accepted++
			}
		}
	}
	if accepted == 0 || accepted == 2*len(crateChanges) {
		t.Errorf("MASP's validator gave every crate one verdict, accepting %d", accepted)
	}
}

func TestEachChangeIsJudged(t *testing.T) {
	prof, raw := exampleCrate(t)
	meets := []string{"as published", "a number as text", "a photo"}
	for name, change := range crateChanges {
		g, err := readGraph(changedCrate(t, raw, change))
		must(t, err)
		if err := prof.validate(g); (err == nil) != slices.Contains(meets, name) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A number's range is in SHACL's words, which MASP does not have, so only lbf checks it.
func TestNumberRangesAreCheckedByLbfAlone(t *testing.T) {
	prof, raw := exampleCrate(t)
	g, err := readGraph(changedCrate(t, raw, func(g map[string]map[string]any, _ func(map[string]any)) { g["#property-wavelength_nm"]["value"] = 90 }))
	must(t, err)
	if err := prof.validate(g); err == nil {
		t.Error("a wavelength of 90 nm was accepted")
	}
}

func TestClassesInheritAndListsAreMatchedByID(t *testing.T) {
	rules := maspCrate("https://example.org/profiles/p/0.1.0", "P", nil,
		propRule("#Root", "author", "", "#Student"),
		`{"@id": "#Anyone", "@type": "rdfs:Class", "name": "Anyone", "prov:specializationOf": {"@id": "schema:Person"}, "sh:maxCount": 5}`,
		`{"@id": "#Student", "@type": "rdfs:Class", "name": "Student", "prov:specializationOf": {"@id": "schema:Person"}, "rdfs:subClassOf": {"@id": "#Anyone"}}`,
		propRule("#Anyone", "name", `"sh:minCount": 1`, "Text"),
		propRule("#Student", "affiliation", `"sh:minCount": 1`, "#universities"),
		`{"@id": "#universities", "@type": "ItemList", "itemListElement": [{"@id": "https://ror.org/041kmwe10"}]}`)
	p, err := readGraph([]byte(rules))
	must(t, err)
	m, problems := readRules(p)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	for name, c := range map[string]struct {
		author string
		want   bool
	}{
		"met":             {`"name": "A", "affiliation": {"@id": "https://ror.org/041kmwe10"}`, true},
		"inherited rule":  {`"affiliation": {"@id": "https://ror.org/041kmwe10"}`, false},
		"not in the list": {`"name": "A", "affiliation": {"@id": "https://ror.org/other"}`, false},
	} {
		g, err := readGraph([]byte(`{"@context": "https://w3id.org/ro/crate/1.3/context", "@graph": [
		 {"@id": "ro-crate-metadata.json", "@type": "CreativeWork", "about": {"@id": "./"}},
		 {"@id": "./", "@type": "Dataset", "author": {"@id": "#a"}},
		 {"@id": "https://ror.org/041kmwe10", "@type": "Organization"}, {"@id": "https://ror.org/other", "@type": "Organization"},
		 {"@id": "#a", "@type": "Person", ` + c.author + `}]}`))
		must(t, err)
		if got := (rule{masp: m}).problems(g); (len(got) == 0) != c.want {
			t.Errorf("%s: %q", name, got)
		}
	}
}
