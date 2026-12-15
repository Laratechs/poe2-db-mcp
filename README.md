# Path Of Exile 2 DB - MCP Server

Path of Exile 2 is a complex game with many game mechanics, items, and relationships. A reliable, high-quality dataset exists at [poe2db.tw](https://poe2db.tw/), and this repository is an MCP server for retrieving that data and injecting it into a model's context.

It runs locally over stdio, fetches pages on demand (at most one request per second, cached on disk), and turns 80 KB–1.4 MB HTML pages into compact Markdown: Comet's 255 KB page becomes a 1.2 KB summary. Every answer ends with the poe2db.tw page it came from, so the model can cite it. Why it exists: [docs/prd.md](docs/prd.md).

## Install

Download the archive for your platform from the [latest release](https://github.com/Laratechs/poe2-db-mcp/releases/latest), check it against `checksums.txt`, and put `poe2db-mcp` on your `PATH`. Or install it with Go 1.27 or later:

```bash
go install github.com/Laratechs/poe2-db-mcp/cmd/poe2db-mcp@latest
```

Then register it with Claude Code for your user, so every session can use it:

```bash
claude mcp add --scope user poe2db -- "$(command -v poe2db-mcp)"
```

`poe2db-mcp version` prints the version you have. On macOS, a downloaded binary is unsigned: clear the quarantine flag with `xattr -d com.apple.quarantine poe2db-mcp` before the first run.

To run it from a checkout instead, `make build` writes `bin/poe2db-mcp`, and this repository's [.mcp.json](.mcp.json) registers that binary for Claude Code sessions started here (approve it when Claude Code asks).

Then ask Claude Code things like "What support gems are recommended for Comet in PoE2?", "What does Chaos Inoculation do?" or "How many points does a Witch need to reach Chaos Inoculation?".

## Tools

| Tool | What it returns |
|---|---|
| `search` | Ranked matches from poe2db.tw's own search index (7,700+ entries); tolerates typos; optional `category` filter. |
| `get_entity` | An entity's in-game card (properties, requirements, implicit/explicit mods, description) and the titles of its page's sections. Fuzzy names resolve to the best match and say so. |
| `get_section` | The rows of one section (a gem's `Level Effect`, `Supported By`, `Recommended Support Gems`, `Version history`, …), paginated with `offset`. |
| `list_categories` | The index's categories with entry counts. |
| `list_category` | The entries of one category, from the index alone. |
| `tree_overview` | The passive tree's map: class starts (shared by class pairs), ascendancies, point budget, and every keystone's point cost from each start, optionally sorted by one class. |
| `tree_node` | One passive tree node by name or ID, small nodes included: stats as a class reads them, cost from each start, nearest notables and keystones, gating, anoint recipe. |
| `tree_path` | Point cost to reach targets from a class or an allocated build, the order, each target's marginal cost and band (adjacent, nearby, detour, across the tree), what the path passes, and targets that cannot be pathed. |
| `tree_nearby` | Notables and keystones reachable within N points of a build, filterable by a stat or theme (`minion`, `energy shield`). |
| `tree_build` | A summary of a poe2db passive tree share link: points used, keystones and the distances between them, notables, themes. |

Every tool takes `format: "json"` for structured output instead of Markdown. `get_entity` on a passive or keystone adds a line with its cost from each class start. The tree tools accept a build as `allocated`: node names (connected to the start by their shortest paths), node IDs, or a poe2db share link. Costs are shortest paths by point count, not judgements of value.

## Command line

The same lookups run from the shell, which helps when debugging what the model sees. Add `--json` to any lookup for structured output.

```bash
bin/poe2db-mcp search "chaos inoc"
bin/poe2db-mcp get Comet
bin/poe2db-mcp section Comet "Level Effect" --offset 10 --limit 5
bin/poe2db-mcp category Quarterstaves
bin/poe2db-mcp tree overview --class Witch
bin/poe2db-mcp tree node "Chaos Inoculation"
bin/poe2db-mcp tree path --class Witch "Chaos Inoculation" "Eldritch Battery"
bin/poe2db-mcp tree nearby --class Witch --allocated "Eldritch Battery" --kind keystone
bin/poe2db-mcp tree build https://poe2db.tw/us/passive-skill-tree/<code>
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
| `make check` | `go vet`, pinned golangci-lint, and all offline tests: parser facts and golden files, index discovery and ranking, fetch cache/retry/rate limit/conditional GET, passive tree graph facts and share links, MCP integration over in-memory transports, token budgets, CLI exit codes | Only to download tools |
| `make live` | Drift check: the real site still yields the index, Comet's Level Effect, Exalted Orb's category, and a passive tree with more than 30 keystones where a Witch reaches Chaos Inoculation in 10–30 points | poe2db.tw |
| `make inspect` | `tools/list` through the MCP Inspector in the modern and legacy protocol eras | npm |
| `make eval` | 16 end-to-end questions through `claude -p` with only this server: each answer must call a poe2db tool, contain the expected facts, and cite poe2db.tw. `RUN=<id>` runs a subset. | poe2db.tw, Claude |

When `make live` fails, the site's markup changed: run `make fixtures` to refresh `testdata/site`, fix the parser if needed, and `make golden` to accept intended output changes after reviewing the diff. `go run ./tools/fixtures -pages=false` refreshes only the passive tree fixtures (the tree page, its canvas script, and the tree JSON stripped to about 1.3 MB).

CI ([.github/workflows/ci.yml](.github/workflows/ci.yml)) runs the race-enabled tests, golangci-lint, a `go mod tidy` check, govulncheck and a GoReleaser snapshot build on every pull request and push to `main`. A weekly job runs `make live`, so markup drift shows up before users hit it.

### Releases

Releases are automated with [release-please](https://github.com/googleapis/release-please) and [GoReleaser](https://goreleaser.com/), driven by [Conventional Commits](https://www.conventionalcommits.org/):

1. Merge `feat:`, `fix:` and other conventional commits to `main`.
2. release-please keeps a release pull request open that bumps the version and updates [CHANGELOG.md](CHANGELOG.md). Before 1.0, `feat:` bumps the minor version and `fix:` the patch; a breaking change (`feat!:`) bumps the minor.
3. Merging that pull request tags `vX.Y.Z` and creates the GitHub release; GoReleaser then attaches binaries for Linux, macOS and Windows (amd64 and arm64) and `checksums.txt`.

The version is never written in the source: release binaries get it from a linker flag, `go install ...@vX.Y.Z` and `go build` in a checkout from Go's build info, and anything else reports `dev`.

How a request flows: `internal/index` finds the site's hashed search-index file (page → `poedb_header.<hash>.js` → `autocompletecb_us.<hash>.json`; the `cb` file is PoE2, the plain one is PoE1), `internal/fetch` gets pages politely, `internal/parse` turns HTML into a card plus titled sections, `internal/render` writes budgeted Markdown, and `internal/server` exposes it as MCP tools. The passive tree is `internal/tree`: it finds the current version through the tree page's `passive-skill-tree-canvas.<hash>.js` (`poe2version`), loads `/data/passive-skill-tree/<version>/data_us.json` on the first tree call (cached, then revalidated with a conditional GET), and answers with breadth-first searches over the graph.

## License

MIT: see [LICENSE](LICENSE). The poe2db.tw pages and data under `testdata/` are not covered by it; see [testdata/NOTICE.md](testdata/NOTICE.md).

This project is not affiliated with or endorsed by poe2db.tw or Grinding Gear Games. Path of Exile is a trademark of Grinding Gear Games.

## Sources
- [Model Context Protocol - Build an MCP server](https://modelcontextprotocol.io/docs/2026-07-28/develop/build-server#best-practices-8)
- [poe2db](https://poe2db.tw/)
