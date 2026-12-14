# Implementation Plan

This plan delivers the [PRD](prd.md): a local MCP server that Claude Code can call to answer Path of Exile 2 questions from [poe2db.tw](https://poe2db.tw/) data, with small, token-efficient outputs and a search index.

## What poe2db.tw gives us (checked 2026-12-14)

- **A search index already exists.** The site's search box loads `https://cdn.poe2db.tw/json/autocompletecb_us.<hash>.json`. It is about 680 KB, has 7,782 entries in 69 categories, and is served `immutable`. Each entry looks like `{"label": "Comet", "value": "Comet", "desc": "Skill Gems", "class": "gemitem"}`, where `value` is the page slug (`/us/Comet`) and `desc` is the category.
- **The hash in that filename changes when the site deploys.** The mapping lives in `https://cdn.poe2db.tw/js/poedb_header.<hash>.js`, and that script's own hash comes from a `<script src>` on any page. So the server finds the index in three steps: page → header script → JSON.
- **Watch the prefix.** `autocomplete_us.*.json` without the `cb` prefix, on `cdn.poedb.tw`, is Path of Exile 1 data. Only the `cb` file on `cdn.poe2db.tw` is PoE2.
- **Pages are large but regular.** They range from 80 KB to 1.4 MB (`/us/Ingenuity` is 1.37 MB). Each page has:
  - one `.newItemPopup` block with the item card: name, type, properties, requirements, implicit and explicit mods, description and flavour text.
  - Bootstrap tab panes made of cards whose header reads `Title /count`, for example `Level Effect /30`, `Supported By /199` or `Quarterstaves Item /39`. Each card usually holds a `<table>`.
- **The token saving is large.** The Comet item card is about 900 characters of text, while the full page is 255 KB.
- **robots.txt** only disallows `/*/marked` and `/*/markdown_history`.

## Decisions

| Topic | Choice | Why |
|---|---|---|
| Language | Go, using the official `github.com/modelcontextprotocol/go-sdk` | It builds to one static binary for `claude mcp add`, and Go 1.27 is already installed. The SDK has in-memory transports for testing. TypeScript (`@modelcontextprotocol/server`) works too if you prefer it. |
| HTML parsing | `github.com/PuerkitoBio/goquery` | CSS selectors match the site's class-based markup. |
| Transport | stdio | Claude Code runs the server locally. Logs go to stderr only, because stdout carries JSON-RPC. |
| Locale | `us` (English) only | Keeps the scope small. Locale becomes a config value later. |
| Data ownership | Fetch on demand and cache. Never crawl in bulk. | The PRD's non-goal is building our own dataset, and the site is a community resource. |

## Architecture

```
cmd/poe2db-mcp/        main: `serve` (default) plus debug subcommands
internal/fetch/        HTTP client: User-Agent, 1 req/s limit, disk cache, retries
internal/index/        find, load and search the autocomplete index
internal/parse/        HTML → Entity (pure function, golden-tested)
internal/render/       Entity → compact Markdown within a character budget
internal/server/       MCP tool registration and handlers
testdata/              saved HTML/JS/JSON fixtures and golden outputs
```

**fetch.** An `http.Client` that sends a User-Agent naming this project and allows at most 1 request per second to the site. It caches responses on disk under `$XDG_CACHE_HOME/poe2db-mcp`: pages for 6 hours (`POE2DB_CACHE_TTL`), and the hashed header script and index forever, since their names change with their content. It retries 5xx responses with backoff and does not retry 4xx. The base URL is injectable so tests can point it at `httptest`.

**index.** `Discover()` finds the current index file as described above. `Search(query, category, limit)` normalizes text (case, punctuation, apostrophes) and ranks matches in this order: exact match, then prefix, then word prefix, then substring, then typo-tolerant match (edit distance ≤ 2 on short queries). `Categories()` returns each category with its entry count.

**parse.** `Parse(html []byte, slug string) (Entity, error)`, where:

```go
type Entity struct {
    Name, Slug, URL, Category string
    Card     ItemCard       // from .newItemPopup: type line, properties, requirements, mods, description, flavour
    Sections []SectionInfo  // card-header title, declared count, tab id
}
type Section struct{ Title string; Columns []string; Rows [][]string; Total int }
```

The parser strips scripts, ads and tooltip markup, and keeps text values such as `(212 — 787)`.

**render.** Turns an entity into short Markdown: a header line, the item card, then a list of sections with row counts. Tables become pipe tables, truncated to a row or character budget with a "N more rows, use offset" note. Every output ends with `Source: https://poe2db.tw/us/<slug> (fetched <time>)`.

## MCP tools

| Tool | Input | Output |
|---|---|---|
| `search` | `query`, `category?`, `limit?` (default 10) | Ranked list of name, category and slug. With no matches, the closest names. |
| `get_entity` | `name` (name or slug) | Item card plus the list of available sections. If the name is not an exact match, it is resolved through `search` and the output says so. |
| `get_section` | `name`, `section`, `offset?`, `limit?` (default 25) | One table, paginated. For example Comet `Level Effect` or Quarterstaves `Quarterstaves Item`. |
| `list_categories` | none | The 69 categories with their counts. |
| `list_category` | `category`, `offset?`, `limit?` | The entries in one category, taken from the index without fetching any pages. |

Every tool has `readOnlyHint: true` and a clear description. The server's `instructions` tell the model to search first, cite the source URL, and say when poe2db.tw has no answer rather than guess. Errors come back as `isError` results with an actionable message, for example `No entity "Commet". Did you mean: Comet (Skill Gems)?`.

Debug subcommands reuse the same code with `--json` output, so they can be piped or scripted: `poe2db-mcp search comet`, `poe2db-mcp get Comet`, `poe2db-mcp section Comet "Level Effect"`, `poe2db-mcp index refresh`, `poe2db-mcp cache clear`.

## Verification

Each layer gets a check that runs without the network, plus one opt-in check against the live site.

1. **Parser golden tests.** Fixtures in `testdata/pages/` for Comet (skill gem), Ingenuity (unique), Exalted_Orb (currency), Quarterstaves (category), Sorceress (class) and Keystone (wiki-style page). Each fixture's rendered output is compared with `testdata/golden/*.md`, and `go test ./... -update` regenerates them. Assertions also check specific facts, for example that Comet's cast time is `2.40 sec` and that the Level Effect section has 30 rows.
2. **Index tests.** Discovery runs against a fixture page, header JS and JSON. A test confirms the PoE1 `autocomplete_us` file is never chosen. Search ranking is covered by table-driven cases: `comet` → Comet first, `exalt` → Exalted Orb, `chaos inoc` → Chaos Inoculation, `commet` → Comet.
3. **Fetch tests.** These use `httptest` to cover cache hits and misses, TTL expiry, the rate limiter, 404 handling, 5xx retry, and the User-Agent header.
4. **MCP integration tests.** The go-sdk in-memory transports connect a real client session to the server, which fetches from an `httptest` server serving the fixtures. These tests check `tools/list` and the input schemas, call every tool, and assert the content, `isError` handling and the source line.
5. **Token budget tests.** Each fixture's `get_entity` output must stay under a set size, for example 3 KB, and the test logs the compression ratio against the raw HTML size.
6. **Live drift check.** `go test -tags live ./...` runs only when you ask for it and hits poe2db.tw. It checks invariants rather than exact text: discovery succeeds, the index has more than 5,000 entries, Comet has a `Level Effect` section, Exalted Orb is `Stackable Currency`. A failure means the site's markup changed and the fixtures need to be refreshed (`make fixtures`).
7. **Protocol check.** `npx @modelcontextprotocol/inspector --cli ./bin/poe2db-mcp --method tools/list`, run in both the `modern` and `legacy` protocol eras.
8. **Claude Code end-to-end evals.** `evals/prompts.json` holds 12 questions with the facts each answer must contain, for example "What support gems are recommended for Comet?" and "What does Ingenuity do and what level does it need?". `make eval` (`tools/eval`) runs each question with `claude -p --mcp-config .mcp.json --strict-mcp-config --output-format stream-json`, with web and file tools disabled, and checks two things: that a poe2db tool was called, and that the expected facts and the source URL appear in the answer.

`make check` runs steps 1 to 5 plus `go vet` and `golangci-lint`. Steps 6 to 8 are manual or nightly.

## Using it from Claude Code

```bash
go build -o bin/poe2db-mcp ./cmd/poe2db-mcp
claude mcp add poe2db -- "$PWD/bin/poe2db-mcp"
```

A checked-in `.mcp.json` registers the server for this repository, and `README.md` documents the user-scope command shown above.

## Milestones

Each milestone ends green on `make check`.

1. **Skeleton.** Go module, `serve` with a stub `search` tool, Makefile, Inspector `tools/list` passes, server registered in Claude Code.
2. **Index and search.** Discovery, ranking, `search`, `list_categories`, `list_category`, and test layers 2 to 4.
3. **Entity parsing.** Item card parser, `get_entity`, golden fixtures, token budget tests.
4. **Sections.** Card and table parsing, `get_section` with pagination, fuzzy section-name matching.
5. **Hardening.** Disk cache TTLs, retries, live drift test, `make fixtures`, eval set, README.

## Considerations

- The cache TTL should be shorter, default is 24 hours, with `cache clear` available.
- No other locales are in scope, and POE1 is also out of scope. 
- Output plain Markdown tables, which models read cheaply. Offer an option for --json that can be used to output the data as JSON.

## Status (2026-12-14)

All five milestones are implemented. Decisions taken while building:

- **Cache TTL** defaults to 6 hours, configurable with `POE2DB_CACHE_TTL`; `cache clear` and `index refresh` force fresh data.
- **JSON output**: every tool takes `format: "json"`, and every CLI lookup takes `--json`.
- **Evals** are JSON (`evals/prompts.json`) to avoid a YAML dependency. Each expected fact is a list of accepted phrasings.
- **Unindexed pages**: some pages (e.g. `Keystone`) have no index entry. `get_entity` tries a strong index match first, then the name as a page, then a fuzzy match.
- **Section parsing**: a card body can be a table, several tables (merged into Group/Entry rows), a mod list (`.mod-title`), or a list of entries (`.col`). The reading whose size is closest to the header's `/count` wins. Tables inside hidden `.modal` dialogs are ignored, and identical cards repeated in several tabs are kept once.
