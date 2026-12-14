package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Laratechs/poe2-db-mcp/internal/render"
)

// Name and Version identify the server to clients.
const (
	Name    = "poe2db"
	Version = "0.1.0"
)

// Instructions tell the model how to use the tools.
const Instructions = `Path of Exile 2 game data from poe2db.tw: items, uniques, skill and support gems, passives, keystones, currency, mechanics.

How to use:
1. Use search to find the exact name of something (it ranks fuzzy matches and accepts a category filter). list_categories and list_category browse the index without fetching pages.
2. Use get_entity for an entity's item card (stats, requirements, mods, description) and the list of its page's sections.
3. Use get_section for the rows of one section, such as a gem's "Level Effect", "Supported By" or "Recommended Support Gems", or a unique's "Version history". Page through long sections with offset.

Ground answers in what these tools return and cite the Source URL they print. If poe2db.tw does not have the answer, say so instead of guessing. Values like (212—787) are ranges across gem levels or item rolls.`

func isJSON(format string) bool { return strings.EqualFold(format, "json") }

// FormatInput is the input of tools that take only a format.
type FormatInput struct {
	Format string `json:"format,omitempty" jsonschema:"output form: markdown (default, compact) or json (structured)"`
}

// SearchInput is the input of the search tool.
type SearchInput struct {
	Query    string `json:"query" jsonschema:"name or part of a name, e.g. comet or chaos inoc; typos are tolerated"`
	Category string `json:"category,omitempty" jsonschema:"only entries in this category, e.g. Unique or Skill Gems (see list_categories)"`
	Limit    int    `json:"limit,omitempty" jsonschema:"maximum results, 1-50 (default 10)"`
	Format   string `json:"format,omitempty" jsonschema:"output form: markdown (default, compact) or json (structured)"`
}

// EntityInput is the input of the get_entity tool.
type EntityInput struct {
	Name   string `json:"name" jsonschema:"entity name or slug, e.g. Comet, Exalted Orb or Exalted_Orb"`
	Format string `json:"format,omitempty" jsonschema:"output form: markdown (default, compact) or json (structured)"`
}

// SectionInput is the input of the get_section tool.
type SectionInput struct {
	Name    string `json:"name" jsonschema:"entity name or slug, as for get_entity"`
	Section string `json:"section" jsonschema:"section title from get_entity, e.g. Level Effect; a unique prefix or words are enough"`
	Offset  int    `json:"offset,omitempty" jsonschema:"first row to return, from 0 (default 0)"`
	Limit   int    `json:"limit,omitempty" jsonschema:"maximum rows, 1-200 (default 25); long rows may return fewer to stay compact"`
	Format  string `json:"format,omitempty" jsonschema:"output form: markdown (default, compact) or json (structured)"`
}

// CategoryInput is the input of the list_category tool.
type CategoryInput struct {
	Category string `json:"category" jsonschema:"category name from list_categories, e.g. Quarterstaves"`
	Offset   int    `json:"offset,omitempty" jsonschema:"first entry to return, from 0 (default 0)"`
	Limit    int    `json:"limit,omitempty" jsonschema:"maximum entries, 1-500 (default 50)"`
	Format   string `json:"format,omitempty" jsonschema:"output form: markdown (default, compact) or json (structured)"`
}

