# Publishing and fetching

Sign-in order: a login saved by `lbf login`, an existing `az login`, then the
browser. Always against Imperial's tenant (`--tenant` overrides). Remembered
logins need the OS credential store, so the static Linux build uses `az` or
`--sas-env` instead. Before uploading, lbf checks it can write to the target and
stops with nothing uploaded if not.

Every publish is validated before anything is uploaded. Every dataset must meet
the bronze profile (`profiles/bronze/0.10.1/ro-crate-metadata.json`, compiled into the binary),
plus each one given with `--profile`. Derived datasets record what they came from:

```
lbf publish results/ --container silver \
    --derived-from 20261001-fancy-dassie-eadb \
    --instrument name=my-pipeline,version=0.1.0,url=https://... \
    --property sample_id=SAM-0001 \
    --profile profiles/minimal-silver/0.1.0
```

`--property NAME=VALUE` repeats for several properties, and `--properties metadata.json`
gives them as a JSON object, e.g. `{"sample_id": "SAM-0001", "wavelength_nm": 450}`, whose
values are text, numbers or true/false, as a form writes them.
`--name` and `--description` say what the dataset is; without them lbf uses the
folder's name and writes a description. `--derived-from` and `--instrument`
come together, and `--instrument` repeats for several. The same can instead be
given as one file with `--provenance provenance.json`, which `--property`,
`--name` and `--description` add to; anything given twice is refused:

```json
{"name": "Plate 1 features",
 "derived_from": "20261001-fancy-dassie-eadb",
 "instruments": [{"name": "my-pipeline", "version": "0.1.0", "url": "https://..."}],
 "properties": {"sample_id": "SAM-0001"}}
```

Every field is optional, but `derived_from` and `instruments` come together.
`derived_from` must be an ID lbf minted, and instruments that share a `url`
must be the same instrument. Field names are exact: unknown or differently
cased fields are rejected, as is anything after the closing brace.

The crate is RO-Crate 1.3, in schema.org terms or those RO-Crate adopts:
a property a profile declares is a term of the dataset, any other a
`PropertyValue`, the parent is `isBasedOn`, and a derived
dataset also has a `CreateAction` run, which the root `mentions`, conforming to
Process Run Crate 0.6.

## Profiles

