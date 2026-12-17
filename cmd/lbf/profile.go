package main

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/ImperialCollegeLondon/lbf-cli/profiles"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/message/catalog"
)

// A profile version is semantic, as 1, 1.2 or 1.2.3, with or without a leading v.
var versionFolder = regexp.MustCompile(`^v?[0-9]+(\.[0-9]+){0,2}$`)

var profileSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Where a dataset keeps the profiles it was checked against, beside the published folder.
const profilesDir = "ro-crate-profiles"

// What lbf checked profiles as before bronze 0.10.0.
const jsonSchemaProfile = "profile.json"

// Where the properties profiles declare are terms, which a crate's @context maps their names to.
const propertyTerms = "https://github.com/ImperialCollegeLondon/lbf-cli/blob/main/docs/properties.md#"

// A declared property's name is a key of the crate's root and the end of its term's URL.
var propertyName = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

type rule struct {
	id, title     string
	parents       []string
	name, version string
	raw           []byte
	masp          *maspRules
	contents      []contentRule
}

// The folder a dataset keeps this profile in, and the profile crate there.
func (r rule) folder() string { return profilesDir + "/" + r.name + "/" + r.version + "/" }

func (r rule) file() string { return r.folder() + crateName }

func (r rule) sameAs(o rule) bool {
	return bytes.Equal(r.raw, o.raw) && slices.EqualFunc(r.contents, o.contents, func(a, b contentRule) bool {
		return a.url == b.url && bytes.Equal(a.raw, b.raw)
	})
}

// The profiles named and every profile they build on, bronze first; ID is the last named.
type profile struct {
	ID    string
	rules []rule
}

type profileSource struct {
	path  string
	raw   []byte
	graph *graph
	head  profileHead
}

func readProfile(path string, raw []byte) (profileSource, error) {
	g, err := readGraph(raw)
	if err != nil {
		return profileSource{}, err
	}
	head, err := headOf(g)
	return profileSource{path, raw, g, head}, err
}

