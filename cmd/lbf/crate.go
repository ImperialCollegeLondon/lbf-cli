package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const processRunCrate = "https://w3id.org/ro/wfrun/process/0.6"

const (
	roCrateContext   = "https://w3id.org/ro/crate/1.3/context"
	roCrate12Context = "https://w3id.org/ro/crate/1.2/context"
)

const licenseURL = "https://rightsstatements.org/vocab/InC/1.0/"

// A fixed table, not the OS's, so a crate is the same wherever it is written.
var mediaTypes = map[string]string{
	".csv": "text/csv", ".tsv": "text/tab-separated-values", ".txt": "text/plain", ".md": "text/markdown",
	".json": "application/json", ".xml": "application/xml", ".pdf": "application/pdf",
	".tif": "image/tiff", ".tiff": "image/tiff", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".zip": "application/zip", ".gz": "application/gzip", ".parquet": "application/vnd.apache.parquet",
	".h5": "application/x-hdf5", ".hdf5": "application/x-hdf5", ".fcs": "application/vnd.isac.fcs",
}

type entity map[string]any

func ref(id string) entity { return entity{"@id": id} }

// RO-Crate 1.3 writes one value on its own, not as a list of one.
func refs(ids []entity) any {
	if len(ids) == 1 {
		return ids[0]
	}
	return ids
}

const (
	roCrateSpec = "https://w3id.org/ro/crate/1.3"
	roleSchema  = "http://www.w3.org/ns/dx/prof/role/schema"
)

// What lbf names a dataset and says of it when the publisher does not.
func defaultName(source string) string { return filepath.Base(source) }

func defaultDescription(source string, files int, derivedFrom string) string {
	noun := "files"
	if files == 1 {
		noun = "file"
	}
	d := fmt.Sprintf("Dataset of %d %s from %s", files, noun, filepath.Base(source))
	if derivedFrom != "" {
		d += ", derived from " + derivedFrom
	}
	return d
}

// Checked here rather than in preparePublication because the uploader is only known once signed in.
func (p publication) validate(t target) (time.Time, error) {
	published := time.Now()
	crate, err := p.buildCrate(t, published)
	if err != nil {
		return time.Time{}, err
	}
	view, err := embeddedRoot(crate)
	if err != nil {
		return time.Time{}, err
	}
	if err := p.Profile.validate(view); err != nil {
		return time.Time{}, err
	}
	logf("[profile] meets %s\n", strings.Join(p.Profile.ids(), ", "))
	return published, nil
}

// The files published from the folder, as opposed to the schemas the dataset carries beside them.
func (p publication) dataFiles() int {
	n := 0
	for _, f := range p.Files {
		if !isProfileFile(f.Rel) {
			n++
		}
	}
	return n
}

func (p publication) crate(t target) ([]byte, error) {
	published, err := p.validate(t)
	if err != nil {
		return nil, err
	}
	return p.buildCrate(t, published)
}

