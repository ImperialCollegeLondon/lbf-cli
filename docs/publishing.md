# Publishing and fetching

Sign-in order: a login saved by `lbf login`, an existing `az login`, then the
browser. Always against Imperial's tenant (`--tenant` overrides). Remembered
logins need the OS credential store, so the static Linux build uses `az` or
`--sas-env` instead. Before uploading, lbf checks it can write to the target and
stops with nothing uploaded if not.

Every publish is validated before anything is uploaded. Every dataset must meet
the bronze profile (`profiles/bronze/0.9.0/profile.json`, compiled into the binary),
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

A profile is a folder holding a JSON Schema 2020-12 `profile.json`, whose `$id`
ends in `/<name>/<version>`, e.g. `https://example.org/profiles/plate-read/0.1.0`.
It builds on bronze, or on another profile, with `$ref`; sibling profiles
(`profiles/<name>/profile.json` or, versioned, `profiles/<name>/<version>/profile.json`)
and bronze resolve locally. `--profile` repeats for a dataset that meets several.

A profile checks one thing, the crate itself, in RO-Crate's terms: its root,
with everything the root refers to written inside it. So `hasPart` lists the
published files (each with `@id`, `contentSize`, `encodingFormat`), `isBasedOn`
is the parent, `mentions` the run with its `instrument`s, and `license`,
`creator` and `conformsTo` are entities. `hasPart`, `conformsTo`, `isBasedOn`,
`mentions`, `instrument`, `object` and `hasResource` are lists however many
values they hold, and `additionalProperty` is keyed by each property's name.

To write one, start from a dataset you have: `lbf profiles new plate-read --from
plate1/ --property plate_id` writes `profiles/plate-read/0.1.0/profile.json`,
which asks for the files and table columns the example has, for you to edit.

A profile declares a property by listing it in its own `properties`, beside the
crate's terms; its `required` and any condition can then use it. lbf then writes that property on the dataset under its name, as a term the crate defines
([docs/properties.md](properties.md)), where the profile checks it like any
other field:

- Its `type` (`string`, `integer`, `number` or `boolean`) is how lbf stores
  it, so `--property lidded=true` is `true` in the crate.
- A property whose schema has a `value` of its own is a quantity, a
  `QuantitativeValue`: `value`'s schema types and checks the number, and the
  unit is what the schema fixes `unitCode` (the unit's URL, e.g. QUDT's
  `http://qudt.org/vocab/unit/NanoM`) and `unitText` (`nm`) to.
- Its name is letters, digits, `_`, `-` and `.`, and not a word RO-Crate's
  context defines, such as `version` or `duration`.

A property no profile declares is a `PropertyValue` under `additionalProperty`,
keyed by name, as lbf's own (`subscription_name`, `subscription_id`,
`source_path`) are.

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "https://example.org/profiles/plate-read/0.1.0",
  "$ref": "https://github.com/ImperialCollegeLondon/lbf-cli/tree/main/profiles/bronze/0.9.0",
  "title": "Plate read",
  "required": ["plate_id"],
  "properties": {
    "hasPart": {"description": "The reader's export, saved as readings.csv",
                "contains": {"properties": {"@id": {"pattern": "(^|/)readings\\.csv$"}}}},
    "plate_id": {"type": "string", "title": "Plate barcode", "description": "On the side of the plate",
                 "examples": ["P-0001"], "pattern": "^P-[0-9]{4}$"},
    "wavelength_nm": {"title": "Wavelength", "description": "In nanometres",
                      "properties": {
                        "value": {"type": "integer", "examples": [450], "minimum": 200, "maximum": 1000},
                        "unitCode": {"const": "http://qudt.org/vocab/unit/NanoM"},
                        "unitText": {"const": "nm"}}}
  }
}
```

### Which files, and what they hold

`hasPart` is a list, so a rule for a kind of file is a `contains`, matched on
the file's `@id`: its path from the published folder's name down, with a space
written `%20`. One is needed unless `minContains` says otherwise (`0` for a file
that need not be there), and `"unevaluatedItems": false` refuses every file no
rule asks for:

```json
"hasPart": {
  "allOf": [
    {"description": "The reader's export",
     "contains": {"required": ["@id"], "properties": {
       "@id": {"pattern": "^[^/]+/readings\\.csv$"},
       "text": {"contentMediaType": "text/csv", "contentSchema": {
         "type": "array", "items": {
           "required": ["well", "absorbance"],
           "properties": {"well": {"type": "string"}, "absorbance": {"type": "number", "minimum": 0}}}}}}}},
    {"description": "Photos, if any were taken", "minContains": 0,
     "contains": {"required": ["@id"], "properties": {"@id": {"pattern": "^[^/]+/photos/[^/]+\\.jpg$"}}}}
  ],
  "unevaluatedItems": false
}
```

A file's `text` is what it holds, and its `contentSchema` is checked for every
file the rule matches, once the crate itself meets the profile. lbf reads
`text/csv` and `text/tab-separated-values` a row at a time, each row an object
keyed by the header, and `application/json` whole. A cell becomes the `type` its
column asks for, and an empty cell is left out, so `required` means a column that
is there and filled in. The crate never holds a file's `text`.

A profile's `title`, `description` and `examples` are what lbf says when a
dataset falls short, in terms of the flag that fixes it:

```
dataset does not meet profile Plate read (https://example.org/profiles/plate-read/0.1.0):
  --property wavelength_nm: is 9000, but must be at most 1000
      Wavelength; In nanometres; e.g. 450
  missing --property plate_id=...
      Plate barcode; On the side of the plate; e.g. P-0001
```

lbf refuses a profile with a part nothing would check: a keyword that is not JSON
Schema's (`x-` ones are allowed), an earlier draft, a file term lbf does not
record, a property used but not declared, or bronze 0.7.0's `$defs/properties`.
Most of that is itself a schema, [`profiles/profile.schema.json`](../profiles/profile.schema.json).
`lbf profiles check <dir>` also finds what no publisher could give well: properties
without a type, title, description or examples, examples that break their own
rules, and a unit without its URL. Run it before anyone publishes against a profile.

A profile built on bronze 0.8.0 still works, since 0.9.0 lays the crate out the
same way; its datasets record both.

Each dataset keeps the exact schemas it met, bronze's included, as files beside
the published folder: `ro-crate-profiles/<name>/<version>/profile.json`. The
crate lists each in `conformsTo` with its `version`, the profile it builds on
(`isProfileOf`) and a `ResourceDescriptor` whose `hasArtifact` is that file, with
its `sha256`. Publishing again under the same ID with a schema that has changed
is refused, since the dataset was checked against another. A published folder
cannot itself be named `ro-crate-profiles`.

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
