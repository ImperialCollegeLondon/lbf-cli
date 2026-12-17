package main

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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

var bronzeProfileJSON = profiles.Bronze

// Where a dataset keeps the schemas it was checked against, beside the published folder.
const profilesDir = "ro-crate-profiles"

// Where the properties profiles declare are terms, which a crate's @context maps their names to.
const propertyTerms = "https://github.com/ImperialCollegeLondon/lbf-cli/blob/main/docs/properties.md#"

// A declared property's name is a key of the crate's root and the end of its term's URL.
var propertyName = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

type rule struct {
	id, title, parent string
	name, version     string
	raw               []byte
	schema            *jsonschema.Schema
	compiler          *jsonschema.Compiler
}

// The schema file a dataset carries for this profile.
func (r rule) file() string { return profilesDir + "/" + r.name + "/" + r.version + "/profile.json" }

// The profiles named and every profile they build on through $ref, bronze first; ID is the last named.
type profile struct {
	ID    string
	rules []rule
}

// Profiles are registered by $id so `$ref` between siblings and bronze resolves without the network.
func loadProfile(dir string) (*profile, error) {
	bronzeID, _, err := schemaHead(bronzeProfileJSON)
	if err != nil {
		return nil, err
	}
	docs := map[string][]byte{bronzeID: bronzeProfileJSON}
	parents := map[string]string{}
	var skipped []string
	paths := map[string]string{bronzeID: bronzeID}
	for _, raw := range profiles.EarlierBronze {
		id, _, err := schemaHead(raw)
		if err != nil {
			return nil, err
		}
		docs[id], paths[id] = raw, id
	}
	ours := slices.Collect(maps.Keys(docs))
	targetID := bronzeID

	if dir != "" {
		if dir, err = filepath.Abs(dir); err != nil {
			return nil, err
		}
		target := filepath.Join(dir, "profile.json")
		if info, err := os.Stat(dir); err == nil && !info.IsDir() {
			target = dir
		}
		for _, path := range append(profilesBeside(target), target) {
			var id, ref string
			raw, err := os.ReadFile(path)
			if err == nil {
				id, ref, err = schemaHead(raw)
			}
			if err != nil && path != target {
				skipped = append(skipped, fmt.Sprintf("%s (%v)", path, err))
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			if slices.Contains(ours, id) && path != target {
				continue
			}
			if slices.Contains(ours, id) {
				return nil, fmt.Errorf("%s: $id %s is lbf's bronze profile, which only lbf defines", path, id)
			}
			if have, ok := docs[id]; ok && paths[id] != path && !bytes.Equal(have, raw) {
				return nil, fmt.Errorf("%s and %s both have the $id %s but differ; a profile version never changes, so give one a new version", paths[id], path, id)
			}
			docs[id], parents[id], paths[id] = raw, ref, path
			if path == target {
				targetID = id
			}
		}
	}

	var chain []string
	for id := targetID; id != "" && id != bronzeID && !slices.Contains(chain, id); id = parents[id] {
		if parent := parents[id]; parent != "" && docs[parent] == nil {
			return nil, missingParent(paths[id], parent, bronzeID, skipped)
		}
		chain = append([]string{id}, chain...)
	}
	ids := append([]string{bronzeID}, chain...)

	c := jsonschema.NewCompiler()
	c.AssertFormat()
	registerTables(c)
	for id, raw := range docs {
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", paths[id], err)
		}
		if err := c.AddResource(id, doc); err != nil {
			return nil, fmt.Errorf("%s: %w", paths[id], err)
		}
	}
	p := &profile{ID: targetID}
	for _, id := range ids {
		if problems := profileProblems(docs[id]); len(problems) > 0 {
			return nil, fmt.Errorf("profile %s (%s) is not one lbf can check:\n  %s", id, paths[id], strings.Join(problems, "\n  "))
		}
		sch, err := c.Compile(id)
		if err != nil {
			return nil, fmt.Errorf("profile %s (%s): %w", id, paths[id], err)
		}
		r := rule{id: id, title: sch.Title, parent: parents[id], raw: docs[id], schema: sch, compiler: c}
		r.name, r.version, _ = nameAndVersion(id)
		p.rules = append(p.rules, r)
		if err := p.declarationProblem(r); err != nil {
			return nil, fmt.Errorf("profile %s (%s): %w", id, paths[id], err)
		}
	}
	return p, nil
}

