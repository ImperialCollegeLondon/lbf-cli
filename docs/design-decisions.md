# Design decisions

Why lbf describes datasets as it does. Change these deliberately,
and record a new decision here.

- **The crate is RO-Crate 1.3, in the RO-Crate specification's terms first and
  schema.org's next; lbf invents none.** Where schema.org has no word, the
  specification's own choice is used (`conformsTo` from Dublin Core, the
  Profiles vocabulary for profiles). A lab's own property is a term the
  crate's `@context` defines, as the specification asks of terms schema.org
  lacks; one no profile declares is an `additionalProperty` `PropertyValue`,
  schema.org's mechanism for properties nothing names.
- **A parent is `isBasedOn`, and how it was made is a `CreateAction` the root
  `mentions`, conforming to Process Run Crate 0.6.** The specification records
  provenance with schema.org actions, never PROV's `wasDerivedFrom`, which
  earlier lbf versions wrote and lbf still reads. lbf records only what it saw
  or was told: the uploader is the `creator`, and the run has no `endTime`,
  since lbf never sees the run.
- **A profile is JSON Schema over the crate itself, and over nothing else.**
  Bronze 0.4.0 checked a view only lbf used (`data` for the files beside
  `crate` for its metadata), so profile authors learned lbf's names rather
  than RO-Crate's. From 0.7.0 a profile checks the crate's root with what it
  refers to written inside it, so what a crate stores, what a profile checks
  and what RO-Crate tools read share one vocabulary. 0.7.0 still checked the
  properties given apart, against a second schema at `$defs/properties` that
  only lbf knew to apply. From 0.8.0 a profile is one schema over one document.
- **A profile author reads one file, and lbf lays the crate's root out
  itself.** A crate is a flat list of entities that refer to one another by
  `@id`, and JSON Schema cannot follow a reference, so the root is checked
  with each entity it refers to written in place of the reference. The rule is
  fixed and short: an `@id` is as the crate writes it; an entity the crate
  does not hold, or one already being written, stays a reference; `hasPart`,
  `conformsTo`, `isBasedOn`, `mentions`, `instrument`, `object` and
  `hasResource` are always lists; `additionalProperty` is keyed by name; and
  `hasPart` lists the published files, not the schemas the dataset keeps.
  0.7.0 and the first 0.8.0 drafts stated this as a JSON-LD frame,
  `frame.json`, beside `profile.json`, which json-gold applied. It was a
  second file in a second language that no profile author wrote, yet each had
  to learn it to read a profile. It also could not give the whole layout,
  since the files joined after framing, and json-gold's framing follows an
  earlier draft of JSON-LD 1.1 Framing, so another processor was not sure to
  give the same tree. It rewrote an `@id` under a prefix of the RO-Crate
  context too, so a profile saw `profrole:schema` where the crate says
  `http://www.w3.org/ns/dx/prof/role/schema`. The layout is still part of bronze's version.
- **What a file holds is checked through its `text`, with JSON Schema's own
  `contentSchema`.** `text` is schema.org's word for a work's content and is in
  the RO-Crate context, and `contentMediaType` with `contentSchema` is how JSON
  Schema describes a document held in a string, so a profile stays one file with
  no keyword of lbf's. This widens "over nothing else" above to the files
  themselves. JSON Schema says a bad document must not fail the schema around it,
  so lbf checks the crate first and then each file the profile's rules match,
  rather than switching on the library's content assertions, which merge the two
  and need the whole file in memory. A table is read a row at a time, so a
  `contentSchema` for one may only describe its rows and `minItems`. A layout file
  of globs and a schema file named after each table were tried and dropped: each
  was a format only lbf knew, and `contains` with `unevaluatedItems` says the same.
- **A profile with a part nothing would check is refused, not warned about.**
  JSON Schema passes over a keyword it does not know, and draft-07 passes over
  everything beside a `$ref`, so a misspelt or misplaced rule let any dataset
  through. `profiles/profile.schema.json` states what a profile may hold, as JSON
  Schema 2020-12 does for schemas, and lbf checks every profile against it as it
  loads. Only 2020-12 is accepted, since earlier drafts lack `unevaluatedItems`
  and `contentSchema` too.