// A profile's isProfileOf is found among bronze and the profiles beside it, without the network.
func loadProfile(dir string) (*profile, error) {
	bronze, err := readProfile("", profiles.Bronze)
	if err != nil {
		return nil, fmt.Errorf("lbf's bronze profile: %w", err)
	}
	known := map[string]profileSource{bronze.head.id: bronze}
	target := bronze.head.id
	var skipped []string

	if dir != "" {
		if dir, err = filepath.Abs(dir); err != nil {
			return nil, err
		}
		file := filepath.Join(dir, crateName)
		if info, err := os.Stat(dir); err == nil && !info.IsDir() {
			file = dir
		}
		for _, path := range append(profilesBeside(file), file) {
			var src profileSource
			raw, err := os.ReadFile(path)
			if err == nil {
				src, err = readProfile(path, raw)
			}
			switch {
			case err != nil && path != file:
				skipped = append(skipped, fmt.Sprintf("%s (%v)", path, err))
				continue
			case err != nil:
				return nil, cmp.Or(earlierProfile(file), fmt.Errorf("%s: %w", path, err))
			}
			id := src.head.id
			if id == bronze.head.id && path != file {
				continue
			}
			if id == bronze.head.id {
				return nil, fmt.Errorf("%s: %s is lbf's bronze profile, which only lbf defines", path, id)
			}
			if have, ok := known[id]; ok && have.path != path && !bytes.Equal(have.raw, raw) {
				return nil, fmt.Errorf("%s and %s are both %s but differ; a profile version never changes, so give one a new version", have.path, path, id)
			}
			known[id] = src
			if path == file {
				target = id
			}
		}
	}

	p := &profile{ID: target}
	seen := map[string]bool{}
	var add func(string) error
	add = func(id string) error {
		if seen[id] {
			return nil
		}
		seen[id] = true
		src := known[id]
		for _, parent := range src.head.parents {
			if _, ok := known[parent]; !ok {
				return missingParent(src.path, parent, bronze.head.id, skipped)
			}
			if err := add(parent); err != nil {
				return err
			}
		}
		r, err := src.rule()
		if err == nil {
			err = p.declarationProblem(r)
		}
		if err != nil {
			return fmt.Errorf("profile %s (%s): %w", id, cmp.Or(src.path, "lbf's own"), err)
		}
		p.rules = append(p.rules, r)
		return nil
	}
	for _, id := range []string{bronze.head.id, target} {
		if err := add(id); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// What to do with a folder holding only a profile written for an earlier lbf.
func earlierProfile(file string) error {
	old := filepath.Join(filepath.Dir(file), jsonSchemaProfile)
	if filepath.Base(file) == jsonSchemaProfile {
		old = file
	} else if _, err := os.Stat(file); err == nil {
		return nil
	}
	if _, err := os.Stat(old); err != nil {
		return nil
	}
	return fmt.Errorf("%s is a JSON Schema profile, which lbf checked before bronze 0.10.0; give the profile a new version written as a MASP profile crate, %s, as docs/publishing.md describes", old, crateName)
}

func missingParent(path, parent, bronzeID string, skipped []string) error {
	if name, version, err := nameAndVersion(parent); err == nil && name == "bronze" {
		_, have, _ := nameAndVersion(bronzeID)
		return fmt.Errorf("%s builds on bronze %s, but this lbf checks bronze %s; give the profile a new version whose isProfileOf is %s", path, version, have, bronzeID)
	}
	err := fmt.Errorf("%s builds on %s, which is neither lbf's bronze profile %s nor a profile beside it", path, parent, bronzeID)
	if len(skipped) > 0 {
		err = fmt.Errorf("%w; these could not be read: %s", err, strings.Join(skipped, ", "))
	}
	return err
}

func (src profileSource) rule() (rule, error) {
	r := rule{id: src.head.id, title: src.head.name, parents: src.head.parents, raw: src.raw}
	r.name, r.version, _ = nameAndVersion(r.id)
	var problems []string
	r.masp, problems = readRules(src.graph)
	if r.masp != nil {
		problems = append(problems, r.masp.misjudged(r)...)
	}
	if r.masp != nil && len(problems) == 0 {
		r.contents, problems = readContents(src, r.masp)
	}
	if len(problems) > 0 {
		slices.Sort(problems)
		return rule{}, fmt.Errorf("is not one lbf can check:\n  %s", strings.Join(slices.Compact(problems), "\n  "))
	}
	return r, nil
}

// Whether the rules refuse what every crate lbf writes holds: the profiles a dataset keeps, and a derived dataset's parent.
func (m *maspRules) misjudged(r rule) []string {
	var problems []string
	kept := map[string]any{}
	raw, _ := json.Marshal(fileEntity(localFile{Rel: r.file(), Size: 1}))
	_ = json.Unmarshal(raw, &kept)
	parent := map[string]any{"@id": "#source", "@type": "Dataset", "identifier": "20260101-a-b-0000", "name": "20260101-a-b-0000"}
	c := newChecker(&graph{byID: map[string]map[string]any{refID(kept): kept, refID(parent): parent}})
	for _, p := range m.root.rules {
		if p.label != "hasPart" || len(p.classes)+len(p.entities)+len(p.primitives) == 0 {
			continue
		}
		if !c.inRange(map[string]any{"@id": refID(kept)}, p) {
			problems = append(problems, p.id+": refuses the profiles every dataset keeps in "+profilesDir+"/; add a class to its rangeIncludes whose @id matches /^"+profilesDir+`\//`)
		}
	}
	schema := map[string]any{"@id": r.folder() + "x.json", "@type": "File", "encodingFormat": schemaFormat()}
	for _, class := range m.classes {
		if p := class.rule("encodingFormat"); p != nil && c.matches(schema, class) && len(asList(schema[p.label])) > p.max {
			problems = append(problems, p.id+": has sh:maxCount 1, which MASP applies to every file, and a schema the dataset keeps has two; leave out its sh:maxCount")
		}
	}
	if m.root.max != noLimit && c.valid(parent, m.root) {
		problems = append(problems, m.root.id+": also describes a derived dataset's parent, so its sh:maxCount would refuse one; require something only the dataset has, such as datePublished")
	}
	return problems
}

// Whether lbf writes a term at the crate's root itself, so a profile naming it checks the crate rather than declares a property.
func rootTerm(name string) bool {
	_, flag := rootFlags[name]
	_, set := lbfSets[name]
	return flag || set || strings.HasPrefix(name, "@")
}

// The properties a profile declares: every rule on the root's class for a term lbf does not write there itself.
func (r rule) declared() []*propertyRule {
	if r.masp == nil {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(r.masp.root.rules), func(p *propertyRule) bool { return rootTerm(p.label) })
}

//go:embed ro-crate-1.3-context.json
var roCrateContextJSON []byte

// The words the RO-Crate context defines, whose meaning a property cannot take over.
var roCrateTerms = sync.OnceValue(func() map[string]any {
	var doc struct {
		Context map[string]any `json:"@context"`
	}
	_ = json.Unmarshal(roCrateContextJSON, &doc)
	return doc.Context
})

// What lbf records of a file before it is stored, so what a profile can check.
var fileTerms = []string{"@id", "@type", "name", "contentSize", "encodingFormat", conformsLabel}

// Why lbf cannot write what a profile declares, if it cannot.
func (p *profile) declarationProblem(r rule) error {
	for _, d := range r.declared() {
		_, taken := roCrateTerms()[d.label]
		switch name := d.label; {
		case slices.Contains(lbfProperties, name):
			return fmt.Errorf("%s is a property earlier versions of lbf set, so it would not be read back; choose another name", name)
		case taken:
			return fmt.Errorf("%s is RO-Crate's own word, which lbf does not write on a dataset and a property cannot take; give the property another name", name)
		case !propertyName.MatchString(name):
			return fmt.Errorf(`property %q cannot be a name in the crate; use letters, digits, "_", "-" and "."`, name)
		case len(d.entities) > 0:
			return fmt.Errorf("property %s must be one of a list of entities, but --property gives text; give it a PropertyValue with each choice as a value", name)
		case len(d.classes) > 0 && !d.classes[0].is(quantityType):
			return fmt.Errorf("property %s is a %s, but a property is text, a number, true/false or a QuantitativeValue", name, d.classes[0].name)
		}
	}
	for _, c := range r.masp.classes {
		for _, d := range c.rules {
			if slices.Equal(c.types, []string{fileType}) && !slices.Contains(fileTerms, d.label) {
				return fmt.Errorf("%s checks a file's %s, which lbf does not record; it records %s", d.id, d.label, strings.Join(fileTerms, ", "))
			}
		}
	}
	return nil
}

// The profile crates a profile may build on without the network: profiles/<name>/ or, versioned, profiles/<name>/<version>/.
func profilesBeside(target string) []string {
	root := filepath.Dir(filepath.Dir(target))
	if versionFolder.MatchString(filepath.Base(filepath.Dir(target))) {
		root = filepath.Dir(root)
	}
	siblings, _ := filepath.Glob(filepath.Join(root, "*", crateName))
	nested, _ := filepath.Glob(filepath.Join(root, "*", "*", crateName))
	versioned := slices.DeleteFunc(nested, func(path string) bool {
		return !versionFolder.MatchString(filepath.Base(filepath.Dir(path)))
	})
	return slices.Concat(siblings, versioned)
}

// Every profile named and those each builds on, once each and bronze first; ID is the last named.
func loadProfiles(dirs []string) (*profile, error) {
	merged, err := loadProfile("")
	if err != nil {
		return nil, err
	}
	for _, dir := range dirs {
		p, err := loadProfile(dir)
		if err != nil {
			return nil, err
		}
		for _, r := range p.rules {
			i := slices.IndexFunc(merged.rules, func(m rule) bool { return m.id == r.id })
			if i >= 0 {
				if !merged.rules[i].sameAs(r) {
					return nil, fmt.Errorf("two copies of %s differ, and a profile version never changes; give the same folder each time, or a new version", r.id)
				}
				continue
			}
			if j := slices.IndexFunc(merged.rules, func(m rule) bool { return m.file() == r.file() }); j >= 0 {
				return nil, fmt.Errorf("%s and %s are both %s %s, so a dataset cannot carry both; give one a new name or version", merged.rules[j].id, r.id, r.name, r.version)
			}
			merged.rules = append(merged.rules, r)
		}
		merged.ID = p.ID
	}
	return merged, nil
}

func (p *profile) ids() []string {
	ids := make([]string, len(p.rules))
	for i, r := range p.rules {
		ids[i] = r.id
	}
	return ids
}

// Checks the crate against each profile's rules, bronze first.
func (p *profile) validate(g *graph) error {
	for _, r := range p.rules {
		if problems := r.problems(g); len(problems) > 0 {
			return r.unmet(problems)
		}
	}
	return nil
}

func (r rule) unmet(problems []string) error {
	slices.Sort(problems)
	return fmt.Errorf("dataset does not meet profile %s (%s):\n%s", cmp.Or(r.title, r.id), r.id, strings.Join(slices.Compact(problems), "\n"))
}

// How a publisher gives each term of the crate's root that is theirs to give.
var rootFlags = map[string]string{
	"name": "--name", "description": "--description", "additionalProperty": "--property",
	"isBasedOn": "--derived-from", "mentions": "--instrument", "hasPart": "files",
}

// Terms of the crate's root lbf sets itself, with what a publisher can do when one fails a profile.
var lbfSets = map[string]string{
	"identifier": "", "datePublished": "", "license": "", "distribution": "", "conformsTo": "",
	"creator": "lbf names whoever signed in, and could not tell who that is; sign in with 'lbf login', or mint the --sas-env file again with 'lbf mint-sas'",
}

// Every way the crate breaks the profile, each in the terms of the flag that fixes it.
func (r rule) problems(g *graph) []string {
	c := newChecker(g)
	root := g.root()
	var out []string
	underived := false
	for _, f := range c.failures(root, r.masp.root) {
		if f.kind == missing && (f.rule.label == "isBasedOn" || f.rule.label == "mentions") {
			if !underived {
				out = append(out, "  missing --derived-from ID and --instrument, saying what it was made from and with"+f.rule.hint())
			}
			underived = true
			continue
		}
		out = append(out, c.say(f, "")...)
	}
	for _, class := range r.masp.classes {
		n := 0
		var near []string
		for _, e := range g.entities {
			if !c.matches(e, class) {
				continue
			}
			if c.valid(e, class) {
				n++
				continue
			}
			failures := c.failures(e, class)
			for _, f := range failures {
				// MASP's validator refuses a crate for this wherever it finds it.
				if f.kind == tooMany && refID(e) != refID(root) {
					out = append(out, c.say(f, placeOf(e))...)
				}
			}
			if id := class.rule("@id"); class.is(fileType) && id != nil && len(c.broken(e, id)) == 0 {
				for _, f := range failures {
					if f.rule.label != conformsLabel {
						near = append(near, c.say(f, placeOf(e))...)
					}
				}
			}
		}
		isRoot := class == r.masp.root || class == r.masp.descriptor
		switch {
		case isRoot && n <= class.max, n >= class.min && n <= class.max:
		case underived && !class.is(fileType):
		case n < class.min && len(near) > 0:
			out = append(out, near...)
		default:
			out = append(out, class.miscounted(n))
		}
	}
	return out
}

func (class *classRule) miscounted(n int) string {
	what := "  " + class.name + ": the crate has %d, but the profile asks for "
	hint := class.description
	switch {
	case class.is(fileType) && n == 0:
		return "  files: no file is what the profile asks for" + note(class.name, class.description)
	case class.is(softwareType) && n == 0:
		return "  --instrument: the --instrument flags do not give what the profile asks for" + note(class.name, class.description)
	case class.is(fileType):
		what = "  files: %d of the files are what the profile asks for, but there must be "
		hint = note(class.name, class.description)
	case hint != "":
		hint = note(hint)
	}
	if n < class.min {
		return fmt.Sprintf(what+"at least %d", n, class.min) + hint
	}
	return fmt.Sprintf(what+"at most %d", n, class.max) + hint
}

func placeOf(e map[string]any) string {
	if name, err := url.PathUnescape(refID(e)); err == nil && slices.Contains(typesOf(e), "File") {
		return "file " + name
	}
	return "/" + cmp.Or(firstText(e["name"]), refID(e))
}

// Where a rule's value is, by the flag that sets it when there is one; at is the place of the entity that has it, empty for the root.
func (p *propertyRule) where(at string) string {
	switch {
	case at == "" && !rootTerm(p.label):
		return "--property " + p.label
	case at == "":
		return cmp.Or(rootFlags[p.label], "/"+p.label)
	case p.label == "@id" || strings.HasPrefix(at, "--property") && p.label == "value":
		return at
	case strings.HasPrefix(at, "/"):
		return at + "/" + p.label
	}
	return at + ", " + p.label
}

func (p *propertyRule) hint() string {
	if p.name == p.label {
		return note(p.description)
	}
	return note(p.name, p.description)
}

func note(parts ...string) string {
	parts = slices.DeleteFunc(parts, func(s string) bool { return s == "" })
	if len(parts) == 0 {
		return ""
	}
	return "\n      " + strings.Join(parts, "; ")
}

func (c *checker) say(f failure, at string) []string {
	p := f.rule
	line := func(format string, a ...any) []string {
		msg := "  " + p.where(at) + ": " + fmt.Sprintf(format, a...)
		if _, ok := lbfSets[p.label]; ok && at == "" {
			msg += ", but lbf sets this itself; ask whoever looks after the profile"
		}
		return []string{msg + p.hint()}
	}
	switch f.kind {
	case missing:
		switch {
		case at != "":
			return []string{"  " + at + ": missing " + p.label + p.hint()}
		case lbfSets[p.label] != "":
			return []string{"  missing " + p.label + ": " + lbfSets[p.label] + p.hint()}
		case rootFlags[p.label] != "":
			return []string{"  missing " + rootFlags[p.label] + p.hint()}
		case !rootTerm(p.label):
			return []string{"  missing --property " + p.label + "=..." + p.hint()}
		}
		return line("missing")
	case tooFew:
		return line("has %d, but must have at least %d", f.count, p.min)
	case tooMany:
		return line("has %d, but must have at most %d", f.count, p.max)
	case outOfBounds:
		return line("is %s, but must be %s %s", valueText(f.value), boundWords[f.bound], valueText(p.bounds[f.bound]))
	case manyMatch:
		return []string{fmt.Sprintf("  %s: %d are %s, but at most %d may be", p.where(at), f.count, f.want.name, f.want.max) + note(f.want.description)}
	case fewMatch:
		switch {
		case p.label == "hasPart" && f.count == 0:
			return []string{"  files: no file is what the profile asks for" + note(f.want.name, f.want.description)}
		case p.label == "hasPart":
			return []string{fmt.Sprintf("  files: %d of the files are what the profile asks for, but there must be at least %d", f.count, f.want.min) + note(f.want.name, f.want.description)}
		case p.max != 1 && refID(f.value) != "":
			return []string{"  " + p.where(at) + ": nothing here is what the profile asks for" + note(f.want.name, f.want.description)}
		}
		return line("%s", f.want.refusal(f.value))
	}

	e := c.byID[refID(f.value)]
	if e == nil {
		return line("%s", wanted(f.value, p))
	}
	if at == "" && p.label == "additionalProperty" {
		return []string{"  --property " + firstText(e["name"]) + ": not a property the profile asks for"}
	}
	inside := p.where(at)
	if p.label == "hasPart" {
		inside = placeOf(e)
	}
	var could []*classRule
	for _, class := range p.classes {
		if id := class.rule("@id"); c.matches(e, class) && (id == nil || len(c.broken(e, id)) == 0) {
			could = append(could, class)
		}
	}
	if len(could) != 1 {
		what := map[string]string{"hasPart": "a file", "instrument": "an instrument"}[p.label]
		return []string{"  " + inside + ": is not " + cmp.Or(what, "what") + " the profile asks for" + p.hint()}
	}
	var out []string
	for _, inner := range c.failures(e, could[0]) {
		if could[0].is(quantityType) {
			about := *inner.rule
			about.name, about.description = p.name, p.description
			inner.rule = &about
		}
		out = append(out, c.say(inner, inside)...)
	}
	return out
}

func (w *valueRule) refusal(v any) string {
	if len(w.patterns) > 0 {
		return fmt.Sprintf("'%s' is not in the form the profile asks for", cmp.Or(refID(v), valueText(v)))
	}
	var choices []string
	for _, want := range w.literals {
		choices = append(choices, "'"+cmp.Or(refID(want), valueText(want))+"'")
	}
	return fmt.Sprintf("is '%s', but must be %s", cmp.Or(refID(v), valueText(v)), strings.Join(choices, " or "))
}

// MASP's kinds of literal, as a publisher would say them.
var primitiveWords = map[string]string{
	"Text": "text", "URL": "a URL", "Integer": "a whole number", "Number": "a number", "Boolean": "true or false",
	"Date": "a date, such as 2026-01-31", "DateTime": "a date and time, such as 2026-01-31T09:30:00Z",
}

func wanted(v any, p *propertyRule) string {
	got := "text"
	switch v := v.(type) {
	case float64:
		got = "a number"
	case bool:
		got = "true or false"
	case map[string]any:
		return "refers to " + refID(v) + ", which the crate does not describe"
	}
	var want []string
	for _, typ := range p.primitives {
		want = append(want, primitiveWords[typ])
	}
	for _, w := range p.values {
		want = append(want, w.name)
	}
	for _, class := range p.classes {
		want = append(want, class.name)
	}
	return "is " + got + ", but must be " + strings.Join(want, " or ")
}

// Each failure that has no other beneath it, with a list that lacks what it must contain as one.
func leaves(err error) []*jsonschema.ValidationError {
	e, ok := err.(*jsonschema.ValidationError)
	if !ok {
		return nil
	}
	switch e.ErrorKind.(type) {
	case *kind.Contains, *kind.MinContains:
		return []*jsonschema.ValidationError{e}
	}
	if len(e.Causes) == 0 {
		return []*jsonschema.ValidationError{e}
	}
	var out []*jsonschema.ValidationError
	for _, c := range e.Causes {
		out = append(out, leaves(c)...)
	}
	return out
}

// jsonschema words its messages through x/text, so lbf rewords those a publisher meets.
var plainWords = func() *catalog.Builder {
	b := catalog.NewBuilder()
	for key, msg := range map[string]string{
		"minLength: got %d, want %d":   "is %[1]d characters long, but must be at least %[2]d",
		"maxLength: got %d, want %d":   "is %[1]d characters long, but must be at most %[2]d",
		"%s does not match pattern %s": "%[1]s is not in the form the profile asks for",
		"minItems: got %d, want %d":    "has %[1]d, but must have at least %[2]d",
	} {
		b.SetString(language.English, key, msg)
	}
	return b
}()

func plainMessage(k jsonschema.ErrorKind, pr *message.Printer) string {
	if got, want, bound := numberBound(k); bound != "" {
		return fmt.Sprintf("is %s, but must be %s %s", got, bound, want)
	}
	if t, ok := k.(*kind.Type); ok {
		var want []string
		for _, w := range t.Want {
			want = append(want, typeWords[w])
		}
		return "is " + typeWords[t.Got] + ", but must be " + strings.Join(want, " or ")
	}
	return k.LocalizedString(pr)
}

// The title, description and first example a profile gives a schema; a quantity's examples are its value's.
func annotations(s *jsonschema.Schema) string {
	if s == nil {
		return ""
	}
	var parts []string
	for _, t := range []string{s.Title, s.Description} {
		if t != "" {
			parts = append(parts, t)
		}
	}
	examples := s.Examples
	if value := s.Properties["value"]; len(examples) == 0 && value != nil {
		examples = value.Examples
	}
	if len(examples) > 0 {
		parts = append(parts, "e.g. "+exampleText(examples[0]))
	}
	return strings.Join(parts, "; ")
}

func exampleText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(raw)
}

// The name and version a profile goes by: the last two segments of its ID's path, before the profile crate's own name.
func nameAndVersion(id string) (name, version string, err error) {
	u, err := url.Parse(id)
	if err == nil && u.RawQuery == "" {
		segs := strings.Split(strings.Trim(strings.TrimSuffix(u.Path, crateName), "/"), "/")
		if len(segs) >= 2 && profileSlug.MatchString(segs[len(segs)-2]) && versionFolder.MatchString(segs[len(segs)-1]) {
			return segs[len(segs)-2], segs[len(segs)-1], nil
		}
	}
	return "", "", fmt.Errorf("its root's @id %s does not name a /<name>/<version>, such as https://example.org/profiles/plate-read/0.1.0/%s#profile; a dataset keeps the profile it was checked against under that name and version", id, crateName)
}

// JSON Schema's types, as a publisher would say them.
var typeWords = map[string]string{
	"string": "text", "integer": "a whole number", "number": "a number", "boolean": "true or false",
	"object": "an object", "array": "a list", "null": "empty",
}

// What a profile says a property it declares is: its value's type, the unit a quantity is in, and what the crate calls it.
type propertyKind struct {
	typ, unitCode, unitText string
	quantity                bool
	title, description      string
}

// Every property the profiles declare, so text from a flag is stored as the value it is, where the profile puts it.
func (p *profile) propertyKinds() map[string]propertyKind {
	kinds := map[string]propertyKind{}
	if p == nil {
		return kinds
	}
	for _, r := range p.rules {
		for _, d := range r.declared() {
			kinds[d.label] = d.kind().over(kinds[d.label])
		}
	}
	return kinds
}

func (k propertyKind) over(base propertyKind) propertyKind {
	return propertyKind{cmp.Or(k.typ, base.typ), cmp.Or(k.unitCode, base.unitCode), cmp.Or(k.unitText, base.unitText),
		k.quantity || base.quantity, cmp.Or(k.title, base.title), cmp.Or(k.description, base.description)}
}

// A property whose range is a QuantitativeValue class is a quantity, whose unit is what the class fixes unitCode and unitText to.
func (p *propertyRule) kind() propertyKind {
	k := propertyKind{description: p.description, typ: p.literalType()}
	if p.name != p.label {
		k.title = p.name
	}
	if len(p.classes) > 0 && p.classes[0].is(quantityType) {
		class := p.classes[0]
		k.quantity = true
		if value := class.rule("value"); value != nil {
			k.typ = value.literalType()
		}
		k.unitCode, k.unitText = class.rule("unitCode").only(), class.rule("unitText").only()
	}
	return k
}

// JSON Schema's word for the one type a property's values have, or none if it does not say.
func (p *propertyRule) literalType() string {
	if len(p.primitives) == 1 {
		return cmp.Or(map[string]string{"Integer": "integer", "Number": "number", "Boolean": "boolean"}[p.primitives[0]], "string")
	}
	if len(p.primitives) > 1 || len(p.values) == 0 {
		return ""
	}
	for _, v := range p.values {
		for _, want := range v.literals {
			switch want.(type) {
			case float64:
				return "number"
			case bool:
				return "boolean"
			}
		}
	}
	return "string"
}

// The one text a rule allows, if it allows one.
func (p *propertyRule) only() string {
	if p == nil || len(p.values) != 1 || len(p.values[0].literals) != 1 {
		return ""
	}
	text, _ := p.values[0].literals[0].(string)
	return text
}

// Text as the value its type makes it; text that is not one stays text, for the profile to refuse.
func (k propertyKind) value(text string) any {
	switch k.typ {
	case "integer":
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return n
		}
	case "number":
		if n, err := strconv.ParseFloat(text, 64); err == nil && !math.IsInf(n, 0) && !math.IsNaN(n) {
			return n
		}
	case "boolean":
		if text == "true" || text == "false" {
			return text == "true"
		}
	}
	return text
}

