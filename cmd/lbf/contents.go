package main

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/ImperialCollegeLondon/lbf-cli/profiles"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

// How many problems lbf reports of one file before it stops reading.
const contentProblems = 5

// The tables lbf reads, by media type and what separates their columns.
var tables = map[string]rune{"text/csv": ',', "text/tab-separated-values": '\t'}

// The kinds of file whose contents lbf reads, by the encodingFormat it records for them.
var readable = []string{"text/csv", "text/tab-separated-values", "application/json"}

// What the files of one class hold: a JSON Schema beside the profile, which the class's conformsTo names.
type contentRule struct {
	class     *classRule
	url, rel  string
	mediaType string
	raw       []byte
	schema    *jsonschema.Schema
	compiler  *jsonschema.Compiler
}

const contentsSchemaID = "https://github.com/ImperialCollegeLondon/lbf-cli/blob/main/profiles/contents.schema.json"

var contentsSchema = sync.OnceValue(func() *jsonschema.Compiler {
	c, err := compilerOf(contentsSchemaID, profiles.ContentsSchema)
	if err != nil {
		panic(err)
	}
	return c
})

func compilerOf(id string, raw []byte) (*jsonschema.Compiler, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	return c, c.AddResource(id, doc)
}

// The schemas a profile's file classes conform to, read from beside the profile crate.
func readContents(src profileSource, m *maspRules) ([]contentRule, []string) {
	var out []contentRule
	var problems []string
	base, _, _ := strings.Cut(src.head.id, "#")
	base = strings.TrimSuffix(strings.TrimSuffix(base, crateName), "/") + "/"
	for _, class := range m.classes {
		conforms := class.rule(conformsLabel)
		if !class.is(fileType) || conforms == nil {
			continue
		}
		say := func(format string, a ...any) { problems = append(problems, conforms.id+": "+fmt.Sprintf(format, a...)) }
		var urls []string
		for _, v := range conforms.values {
			for _, want := range v.literals {
				urls = append(urls, refID(want))
			}
		}
		if len(urls) != 1 || len(conforms.classes)+len(conforms.entities)+len(conforms.primitives) > 0 {
			say("must allow only one PropertyValue, whose value is the @id of a JSON Schema in the profile's folder")
			continue
		}
		rel, beside := strings.CutPrefix(urls[0], base)
		if !beside || !fs.ValidPath(rel) || rel == crateName {
			say("conforms to %s, which lbf cannot check; name a JSON Schema in the profile's folder, as %s<file>", urls[0], base)
			continue
		}
		mediaType := class.rule("encodingFormat").only()
		if !slices.Contains(readable, mediaType) {
			say("lbf reads only %s; give %s an encodingFormat rule whose PropertyValue is one of them", strings.Join(readable, ", "), class.id)
			continue
		}
		c := contentRule{class: class, url: urls[0], rel: rel, mediaType: mediaType}
		var err error
		if c.raw, err = os.ReadFile(filepath.Join(filepath.Dir(src.path), filepath.FromSlash(rel))); err != nil {
			say("%v", err)
			continue
		}
		if found := c.schemaProblems(); len(found) > 0 {
			for _, p := range found {
				problems = append(problems, rel+" "+p)
			}
			continue
		}
		if c.compiler, err = compilerOf(c.url, c.raw); err == nil {
			c.schema, err = c.compiler.Compile(c.url)
		}
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", rel, err))
			continue
		}
		out = append(out, c)
	}
	return out, problems
}

