# Path Of Exile 2 DB - MCP Server

Path of Exile 2 is a complex game with many game mechanics, items, and relationships. A reliable, high-quality dataset exists at [poe2db.tw](https://poe2db.tw/), and this repository is an MCP server for retrieving that data and injecting it into a models context.

It runs locally over stdio, fetches pages on demand (at most one request per second, cached on disk), and turns 80 KB–1.4 MB HTML pages into compact Markdown: Comet's 255 KB page becomes a 1.2 KB summary. Every answer ends with the poe2db.tw page it came from, so the model can cite it. Design and verification plan: [docs/plan.md](docs/plan.md).

## Install

Requires Go 1.27.

```bash
make build
```

This repository's [.mcp.json](.mcp.json) registers the server for Claude Code sessions started here (approve it when Claude Code asks). To use it from any directory, register it for your user:

```bash
claude mcp add --scope user poe2db -- "$PWD/bin/poe2db-mcp"
```

Then ask Claude Code things like "What support gems are recommended for Comet in PoE2?" or "What does Chaos Inoculation do?".

## Tools

| Tool | What it returns |
|---|---|
| `search` | Ranked matches from poe2db.tw's own search index (7,700+ entries); tolerates typos; optional `category` filter. |
| `get_entity` | An entity's in-game card (properties, requirements, implicit/explicit mods, description) and the titles of its page's sections. Fuzzy names resolve to the best match and say so. |
| `get_section` | The rows of one section (a gem's `Level Effect`, `Supported By`, `Recommended Support Gems`, `Version history`, …), paginated with `offset`. |
| `list_categories` | The index's categories with entry counts. |
| `list_category` | The entries of one category, from the index alone. |

Every tool takes `format: "json"` for structured output instead of Markdown.

## Command line

The same lookups run from the shell, which helps when debugging what the model sees. Add `--json` to any lookup for structured output.

```bash
bin/poe2db-mcp search "chaos inoc"
bin/poe2db-mcp get Comet
bin/poe2db-mcp section Comet "Level Effect" --offset 10 --limit 5
bin/poe2db-mcp category Quarterstaves
bin/poe2db-mcp index refresh
bin/poe2db-mcp cache clear
bin/poe2db-mcp --help
```

| Environment variable | Meaning | Default |
|---|---|---|
| `POE2DB_CACHE_DIR` | Cache directory | `$XDG_CACHE_HOME/poe2db-mcp`, else the OS cache dir |
| `POE2DB_CACHE_TTL` | How long cached pages stay fresh (Go duration) | `6h` |
| `POE2DB_LOG` | Log level on stderr: `debug`, `info`, `warn`, `error` | `warn` |

## Development

| Command | What it checks | Network |
|---|---|---|
| `make check` | `go vet`, pinned golangci-lint, and all offline tests: parser facts and golden files, index discovery and ranking, fetch cache/retry/rate limit, MCP integration over in-memory transports, token budgets, CLI exit codes | Only to download tools |
| `make live` | Drift check: the real site still yields the index, Comet's Level Effect, Exalted Orb's category | poe2db.tw |
| `make inspect` | `tools/list` through the MCP Inspector in the modern and legacy protocol eras | npm |
| `make eval` | 12 end-to-end questions through `claude -p` with only this server: each answer must call a poe2db tool, contain the expected facts, and cite poe2db.tw. `RUN=<id>` runs a subset. | poe2db.tw, Claude |

When `make live` fails, the site's markup changed: run `make fixtures` to refresh `testdata/site`, fix the parser if needed, and `make golden` to accept intended output changes after reviewing the diff.

How a request flows: `internal/index` finds the site's hashed search-index file (page → `poedb_header.<hash>.js` → `autocompletecb_us.<hash>.json`; the `cb` file is PoE2, the plain one is PoE1), `internal/fetch` gets pages politely, `internal/parse` turns HTML into a card plus titled sections, `internal/render` writes budgeted Markdown, and `internal/server` exposes it as MCP tools.

## Sources
- [Model Context Protocol - Build an MCP server](https://modelcontextprotocol.io/docs/2026-07-28/develop/build-server#best-practices-8)
- [poe2db](https://poe2db.tw/)