- **A bronze version stays usable while the crate is laid out as it expects.**
  0.9.0 adds `text` and changes nothing 0.8.0 checks, so lbf holds both, and a
  profile built on 0.8.0 need not change. A version that lays the root out
  differently ends this for those before it.
- **A property a profile declares is a term of the crate's root.** A profile
  declares a property by listing it in its own `properties`, beside `hasPart` and
  `mentions`. Before bronze 0.9.0, naming it in `required` or a condition was
  enough, so lbf searched the whole schema for names and could miss its type; now
  one used without being declared is refused. lbf writes it on
  the dataset under that name, maps the name in the crate's `@context` to
  [docs/properties.md](properties.md)`#<name>`, and defines the term in the
  crate as an `rdf:Property` with the profile's `title` and `description`, as
  RO-Crate asks of an ad hoc term. So a property's schema is as flat as what a
  publisher or a form gives, and a profile can tie a property to the rest of
  the crate. One namespace holds every property, so a name means the same
  whichever profile declares it. A name RO-Crate's context already defines is refused, since the
  crate could not give it another meaning.
- **A property's type and unit are its profile's.** `--property` gives text;
  the profile's `type` makes it a number or true/false in the crate. A
  property whose schema has a `value` of its own is a quantity, schema.org's
  `QuantitativeValue`: the value is typed by `value`'s schema, and its
  `unitCode` (a unit's URL, such as QUDT's) and `unitText` are what the schema
  fixes them to with `const`. `lbf fetch --json` gives properties back as
  text, as a `--provenance` file takes them.
- **A dataset keeps the exact schemas it met, as files.** Each is
  `ro-crate-profiles/<name>/<version>/profile.json` beside the published folder,
  a `File` with its `sha256`, linked from `conformsTo` through the Profiles
  Vocabulary (`hasResource`, a `ResourceDescriptor` in the schema role,
  `hasArtifact`), as an RO-Crate profile crate describes its own. The files are
  in the root's `hasPart`, which RO-Crate requires of every file and which
  earlier lbf versions can still fetch; profiles see only the published files
  there. A schema that changed under the same `$id` is therefore a different
  file, and resuming a publish with it is refused. `ro-crate-` matches
  `ro-crate-metadata.json`, and a published folder of that name is refused;
  `profiles` alone is a common folder name in cell painting.
- **A profile's `$id` ends in `/<name>/<version>`, and a version never
  changes.** The name and version say where the dataset keeps the schema. IDs
  are GitHub URLs of the folder holding the profile, as bronze's is, so they
  resolve without registering a namespace.
- **What a publisher states is one record: a name, description, parent,
  instruments and properties.** The flags, the `--provenance` file and
  `lbf fetch --json` all use it. Flags give values (`--property`) and links
  (`--derived-from`, `--instrument`, since those point at other entities);
  lbf fills a missing name and description. Richer metadata travels as a crate
  of its own inside the published folder, which lbf publishes as a file and
  never merges.
- **lbf states only what it knows.** The licence is an entity with a name,
  as RO-Crate asks. A file's `encodingFormat` comes from a fixed table of
  extensions, not the operating system's, so a crate is the same wherever it is
  written; a file whose type is not in the table has none. Without a known
  uploader the crate has no `creator`, rather than an invented one, so bronze
  refuses it. `lbf fetch --json` leaves out a name or description lbf filled
  in, so carrying it forward never passes off lbf's words as the publisher's.
- **On Windows, lbf is built on the computer that runs it.** Imperial's managed
  Windows computers blocked the unsigned `lbf.exe` a release carries. From
  v0.2.0 to v0.4.0 Windows ran `lbf.ps1`, a PowerShell port held to the Go lbf by
  conformance tests, so every change was written twice. Now `install.ps1`
  fetches Go and builds the release's source, and `lbf upgrade` builds the next
  with the same Go, so there is one lbf. It needs no admin rights and changes no
  execution policy. Releases still carry a short `lbf.ps1`, which moves an
  install of the script to `lbf.exe`.
