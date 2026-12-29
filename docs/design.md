# How Keyes routes a call

```text
                 review and restart
inspect ──► candidate ──► local catalog ◄── compare with live list via check
                                │
MCP client ──► stdio or HTTP ──► lookup ──► access and schema checks
                                                    │
                                             source session pool
                                                    │
                                            HTTPS MCP provider
```

## Keep discovery off the request path

At startup Keyes validates the configuration, resolves schemas locally and indexes approved tool IDs. Direct calls use a map lookup. Compact search ranks exact IDs and operation names above partial name and description matches. It keeps the best five results, breaks ties by ID and sets `truncated` when more matches exist. It returns the schema alongside each match so the agent can prepare arguments immediately.

A disabled tool has no route. Caller input cannot select a destination, credential or remote operation outside the catalog. A new remote operation cannot silently appear in a client's tool list. A provider can still change what an existing operation does. Review providers, run the live check and use the narrowest available token scopes.

## Reuse sessions within one trust boundary

Each configured source gets its own transport, fixed credential and pool of up to four MCP sessions. A session serves one call at a time and returns to its pool on success. The first request initializes it using the 2025-11-25 handshake. The gateway skips standalone event streams and does not forward client metadata, cookies or authorization headers.

A transport failure retires the session. The next explicit call can open a new one. A timed-out write may already have succeeded. Check the provider before repeating it. A failed tool response is distinct from authentication failure, access denial or a rate limit. Logs report the local tool ID, outcome, elapsed time and request reference. They omit arguments, results, provider error bodies and credentials. Successful results are untrusted provider data and can contain sensitive material.

## Limits and operating assumptions

| Boundary | Behavior |
| --- | --- |
| Identity | One set of permissions per process. Stdio relies on OS process access. Loopback HTTP requires a distinct bearer token and rejects requests carrying a browser origin. |
| Upstream | Public HTTPS on port 443, fixed URL, no query, credentials in URL, redirects or environment proxies. A socket check rejects private, loopback, link-local and selected reserved addresses after DNS resolution. |
| Work | 20 tool calls per second per process with burst 40, 16 concurrent invocations, 4 sessions per source. Busy callers receive an error. |
| Bytes | 256 KiB per inbound frame or HTTP body, 2 MiB per upstream response, 32 KiB per enabled schema and 8 MiB per configuration. Listing stops at 8 pages or 2,048 tools per source. |
| Time | 20-second context per upstream operation. Session teardown can take additional time. |

Protect configuration files like code. Anyone who can edit a source URL or token variable name can redirect credentials. Use a dedicated environment and restrict outbound traffic at the OS or network layer. Address checks cannot identify every private route on a custom network. Tool input can also cause a remote provider to fetch URLs under its own policies.

The operator classifies read and write behavior. The gateway enforces that routing distinction, while the provider controls real permissions. A client with access to the process can use all enabled routes. For a read-only client, omit every write tool and use read-only upstream grants. Restart to apply policy or credential changes.

A central service that distinguishes individual callers would need authenticated principals, per-principal authorization at discovery and execution, separate credential and session lifecycles, revocation, quotas and audit retention. Keep separate processes and credentials for independent users.

## Reproduce the measurements

```sh
go test -run '^$' -bench . -benchmem -count 3
```

Median of three runs on Apple M5 Pro, darwin/arm64, Go 1.27.5. Each run reports the mean per operation. The synthetic provider counts words over loopback TLS. Both modes reuse HTTP connections. The fresh-session case includes MCP initialization, initialized notification, call and session deletion. The pool amortizes initialization across calls.

| Operation | Time per operation | HTTP requests | Allocations |
| --- | ---: | ---: | ---: |
| Create and close an MCP session each call | 241 µs | 4 | 897 |
| Reuse an MCP session | 69 µs | ~1 | 311 |
| Local search across 1,000 tools, one match | 28 µs | 0 | 4 |

These measurements isolate the upstream session path and local search. They exclude client transport, model latency, external network delays and real provider execution. Measure tail latency with your own tools before sizing a deployment.
