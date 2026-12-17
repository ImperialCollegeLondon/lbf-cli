# Profile skeleton

Two profiles to copy when writing your own: `plate-read`, for a plate as the
reader exported it, and `plate-summary`, for statistics derived from one by a
script. `plate-read` 0.5.1 also checks what readings.csv holds. How profiles work is in
[docs/publishing.md](../../docs/publishing.md#profiles).

```
profiles/
  plate-read/0.3.1/      a bronze dataset: readings.csv and the plate's properties
  plate-read/0.5.1/      the same, and readings.csv's columns, optional photos and no other file
  plate-summary/0.2.1/   a derived dataset: summary.csv, its parent and the script
example/
  plate1/readings.csv                a plate read
  plate1.properties.json             its properties, as a form would write them
  plate-summary/summary.csv          per-row statistics of plate1
  summary.properties.json
```

## What a profile checks

A profile is a MASP profile crate, `ro-crate-metadata.json`, whose rules are about the
dataset's crate. `plate-read` 0.3.1 asks that some file in `hasPart` be `readings.csv`.
0.5.1 has a class for each kind of file instead, so no other is allowed, and says that
`readings.csv` `conformsTo` `readings.schema.json` beside it: rows with a `well` and an
`absorbance`. `plate-summary` requires a parent (`isBasedOn`) and a run (`mentions`) one of
whose `instrument`s is the plate-summary script.

A property is a rule on `#Root` for a term of your own: lbf then writes it on the
dataset under that name. Give each a `name`, a `description` with an example, and a
`rangeIncludes`: lbf stores the value as that type, and says the name and
description when a dataset falls short. A quantity, such as `wavelength_nm`, has a class of
`QuantitativeValue` as its range, whose rules type the `value` and fix its unit with
`unitCode`, the unit's URL, and `unitText`, how people write it.

## Check, then publish

Run from this folder. Check a profile before anyone publishes against it:

```bash
lbf profiles check profiles/plate-read/0.5.1
```

`--dry-run` checks a dataset and prints its crate without signing in:

```bash
lbf publish example/plate1 --profile profiles/plate-read/0.5.1 \
    --properties example/plate1.properties.json --dry-run

lbf publish example/plate-summary --profile profiles/plate-summary/0.2.1 \
    --properties example/summary.properties.json \
    --derived-from <plate1's ID> \
    --instrument name=plate-summary,version=0.1.0,url=https://example.org/plate-summary --dry-run
```

Leave a property out, or give one the profile refuses, to see what lbf says:

```
dataset does not meet profile Plate read (https://raw.githubusercontent.com/.../plate-read/0.5.1/ro-crate-metadata.json#profile):
  --property wavelength_nm: is 90, but must be at least 200
      Wavelength; The wavelength the reader measured at, in nanometres, e.g. 450
  missing --property operator=...
      Who ran the reader; Your name as the lab rota gives it, e.g. A. Researcher
```

Each published dataset keeps the profiles it met under `ro-crate-profiles/`,
beside the published folder.

## Changing a profile

A published version never changes: copy the folder to a new version, change its root's
`@id` and `version` to match, along with any schema's URL, and point the pipeline's
`--profile` at it. These use the raw GitHub URL of their file, so they resolve, and
NovaCrate can load them, once committed to `main`.
