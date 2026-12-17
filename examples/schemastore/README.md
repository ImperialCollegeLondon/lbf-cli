# A SchemaStore schema as a profile

A profile is plain JSON Schema, so a schema written for something else can be
one. `profiles/minecraft-damage-type/0.2.0/profile.json` is
[SchemaStore](https://www.schemastore.org/)'s
[minecraft-damage-type.json](https://www.schemastore.org/minecraft-damage-type.json),
chosen because it is small: five properties, each text or a number. Its
subject does not matter; what it shows is that lbf takes a schema it did not
write.

```
profiles/minecraft-damage-type/0.2.0/profile.json   SchemaStore's schema, with an $id lbf accepts
data/hits.csv                                       a dataset to publish
```

## What changed

`$schema`, `$id` and `description`. SchemaStore publishes it at
`https://www.schemastore.org/minecraft-damage-type.json`, but lbf needs an `$id`
ending in `/<name>/<version>`, since a dataset keeps the schema it met under
that name and version. So the `$id` is this folder's GitHub URL, and the
`description` names the SchemaStore URL it came from:

```json
"$id": "https://github.com/ImperialCollegeLondon/lbf-cli/tree/main/examples/schemastore/profiles/minecraft-damage-type/0.2.0",
"description": "A damage type's for a Minecraft data pack config schema. SchemaStore's https://www.schemastore.org/minecraft-damage-type.json, under an $id lbf accepts.",
```

`$schema` was draft-07, and lbf takes only 2020-12, since earlier drafts lack
keywords profiles use and pass over them in silence. Everything else is as
SchemaStore has it:

- It has no `$ref` to bronze. lbf checks every dataset against bronze anyway.
- Each name under `properties` (`message_id`, `scaling`, `exhaustion`,
  `effects`, `death_message_type`) is a property lbf writes on the dataset, typed
  as the schema types it, so `exhaustion=0.1` is the number `0.1`.

Not every schema can be used like this. lbf refuses one with `"additionalProperties": false`
at its root, which would refuse the crate's own terms, such as `hasPart`, and one
that declares a word RO-Crate defines, such as `version`.

## Check, then publish

Run from this folder:

```bash
lbf profiles check profiles/minecraft-damage-type/0.2.0
```

It says the schema is not ready to publish: its properties have no `title`,
`description` or `examples`, which a form and lbf's messages would use. The
schema still checks every dataset; add those to a new version to make it ready.

```bash
lbf publish data --profile profiles/minecraft-damage-type/0.2.0 \
    --property message_id=fall --property scaling=always --property exhaustion=0.1 \
    --dry-run
```

Give `scaling=sometimes` and leave out `exhaustion` to see what lbf says:

```
dataset does not meet profile Minecraft Data Pack Damage Type (https://github.com/.../minecraft-damage-type/0.2.0):
  --property scaling: value must be one of 'never', 'always', 'when_caused_by_living_non_player'
  missing --property exhaustion=...
```