// RO-Crate 1.3, flattened; encoding/json sorts keys.
func (p publication) buildCrate(t target, published time.Time) ([]byte, error) {
	props, terms, described := p.properties(t)
	parts := make([]entity, len(p.Files))
	for i, f := range p.Files {
		parts[i] = ref(fileID(f.Rel))
	}
	root := entity{
		"@id":                "./",
		"@type":              "Dataset",
		"identifier":         p.ID,
		"name":               cmp.Or(p.Provenance.Name, defaultName(p.Source)),
		"description":        cmp.Or(p.Provenance.Description, defaultDescription(p.Source, p.dataFiles(), p.Provenance.DerivedFrom)),
		"datePublished":      timestamp(published),
		"license":            ref(licenseURL),
		"distribution":       ref("#blob-location"),
		"additionalProperty": refs(refsTo(props)),
		"hasPart":            refs(parts),
	}
	graph := []entity{
		root,
		{"@id": crateName, "@type": "CreativeWork", "about": ref("./"), "conformsTo": ref(roCrateSpec)},
		{"@id": "#blob-location", "@type": "DataDownload", "name": "Where " + p.ID + " is stored", "contentUrl": t.containerURL() + "/" + p.ID},
		{"@id": licenseURL, "@type": "CreativeWork", "name": "In Copyright",
			"description": "This item is protected by copyright and/or related rights; uses beyond those the law permits need the rights-holders' permission."},
	}
	// Without a known uploader there is no creator, which bronze refuses.
	uploader := strings.TrimSpace(t.User)
	if uploader != "" {
		root["creator"] = ref("#uploader")
		graph = append(graph, entity{"@id": "#uploader", "@type": "Person", "name": uploader})
	}
	maps.Copy(root, terms)
	graph = append(append(graph, props...), described...)
	if p.Provenance.DerivedFrom != "" {
		root["isBasedOn"] = ref(parentID(p.Provenance.DerivedFrom))
		root["mentions"] = ref("#run")
		graph = append(graph, p.run(uploader != "")...)
	}
	if conformsTo := p.conformsTo(); len(conformsTo) > 0 {
		profiles := make([]entity, len(conformsTo))
		for i, uri := range conformsTo {
			profiles[i] = ref(uri)
			graph = append(graph, p.Profile.crateEntities(uri)...)
		}
		root["conformsTo"] = refs(profiles)
		if len(p.Profile.rules) > 0 {
			graph = append(graph, entity{"@id": roleSchema, "@type": "DefinedTerm", "name": "Schema", "description": "A schema the profile's data must meet"})
			var dialects []string
			for _, r := range p.Profile.rules {
				if d := jsonSchemaDialect(r.raw); r.raw != nil && !slices.Contains(dialects, d) {
					dialects = append(dialects, d)
					graph = append(graph, entity{"@id": d, "@type": "CreativeWork", "name": cmp.Or(dialectNames[d], d)})
				}
			}
		}
	}
	for _, f := range p.Files {
		graph = append(graph, fileEntity(f))
	}
	context := any(roCrateContext)
	if len(terms) > 0 {
		local := map[string]string{}
		for name := range terms {
			local[name] = propertyTerms + name
		}
		context = []any{roCrateContext, local}
	}
	return json.MarshalIndent(map[string]any{
		"@context": context,
		"@graph":   graph,
	}, "", "    ")
}

// lbf's own properties and those no profile declares, as PropertyValues; one a profile declares is a term of the root, with the entities that define the term and hold a quantity.
func (p publication) properties(t target) (props []entity, terms map[string]any, described []entity) {
	pv := func(name string, value any) entity {
		return entity{"@id": "#" + fileID(name), "@type": "PropertyValue", "name": name, "value": value}
	}
	props = []entity{
		pv("subscription_name", orUnknown(t.SubscriptionName)),
		pv("subscription_id", orUnknown(t.SubscriptionID)),
		pv("source_path", filepath.ToSlash(p.Source)),
	}
	terms = map[string]any{}
	kinds := p.Profile.propertyKinds()
	for _, name := range slices.Sorted(maps.Keys(p.Provenance.Properties)) {
		kind, declared := kinds[name]
		value := kind.value(p.Provenance.Properties[name])
		if !declared {
			props = append(props, pv(name, value))
			continue
		}
		terms[name] = value
		if kind.quantity {
			quantity := entity{"@id": "#" + fileID(name), "@type": "QuantitativeValue", "value": value}
			if kind.unitCode != "" {
				quantity["unitCode"] = kind.unitCode
			}
			if kind.unitText != "" {
				quantity["unitText"] = kind.unitText
			}
			terms[name] = ref("#" + fileID(name))
			described = append(described, quantity)
		}
		term := entity{"@id": propertyTerms + name, "@type": "rdf:Property", "name": cmp.Or(kind.title, name)}
		if kind.description != "" {
			term["description"] = kind.description
		}
		described = append(described, term)
	}
	return props, terms, described
}

func parentID(id string) string { return "#source-" + id }

