# Sample ID

The smallest useful profile: it adds one property, `sample_id`, to bronze.
Start here; [profile-skeleton](../profile-skeleton) shows more. How profiles
work is in [docs/publishing.md](../../docs/publishing.md#profiles).

```
profiles/example-profile-with-sample-id/0.2.1/ro-crate-metadata.json   bronze, plus a sample_id
data/readings.csv                                                      a dataset to publish
```

## The profile

Most of the file is the same in every profile. To make your own, change:

- the root's `@id`, there and in the first entity's `about`: the URL the file will have, ending
  `/<name>/<version>/ro-crate-metadata.json#profile`, with its `version` to match;
- its `name` and `description`;
- the last two rules, which are what this profile asks for:

```json
{"@id": "#Root-sample_id", "@type": "rdf:Property", "rdfs:label": "sample_id", "name": "Sample ID",
  "description": "On the sample's tube label, e.g. SAM-0001",
  "domainIncludes": {"@id": "#Root"}, "rangeIncludes": {"@id": "#sample-id-form"}, "sh:minCount": 1, "sh:maxCount": 1},
{"@id": "#sample-id-form", "@type": "PropertyValue", "name": "A sample ID", "description": "SAM- and four digits",
  "value": "/^SAM-[0-9]{4}$/", "sh:minCount": 1}
```

- The first declares `sample_id`: lbf writes it on the dataset as
  `"sample_id": "SAM-0001"`, a term the crate defines
  ([docs/properties.md](../../docs/properties.md)). `sh:minCount` 1 makes every publish give it.
- The second is the form it takes. For any text, make `rangeIncludes` `{"@id": "http://schema.org/Text"}` instead.
- `name` and `description` are what lbf says when it is missing or wrong.
- List each rule you add in `#rules`' `hasPart`; lbf refuses one that is not there.

## Check, then publish

Run from this folder:

```bash
lbf profiles check profiles/example-profile-with-sample-id/0.2.1

lbf publish data --profile profiles/example-profile-with-sample-id/0.2.1 \
    --property sample_id=SAM-0001 --dry-run
```

Leave `--property` out, or give `sample_id=S1`, to see what lbf says:

```
dataset does not meet profile Example profile with sample ID (https://raw.githubusercontent.com/.../0.2.1/ro-crate-metadata.json#profile):
  missing --property sample_id=...
      Sample ID; On the sample's tube label, e.g. SAM-0001
```

Drop `--dry-run` and add `--tag tag=storage-test` to publish to the test account.
