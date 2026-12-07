# Properties

A dataset's crate may hold properties RO-Crate has no word for, such as
`plate_id` or `wavelength_nm`. A profile declares each one, and lbf writes it
on the dataset as a term of this namespace:

```
https://github.com/ImperialCollegeLondon/lbf-cli/blob/main/docs/properties.md#<name>
```

So the crate's `@context` maps `plate_id` to `…/docs/properties.md#plate_id`,
and the dataset has `"plate_id": "P-0001"`.

What a property means is said where it is declared and where it is used:

- The profile that declares it gives its `title`, `description`, type and
  rules. Each dataset keeps the profiles it met under `ro-crate-profiles/`.
- The crate defines the term itself, as an `rdf:Property` whose `name` and
  `description` are the profile's `title` and `description`.

One name is one property, whichever profile declares it, so two profiles that
both ask for `plate_id` ask for the same thing.

How to declare a property is in [publishing.md](publishing.md); why properties
are terms is in [design-decisions.md](design-decisions.md).
