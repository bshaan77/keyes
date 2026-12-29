![Keyes • MCP gateway for AI agents](docs/keyes.svg)

[![Verify](https://github.com/bshaan77/keyes/actions/workflows/test.yml/badge.svg)](https://github.com/bshaan77/keyes/actions/workflows/test.yml) [![Apache 2.0](https://img.shields.io/badge/license-Apache_2.0-blue)](LICENSE)

**One gateway to your organization’s tools.**

Keyes (pronounced “keys”) is an MCP gateway that connects AI agents to the tools your organization approves. Teams can review a tool catalog in version control, distribute it across workstations and CI jobs, and keep credentials local to each deployment. The gateway runs as a single Go binary with no database or background sync.

## Try it locally

Build with Go 1.27.5 or later. The demo runs a word counter entirely in memory.

```sh
go build -trimpath -o keyes .
./keyes check -config examples/demo.json
go test -run '^TestStdio$' -v
```

To try it in a client that uses a JSON MCP configuration, replace the executable path below. The client launches Keyes and communicates over standard input and output.

```json
{
  "mcpServers": {
    "keyes": {
      "command": "/absolute/path/to/keyes",
      "args": ["demo"]
    }
  }
}
```

Ask the client to count the words in “one small gateway” with Keyes. It should find `bench__count_words` and return **3 words**.

For a real provider, use `["serve", "-config", "/absolute/path/to/examples/learn.json"]`. The [Microsoft Learn example](examples/learn.json) enables only documentation search. Queries go to Microsoft. To test that path explicitly, run `KEYES_LIVE=1 go test -run '^TestLiveLearn$' -v`.

## Choose how the client sees tools

| Mode | Client experience | Good fit |
| --- | --- | --- |
| `direct` | One native tool per approved operation, named `source__tool`. The client sees its schema immediately. | Small catalogs or clients with per-tool approval controls |
| `compact` | `find` returns up to five matches with input schemas. Call `read` or `write` with the exact ID and arguments. Unused modes are omitted. | Large catalogs where listing every schema consumes context |

For example, call `find` with `{"query":"count words"}`, then call `read` with `{"tool":"bench__count_words","arguments":{"text":"one small gateway"}}`. Search and listing stay local even if a provider is offline.

## Add a provider

1. Verify the endpoint with the provider. For bearer authentication, supply the credential through an environment variable. Omit `-token-env` for a public server.
2. Generate a candidate file. This contacts the endpoint and lists tools. It leaves every operation **off**.

   ```sh
   ./keyes inspect -name docs -url https://example.org/mcp \
     -token-env DOCS_TOKEN > candidate.local.json
   ```

3. Review the URL, descriptions, schemas and permissions. Remove unneeded entries. Set `access` to `read` only for operations you have verified are read-only. Use `write` for changes. Merge the approved source into the `sources` array in `keyes.json`. Source names must be unique. See the [demo config](examples/demo.json).
4. Run the checks, then restart the client with `serve -config /absolute/path/to/keyes.json`.

   ```sh
   ./keyes validate -config keyes.json
   ./keyes check -config keyes.json
   ```

`validate` checks the file, schemas and required environment variables offline. `check` connects to each provider and compares enabled tool names and input schemas. A successful list does not guarantee permission to execute a tool. Rerun the check periodically and after credential changes. The running process never adopts remote catalog changes automatically.

## Roll out across an organization

A platform team can maintain a shared catalog while each developer or workload runs its own gateway process. For example, distribute the same read-only catalog to engineers and CI jobs, then inject a separate, scoped provider token into each environment. Keep write operations in a separate catalog for workloads that need them.

Review catalog changes like code, especially endpoint URLs and credential variable names. Run `validate` before rollout, run `check` against the approved providers, and restart affected processes to load changes.

Each process shares one set of permissions and upstream credentials across its clients. Run separate processes for users or workloads that need different access or independent audit trails. See [deployment boundaries](docs/design.md#limits-and-operating-assumptions).

## Connect over loopback HTTP

For local clients that share the same permissions, start one process with a fresh high-entropy bearer token.

```sh
export KEYES_TOKEN="$(openssl rand -hex 32)"
./keyes serve -config examples/learn.json -listen 127.0.0.1:7841
```

Point a native Streamable HTTP client at `http://127.0.0.1:7841/mcp` and configure its bearer token from `KEYES_TOKEN`. All clients of this process share permissions, upstream sessions and rate limits. Keep this listener on your machine.

## Review call outcomes

Point the gateway's standard error at a protected local log file and summarize the period you want to examine.

```sh
./keyes stats < calls.jsonl
```

For example, two successful calls and a denied call produce `{"denied":1,"ok":2}`. This counts invocation attempts that reach the execution handler. Discovery, HTTP authentication failures and requests rejected before routing are excluded. The summary omits tool names and request IDs. Restrict access to the raw logs, which include both.

## Engineering

- [Design, trust boundaries and performance measurements](docs/design.md)
- [Tests and CI](.github/workflows/test.yml) cover stdio, loopback HTTP, upstream TLS, schema validation, access separation, bounded reads, denial paths, concurrency and session reuse.

This first version supports tool calls to Streamable HTTP providers using public access or a pre-issued bearer credential. OAuth login, multi-user identity, child-process providers, prompts, resources and interactive workflows are outside its scope.


## Open source

Keyes is available under the [Apache License 2.0](LICENSE). See [how to contribute](CONTRIBUTING.md), [the code of conduct](CODE_OF_CONDUCT.md), [changes](CHANGELOG.md) and [private security reporting](SECURITY.md).
