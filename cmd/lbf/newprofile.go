package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// How many rows of an example table lbf reads to guess its columns' types.
const sampledRows = 1000

// Text a number would not survive as, such as the plate ID 0012, stays text.
var plainNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][-+]?[0-9]+)?$`)

// The keywords of a new profile, in the order a person reads them.
type sketch struct {
	Schema           string             `json:"$schema,omitempty"`
	ID               string             `json:"$id,omitempty"`
	Ref              string             `json:"$ref,omitempty"`
	Title            string             `json:"title,omitempty"`
	Description      string             `json:"description,omitempty"`
	Type             string             `json:"type,omitempty"`
	Pattern          string             `json:"pattern,omitempty"`
	ContentMediaType string             `json:"contentMediaType,omitempty"`
	ContentSchema    *sketch            `json:"contentSchema,omitempty"`
	Contains         *sketch            `json:"contains,omitempty"`
	Required         []string           `json:"required,omitempty"`
	Properties       map[string]*sketch `json:"properties,omitempty"`
	Items            *sketch            `json:"items,omitempty"`
	AllOf            []*sketch          `json:"allOf,omitempty"`
}

// Writes a profile that the example dataset meets, for its author to tighten, and returns its path.
func writeNewProfile(name, example string, properties []string) (string, error) {
	if !profileSlug.MatchString(name) {
		return "", fmt.Errorf("%q cannot name a profile; use lower-case letters, digits and -, such as plate-read", name)
	}
	_, files, err := datasetFiles(example)
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", fmt.Errorf("%s holds no files to base a profile on", example)
	}
	bronzeID, _, err := schemaHead(bronzeProfileJSON)
	if err != nil {
		return "", err
	}
	fields := map[string]*sketch{"hasPart": {AllOf: fileRules(files)}}
	for _, p := range properties {
		fields[p] = &sketch{Type: "string"}
	}
	doc := sketch{Schema: jsonSchema, ID: "https://example.org/profiles/" + name + "/0.1.0", Ref: bronzeID,
		Title: strings.ToUpper(name[:1]) + strings.ReplaceAll(name[1:], "-", " "), Description: "Datasets like " + filepath.Base(example),
		Required: properties, Properties: fields}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return "", err
	}

	dir := filepath.Join("profiles", name, "0.1.0")
	file := filepath.Join(dir, "profile.json")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return "", fmt.Errorf("%s is already there, and lbf does not replace it; choose another name or delete it", file)
	}
	if err != nil {
		return "", err
	}
	_, err = f.Write(out.Bytes())
	if err := errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	if _, err := loadProfile(dir); err != nil {
		return "", errors.Join(err, os.Remove(file))
	}
	return file, nil
}

// One rule for each file, or for the files of one folder that share an extension.
func fileRules(files []localFile) []*sketch {
	groups := map[string][]localFile{}
	for _, f := range files {
		key := path.Dir(f.Rel) + "/*" + path.Ext(f.Rel)
		groups[key] = append(groups[key], f)
	}
	var rules []*sketch
	for _, key := range slices.Sorted(maps.Keys(groups)) {
		group := groups[key]
		top, below, inFolder := strings.Cut(group[0].Rel, "/")
		pattern, said := "^", top
		if inFolder {
			pattern, said = "^[^/]+/", below
		}
		if len(group) == 1 {
			pattern += regexp.QuoteMeta(fileID(said))
		} else {
			folder := strings.TrimSuffix(said, path.Base(said))
			pattern += regexp.QuoteMeta(fileID(folder)) + "[^/]+" + regexp.QuoteMeta(fileID(path.Ext(said)))
			said = folder + "*" + path.Ext(said)
		}
		about := map[string]*sketch{"@id": {Pattern: pattern + "$"}}
		if text := exampleTable(group[0]); text != nil {
			about["text"] = text
		}
		rules = append(rules, &sketch{Description: said, Contains: &sketch{Required: []string{"@id"}, Properties: about}})
	}
	return rules
}

// What an example table holds, or nil for a file that is not one lbf can read.
func exampleTable(f localFile) *sketch {
	media := mediaTypes[strings.ToLower(path.Ext(f.Rel))]
	comma, ok := tables[media]
	if !ok {
		return nil
	}
	in, err := f.open()
	if err != nil {
		return nil
	}
	defer in.Close()
	cells, header, err := readTable(in, comma)
	if err != nil {
		return nil
	}
	number, boolean, filled, seen := make([]bool, len(header)), make([]bool, len(header)), make([]bool, len(header)), make([]bool, len(header))
	for i := range header {
		number[i], boolean[i], filled[i] = true, true, true
	}
	for range sampledRows {
		record, err := cells.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil
		}
		for i, cell := range record {
			if cell == "" {
				filled[i] = false
				continue
			}
			seen[i] = true
			number[i] = number[i] && plainNumber.MatchString(cell)
			boolean[i] = boolean[i] && (cell == "true" || cell == "false")
		}
	}
	columns, required := map[string]*sketch{}, []string{}
	for i, name := range header {
		typ := "string"
		switch {
		case !seen[i]:
			columns[name] = &sketch{}
			continue
		case number[i]:
			typ = "number"
		case boolean[i]:
			typ = "boolean"
		}
		columns[name] = &sketch{Type: typ}
		if filled[i] {
			required = append(required, name)
		}
	}
	return &sketch{ContentMediaType: media, ContentSchema: &sketch{Type: "array", Items: &sketch{Required: required, Properties: columns}}}
}

// A table and its header, whose names must differ.
func readTable(in io.Reader, comma rune) (*csv.Reader, []string, error) {
	cells := csv.NewReader(in)
	cells.Comma = comma
	cells.LazyQuotes = comma == '\t'
	cells.ReuseRecord = true
	first, err := cells.Read()
	if errors.Is(err, io.EOF) {
		return nil, nil, errors.New("is empty, but must have a header row")
	}
	if err != nil {
		return nil, nil, fmt.Errorf("cannot be read as a table (%w)", err)
	}
	header := slices.Clone(first)
	// Excel starts a CSV it saves as UTF-8 with a byte order mark.
	header[0] = strings.TrimPrefix(header[0], "\ufeff")
	for i, h := range header {
		if slices.Contains(header[:i], h) {
			return nil, nil, fmt.Errorf("has two columns named %q", h)
		}
	}
	return cells, header, nil
}
