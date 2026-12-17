package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const noLimit = math.MaxInt

const (
	schemaOrg     = "http://schema.org/"
	fileType      = schemaOrg + "MediaObject"
	softwareType  = schemaOrg + "SoftwareApplication"
	quantityType  = schemaOrg + "QuantitativeValue"
	enumeration   = schemaOrg + "Enumeration"
	roCrateSpecs  = "https://w3id.org/ro/crate/"
	shacl         = "http://www.w3.org/ns/shacl#"
	conformsLabel = "conformsTo"
)

// A MASP class rule: which entities it describes, by @type, how many a crate must hold, and what each must have.
type classRule struct {
	id, name, description string
	types                 []string
	min, max              int
	rules                 []*propertyRule
}

// A MASP property rule: how many values a term has on its class's entities, and what each may be.
type propertyRule struct {
	id, label, name, description string
	min, max                     int
	primitives                   []string
	classes                      []*classRule
	values                       []*valueRule
	entities                     []map[string]any
	bounds                       map[string]float64
}

// A MASP PropertyValue: what a value must equal or match, and how many of a property's values do.
type valueRule struct {
	id, name, description string
	patterns              []*regexp.Regexp
	literals              []any
	min, max              int
}

type maspRules struct {
	classes          []*classRule
	descriptor, root *classRule
}

// The kinds of literal MASP names, each a schema.org data type.
var primitives = []string{"Text", "URL", "Integer", "Number", "Boolean", "Date", "DateTime"}

// SHACL's limits on a number, which lbf checks and other MASP tools pass over.
var boundWords = map[string]string{
	"sh:minInclusive": "at least", "sh:maxInclusive": "at most", "sh:minExclusive": "more than", "sh:maxExclusive": "less than",
}

// What each kind of rule may hold; lbf refuses anything else, since nothing would check it.
var ruleTerms = func() map[string][]string {
	about := []string{"@id", "@type", "name", "description", "rdfs:label", "rdfs:comment", "prov:specializationOf", "sameAs", "url"}
	counts := []string{"sh:minCount", "sh:maxCount"}
	return map[string][]string{
		"rdfs:Class":    slices.Concat(about, counts, []string{"rdfs:subClassOf"}),
		"rdf:Property":  slices.Concat(about, counts, []string{"domainIncludes", "rangeIncludes"}, slices.Collect(maps.Keys(boundWords))),
		"PropertyValue": slices.Concat(about, counts, []string{"value"}),
		"ItemList":      slices.Concat(about, []string{"itemListElement", "numberOfItems"}),
	}
}()

type graph struct {
	entities []map[string]any
	byID     map[string]map[string]any
	local    map[string]any
}

