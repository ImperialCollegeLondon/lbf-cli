# Sample ID

The smallest useful profile: it adds one property, `sample_id`, to bronze.
Start here; [profile-skeleton](../profile-skeleton) shows more. How profiles
work is in [docs/publishing.md](../../docs/publishing.md).

```
profiles/example-profile-with-sample-id/0.1.0/profile.json   bronze, plus a sample_id
data/readings.csv                                            a dataset to publish
```

## The profile

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "https://github.com/ImperialCollegeLondon/lbf-cli/tree/main/examples/sample-id/profiles/example-profile-with-sample-id/0.1.0",
  "$ref": "https://github.com/ImperialCollegeLondon/lbf-cli/tree/main/profiles/bronze/0.8.0",
  "title": "Example profile with sample ID",
  "description": "Any dataset, with the ID of the sample it came from.",
  "required": ["sample_id"],
  "properties": {
    "sample_id": {
      "type": "string", "title": "Sample ID", "description": "On the sample's tube label",
      "examples": ["SAM-0001"], "pattern": "^SAM-[0-9]{4}$"
    }
  }
}
```

- `$id` ends in `/<name>/<version>`, which names the folder the profile is in.
- `$ref` builds on bronze, so the dataset meets everything bronze asks too.
- Naming `sample_id` under `properties` declares it: lbf writes it on the
  dataset as `"sample_id": "SAM-0001"`, a term the crate defines
  ([docs/properties.md](../../docs/properties.md)).
- `required` makes every publish give it, and `pattern` checks its form.
- `title`, `description` and `examples` are what lbf says when it is missing
  or wrong.

## Check, then publish

Run from this folder:

```bash
lbf profiles check profiles/example-profile-with-sample-id/0.1.0

lbf publish data --profile profiles/example-profile-with-sample-id/0.1.0 \
    --property sample_id=SAM-0001 --dry-run
```

Leave `--property` out, or give `sample_id=S1`, to see what lbf says:

```
dataset does not meet profile Example profile with sample ID (https://github.com/.../example-profile-with-sample-id/0.1.0):
  missing --property sample_id=...
      Sample ID; On the sample's tube label; e.g. SAM-0001
```

Drop `--dry-run` and add `--tag tag=storage-test` to publish to the test account.
