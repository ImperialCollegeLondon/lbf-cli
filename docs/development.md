# Building and testing

What a change must pass before it is merged is in
[AGENTS.md](../AGENTS.md#checking-a-change): the tests against Azurite and MASP's own validator, real
publishes on the test account, and the RO-Crate validator. Pushing a `v*` tag
builds every platform and publishes a release.

With Azurite running (`npx -p azurite azurite-blob --inMemoryPersistence --skipApiVersionCheck`):

```
LBF_AZURITE=1 LBF_MASP=1 go test ./...
```

Building by hand:

```
go build -o lbf ./cmd/lbf
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o dist/lbf-windows-amd64.exe ./cmd/lbf
```