func readGraph(raw []byte) (*graph, error) {
	var doc struct {
		Context any              `json:"@context"`
		Graph   []map[string]any `json:"@graph"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	g := &graph{entities: doc.Graph, byID: map[string]map[string]any{}, local: map[string]any{}}
	for _, e := range doc.Graph {
		g.byID[refID(e)] = e
	}
	for _, context := range asList(doc.Context) {
		if terms, ok := context.(map[string]any); ok {
			maps.Copy(g.local, terms)
		}
	}
	return g, nil
}

// A term or prefixed name as the URL the crate's context gives it.
func (g *graph) resolve(term string) string {
	lookup := func(name string) string {
		for _, terms := range []map[string]any{g.local, roCrateTerms()} {
			switch v := terms[name].(type) {
			case string:
				return v
			case map[string]any:
				return refID(v)
			}
		}
		return ""
	}
	if to := lookup(term); to != "" && to != term {
		return g.resolve(to)
	}
	if prefix, rest, ok := strings.Cut(term, ":"); ok && !strings.HasPrefix(rest, "//") {
		if base := lookup(prefix); base != "" {
			return base + rest
		}
	}
	return term
}

func (g *graph) types(e map[string]any) []string {
	var out []string
	for _, t := range typesOf(e) {
		out = append(out, g.resolve(t))
	}
	return out
}

// The crate's root, which its metadata descriptor is about.
func (g *graph) root() map[string]any {
	for _, about := range asList(g.byID[crateName]["about"]) {
		return g.byID[refID(about)]
	}
	return nil
}

func texts(v any) []string {
	var out []string
	for _, x := range asList(v) {
		if s, ok := x.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

func firstText(vs ...any) string {
	for _, v := range vs {
		if t := texts(v); len(t) > 0 {
			return t[0]
		}
	}
	return ""
}

func numberOf(v any) (float64, bool) {
	switch v := v.(type) {
	case float64:
		return v, true
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return n, err == nil
	}
	return 0, false
}

func referencesOf(v any) []string {
	var out []string
	for _, x := range asList(v) {
		if id := refID(x); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// A MASP pattern is a JavaScript regular expression between slashes, with its flags after.
func patternOf(v any) (*regexp.Regexp, bool, error) {
	s, _ := v.(string)
	end := strings.LastIndex(s, "/")
	if !strings.HasPrefix(s, "/") || end < 1 {
		return nil, false, nil
	}
	flags := s[end+1:]
	if strings.Trim(flags, "ims") != "" {
		return nil, true, fmt.Errorf("its pattern %s has the flags %s, but lbf takes only i, m and s", s, flags)
	}
	expr := s[1:end]
	if flags != "" {
		expr = "(?" + flags + ")" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, true, fmt.Errorf("its pattern %s cannot be checked (%w); lookaheads and backreferences are not supported", s, err)
	}
	return re, true, nil
}

// The rules of a profile crate, and every part of them that nothing would check.
func readRules(g *graph) (*maspRules, []string) {
	var problems []string
	say := func(id, format string, a ...any) { problems = append(problems, id+": "+fmt.Sprintf(format, a...)) }

	var listed []string
	found := false
	for _, id := range referencesOf(g.root()["hasResource"]) {
		if !found && slices.Contains(referencesOf(g.byID[id]["hasRole"]), roleSchema) {
			listed, found = referencesOf(g.byID[id]["hasPart"]), true
		}
	}
	if len(listed) == 0 {
		return nil, []string{"it has no rules; its root's hasResource must have a ResourceDescriptor whose hasRole is " + roleSchema + " and whose hasPart lists them"}
	}

	if g.resolve("sh:minCount") != shacl+"minCount" {
		problems = append(problems, `its @context must have "sh": "`+shacl+`", for sh:minCount and sh:maxCount to mean what MASP takes them to`)
	}
	m := &maspRules{}
	classes, values, properties := map[string]*classRule{}, map[string]*valueRule{}, map[string]*propertyRule{}
	lists := map[string]bool{}
	for _, id := range listed {
		e, ok := g.byID[id]
		if !ok {
			say(id, "is listed as a rule, but the profile does not hold it")
			continue
		}
		kind := ""
		for _, t := range []string{"rdfs:Class", "rdf:Property", "ItemList", "PropertyValue"} {
			if kind == "" && slices.Contains(typesOf(e), t) {
				kind = t
			}
		}
		if kind == "" {
			if !slices.ContainsFunc(typesOf(e), func(t string) bool { return t == "DefinedTermSet" || t == "DefinedTerm" }) {
				say(id, "is a %s, which is not a kind of MASP rule", strings.Join(typesOf(e), ", "))
			}
			continue
		}
		for _, key := range slices.Sorted(maps.Keys(e)) {
			if !slices.Contains(ruleTerms[kind], key) {
				say(id, "%s is not part of a MASP rule, so nothing checks it", key)
			}
		}
		limit := func(key string, none int) int {
			for _, v := range asList(e[key]) {
				if n, ok := numberOf(v); ok && n >= 0 && n == math.Trunc(n) {
					return int(n)
				}
				say(id, "%s must be a whole number", key)
			}
			return none
		}
		least, most := limit("sh:minCount", 0), limit("sh:maxCount", noLimit)
		if least > most {
			say(id, "sh:minCount is more than sh:maxCount, so nothing could meet it")
		}
		name, description := firstText(e["name"], e["rdfs:label"]), firstText(e["description"], e["rdfs:comment"])
		switch kind {
		case "rdfs:Class":
			c := &classRule{id: id, name: name, description: description, min: least, max: most}
			for _, t := range referencesOf(e["prov:specializationOf"]) {
				c.types = append(c.types, g.resolve(t))
			}
			if len(c.types) == 0 {
				c.types = []string{g.resolve(id)}
			}
			classes[id] = c
			m.classes = append(m.classes, c)
		case "rdf:Property":
			p := &propertyRule{id: id, label: firstText(e["rdfs:label"]), name: name, description: description, min: least, max: most, bounds: map[string]float64{}}
			if p.label == "" {
				say(id, "has no rdfs:label, the term it checks as a crate writes it")
			}
			for key := range boundWords {
				if v, ok := e[key]; ok {
					if n, isNumber := v.(float64); isNumber {
						p.bounds[key] = n
					} else {
						say(id, "%s must be a number", key)
					}
				}
			}
			properties[id] = p
		case "ItemList":
			lists[id] = true
		case "PropertyValue":
			v := &valueRule{id: id, name: name, description: description, min: least, max: most}
			for _, want := range asList(e["value"]) {
				re, isPattern, err := patternOf(want)
				switch {
				case err != nil:
					say(id, "%v", err)
				case isPattern:
					v.patterns = append(v.patterns, re)
				default:
					v.literals = append(v.literals, want)
				}
			}
			if len(asList(e["value"])) == 0 {
				say(id, "has no value, so nothing could meet it")
			}
			values[id] = v
		}
	}

	ancestors := func(id string) []string {
		seen := []string{id}
		for i := 0; i < len(seen); i++ {
			for _, parent := range referencesOf(g.byID[seen[i]]["rdfs:subClassOf"]) {
				if !slices.Contains(seen, parent) {
					seen = append(seen, parent)
				}
			}
		}
		return seen
	}
	for _, id := range listed {
		p := properties[id]
		if p == nil {
			continue
		}
		e := g.byID[id]
		domains := referencesOf(e["domainIncludes"])
		if len(domains) == 0 {
			say(id, "has no domainIncludes, so it applies to nothing")
		}
		for _, d := range domains {
			if classes[d] == nil {
				say(id, "domainIncludes %s, which is not a class the profile lists", d)
			}
		}
		for _, c := range m.classes {
			if slices.ContainsFunc(ancestors(c.id), func(a string) bool { return slices.Contains(domains, a) }) && !slices.Contains(c.rules, p) {
				c.rules = append(c.rules, p)
			}
		}
		for _, r := range referencesOf(e["rangeIncludes"]) {
			primitive, isPrimitive := strings.CutPrefix(strings.Replace(g.resolve(r), "https:", "http:", 1), schemaOrg)
			switch {
			case classes[r] != nil:
				p.classes = append(p.classes, classes[r])
				if slices.Contains(ancestors(r)[1:], enumeration) {
					for _, member := range g.entities {
						if slices.Contains(typesOf(member), r) {
							p.entities = append(p.entities, map[string]any{"@id": refID(member)})
						}
					}
				}
			case values[r] != nil:
				p.values = append(p.values, values[r])
			case lists[r]:
				for _, item := range referencesOf(g.byID[r]["itemListElement"]) {
					want := g.byID[item]
					if want == nil {
						want = map[string]any{"@id": item}
					}
					p.entities = append(p.entities, want)
				}
				if len(referencesOf(g.byID[r]["itemListElement"])) == 0 {
					say(r, "itemListElement must list entities, since MASP matches them by @id; for a choice of words, give a PropertyValue several values")
				}
			case isPrimitive && slices.Contains(primitives, primitive):
				p.primitives = append(p.primitives, primitive)
			case g.byID[r] != nil && !isRule(g.byID[r]):
				p.entities = append(p.entities, g.byID[r])
			default:
				say(id, "rangeIncludes %s, which is neither a rule the profile lists nor one of %s", r, strings.Join(primitives, ", "))
			}
		}
		if len(p.classes)+len(p.entities)+len(p.primitives) == 0 {
			for _, v := range p.values {
				if v.min == 0 && v.max == noLimit {
					say(v.id, "has no sh:minCount, so %s may hold anything; give it sh:minCount 1", p.label)
				}
			}
		}
	}
	for _, e := range g.entities {
		if id := refID(e); isRule(e) && !slices.Contains(listed, id) {
			say(id, "is a rule the schema's hasPart does not list, so nothing checks it")
		}
	}

	for _, c := range m.classes {
		for _, p := range c.rules {
			if p.label == "@id" && slices.ContainsFunc(p.values, func(v *valueRule) bool { return slices.Contains(v.literals, any(crateName)) }) {
				m.descriptor = c
			}
		}
	}
	if m.descriptor != nil {
		for _, p := range m.descriptor.rules {
			if p.label == "about" && len(p.classes) > 0 {
				m.root = p.classes[0]
			}
		}
	}
	if m.root == nil {
		problems = append(problems, "nothing says which class is the crate's root; give a class an @id rule whose PropertyValue is "+crateName+", and an about rule whose rangeIncludes is the root's class")
		return nil, problems
	}
	if m.root.min == 0 {
		say(m.root.id, "has no sh:minCount 1, without which other MASP tools pass a crate whose root breaks its rules")
	}
	reached := m.reachable()
	for _, c := range m.classes {
		if !reached[c] && c.min == 0 && c.max == noLimit {
			say(c.id, "no rule leads to it from the root and it has no sh:minCount, so nothing checks it")
		}
	}
	return m, problems
}

func isRule(e map[string]any) bool {
	return slices.Contains(typesOf(e), "rdfs:Class") || slices.Contains(typesOf(e), "rdf:Property")
}

func (m *maspRules) reachable() map[*classRule]bool {
	seen := map[*classRule]bool{}
	var visit func(*classRule)
	visit = func(c *classRule) {
		if seen[c] {
			return
		}
		seen[c] = true
		for _, p := range c.rules {
			for _, to := range p.classes {
				visit(to)
			}
		}
	}
	visit(m.descriptor)
	return seen
}

func (c *classRule) is(typ string) bool { return slices.Contains(c.types, typ) }

func (c *classRule) rule(label string) *propertyRule {
	for _, p := range c.rules {
		if p.label == label {
			return p
		}
	}
	return nil
}

type failKind int

const (
	missing   failKind = iota
	tooFew             // values
	tooMany            // values
	fewMatch           // a PropertyValue's sh:minCount
	manyMatch          // a PropertyValue's sh:maxCount
	notInRange
	outOfBounds
)

// One way an entity breaks a property rule.
type failure struct {
	kind  failKind
	rule  *propertyRule
	value any
	want  *valueRule
	count int
	bound string
}

// Checks one crate against one profile's rules, as MASP's own validator does.
type checker struct {
	*graph
	verdicts map[checked]bool
}

type checked struct {
	entity string
	class  *classRule
}

func newChecker(g *graph) *checker { return &checker{g, map[checked]bool{}} }

func (c *checker) matches(e map[string]any, class *classRule) bool {
	types := c.types(e)
	return !slices.ContainsFunc(class.types, func(t string) bool { return !slices.Contains(types, t) })
}

// An entity reached again while it is being checked counts as valid, since crates refer in circles.
func (c *checker) valid(e map[string]any, class *classRule) bool {
	if !c.matches(e, class) {
		return false
	}
	key := checked{refID(e), class}
	if verdict, done := c.verdicts[key]; done {
		return verdict
	}
	c.verdicts[key] = true
	c.verdicts[key] = len(c.failures(e, class)) == 0
	return c.verdicts[key]
}

func (c *checker) failures(e map[string]any, class *classRule) []failure {
	var out []failure
	for _, p := range class.rules {
		out = append(out, c.broken(e, p)...)
	}
	return out
}

func (c *checker) broken(e map[string]any, p *propertyRule) []failure {
	values := asList(e[p.label])
	switch {
	case len(values) == 0 && p.min > 0:
		return []failure{{kind: missing, rule: p}}
	case len(values) == 0:
		return nil
	case len(values) < p.min:
		return []failure{{kind: tooFew, rule: p, count: len(values)}}
	case len(values) > p.max:
		return []failure{{kind: tooMany, rule: p, count: len(values)}}
	}
	var out []failure
	for _, want := range p.values {
		n := 0
		for _, v := range values {
			if want.accepts(v) {
				n++
			}
		}
		if n < want.min {
			out = append(out, failure{kind: fewMatch, rule: p, want: want, count: n, value: values[0]})
		}
		if n > want.max {
			out = append(out, failure{kind: manyMatch, rule: p, want: want, count: n})
		}
	}
	open := len(p.classes)+len(p.entities)+len(p.primitives) == 0
	for _, v := range values {
		if !open && !slices.ContainsFunc(p.values, func(want *valueRule) bool { return want.accepts(v) }) && !c.inRange(v, p) {
			out = append(out, failure{kind: notInRange, rule: p, value: v})
			continue
		}
		if n, ok := v.(float64); ok {
			for _, bound := range slices.Sorted(maps.Keys(p.bounds)) {
				if !within(n, bound, p.bounds[bound]) {
					out = append(out, failure{kind: outOfBounds, rule: p, value: v, bound: bound})
				}
			}
		}
	}
	return out
}

func within(n float64, bound string, limit float64) bool {
	switch bound {
	case "sh:minInclusive":
		return n >= limit
	case "sh:maxInclusive":
		return n <= limit
	case "sh:minExclusive":
		return n > limit
	}
	return n < limit
}

func (c *checker) inRange(v any, p *propertyRule) bool {
	if id := refID(v); id != "" {
		e, held := c.byID[id]
		if !held {
			return false
		}
		return slices.ContainsFunc(p.classes, func(class *classRule) bool { return c.valid(e, class) }) ||
			slices.ContainsFunc(p.entities, func(want map[string]any) bool { return isEntity(e, want) })
	}
	return slices.ContainsFunc(p.primitives, func(typ string) bool { return isPrimitive(v, typ) })
}

// Whether an entity is one a profile gives: the same @id, with at least what the profile says of it.
func isEntity(e, want map[string]any) bool {
	if refID(e) != refID(want) {
		return false
	}
	for key, expected := range want {
		if key == "@id" {
			continue
		}
		for _, x := range asList(expected) {
			if !slices.ContainsFunc(asList(e[key]), func(v any) bool { return equivalent(v, x) }) {
				return false
			}
		}
	}
	return true
}

func equivalent(a, b any) bool {
	idA, idB := refID(a), refID(b)
	textA, _ := a.(string)
	textB, _ := b.(string)
	if idA != "" || idB != "" {
		return cmp.Or(idA, textA) == cmp.Or(idB, textB)
	}
	switch a.(type) {
	case string, float64, bool:
		return a == b
	}
	return false
}

// Several patterns must all match, and several literals are a choice.
func (w *valueRule) accepts(v any) bool {
	text, isText := v.(string)
	if id := refID(v); id != "" {
		text, isText = id, true
	}
	for _, re := range w.patterns {
		if !isText || !re.MatchString(text) {
			return false
		}
	}
	if len(w.literals) == 0 {
		return len(w.patterns) > 0
	}
	return slices.ContainsFunc(w.literals, func(want any) bool { return equivalent(v, want) })
}

var (
	wholeNumber = regexp.MustCompile(`^[+-]?[0-9]+$`)
	isoDate     = regexp.MustCompile(`^[0-9]{4}(-[0-9]{2}(-[0-9]{2})?)?(T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]+)?(Z|[+-][0-9]{2}:[0-9]{2})?)?$`)
)

func isPrimitive(v any, typ string) bool {
	text, isText := v.(string)
	n, isNumber := v.(float64)
	switch typ {
	case "Text":
		return isText
	case "URL":
		u, err := url.Parse(text)
		return isText && err == nil && u.Scheme != ""
	case "Integer":
		return isNumber && n == math.Trunc(n) || isText && wholeNumber.MatchString(strings.TrimSpace(text))
	case "Number":
		_, ok := numberOf(v)
		return ok
	case "Boolean":
		_, ok := v.(bool)
		return ok
	case "Date", "DateTime":
		return isoDate.MatchString(strings.TrimSpace(valueText(v)))
	}
	return false
}

// A profile's ID, name, description, version and the profiles it builds on, from its crate's root.
type profileHead struct {
	id, name, version string
	parents           []string
}

func headOf(g *graph) (profileHead, error) {
	root := g.root()
	if root == nil || !slices.Contains(typesOf(root), "Profile") {
		return profileHead{}, errors.New("is not a profile; a profile is a MASP profile crate, whose metadata descriptor is about an entity of @type Dataset and Profile")
	}
	h := profileHead{id: refID(root), name: firstText(root["name"]), version: firstText(root["version"])}
	u, err := url.Parse(h.id)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return h, fmt.Errorf("its root's @id %q is not an absolute URL such as https://example.org/profiles/plate-read/0.1.0/%s#profile; it is recorded as the crate's conformsTo", h.id, crateName)
	}
	_, version, err := nameAndVersion(h.id)
	if err != nil {
		return h, err
	}
	if h.version != "" && strings.TrimPrefix(h.version, "v") != strings.TrimPrefix(version, "v") {
		return h, fmt.Errorf("its version is %s, but its @id %s names %s", h.version, h.id, version)
	}
	for _, parent := range referencesOf(root["isProfileOf"]) {
		if !strings.HasPrefix(parent, roCrateSpecs) {
			h.parents = append(h.parents, parent)
		}
	}
	return h, nil
}