// The parent, the instruments and the run that made the dataset from one with them, as its publisher stated.
func (p publication) run(byUploader bool) []entity {
	prov := p.Provenance
	parent := parentID(prov.DerivedFrom)
	graph := []entity{{"@id": parent, "@type": "Dataset", "identifier": prov.DerivedFrom, "name": prov.DerivedFrom}}
	var tools []entity
	seen := map[string]bool{}
	for _, in := range prov.Instruments {
		tools = append(tools, ref(in.URL))
		if !seen[in.URL] {
			seen[in.URL] = true
			graph = append(graph, entity{"@id": in.URL, "@type": "SoftwareApplication", "name": in.Name, "version": in.Version, "url": in.URL})
		}
	}
	first := prov.Instruments[0]
	run := entity{
		"@id":         "#run",
		"@type":       "CreateAction",
		"name":        fmt.Sprintf("Dataset %s produced by %s", p.ID, first.Name),
		"description": fmt.Sprintf("%s %s made dataset %s from %s, as its publisher stated to lbf", first.Name, first.Version, p.ID, prov.DerivedFrom),
		"instrument":  refs(tools),
		"object":      ref(parent),
		"result":      ref("./"),
	}
	if byUploader {
		run["agent"] = ref("#uploader")
	}
	return append(graph, run)
}

func fileEntity(f localFile) entity {
	file := entity{"@id": fileID(f.Rel), "@type": "File", "name": path.Base(f.Rel), "contentSize": fmt.Sprint(f.Size)}
	if format := mediaTypes[strings.ToLower(path.Ext(f.Rel))]; format != "" {
		file["encodingFormat"] = format
	}
	if isProfileFile(f.Rel) {
		file["encodingFormat"] = "application/schema+json"
		file["conformsTo"] = ref(jsonSchemaDialect(f.Content))
		file["description"] = "A profile's schema, exactly as this dataset was checked against it"
	}
	if f.SHA256 != "" {
		file["sha256"] = f.SHA256
	}
	return file
}

// References to each entity, by its @id.
func refsTo(entities []entity) []entity {
	out := make([]entity, len(entities))
	for i, e := range entities {
		out[i] = ref(e["@id"].(string))
	}
	return out
}

// The profiles a crate declares: Process Run Crate when lbf records how it was made, then bronze up to the chosen one.
func (p publication) conformsTo() []string {
	if p.Profile == nil {
		return nil
	}
	ids := p.Profile.ids()
	if p.Provenance.DerivedFrom != "" {
		ids = append([]string{processRunCrate}, ids...)
	}
	return ids
}

// A profile's entity: what it builds on, and the schema file the dataset was checked against, as the Profiles Vocabulary describes it.
func (p *profile) crateEntities(uri string) []entity {
	e := entity{"@id": uri, "@type": []string{"CreativeWork", "Profile"}, "name": uri}
	if uri == processRunCrate {
		e["name"], e["version"] = "Process Run Crate", "0.6"
		return []entity{e}
	}
	r := p.rules[slices.IndexFunc(p.rules, func(r rule) bool { return r.id == uri })]
	e["name"] = cmp.Or(r.title, uri)
	if r.version != "" {
		e["version"] = strings.TrimPrefix(r.version, "v")
	}
	if r.parent != "" {
		e["isProfileOf"] = ref(r.parent)
	}
	if r.raw == nil {
		return []entity{e}
	}
	descriptor := "#profile-" + fileID(r.name+"-"+r.version)
	e["hasResource"] = ref(descriptor)
	return []entity{e, {"@id": descriptor, "@type": []string{"CreativeWork", "ResourceDescriptor"}, "name": "The schema of " + cmp.Or(r.title, uri),
		"hasRole": ref(roleSchema), "hasArtifact": ref(fileID(r.file()))}}
}

// The schema files a dataset carries, one for each profile it was checked against.
func (p *profile) files() []localFile {
	var files []localFile
	for _, r := range p.rules {
		sum := sha256.Sum256(r.raw)
		files = append(files, localFile{Rel: r.file(), Size: int64(len(r.raw)), Content: r.raw, SHA256: hex.EncodeToString(sum[:])})
	}
	return files
}