// A profile built on another bronze than this lbf's was written for another version of lbf.
func missingParent(path, parent, bronzeID string, skipped []string) error {
	if name, version, err := nameAndVersion(parent); err == nil && name == "bronze" {
		_, have, _ := nameAndVersion(bronzeID)
		return fmt.Errorf("%s builds on bronze %s, but this lbf checks bronze %s, which lays the crate out differently; give the profile a new version whose $ref is %s", path, version, have, bronzeID)
	}
	err := fmt.Errorf("%s builds on %s, which is neither lbf's bronze profile %s nor a profile beside it", path, parent, bronzeID)
	if len(skipped) > 0 {
		err = fmt.Errorf("%w; these could not be read: %s", err, strings.Join(skipped, ", "))
	}
	return err
}

// Whether lbf writes a term at the crate's root itself, so a profile naming it checks the crate rather than declares a property.
func rootTerm(name string) bool {
	_, flag := rootFlags[name]
	_, set := lbfSets[name]
	return flag || set || strings.HasPrefix(name, "@")
}

// The properties a profile declares: every name under its own properties that lbf does not write at the crate's root itself.
func declared(s *jsonschema.Schema) map[string]*jsonschema.Schema {
	out := map[string]*jsonschema.Schema{}
	if s != nil {
		for name, sub := range s.Properties {
			if !rootTerm(name) {
				out[name] = sub
			}
		}
	}
	return out
}

// Every name a schema gives of the object it checks, in itself and each subschema that checks the same object.
func named(s *jsonschema.Schema, seen map[*jsonschema.Schema]bool) []string {
	if s == nil || seen[s] {
		return nil
	}
	seen[s] = true
	names := slices.Concat(s.Required, slices.Collect(maps.Keys(s.Properties)))
	for name, more := range s.DependentRequired {
		names = append(append(names, name), more...)
	}
	subs := slices.Concat([]*jsonschema.Schema{s.Ref, s.If, s.Then, s.Else, s.Not}, s.AllOf, s.AnyOf, s.OneOf, slices.Collect(maps.Values(s.DependentSchemas)))
	for _, sub := range subs {
		names = append(names, named(sub, seen)...)
	}
	return names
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

var profileSchema = sync.OnceValue(func() *profile {
	const id = "https://github.com/ImperialCollegeLondon/lbf-cli/blob/main/profiles/profile.schema.json"
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(profiles.Schema))
	if err != nil {
		panic(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(id, doc); err != nil {
		panic(err)
	}
	return &profile{ID: id, rules: []rule{{id: id, schema: c.MustCompile(id), compiler: c}}}
})

// What in a profile nothing would check, found by the schema every profile must meet.
func profileProblems(raw []byte) []string {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return []string{err.Error()}
	}
	meta := profileSchema()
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
		rule := meta.schemaAt(e.SchemaURL)
		switch {
		case rule != nil && rule.Description != "" && names:
			out = append(out, fmt.Sprintf("%s: %s %s", at, strings.Join(extra.Properties, ", "), rule.Description))
		case rule != nil && rule.Description != "":
			out = append(out, at+": "+rule.Description)
		case names:
			for _, name := range extra.Properties {
				out = append(out, at+": "+name+" is not a JSON Schema keyword, so nothing checks it")
			}
		case len(e.Causes) == 0:
			out = append(out, at+": "+plainMessage(e.ErrorKind, pr))
		default:
			for _, cause := range e.Causes {
				read(cause)
			}
		}
	}
	read(meta.rules[0].schema.Validate(doc))
	slices.Sort(out)
	return slices.Compact(out)
}

// Why lbf cannot write what a profile declares, if it cannot; the profiles it builds on are already in p.
func (p *profile) declarationProblem(r rule) error {
	var doc map[string]any
	_ = json.Unmarshal(r.raw, &doc)
	if defs, _ := doc["$defs"].(map[string]any); defs["properties"] != nil {
		return errors.New("$defs/properties is where bronze 0.7.0 looked for properties, and nothing checks it now; move each property to the profile's own properties")
	}
	known := map[string]bool{}
	for _, r := range p.rules {
		for name := range declared(r.schema) {
			known[name] = true
		}
	}
	names := named(r.schema, map[*jsonschema.Schema]bool{})
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		if rootTerm(name) {
			continue
		}
		switch _, taken := roCrateTerms()[name]; {
		case slices.Contains(lbfProperties, name):
			return fmt.Errorf("%s is a property lbf sets itself, which a profile checks under additionalProperty", name)
		case clashes(name):
			return fmt.Errorf("property %q would clash with an entity or keyword in the crate; choose another name", name)
		case taken:
			return fmt.Errorf("%s is RO-Crate's own word, which lbf does not write on a dataset and a property cannot take; give the property another name", name)
		case !propertyName.MatchString(name):
			return fmt.Errorf(`property %q cannot be a name in the crate; use letters, digits, "_", "-" and "."`, name)
		case !known[name]:
			return fmt.Errorf("it asks for %s without declaring it; list %s under the profile's own properties, with its type", name, name)
		}
	}
	return nil
}