A profile is a folder holding a [MASP](https://github.com/Language-Research-Technology/ro-crate-masp)
profile crate, `ro-crate-metadata.json`: an RO-Crate whose entities are the rules
other crates must meet. Copy one of the [examples](../examples) to start. Its root is
a `Dataset` and `Profile` whose `@id` names the profile and its version, e.g.
`https://raw.githubusercontent.com/<org>/<repo>/main/profiles/plate-read/0.1.0/ro-crate-metadata.json#profile`.
It builds on bronze, or on another profile, with `isProfileOf`; sibling profiles
(`profiles/<name>/` or, versioned, `profiles/<name>/<version>/`) and bronze resolve
locally. `--profile` repeats for a dataset that meets several.

The root's `hasResource` is a `ResourceDescriptor` with the schema role, whose
`hasPart` lists the rules. There are four kinds:

| Rule | What it says |
| --- | --- |
| `rdfs:Class` | a kind of entity, by the types in `prov:specializationOf`, and how many the crate holds (`sh:minCount`, `sh:maxCount`) |
| `rdf:Property` | a term (`rdfs:label`) of the classes in `domainIncludes`: how many values it has, and what each is (`rangeIncludes`) |
| `PropertyValue` | a value to equal, several to choose from, or a pattern as `"/^P-[0-9]{4}$/"`; `sh:minCount` 1 makes it required |
| `ItemList` | entities to choose from, by `@id` |

`rangeIncludes` names classes, `PropertyValue`s, lists, or `Text`, `Integer`, `Number`,
`Boolean`, `URL`, `Date` or `DateTime`, each best written in full, as
`http://schema.org/Text`. Every profile has the same first rules, which
say that the entity `ro-crate-metadata.json` is `about` is the root's class; without
them MASP tools cannot find the dataset. A class or property's `name` and
`description` are what lbf says when a dataset falls short, in terms of the flag
that fixes it:

```
dataset does not meet profile Plate read (https://example.org/profiles/plate-read/0.1.0):
  --property wavelength_nm: is 9000, but must be at most 1000
      Wavelength; In nanometres, e.g. 450
  missing --property plate_id=...
      Plate barcode; On the side of the plate, e.g. P-0001
```

The root also links the profile as written for people, with a `ResourceDescriptor` in
the specification role, as MASP asks.

### What bronze asks for

Every dataset meets bronze, and lbf writes nearly all of it, so a publisher only has to
be signed in and give a folder with a file in it. A dataset has:

- one ID (`identifier`), name, description and date published;
- one licence, with a name and description;
- one creator, the person who signed in, with a name;
- at least one file, each with its size;
- the profiles it was checked against (`conformsTo`), bronze among them, each with a name
  and version;
- any property no profile declares, with a name and a value that is text, a number or true/false.

### Properties

A rule on the root's class for a term lbf does not write there itself declares a
property. lbf writes it on the dataset under that name, as a term the crate defines
([properties.md](properties.md)):

```json
{"@id": "#Root-plate_id", "@type": "rdf:Property", "rdfs:label": "plate_id", "name": "Plate barcode",
 "description": "On the side of the plate, e.g. P-0001", "domainIncludes": {"@id": "#Root"},
 "rangeIncludes": {"@id": "#plate-id-form"}, "sh:minCount": 1, "sh:maxCount": 1},
{"@id": "#plate-id-form", "@type": "PropertyValue", "name": "A plate barcode", "value": "/^P-[0-9]{4}$/", "sh:minCount": 1}
```

- Its range is how lbf stores it, so with `Boolean`, `--property lidded=true` is `true` in the crate.
- A range that is a class of `QuantitativeValue` makes it a quantity: the class's
  `value` rule types and checks the number, and its `unitCode` (the unit's URL, e.g. QUDT's
  `http://qudt.org/vocab/unit/NanoM`) and `unitText` (`nm`) rules fix the unit.
- `sh:minInclusive`, `sh:maxInclusive`, `sh:minExclusive` and `sh:maxExclusive` limit a
  number. They are SHACL's, not MASP's, so lbf checks them and other MASP tools do not.
- Its name is letters, digits, `_`, `-` and `.`, and not a word RO-Crate's
  context defines, such as `version` or `duration`.

A property no profile declares is a `PropertyValue` under `additionalProperty`.

### Which files, and what they hold

A kind of file is a class of `http://schema.org/MediaObject` with a rule for its
`@id`: its path from the published folder's name down, with a space written `%20`.
`sh:minCount` 1 on the class asks for one. Listing classes as `hasPart`'s range
refuses any file that is none of them; that list needs a class for
`/^ro-crate-profiles\//`, since the dataset keeps its profiles there, and lbf refuses
a profile that forgets it.

What a file holds is a JSON Schema 2020-12 in the profile's folder, which the class
says its files `conformsTo`:

```json
{"@id": "#Readings", "@type": "rdfs:Class", "name": "The reader's export", "prov:specializationOf": {"@id": "http://schema.org/MediaObject"}, "sh:minCount": 1},
{"@id": "#Readings-conformsTo", "@type": "rdf:Property", "rdfs:label": "conformsTo", "domainIncludes": {"@id": "#Readings"},
 "rangeIncludes": {"@id": "#readings-schema"}, "sh:minCount": 1},
{"@id": "#readings-schema", "@type": "PropertyValue", "name": "The rows of readings.csv", "sh:minCount": 1,
 "value": {"@id": "https://raw.githubusercontent.com/<org>/<repo>/main/profiles/plate-read/0.1.0/readings.schema.json"}}
```

lbf reads each such file before it publishes and records the `conformsTo` in the
crate, so MASP tools check the claim and lbf checks the file. The class needs an
`encodingFormat` rule, without an `sh:maxCount`, of `text/csv` or `text/tab-separated-values`, read a row at a
time with each row an object keyed by the header, or `application/json`, read whole.
A table's schema is an `array` whose `items` describe a row, with at most `minItems`
beside it. A cell becomes the `type` its column asks for, and an empty cell is left
out, so `required` means a column that is there and filled in.

### Checking a profile

lbf refuses a profile with a part nothing would check: a term no MASP rule has, a
rule nothing leads to, a `PropertyValue` nothing requires, a file term lbf does not
record, or a keyword in a file's schema that is not JSON Schema's
([`profiles/contents.schema.json`](../profiles/contents.schema.json)).
`lbf profiles check <dir>` also finds what no publisher could give well: properties
without a type, name or description, and a unit without its URL. Run it before anyone
publishes against a profile. MASP's own validator gives the same answer about a
crate, number ranges and file contents aside:

```
npx -y -p @crate-works/ro-crate-masp-validator masp-validate <dataset>/ro-crate-metadata.json <profile>/ro-crate-metadata.json
```

Each dataset keeps the exact profiles it met, bronze's included, beside the published
folder: `ro-crate-profiles/<name>/<version>/`, with any file schemas. The crate lists
each in `conformsTo` with its `version`, the profiles it builds on (`isProfileOf`) and
a `ResourceDescriptor` for each kept file, with its `sha256`. Publishing again under the
same ID with a profile that has changed is refused, since the dataset was checked
against another. A published folder cannot itself be named `ro-crate-profiles`.

### In an RO-Crate editor

- [NovaCrate](https://novacrate.datamanager.kit.edu/) loads a profile from the URL in a
  dataset's `conformsTo`. It fetches it from the browser, so the URL must answer a plain GET with the
  crate's JSON and allow other origins: a `raw.githubusercontent.com` URL of the file does, a
  `github.com/.../tree/` one does not. It compares a pattern as if it were the value, so
  it warns about a property or file whose rule is one.
- [Crate-O](https://crate-works.github.io/crate-o/) offers only the profiles in its own
  `crate-o-masp-config.json`. MASP's own is one, so it can edit a profile; to offer
  yours it needs an entry there, or a copy of Crate-O of your own. It cannot read RO-Crate 1.3's context, so a profile
  crate uses 1.2's.

An editor changes a crate on your computer. A published dataset never changes, and
lbf writes every dataset's crate itself.

### Moving a profile from JSON Schema

Before bronze 0.10.0 a profile was a JSON Schema, `profile.json`, which lbf no longer
checks. Datasets published with one still fetch, and keep it. To move one, give it a new version:

| JSON Schema | MASP |
| --- | --- |
| `$id`, `$ref` | the root's `@id`, `isProfileOf` |
| `properties`, with `title` and `description` | an `rdf:Property` on the root's class, with `name` and `description` |
| `required` | `sh:minCount` 1 |
| `type` | `rangeIncludes` |
| `pattern`, `const`, `enum` | a `PropertyValue` |
| `minimum`, `maximum` | `sh:minInclusive`, `sh:maxInclusive` |
| `hasPart`'s `contains`, `minContains` | a class of files, its `sh:minCount` |
| `unevaluatedItems: false` | the classes as `hasPart`'s range |
| `text`'s `contentSchema` | a JSON Schema file the class `conformsTo` |
| `examples` | in the `description` |
| `if`, `not`, `anyOf` over the crate | nothing; MASP has no conditions |

## Output and storage accounts

`--dry-run` validates and prints the crate without signing in, as uploader `dry-run`;
with `--json` it prints `{"id", "url"}` instead, the url on a placeholder `dryrun` account. Progress goes to
stderr; stdout carries only the result (the dataset ID and URL, or the fetched path). With `--json`,
publish prints `{"id", "url"}` and fetch prints `{"id", "url", "path", "data_path", "provenance"}` as one line, where
`path` is `<out>/<id>`, holding the crate and `ro-crate-profiles/`, and `data_path` is the published folder inside it; fetch's
`provenance` is what the crate states (`name`, `description`, `derived_from`, `instruments`, `properties`), as in a `--provenance` file, leaving out a name and description lbf filled in. `--tag KEY=VALUE` picks
the storage account (default `tag=storage`, production; the test account is
`tag=storage-test`). If several accounts carry the tag, lbf asks which one in a terminal, and
otherwise lists them for `--account NAME` to choose. `--container` defaults to `bronze`, and `--sas-env FILE`
uses a pre-minted credential instead of `az login`.

## Browsing datasets

`lbf browse` lists every container in the storage account (or only `--container a,b`), reads each
dataset's `ro-crate-metadata.json`, and opens a page on this computer to search, filter and look
through them, with each dataset's provenance, files and fetch command. It reads crates only, never
data, using your own sign-in, so you see what you can read. Crates never change once published, so
each is downloaded once and cached under the user cache directory (`lbf/crates`); a dataset without
a crate is not shown. Listing containers needs read access to the whole account. Ctrl-C stops it.

## Resuming a publish

A dataset is published once its crate lands, so a publish that fails partway
can be finished: run it again with `--id <the ID it printed>`. Files the earlier
attempt stored are checked by sha256 and not sent again; the rest are sent. lbf
never changes or removes a stored file, so if any stored file differs from the
local one, or the earlier attempt stored a file that is no longer there, the
rerun stops before uploading anything; publish without `--id` for a new dataset.
If the dataset was in fact published, the rerun succeeds without uploading
anything when the files and provenance are the same, and refuses if they differ.
Every refusal because the ID holds other files exits with code 3, so a pipeline
can tell it from a failure worth retrying.

A pipeline can take its ID before computing, name its outputs by it, and retry
its publish step:

```
id=$(lbf new-id)                   # offline; no sign-in
lbf check --mode upload --container silver
...compute into results/, logging $id...
lbf publish results --container silver --id $id
```

In Nextflow, mint the ID in its own process so `-resume` reuses it, and give
the publish process `errorStrategy { task.exitStatus == 3 ? 'terminate' : 'retry' }`.
Give that process everything publish records as inputs: the data, its
properties, the parent and the instruments' versions. Then any change mints a new
ID, and exit code 3 only means an ID was reused by hand. `--id` accepts only an ID from
`lbf new-id`. Two publishes of one ID at once cannot overwrite each other's
files, and the stored files are checked against the crate once more after it
lands.
