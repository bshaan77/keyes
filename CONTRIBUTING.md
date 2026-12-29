# Contributing to Keyes

Use an issue to describe the problem and a minimal reproduction. For a security issue, use [private reporting](SECURITY.md). Discuss changes to the access model or protocol before opening a large implementation PR.

## Run locally

Fork the repository, branch from main and use the Go version in [go.mod](go.mod) or newer. The default tests use in-memory and loopback providers. They need no credentials.

```sh
go mod download
go mod verify
gofmt -w *.go
go vet ./...
go test -race ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
```

Run `go test -run '^$' -bench . -benchmem -count 3` when changing discovery or routing. Include the platform, baseline, test setup and results. Keep live-provider tests opt-in.

## Make a focused pull request

- Explain the observable behavior and add a regression test. For search changes, add synthetic cases to [the search fixture](testdata/search.json).
- When porting an idea across gateways, start with an input, an expected result and a failure case. Implement it against each gateway's own identity, policy and transport APIs. Verify each implementation independently.
- Use sample configurations and generated data. Remove tokens, real requests, user identifiers, internal URLs and customer details. Only submit material you have permission to publish.
- Describe compatibility changes, especially config keys, tool IDs, permissions and failure behavior. Update the README and changelog where relevant.

Contributions are made under [Apache-2.0](LICENSE). Follow the [code of conduct](CODE_OF_CONDUCT.md).
