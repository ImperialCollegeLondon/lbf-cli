package main

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

// How many problems lbf reports of one file before it stops reading.
const contentProblems = 5

// The tables lbf reads, by media type and what separates their columns.
var tables = map[string]rune{"text/csv": ',', "text/tab-separated-values": '\t'}

// The library compiles a contentSchema only for a media type it can read; lbf reads the files itself, so these are never called.
func registerTables(c *jsonschema.Compiler) {
	c.AssertContent()
	for name := range tables {
		c.RegisterContentMediaType(&jsonschema.MediaType{Name: name,
			Validate:      func([]byte) error { return nil },
			UnmarshalJSON: func([]byte) (any, error) { return nil, nil }})
	}
}

// A schema, then each it refers to in turn.
func through(s *jsonschema.Schema) []*jsonschema.Schema {
	var out []*jsonschema.Schema
	for ; s != nil && !slices.Contains(out, s); s = s.Ref {
		out = append(out, s)
	}
	return out
}

// The text schemas that apply to each file, by its @id: the annotations JSON Schema collects from every subschema the crate meets.
func textSchemas(s *jsonschema.Schema, v any, out map[string][]*jsonschema.Schema) {
	if s == nil || s.Validate(v) != nil {
		return
	}
	if s.If != nil && s.If.Validate(v) == nil {
		textSchemas(s.Then, v, out)
	} else if s.If != nil {
		textSchemas(s.Else, v, out)
	}
	for _, sub := range slices.Concat([]*jsonschema.Schema{s.Ref, s.If}, s.AllOf, s.AnyOf, s.OneOf) {
		textSchemas(sub, v, out)
	}
	switch v := v.(type) {
	case []any:
		for _, item := range v {
			textSchemas(s.Contains, item, out)
			textSchemas(s.Items2020, item, out)
		}
	case map[string]any:
		for name, sub := range s.DependentSchemas {
			if _, given := v[name]; given {
				textSchemas(sub, v, out)
			}
		}
		if parts, ok := v["hasPart"]; ok {
			textSchemas(s.Properties["hasPart"], parts, out)
		}
		id := refID(v)
		if text := s.Properties["text"]; text != nil && id != "./" && !slices.Contains(out[id], text) {
			out[id] = append(out[id], text)
		}
	}
}

// Checks what the files hold once the crate itself meets the profile, as JSON Schema asks of contentSchema.
func (p *profile) validateContents(view map[string]any, files []localFile) error {
	crate, err := asInstance(view)
	if err != nil {
		return err
	}
	pr := message.NewPrinter(language.English, message.Catalog(plainWords))
	for _, r := range p.rules {
		if !bytes.Contains(r.raw, []byte(`"contentSchema"`)) {
			continue
		}
		texts := map[string][]*jsonschema.Schema{}
		textSchemas(r.schema, crate, texts)
		var problems []string
		for _, f := range files {
			for _, text := range texts[fileID(f.Rel)] {
				found, err := p.contentProblems(f, text, pr)
				if err != nil {
					return fmt.Errorf("%s: %w", f.Rel, err)
				}
				problems = append(problems, found...)
			}
		}
		if len(problems) > 0 {
			return r.unmet(problems)
		}
	}
	return nil
}

func (p *profile) contentProblems(f localFile, text *jsonschema.Schema, pr *message.Printer) ([]string, error) {
	if text.ContentSchema == nil {
		return nil, errors.New("the profile checks its text in a way lbf cannot; see 'lbf profiles check'")
	}
	in, err := f.open()
	if err != nil {
		return nil, err
	}
	defer in.Close()
	if comma, ok := tables[text.ContentMediaType.Name]; ok {
		return p.tableProblems(f.Rel, in, comma, text.ContentSchema, pr)
	}
	doc, err := jsonschema.UnmarshalJSON(in)
	if err != nil {
		return []string{fmt.Sprintf("  %s: is not JSON (%v)", f.Rel, err)}, nil
	}
	var out []string
	for _, e := range leaves(text.ContentSchema.Validate(doc)) {
		at := f.Rel
		if len(e.InstanceLocation) > 0 {
			at += ", " + strings.Join(e.InstanceLocation, "/")
		}
		out = append(out, "  "+at+": "+plainMessage(e.ErrorKind, pr)+p.hint(e.SchemaURL))
	}
	return out[:min(len(out), contentProblems)], nil
}

// A table's rows, each an object keyed by the header, with an empty cell left out; rows count the header, as a spreadsheet does.
func (p *profile) tableProblems(name string, in io.Reader, comma rune, table *jsonschema.Schema, pr *message.Printer) ([]string, error) {
	cells, header, err := readTable(in, comma)
	if err != nil {
		return []string{fmt.Sprintf("  %s: %v", name, err)}, nil
	}

	columns := map[string]*jsonschema.Schema{}
	var out []string
	for _, s := range through(table.Items2020) {
		for _, column := range slices.Concat(header, s.Required) {
			if columns[column] == nil {
				columns[column] = columnSchema(s, column)
			}
		}
		for _, column := range s.Required {
			if !slices.Contains(header, column) {
				out = append(out, fmt.Sprintf("  %s: has no column %s%s", name, column, p.hintFor(columns[column])))
			}
		}
	}
	if len(out) > 0 {
		return out, nil
	}

	rows := 0
	for len(out) < contentProblems {
		record, err := cells.Read()
		if errors.Is(err, io.EOF) {
			if table.MinItems != nil && rows < *table.MinItems {
				out = append(out, fmt.Sprintf("  %s: has %d rows under its header, but must have at least %d", name, rows, *table.MinItems))
			}
			return out, nil
		}
		rows++
		if err != nil {
			return append(out, fmt.Sprintf("  %s, row %d: cannot be read (%v)", name, rows+1, err)), nil
		}
		row := map[string]any{}
		for i, cell := range record {
			if cell != "" {
				row[header[i]] = cellValue(columns[header[i]], cell)
			}
		}
		for _, e := range leaves(table.Items2020.Validate(row)) {
			at := fmt.Sprintf("  %s, row %d: ", name, rows+1)
			switch k, missing := e.ErrorKind.(*kind.Required); {
			case missing:
				out = append(out, at+strings.Join(k.Missing, ", ")+" is empty")
			case len(e.InstanceLocation) == 0:
				out = append(out, at+plainMessage(e.ErrorKind, pr))
			default:
				column := e.InstanceLocation[0]
				out = append(out, fmt.Sprintf("%s%s %q: %s%s", at, column, valueText(row[column]), plainMessage(e.ErrorKind, pr), p.hintFor(columns[column])))
			}
		}
	}
	return append(out, fmt.Sprintf("  %s: lbf stopped reading at row %d", name, rows+1)), nil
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

// What a row's schema says of a column, by its name, a pattern its name matches, or what it says of any other.
func columnSchema(row *jsonschema.Schema, column string) *jsonschema.Schema {
	if s := row.Properties[column]; s != nil {
		return s
	}
	for pattern, s := range row.PatternProperties {
		if pattern.MatchString(column) {
			return s
		}
	}
	other, _ := row.AdditionalProperties.(*jsonschema.Schema)
	return other
}

// A cell as the first of its column's types it can be.
func cellValue(column *jsonschema.Schema, text string) any {
	for _, s := range through(column) {
		if s.Types == nil {
			continue
		}
		for _, typ := range s.Types.ToStrings() {
			if v := (propertyKind{typ: typ}).value(text); v != any(text) {
				return v
			}
		}
	}
	return text
}