var dialectNames = map[string]string{
	"https://json-schema.org/draft/2020-12/schema": "JSON Schema 2020-12",
	"https://json-schema.org/draft/2019-09/schema": "JSON Schema 2019-09",
	"http://json-schema.org/draft-07/schema#":      "JSON Schema draft-07",
}

func jsonSchemaDialect(raw []byte) string {
	var head struct {
		Schema string `json:"$schema"`
	}
	_ = json.Unmarshal(raw, &head)
	return cmp.Or(head.Schema, "https://json-schema.org/draft/2020-12/schema")
}

type crateFile struct {
	Rel    string
	Size   int64
	SHA256 string
}

// A crate as stored. The crate, written last, is the record of what landed; fetch trusts it over the listing.
type storedCrate struct {
	raw     []byte
	Files   []crateFile
	context any
	stated  []map[string]any
}

func readCrate(raw []byte) (storedCrate, error) {
	var doc struct {
		Context any              `json:"@context"`
		Graph   []map[string]any `json:"@graph"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return storedCrate{}, fmt.Errorf("its %s is not valid JSON: %w", crateName, err)
	}
	entities := map[string]map[string]any{}
	for _, e := range doc.Graph {
		if id, ok := e["@id"].(string); ok {
			entities[id] = e
		}
	}
	c := storedCrate{raw: raw}
	files := map[string]bool{}
	for _, part := range asList(entities["./"]["hasPart"]) {
		id := refID(part)
		files[id] = entities[id]["@type"] == "File"
		rel, err := url.PathUnescape(id)
		if err != nil || rel == "" {
			return storedCrate{}, fmt.Errorf("its %s lists an unreadable file %q", crateName, id)
		}
		size, err := strconv.ParseInt(fmt.Sprint(entities[id]["contentSize"]), 10, 64)
		if err != nil {
			return storedCrate{}, fmt.Errorf("its %s gives no size for %s", crateName, rel)
		}
		sum, _ := entities[id]["sha256"].(string)
		c.Files = append(c.Files, crateFile{Rel: rel, Size: size, SHA256: sum})
	}
	if len(c.Files) == 0 {
		return storedCrate{}, fmt.Errorf("its %s lists no files", crateName)
	}
	c.context = doc.Context
	for _, e := range doc.Graph {
		if !files[refID(e)] {
			c.stated = append(c.stated, e)
		}
	}
	return c, nil
}

// The files published from the folder, leaving out the schemas the dataset carries.
func (c storedCrate) dataFiles() int {
	n := 0
	for _, f := range c.Files {
		if !isProfileFile(f.Rel) {
			n++
		}
	}
	return n
}

func (c storedCrate) byPath() map[string]crateFile {
	files := make(map[string]crateFile, len(c.Files))
	for _, f := range c.Files {
		files[f.Rel] = f
	}
	return files
}

// Why what is stored is not what the crate records; sums also compares sha256s, which files stored before lbf recorded them lack.
func (c storedCrate) differences(stored map[string]crateFile, sums bool) []string {
	var problems []string
	listed := map[string]bool{crateName: true}
	for _, f := range c.Files {
		listed[f.Rel] = true
		s, ok := stored[f.Rel]
		switch {
		case !ok:
			problems = append(problems, f.Rel+": listed in the crate but not stored")
		case s.Size != f.Size:
			problems = append(problems, fmt.Sprintf("%s: stored as %d bytes, but the crate records %d", f.Rel, s.Size, f.Size))
		case sums && s.SHA256 != f.SHA256:
			problems = append(problems, fmt.Sprintf("%s: stored with sha256 %q, but the crate records %q", f.Rel, s.SHA256, f.SHA256))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(stored)) {
		if !listed[name] {
			problems = append(problems, name+": stored but not listed in the crate")
		}
	}
	return problems
}

// How what the crate states differs from what this publication would; a name or description lbf filled in follows the folder, so it only has to match when given.
func (c storedCrate) differsFrom(p publication) ([]string, error) {
	stated, conformsTo, err := c.statement()
	if err != nil {
		return nil, err
	}
	given := p.Provenance
	given.Properties = propertyValues{}
	for name, v := range p.Profile.typed(p.Provenance.Properties) {
		given.Properties[name] = valueText(v)
	}
	if p.Provenance.Name == "" {
		stated.Name = ""
	}
	if p.Provenance.Description == "" {
		stated.Description = ""
	}
	var problems []string
	if !stated.sameAs(given) {
		problems = append(problems, "its name, description, parent, instruments or properties differ from these")
	}
	if !slices.Equal(slices.Sorted(slices.Values(conformsTo)), slices.Sorted(slices.Values(p.conformsTo()))) {
		problems = append(problems, "it was checked against other profiles")
	}
	return problems, nil
}

// One value may be written on its own, as a list of one or as a value object.
func statedValue(node any, key string) any {
	m, _ := node.(map[string]any)
	v := m[key]
	if l, ok := v.([]any); ok && len(l) == 1 {
		v = l[0]
	}
	if o, ok := v.(map[string]any); ok && len(o) == 1 {
		if inner, ok := o["@value"]; ok {
			v = inner
		}
	}
	return v
}

func statedString(node any, key string) string {
	s, _ := statedValue(node, key).(string)
	return s
}

// The values of a property, each once, with a reference replaced by the entity it names.
func referred(node map[string]any, key string, entities map[string]map[string]any) []any {
	var out []any
	seen := map[string]bool{}
	for _, v := range asList(node[key]) {
		mark := "=" + fmt.Sprint(v)
		if _, ok := v.(map[string]any); ok {
			id := refID(v)
			if id == "" {
				out = append(out, v)
				continue
			}
			mark = "@" + id
			if e, ok := entities[id]; ok {
				v = e
			}
		}
		if v != nil && seen[mark] {
			continue
		}
		seen[mark] = true
		out = append(out, v)
	}
	return out
}

// What the crate states about its dataset, leaving out lbf's own properties, and the profiles it declares; earlier versions record the parent as wasDerivedFrom and do not mention the run.
func (c storedCrate) statement() (provenance, []string, error) {
	p := provenance{Properties: propertyValues{}}
	known := false
	for _, context := range asList(c.context) {
		if u, ok := context.(string); ok {
			if u != roCrateContext && u != roCrate12Context {
				return provenance{}, nil, fmt.Errorf("the crate uses the context %s, but lbf reads only the RO-Crate 1.2 and 1.3 contexts of the crates it writes; this crate was not written by lbf", u)
			}
			known = true
		}
	}
	if !known {
		return p, nil, nil
	}
	entities := map[string]map[string]any{}
	for _, e := range c.stated {
		if id, ok := e["@id"].(string); ok {
			entities[id] = e
		}
	}
	root := entities["./"]

	p.Name, p.Description = statedString(root, "name"), statedString(root, "description")
	byName := map[string]map[string]any{}
	for _, v := range referred(root, "additionalProperty", entities) {
		pv, ok := v.(map[string]any)
		if !ok {
			continue
		}
		name := statedString(pv, "name")
		if _, named := pv["name"]; !named {
			name = "@none"
		}
		// A name given twice names neither value.
		if _, twice := byName[name]; twice {
			pv = nil
		}
		byName[name] = pv
	}
	for name, pv := range byName {
		if !slices.Contains(lbfProperties, name) {
			p.Properties[name] = valueText(statedValue(pv, "value"))
		}
	}
	// A property a profile declares is the root's value under the name the crate's own @context maps to its term; a quantity's value is inside it.
	for _, context := range asList(c.context) {
		local, _ := context.(map[string]any)
		for key, term := range local {
			iri, _ := term.(string)
			name, declared := strings.CutPrefix(iri, propertyTerms)
			if _, given := root[key]; !declared || !given {
				continue
			}
			node := map[string]any{"value": root[key]}
			for _, v := range referred(root, key, entities) {
				if quantity, ok := v.(map[string]any); ok {
					node = quantity
				}
			}
			p.Properties[name] = valueText(statedValue(node, "value"))
		}
	}
	for _, parent := range slices.Concat(referred(root, "isBasedOn", entities), referred(root, "wasDerivedFrom", entities)) {
		p.DerivedFrom = statedString(parent, "identifier")
	}
	for _, run := range c.stated {
		if !slices.ContainsFunc(asList(run["result"]), func(r any) bool { return refID(r) == "./" }) {
			continue
		}
		for _, in := range referred(run, "instrument", entities) {
			p.Instruments = append(p.Instruments, instrument{statedString(in, "name"), statedString(in, "version"), statedString(in, "url")})
		}
	}
	// What lbf wrote when the publisher gave nothing, this version or an earlier one, is not what they stated.
	id, source := statedString(root, "identifier"), statedString(byName["source_path"], "value")
	if p.Name == id || p.Name == defaultName(source) {
		p.Name = ""
	}
	if slices.Contains([]string{"Dataset " + id, "Bronze-layer dataset " + id, defaultDescription(source, c.dataFiles(), p.DerivedFrom)}, p.Description) {
		p.Description = ""
	}
	var conformsTo []string
	for _, prof := range referred(root, "conformsTo", entities) {
		conformsTo = append(conformsTo, refID(prof))
	}
	return p, conformsTo, nil
}

// Always lists in what profiles check, however many values the crate gives.
var rootLists = []string{"hasPart", "conformsTo", "isBasedOn", "mentions", "instrument", "object", "hasResource"}

// What profiles check: the crate's root with what it refers to written inside it, the published files, not the schemas, as hasPart, and additionalProperty keyed by name.
func embeddedRoot(crate []byte) (map[string]any, error) {
	var doc struct {
		Graph []map[string]any `json:"@graph"`
	}
	if err := json.Unmarshal(crate, &doc); err != nil {
		return nil, err
	}
	entities := map[string]map[string]any{}
	for _, e := range doc.Graph {
		entities[refID(e)] = e
	}
	root := entities["./"]
	var parts []any
	for _, part := range asList(root["hasPart"]) {
		if id := refID(part); !isProfileFile(id) {
			parts = append(parts, entities[id])
		}
	}
	// A published file stays a reference wherever else the crate refers to it.
	for _, part := range parts {
		delete(entities, refID(part))
	}
	view := embedded(root, entities, []string{"./"})
	view["hasPart"] = parts
	return view, nil
}

func isProfileFile(rel string) bool { return strings.HasPrefix(rel, profilesDir+"/") }

// An entity already being written, or one the crate does not hold, stays a reference.
func embedded(node map[string]any, entities map[string]map[string]any, within []string) map[string]any {
	out := map[string]any{}
	for key, v := range node {
		if v == nil {
			continue
		}
		if key == "@id" || key == "@type" {
			out[key] = v
			continue
		}
		values := []any{}
		seen := map[string]bool{}
		for _, x := range asList(v) {
			id := refID(x)
			target, held := entities[id]
			switch {
			case id == "":
				values = append(values, x)
			case seen[id]:
			case !held || slices.Contains(within, id):
				values = append(values, map[string]any{"@id": id})
			default:
				values = append(values, embedded(target, entities, append(within, id)))
			}
			seen[id] = true
		}
		switch {
		case key == "additionalProperty":
			byName := map[string]any{}
			for _, x := range values {
				if pv, ok := x.(map[string]any); ok {
					if name, ok := pv["name"].(string); ok {
						pv = maps.Clone(pv)
						delete(pv, "name")
						byName[name] = pv
					}
				}
			}
			out[key] = byName
		case slices.Contains(rootLists, key) || len(values) != 1:
			out[key] = values
		default:
			out[key] = values[0]
		}
	}
	return out
}

// Percent-encodes like Python's urllib.parse.quote, as ro-crate-py does.
func fileID(rel string) string {
	var b strings.Builder
	for _, c := range []byte(rel) {
		if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.IndexByte("_.-~/", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func timestamp(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}
