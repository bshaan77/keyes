# Changelog

## Unreleased

- Serve approved tools over stdio and authenticated loopback HTTP.
- Inspect remote catalogs with tools disabled by default, validate configuration offline and check live schema drift.
- Rank compact search results, include schemas and report truncated matches.
- Reuse upstream sessions per source and retire failed sessions without automatic replay.
- Summarize execution outcomes from local JSON logs with `keyes stats`.