// The profiles a profile.json may build on without the network: profiles/<name>/profile.json or, versioned, profiles/<name>/<version>/profile.json.
func profilesBeside(target string) []string {
	root := filepath.Dir(filepath.Dir(target))
	if versionFolder.MatchString(filepath.Base(filepath.Dir(target))) {
		root = filepath.Dir(root)
	}
	siblings, _ := filepath.Glob(filepath.Join(root, "*", "profile.json"))
	nested, _ := filepath.Glob(filepath.Join(root, "*", "*", "profile.json"))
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
				if !bytes.Equal(merged.rules[i].raw, r.raw) {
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

// Checks the crate's root, with what it refers to embedded, against each profile, bronze first.
func (p *profile) validate(view map[string]any) error {
	crate, err := asInstance(view)
	if err != nil {
		return err
	}
	pr := message.NewPrinter(language.English, message.Catalog(plainWords))
	parts, _ := view["hasPart"].([]any)
	for _, r := range p.rules {
		if verr, ok := errors.AsType[*jsonschema.ValidationError](r.schema.Validate(crate)); ok {
			return r.unmet(p.crateProblems(verr, parts, pr))
		}
	}
	return nil
}

func (r rule) unmet(problems []string) error {
	slices.Sort(problems)
	return fmt.Errorf("dataset does not meet profile %s (%s):\n%s", cmp.Or(r.title, r.id), r.id, strings.Join(slices.Compact(problems), "\n"))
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

func asInstance(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return jsonschema.UnmarshalJSON(bytes.NewReader(raw))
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

// Each problem with the crate said in the terms of the flag that fixes it, with the profile's own title, description and examples.
func (p *profile) crateProblems(err error, parts []any, pr *message.Printer) []string {
	all := leaves(err)
	// A list short of files of one kind leaves those it has unevaluated, so they are not strays.
	asked := map[string]bool{}
	for _, e := range all {
		if k, ok := e.ErrorKind.(*kind.MinContains); ok {
			for _, i := range k.Got {
				asked[strings.Join(append(slices.Clone(e.InstanceLocation), strconv.Itoa(i)), "/")] = true
			}
		}
	}
	var out []string
	for _, e := range all {
		if _, stray := e.ErrorKind.(*kind.FalseSchema); stray && asked[strings.Join(e.InstanceLocation, "/")] {
			continue
		}
		out = append(out, p.crateProblem(e, parts, pr)...)
	}
	return out
}

func (p *profile) crateProblem(e *jsonschema.ValidationError, parts []any, pr *message.Printer) []string {
	loc := e.InstanceLocation
	if req, ok := e.ErrorKind.(*kind.Required); ok {
		var out []string
		derived, derivedHint := false, ""
		for _, name := range req.Missing {
			hint := p.hint(e.SchemaURL + "/properties/" + name)
			switch {
			case len(loc) == 0 && (name == "isBasedOn" || name == "mentions"):
				derived, derivedHint = true, cmp.Or(derivedHint, hint)
			case len(loc) == 0 && rootFlags[name] != "":
				out = append(out, "  missing "+rootFlags[name]+hint)
			case len(loc) == 0 && lbfSets[name] != "":
				out = append(out, fmt.Sprintf("  missing %s: %s%s", name, lbfSets[name], hint))
			case len(loc) == 0 && !rootTerm(name), slices.Equal(loc, []string{"additionalProperty"}):
				out = append(out, "  missing --property "+name+"=..."+hint)
			default:
				out = append(out, fmt.Sprintf("  %s: missing %s%s", where(loc, parts), name, hint))
			}
		}
		if derived {
			out = append(out, "  missing --derived-from ID and --instrument, saying what it was made from and with"+derivedHint)
		}
		return out
	}
	if extra, ok := e.ErrorKind.(*kind.AdditionalProperties); ok && slices.Equal(loc, []string{"additionalProperty"}) {
		var out []string
		for _, name := range extra.Properties {
			out = append(out, "  --property "+name+": not a property the profile asks for")
		}
		return out
	}
	msg := plainMessage(e.ErrorKind, pr)
	what := map[string]string{"hasPart": "files", "mentions": "runs"}[strings.Join(loc, "/")]
	switch k := e.ErrorKind.(type) {
	case *kind.MinContains:
		msg = fmt.Sprintf("%d of the %s are what the profile asks for, but at least %d must be", len(k.Got), cmp.Or(what, "entries"), k.Want)
	case *kind.MaxContains:
		msg = fmt.Sprintf("%d of the %s are of a kind the profile allows at most %d of", len(k.Got), cmp.Or(what, "entries"), k.Want)
	case *kind.FalseSchema:
		if len(loc) == 2 && loc[0] == "hasPart" {
			msg = "is not a file the profile asks for"
		}
	case *kind.Contains:
		msg = map[string]string{
			"hasPart":  "no file is what the profile asks for",
			"mentions": "the --instrument flags do not give what the profile asks for",
		}[strings.Join(loc, "/")]
		msg = cmp.Or(msg, "nothing here is what the profile asks for")
	}
	if len(loc) > 0 {
		if _, ok := lbfSets[loc[0]]; ok {
			msg += ", but lbf sets this itself; ask whoever looks after the profile"
		}
	}
	at := e.SchemaURL
	if _, ok := propertyAt(loc); ok {
		at = strings.TrimSuffix(at, "/properties/value")
	}
	return []string{fmt.Sprintf("  %s: %s%s", where(loc, parts), msg, p.hint(at))}
}

// The property a place in the crate belongs to: one a profile declares, a term of the root, or any other, an additionalProperty.
func propertyAt(loc []string) (string, bool) {
	switch {
	case len(loc) >= 2 && loc[0] == "additionalProperty":
		return loc[1], true
	case len(loc) >= 1 && !rootTerm(loc[0]):
		return loc[0], true
	}
	return "", false
}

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

// Where in the crate a problem is, by the flag that sets it when there is one.
func where(loc []string, parts []any) string {
	if len(loc) >= 2 && loc[0] == "hasPart" {
		if i, err := strconv.Atoi(loc[1]); err == nil && i < len(parts) {
			rel := refID(parts[i])
			if name, err := url.PathUnescape(rel); err == nil {
				rel = name
			}
			if rest := strings.Join(loc[2:], "/"); rest != "" && rest != "@id" {
				rel += ", " + rest
			}
			return "file " + rel
		}
	}
	if name, ok := propertyAt(loc); ok {
		return "--property " + name
	}
	if len(loc) > 0 && rootFlags[loc[0]] != "" {
		return strings.Join(append([]string{rootFlags[loc[0]]}, loc[1:]...), "/")
	}
	return "/" + strings.Join(loc, "/")
}

func (p *profile) hint(schemaURL string) string { return p.hintFor(p.schemaAt(schemaURL)) }

func (p *profile) hintFor(s *jsonschema.Schema) string {
	if s := annotations(s); s != "" {
		return "\n      " + s
	}
	return ""
}

// The compiled schema at a location in one of the profile's rules, if there is one.
func (p *profile) schemaAt(loc string) *jsonschema.Schema {
	base, _, _ := strings.Cut(loc, "#")
	for _, r := range p.rules {
		if r.id == base {
			s, _ := r.compiler.Compile(loc)
			return s
		}
	}
	return nil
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

// A profile's $id, recorded as the crate's conformsTo, and the profile it builds on, if any.
func schemaHead(raw []byte) (id, parent string, err error) {
	var head struct {
		ID  string `json:"$id"`
		Ref string `json:"$ref"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return "", "", err
	}
	if head.ID == "" {
		return "", "", errors.New("no $id; it is recorded as the crate's conformsTo")
	}
	if u, err := url.Parse(head.ID); err != nil || u.Scheme == "" || u.Host == "" || u.Fragment != "" {
		return "", "", fmt.Errorf("$id %q is not an absolute URL such as https://example.org/profiles/plate-read/0.1.0; it is recorded as the crate's conformsTo", head.ID)
	}
	if _, _, err := nameAndVersion(head.ID); err != nil {
		return "", "", err
	}
	return head.ID, head.Ref, nil
}

// The name and version a profile goes by: the last two segments of its $id.
func nameAndVersion(id string) (name, version string, err error) {
	u, err := url.Parse(id)
	if err == nil && u.RawQuery == "" {
		segs := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(segs) >= 2 && profileSlug.MatchString(segs[len(segs)-2]) && versionFolder.MatchString(segs[len(segs)-1]) {
			return segs[len(segs)-2], segs[len(segs)-1], nil
		}
	}
	return "", "", fmt.Errorf("$id %s does not end in /<name>/<version>, such as https://example.org/profiles/plate-read/0.1.0; a dataset keeps the schema it was checked against under that name and version", id)
}

// JSON Schema's types, as a publisher would say them.
var typeWords = map[string]string{
	"string": "text", "integer": "a whole number", "number": "a number", "boolean": "true or false",
	"object": "an object", "array": "a list", "null": "empty",
}

// What a profile says a property it declares is: its value's JSON Schema type, the unit a quantity is in, and what the crate calls it.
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
		for name, schema := range declared(r.schema) {
			kinds[name] = kindOf(schema).over(kinds[name])
		}
	}
	return kinds
}

func (k propertyKind) over(base propertyKind) propertyKind {
	return propertyKind{cmp.Or(k.typ, base.typ), cmp.Or(k.unitCode, base.unitCode), cmp.Or(k.unitText, base.unitText),
		k.quantity || base.quantity, cmp.Or(k.title, base.title), cmp.Or(k.description, base.description)}
}

// A schema with a value of its own describes a quantity, schema.org's QuantitativeValue, whose unit is what the schema fixes unitCode and unitText to.
func kindOf(schema *jsonschema.Schema) propertyKind {
	var k propertyKind
	for _, s := range through(schema) {
		k.title, k.description = cmp.Or(k.title, s.Title), cmp.Or(k.description, s.Description)
		value := s.Properties["value"]
		if value == nil {
			k.typ = cmp.Or(k.typ, onlyType(s))
			continue
		}
		k.quantity = true
		for _, v := range through(value) {
			k.typ = cmp.Or(k.typ, onlyType(v))
		}
		k.unitCode, k.unitText = cmp.Or(k.unitCode, constText(s.Properties["unitCode"])), cmp.Or(k.unitText, constText(s.Properties["unitText"]))
	}
	return k
}

func onlyType(s *jsonschema.Schema) string {
	if s.Types == nil || len(s.Types.ToStrings()) != 1 {
		return ""
	}
	return s.Types.ToStrings()[0]
}

func constText(s *jsonschema.Schema) string {
	if s == nil || s.Const == nil {
		return ""
	}
	text, _ := (*s.Const).(string)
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
	target := prof.rules[len(prof.rules)-1]
	inherited := (&profile{rules: prof.rules[:len(prof.rules)-1]}).propertyKinds()
	fields := declared(target.schema)
	var problems []string
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		if _, described := inherited[name]; described {
			continue
		}
		field := fields[name]
		k := kindOf(field)
		schemas := through(field)
		var unitCode, unitText bool
		if k.quantity {
			for _, s := range schemas {
				unitCode, unitText = unitCode || s.Properties["unitCode"] != nil, unitText || s.Properties["unitText"] != nil
			}
			for _, s := range schemas {
				if value := s.Properties["value"]; value != nil {
					schemas = through(value)
					break
				}
			}
		}
		say := func(format string, a ...any) { problems = append(problems, "property "+name+fmt.Sprintf(format, a...)) }
		choices := slices.ContainsFunc(schemas, func(s *jsonschema.Schema) bool { return s.Enum != nil || s.Const != nil })
		switch {
		case k.typ == "" && !choices:
			say(` has no type; give "string", "integer", "number" or "boolean", or a list of choices`)
		case k.typ != "" && !slices.Contains([]string{"string", "integer", "number", "boolean"}, k.typ):
			say(" has type %s, but a property's value is text, a number or true/false", k.typ)
		}
		if k.title == "" {
			say(" has no title, which a form shows as its label")
		}
		if k.description == "" {
			say(" has no description, which a form shows as help")
		}
		var examples []any
		for _, s := range schemas {
			if examples == nil {
				examples = s.Examples
			}
			if s.Default != nil && slices.Contains(target.schema.Required, name) {
				say(" is required, so a default would answer for whoever publishes; leave it out")
			}
		}
		if len(examples) == 0 {
			say(" has no examples, which a form shows as a placeholder")
		}
		if unitCode && !isAbsoluteURL(k.unitCode) {
			say(" has unitCode %s, but it must be a unit's URL, such as http://qudt.org/vocab/unit/NanoM", k.unitCode)
		}
		if unitCode != unitText {
			say(" gives only one of unitCode and unitText; give both, the unit's URL and how people write it")
		}
		for _, ex := range examples {
			written := ex
			if k.quantity {
				q := map[string]any{"@id": "#" + fileID(name), "@type": "QuantitativeValue", "value": ex}
				if unitCode {
					q["unitCode"] = k.unitCode
				}
				if unitText {
					q["unitText"] = k.unitText
				}
				written = q
			}
			if field.Validate(written) != nil {
				say(": example %s does not meet the property's own rules", exampleText(ex))
			}
		}
	}
	return prof, problems, nil
}

func isAbsoluteURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme != "" && u.Host != ""
}
