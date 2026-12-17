# lbf

A Go CLI that publishes datasets to the lab's Azure storage with an RO-Crate beside them, checks each against profiles, and fetches them back.

- Domain words (dataset, parent, instrument, property, profile, crate): `CONTEXT.md`. Use them in code, messages and docs.
- Changing the crate lbf writes, a profile, how the crate's root is laid out for profiles to check, or what publish and fetch take and print: read `docs/design-decisions.md` first, and record any new decision there with its reason.
- Bronze is compiled in from `profiles/bronze/<version>/profile.json`. Changing it, or how `embeddedRoot` lays the crate's root out for profiles to check, is a new bronze version in a new folder, with its `$id` naming that folder, and changes what every profile built on it means. `profiles/embed.go` keeps the earlier versions whose layout is unchanged.
- `profiles/profile.schema.json` is what every profile must meet; a rule's `description` there is what lbf says when a profile breaks it.
- lbf reads crates as plain JSON and holds no JSON-LD processor. `cmd/lbf/ro-crate-1.3-context.json` gives it the names RO-Crate defines; only the tests run json-gold, offline, to check a crate against that context.

## Checking a change

1. Start Azurite (`npx -p azurite azurite-blob --inMemoryPersistence --skipApiVersionCheck`), then `LBF_AZURITE=1 go test ./...` passes.
2. With lbf built from the working tree first on PATH, publish, fetch and resume real datasets on the test account, `--tag tag=storage-test`. A change to the crate or profiles also runs bronze-to-silver-skeleton and cell-paint-analysis there (their AGENTS.md say how). Tests use only the test account.
3. `uvx --from roc-validator rocrate-validator validate -p ro-crate-1.3 -l required <fetched dataset>` passes on what was published.

Done when all three pass.

## Writing code

- Comments are one line, for what the code cannot show.
- Messages say what happened and what to do, in the domain words; a profile failure names the flag that fixes it.