// NewMCPServer returns an MCP server exposing svc's lookups as tools.
func NewMCPServer(svc *Service, opts *mcp.ServerOptions) *mcp.Server {
	if opts == nil {
		opts = &mcp.ServerOptions{}
	}
	if opts.Instructions == "" {
		opts.Instructions = Instructions
	}
	if opts.Capabilities == nil {
		opts.Capabilities = &mcp.ServerCapabilities{}
	}
	s := mcp.NewServer(&mcp.Implementation{Name: Name, Title: "poe2db.tw (Path of Exile 2)", Version: Version}, opts)

	mcp.AddTool(s, tool("search", "Search Path of Exile 2 entities",
		"Search poe2db.tw's index of Path of Exile 2 entities (items, uniques, gems, passives, keystones, currency, mechanics) by name. Returns ranked names, categories and slugs. Use this first when unsure of an exact name."),
		func(ctx context.Context, _ *mcp.CallToolRequest, in SearchInput) (*mcp.CallToolResult, any, error) {
			r, err := svc.Search(ctx, in.Query, in.Category, in.Limit)
			if err != nil {
				return nil, nil, err
			}
			if isJSON(in.Format) {
				return jsonResult(r)
			}
			return text(SearchMarkdown(r)), nil, nil
		})

	mcp.AddTool(s, tool("get_entity", "Get a Path of Exile 2 entity",
		"Get one entity's page from poe2db.tw: its in-game card (properties, requirements, implicit and explicit mods, description) and the titles of the page's sections. Fuzzy names are resolved to the best match, and the output says so."),
		func(ctx context.Context, _ *mcp.CallToolRequest, in EntityInput) (*mcp.CallToolResult, any, error) {
			r, err := svc.Entity(ctx, in.Name)
			if err != nil {
				return nil, nil, err
			}
			if isJSON(in.Format) {
				return jsonResult(r)
			}
			return text(render.Entity(r.Page, r.Meta(), 0)), nil, nil
		})

	mcp.AddTool(s, tool("get_section", "Get a section of a Path of Exile 2 entity's page",
		"Get the rows of one section of an entity's poe2db.tw page, such as a gem's Level Effect table, Supported By list or Recommended Support Gems, an item's mods, or Version history. Paginated: the output says which offset to request next."),
		func(ctx context.Context, _ *mcp.CallToolRequest, in SectionInput) (*mcp.CallToolResult, any, error) {
			r, md, err := svc.Section(ctx, in.Name, in.Section, in.Offset, in.Limit)
			if err != nil {
				return nil, nil, err
			}
			if isJSON(in.Format) {
				return jsonResult(r)
			}
			return text(md), nil, nil
		})

	mcp.AddTool(s, tool("list_categories", "List Path of Exile 2 entity categories",
		"List every category in poe2db.tw's index (Unique, Skill Gems, Support Gems, Passive, Body Armours, ...) with how many entries each holds."),
		func(ctx context.Context, _ *mcp.CallToolRequest, in FormatInput) (*mcp.CallToolResult, any, error) {
			ix, err := svc.Index(ctx)
			if err != nil {
				return nil, nil, err
			}
			cats := ix.Categories()
			if isJSON(in.Format) {
				return jsonResult(cats)
			}
			var b strings.Builder
			fmt.Fprintf(&b, "# Categories (%d)\n\n", len(cats))
			for _, c := range cats {
				fmt.Fprintf(&b, "- %s (%d)\n", c.Category, c.Count)
			}
			fmt.Fprintf(&b, "\nSource: %s/us/ search index\n", "https://poe2db.tw")
			return text(b.String()), nil, nil
		})

	mcp.AddTool(s, tool("list_category", "List the entities in a Path of Exile 2 category",
		"List the entity names in one category of poe2db.tw's index, such as every Quarterstaff base or every Unique. Uses the index only, so it is fast; call get_entity for details."),
		func(ctx context.Context, _ *mcp.CallToolRequest, in CategoryInput) (*mcp.CallToolResult, any, error) {
			r, err := svc.Category(ctx, in.Category, in.Offset, in.Limit)
			if err != nil {
				return nil, nil, err
			}
			if isJSON(in.Format) {
				return jsonResult(r)
			}
			return text(CategoryMarkdown(r)), nil, nil
		})
	return s
}

func tool(name, title, description string) *mcp.Tool {
	open := true
	return &mcp.Tool{
		Name:        name,
		Title:       title,
		Description: description,
		Annotations: &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &open},
	}
}

func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

func jsonResult(v any) (*mcp.CallToolResult, any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, nil, err
	}
	return text(string(b)), nil, nil
}

// SearchMarkdown renders search results.
func SearchMarkdown(r *SearchResult) string {
	var b strings.Builder
	scope := ""
	if r.Category != "" {
		scope = " in " + r.Category
	}
	if len(r.Matches) == 0 {
		fmt.Fprintf(&b, "No matches for %q%s. Try a shorter name, a different spelling, or list_categories.\n", r.Query, scope)
		return b.String()
	}
	fmt.Fprintf(&b, "# Search: %q%s\n\n", r.Query, scope)
	for _, m := range r.Matches {
		fmt.Fprintf(&b, "- %s (%s) — slug %s\n", m.Name, m.Category, m.Slug)
	}
	b.WriteString("\nCall get_entity with a name or slug for details.\n")
	return b.String()
}

// CategoryMarkdown renders a category listing.
func CategoryMarkdown(r *CategoryResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", r.Category)
	if r.Total == 0 {
		b.WriteString("No entries.\n")
		return b.String()
	}
	fmt.Fprintf(&b, "Entries %d–%d of %d.", r.Offset+1, r.Offset+len(r.Entries), r.Total)
	if r.Next >= 0 {
		fmt.Fprintf(&b, " More: call again with offset=%d.", r.Next)
	}
	b.WriteString("\n\n")
	for _, e := range r.Entries {
		fmt.Fprintf(&b, "- %s\n", e.Name)
	}
	return b.String()
}