// The properties a publisher gave, each as the value its profile types it as.
func (p *profile) typed(props map[string]string) map[string]any {
	kinds := p.propertyKinds()
	out := make(map[string]any, len(props))
	for name, text := range props {
		out[name] = kinds[name].value(text)
	}
	return out
}

// A property's value as text, as a publisher gives it.
func valueText(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

// A number outside a profile's range, written as given rather than grouped as the English printer would.
func numberBound(k jsonschema.ErrorKind) (got, want, bound string) {
	text := func(r *big.Rat) string { f, _ := r.Float64(); return valueText(f) }
	switch k := k.(type) {
	case *kind.Minimum:
		return text(k.Got), text(k.Want), "at least"
	case *kind.Maximum:
		return text(k.Got), text(k.Want), "at most"
	case *kind.ExclusiveMinimum:
		return text(k.Got), text(k.Want), "more than"
	case *kind.ExclusiveMaximum:
		return text(k.Got), text(k.Want), "less than"
	}
	return "", "", ""
}

// What 'lbf profiles check' finds in a profile that loads: properties a publisher or form could not give well.
func checkProfile(dir string) (*profile, []string, error) {
	prof, err := loadProfile(dir)
	if err != nil {
		return nil, nil, err
	}
	last := len(prof.rules) - 1
	inherited := (&profile{rules: prof.rules[:last]}).propertyKinds()
	var problems []string
	for _, d := range prof.rules[last].declared() {
		if _, described := inherited[d.label]; described {
			continue
		}
		say := func(format string, a ...any) {
			problems = append(problems, "property "+d.label+fmt.Sprintf(format, a...))
		}
		k := d.kind()
		if k.typ == "" {
			say(" has no one type; give its rangeIncludes one of Text, Integer, Number, Boolean, URL, Date or DateTime, or a PropertyValue with the choices")
		}
		if k.title == "" {
			say(" has no name other than its rdfs:label, and lbf's messages show the name")
		}
		if k.description == "" {
			say(" has no description, which a form shows as help")
		}
		if k.unitCode != "" && !isAbsoluteURL(k.unitCode) {
			say(" has unitCode %s, but it must be a unit's URL, such as http://qudt.org/vocab/unit/NanoM", k.unitCode)
		}
		if (k.unitCode == "") != (k.unitText == "") {
			say(" gives only one of unitCode and unitText; give both, the unit's URL and how people write it")
		}
	}
	return prof, problems, nil
}

func isAbsoluteURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme != "" && u.Host != ""
}