// What in a file's schema nothing would check, found by the schema every one must meet.
func (c contentRule) schemaProblems() []string {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(c.raw))
	if err != nil {
		return []string{"is not JSON: " + err.Error()}
	}
	at := contentsSchemaID
	if _, isTable := tables[c.mediaType]; isTable {
		at += "#/$defs/table"
	}
	pr := message.NewPrinter(language.English)
	var out []string
	var read func(error)
	read = func(err error) {
		e, ok := err.(*jsonschema.ValidationError)
		if !ok {
			return
		}
		at := "/" + strings.Join(e.InstanceLocation, "/")
		extra, names := e.ErrorKind.(*kind.AdditionalProperties)
		rule, _ := contentsSchema().Compile(e.SchemaURL)
		switch {
		case rule != nil && rule.Description != "" && names:
			out = append(out, fmt.Sprintf("%s: %s %s", at, strings.Join(extra.Properties, ", "), rule.Description))
		case rule != nil && rule.Description != "":
			out = append(out, at+": "+rule.Description)
		case names:
			for _, name := range extra.Properties {
				out = append(out, at+": "+name+" is not a JSON Schema keyword lbf checks, so nothing would check it")
			}
		case len(e.Causes) == 0:
			out = append(out, at+": "+plainMessage(e.ErrorKind, pr))
		default:
			for _, cause := range e.Causes {
				read(cause)
			}
		}
	}
	read(contentsSchema().MustCompile(at).Validate(doc))
	slices.Sort(out)
	return slices.Compact(out)
}

// A schema, then each it refers to in turn.
func through(s *jsonschema.Schema) []*jsonschema.Schema {
	var out []*jsonschema.Schema
	for ; s != nil && !slices.Contains(out, s); s = s.Ref {
		out = append(out, s)
	}
	return out
}

// The file schemas this file's kind must conform to, which lbf states of it and then checks.
func (p *profile) contentsOf(file map[string]any) []contentRule {
	var out []contentRule
	if p == nil {
		return nil
	}
	for _, r := range p.rules {
		for _, c := range r.contents {
			check := newChecker(&graph{byID: map[string]map[string]any{refID(file): file}})
			broken := slices.ContainsFunc(check.failures(file, c.class), func(f failure) bool { return f.rule.label != conformsLabel })
			if check.matches(file, c.class) && !broken && !slices.ContainsFunc(out, func(o contentRule) bool { return o.url == c.url }) {
				out = append(out, c)
			}
		}
	}
	return out
}

// Checks what the files hold, once the crate itself meets every profile.
func (p *profile) validateContents(g *graph, files []localFile) error {
	pr := message.NewPrinter(language.English, message.Catalog(plainWords))
	for _, r := range p.rules {
		var problems []string
		for _, f := range files {
			for _, url := range referencesOf(g.byID[fileID(f.Rel)][conformsLabel]) {
				for _, c := range r.contents {
					if c.url != url {
						continue
					}
					found, err := c.problems(f, pr)
					if err != nil {
						return fmt.Errorf("%s: %w", f.Rel, err)
					}
					problems = append(problems, found...)
					break
				}
			}
		}
		if len(problems) > 0 {
			return r.unmet(problems)
		}
	}
	return nil
}

func (c contentRule) hint(schemaURL string) string {
	s, _ := c.compiler.Compile(schemaURL)
	return note(annotations(s))
}

func (c contentRule) problems(f localFile, pr *message.Printer) ([]string, error) {
	in, err := f.open()
	if err != nil {
		return nil, err
	}
	defer in.Close()
	if comma, ok := tables[c.mediaType]; ok {
		return c.tableProblems(f.Rel, in, comma, pr)
	}
	doc, err := jsonschema.UnmarshalJSON(in)
	if err != nil {
		return []string{fmt.Sprintf("  %s: is not JSON (%v)", f.Rel, err)}, nil
	}
	var out []string
	for _, e := range leaves(c.schema.Validate(doc)) {
		at := f.Rel
		if len(e.InstanceLocation) > 0 {
			at += ", " + strings.Join(e.InstanceLocation, "/")
		}
		out = append(out, "  "+at+": "+plainMessage(e.ErrorKind, pr)+c.hint(e.SchemaURL))
	}
	return out[:min(len(out), contentProblems)], nil
}

// A table's rows, each an object keyed by the header, with an empty cell left out; rows count the header, as a spreadsheet does.
func (c contentRule) tableProblems(name string, in io.Reader, comma rune, pr *message.Printer) ([]string, error) {
	table := c.schema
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
				out = append(out, fmt.Sprintf("  %s: has no column %s%s", name, column, note(annotations(columns[column]))))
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
				out = append(out, fmt.Sprintf("%s%s %q: %s%s", at, column, valueText(row[column]), plainMessage(e.ErrorKind, pr), note(annotations(columns[column]))))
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
