![Latchway • MCP gateway for AI agents](docs/latchway.svg)

Latchway is an MCP gateway that connects AI agents to the tools your organization approves. Teams can review a tool catalog in version control, distribute it across workstations and CI jobs, and keep credentials local to each deployment. The gateway runs as a single Go binary with no database or background sync.

## Try it locally

Build with Go 1.27.5 or later. The demo runs a word counter entirely in memory.

```sh
go build -trimpath -o latchway .
./latchway check -config examples/demo.json
go test -run '^TestStdio$' -v
```

To try it in a client that uses a JSON MCP configuration, replace the executable path below. The client launches Latchway and communicates over standard input and output.

```json
{
  "mcpServers": {
    "latchway": {
      "command": "/absolute/path/to/latchway",
      "args": ["demo"]
    }
  }
}
```

Ask the client to count the words in “one small gateway” with Latchway. It should find `bench__count_words` and return **3 words**.

For a real provider, use `["serve", "-config", "/absolute/path/to/examples/learn.json"]`. The [Microsoft Learn example](examples/learn.json) enables only documentation search. Queries go to Microsoft. To test that path explicitly, run `LATCHWAY_LIVE=1 go test -run '^TestLiveLearn$' -v`.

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
   ./latchway inspect -name docs -url https://example.org/mcp \
     -token-env DOCS_TOKEN > candidate.local.json
   ```

3. Review the URL, descriptions, schemas and permissions. Remove unneeded entries. Set `access` to `read` only for operations you have verified are read-only. Use `write` for changes. Merge the approved source into the `sources` array in `latchway.json`. Source names must be unique. See the [demo config](examples/demo.json).
4. Run the checks, then restart the client with `serve -config /absolute/path/to/latchway.json`.

   ```sh
   ./latchway validate -config latchway.json
   ./latchway check -config latchway.json
   ```

`validate` checks the file, schemas and required environment variables offline. `check` connects to each provider and compares enabled tool names and input schemas. A successful list does not guarantee permission to execute a tool. Rerun the check periodically and after credential changes. The running process never adopts remote catalog changes automatically.

## Roll out across an organization

A platform team can maintain a shared catalog while each developer or workload runs its own gateway process. For example, distribute the same read-only catalog to engineers and CI jobs, then inject a separate, scoped provider token into each environment. Keep write operations in a separate catalog for workloads that need them.

Review catalog changes like code, especially endpoint URLs and credential variable names. Run `validate` before rollout, run `check` against the approved providers, and restart affected processes to load changes.

Each process shares one set of permissions and upstream credentials across its clients. Run separate processes for users or workloads that need different access or independent audit trails. See [deployment boundaries](docs/design.md#limits-and-operating-assumptions).

## Connect over loopback HTTP

For local clients that share the same permissions, start one process with a fresh high-entropy bearer token.

```sh
export LATCHWAY_TOKEN="$(openssl rand -hex 32)"
./latchway serve -config examples/learn.json -listen 127.0.0.1:7841
```

Point a native Streamable HTTP client at `http://127.0.0.1:7841/mcp` and configure its bearer token from the same environment variable. All clients of this process share permissions, upstream sessions and rate limits. Keep this listener on your machine.

## Engineering

- [Design, trust boundaries and performance measurements](docs/design.md)
- [Tests and CI](.github/workflows/test.yml) cover stdio, loopback HTTP, upstream TLS, schema validation, access separation, bounded reads, denial paths, concurrency and session reuse.

This first version supports tool calls to Streamable HTTP providers using public access or a pre-issued bearer credential. OAuth login, multi-user identity, child-process providers, prompts, resources and interactive workflows are outside its scope.
