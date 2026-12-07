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
  `http://www.w3.org/ns/dx/prof/role/schema`. lbf.ps1 always laid the root
  out in plain code, so both now do, and the conformance tests hold them to
  the same result. The layout is still part of bronze's version.
- **A property a profile declares is a term of the crate's root.** A profile
  declares a property by naming it at the crate's root, in `properties`,
  `required` or a condition, beside `hasPart` and `mentions`. lbf writes it on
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
- **On Windows, lbf is `lbf.ps1`, a PowerShell port that must behave
  byte for byte as the Go lbf does.** Managed Windows machines at Imperial
  blocked the unsigned `lbf.exe`, so the same commands, flags, messages, exit
  codes, crates and blobs come from a script. The Go code stays the specification, and `conformance_*_test.go`
  runs both on the same input on Windows PowerShell 5.1, PowerShell 7 and Linux.
  The installer sets only the execution policy of the user's own account, and
  stops where Group Policy forbids unsigned scripts rather than work round it.
  `lbf.cmd` is there for Command Prompt; PowerShell picks `lbf.ps1` over it in
  the same folder, so output can be captured. `lbf upgrade` replaces the
  script, and `lbf browse` serves on a socket listener, which, unlike
  Windows' HTTP listener, needs no URL reservation for a user without admin
  rights.
