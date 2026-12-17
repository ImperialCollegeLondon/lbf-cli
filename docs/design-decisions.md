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
- **A profile is a MASP profile crate.** RO-Crate has no standard for rules a
  program can check. [MASP](https://github.com/Language-Research-Technology/ro-crate-masp)
  is the nearest to one: its rules are entities of an RO-Crate, Crate-O and NovaCrate
  read them, and NovaCrate expects RO-Crate to adopt it. Bronze 0.4.0 to 0.9.0 were
  JSON Schema, over a view of the crate only lbf laid out, so no other tool could use
  one. MASP calls itself a prototype and may change (its
  [#47](https://github.com/Language-Research-Technology/ro-crate-masp/issues/47) would replace
  patterns in `value` with `sh:pattern`); a dataset keeps the profile it met, and a
  profile version never changes, so a change needs new versions and not old datasets.
  What it costs: a profile is two to four times as long, has no conditions over the crate, and
  a schema written for something else can no longer be one.
- **lbf checks MASP itself, and agrees with MASP's own validator.** That validator is
  JavaScript, needs Node and the network, and says only that the root is not valid,
  where lbf names the flag to fix. So `masp.go` follows its rules, and a test run with
  `LBF_MASP=1` compares their verdicts. lbf also checks that the root itself meets the
  root's class, which the validator infers from a count.
- **Beyond MASP, lbf adds only what other tools can pass over.** A number's range is
  SHACL's `sh:minInclusive` and its like, as MASP's counts are SHACL's.
- **What a file holds is a JSON Schema its class `conformsTo`.** MASP's requirements
  name a `conformsTo` on a table's schema as the way to check part of a crate. lbf
  writes `conformsTo` on a file only when it is about to check the file, so the crate
  never claims what nobody looked at, and a MASP tool without the file can still
  see the claim is there. The schema is a file beside the profile, not inside it, since
  MASP has no place for one. A table is read a row at a time, so its schema may only describe
  its rows and `minItems`.
- **A profile with a part nothing would check is refused, not warned about.** MASP's
  validator passes over a term it does not know, a rule the schema's `hasPart` does
  not list, and a `PropertyValue` without `sh:minCount`, so a slip let any dataset through. lbf names
  what each kind of rule may hold and refuses the rest. It also refuses a rule that would misjudge
  what every crate holds: a closed list of files with no room for the profiles the
  dataset keeps, or a root's class that a derived dataset's parent also fits.
  `profiles/contents.schema.json` does the same for a file's schema.
- **A bronze version lbf does not hold ends the profiles built on it.** lbf holds one
  bronze, and 0.10.0 shares no format with those before it. `profiles/bronze/0.8.0`,
  `0.9.0` and `0.10.0` stay in the repository because published crates name their URLs.
- **A property a profile declares is a term of the crate's root.** A profile
  declares a property with a rule on the root's class for a term lbf does not write
  there itself. lbf writes it on
  the dataset under that name, maps the name in the crate's `@context` to
  [docs/properties.md](properties.md)`#<name>`, and defines the term in the
  crate as an `rdf:Property` with the rule's `name` and `description`, as
  RO-Crate asks of an ad hoc term. So a property is as flat as what a
  publisher or a form gives. One namespace holds every property, so a name means the same
  whichever profile declares it. A name RO-Crate's context already defines is refused, since the
  crate could not give it another meaning.
- **A property's type and unit are its profile's.** `--property` gives text;
  the rule's range makes it a number or true/false in the crate. A
  property whose range is a class of schema.org's `QuantitativeValue` is a quantity: the
  class's `value` rule types it, and its `unitCode` (a unit's URL, such as QUDT's)
  and `unitText` are the one value the class allows. `lbf fetch --json` gives properties back as
  text, as a `--provenance` file takes them.
- **A dataset keeps the exact profiles it met, as files.** Each is
  `ro-crate-profiles/<name>/<version>/ro-crate-metadata.json` beside the published folder,
  with the schemas its files conform to, each a `File` with its `sha256`, linked from
  `conformsTo` through the Profiles Vocabulary (`hasResource`, a `ResourceDescriptor`
  in the schema or validation role, `hasArtifact`). The files are in the root's `hasPart`, which
  RO-Crate requires of every file and which earlier lbf versions can still fetch.
  A profile that changed under the same ID is therefore a different
  file, and resuming a publish with it is refused. `ro-crate-` matches
  `ro-crate-metadata.json`, and a published folder of that name is refused;
  `profiles` alone is a common folder name in cell painting.
- **A profile's ID names `/<name>/<version>`, and a version never
  changes.** The name and version say where the dataset keeps the profile. An ID is the
  URL of the profile crate's own file on `raw.githubusercontent.com`, with `#profile`, so it
  resolves without registering a namespace and an editor in a browser can load it:
  a `github.com` page does not allow other origins, and GitHub answers for a folder
  with a page or an error. `#profile` keeps the profile and the file that
  describes it two entities.
- **A profile crate is RO-Crate 1.2, though a dataset's is 1.3.** Its `isProfileOf` is
  still 1.3, the RO-Crate its datasets follow. Crate-O's library
  holds no 1.3 context, and fails to build a form from a profile that uses it.
- **What a publisher states is one record: a name, description, parent,
  instruments and properties.** The flags, the `--provenance` file and
  `lbf fetch --json` all use it. Flags give values (`--property`) and links
  (`--derived-from`, `--instrument`, since those point at other entities);
  lbf fills a missing name and description. Richer metadata travels as a crate
  of its own inside the published folder, which lbf publishes as a file and
  never merges.
- **lbf adds no property of its own.** Before bronze 0.10.0 it added the
  subscription's name and ID, which nobody asked for, and
  `source_path`, a path on the publisher's computer with their username in it.
  Reading an earlier crate back leaves the three out, so those names stay refused.
  A property's entity is `#property-<name>`, so no other name clashes with one of lbf's.
- **lbf states only what it knows.** The licence is an entity with a name
  and description, as RO-Crate asks; bronze requires both, since a licence is
  otherwise any named `CreativeWork`, as a crate's schemas and profiles are. It
  requires a version of each profile for the same reason. A file's `encodingFormat` comes from a fixed table of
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
