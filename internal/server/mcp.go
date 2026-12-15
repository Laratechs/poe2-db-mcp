package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Laratechs/poe2-db-mcp/internal/render"
	"github.com/Laratechs/poe2-db-mcp/internal/version"
)

// Name identifies the server to clients.
const Name = "poe2db"

// Version is this build's version, as clients and `poe2db-mcp version` see it.
var Version = version.String()

// Instructions tell the model how to use the tools.
const Instructions = `Path of Exile 2 game data from poe2db.tw: items, uniques, skill and support gems, passives, keystones, currency, mechanics.

How to use:
1. Use search to find the exact name of something (it ranks fuzzy matches and accepts a category filter). list_categories and list_category browse the index without fetching pages.
2. Use get_entity for an entity's item card (stats, requirements, mods, description) and the list of its page's sections.
3. Use get_section for the rows of one section, such as a gem's "Level Effect", "Supported By" or "Recommended Support Gems", or a unique's "Version history". Page through long sections with offset.

Passive tree locality (where a node sits, what it costs):
4. tree_overview maps the tree: class starts, ascendancies, budget, and every keystone's point cost from each start.
5. tree_node shows one node (stats as the class reads them, cost from each start, nearest notables and keystones). tree_path costs targets from a class or an allocated build (names, node IDs or a poe2db share link) and lists what the path passes. tree_nearby lists what is cheap to reach from a build, filtered by kind or by a stat/theme such as "minion". tree_build summarises a share link.
Whenever you recommend a passive, notable or keystone for a build, or judge whether one fits a build ("is X a good addition?"), call tree_path from the build's class and allocated nodes first, report the point cost, and say plainly when it is across the tree from the build (more than 20 points). A node can fit a build's theme and still be too far to be worth taking. Costs are shortest paths by point count, not judgements of value.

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

// TreeOverviewArgs is the input of tree_overview.
type TreeOverviewArgs struct {
	Class  string `json:"class,omitempty" jsonschema:"sort keystones by point cost from this class's start, e.g. Witch"`
	Format string `json:"format,omitempty" jsonschema:"output form: markdown (default, compact) or json (structured)"`
}

// TreeNodeArgs is the input of tree_node.
type TreeNodeArgs struct {
	Name   string `json:"name" jsonschema:"node name or node ID, e.g. Chaos Inoculation, Eldritch Battery or Spell Damage"`
	Class  string `json:"class,omitempty" jsonschema:"character class (e.g. Witch) or ascendancy (e.g. Lich, Infernalist); some nodes read differently per class"`
	Format string `json:"format,omitempty" jsonschema:"output form: markdown (default, compact) or json (structured)"`
}

// TreePathArgs is the input of tree_path.
type TreePathArgs struct {
	Class     string   `json:"class,omitempty" jsonschema:"character class (e.g. Witch) or ascendancy (e.g. Lich, Infernalist); required unless allocated holds a share link"`
	Targets   []string `json:"targets" jsonschema:"nodes to reach: names or node IDs, e.g. [\"Chaos Inoculation\", \"Eldritch Battery\"]"`
	Allocated []string `json:"allocated,omitempty" jsonschema:"nodes the build already has: names (connected to the start by their shortest paths), node IDs, or one poe2db tree share link (https://poe2db.tw/us/passive-skill-tree/...), which also sets the class"`
	Points    int      `json:"points,omitempty" jsonschema:"passive point budget (default 123)"`
	Format    string   `json:"format,omitempty" jsonschema:"output form: markdown (default, compact) or json (structured)"`
}

// TreeNearbyArgs is the input of tree_nearby.
type TreeNearbyArgs struct {
	Class     string   `json:"class,omitempty" jsonschema:"character class (e.g. Witch) or ascendancy (e.g. Lich); searches from its start when allocated is empty"`
	Allocated []string `json:"allocated,omitempty" jsonschema:"nodes the build already has: names (connected to the start by their shortest paths), node IDs, or one poe2db tree share link (https://poe2db.tw/us/passive-skill-tree/...), which also sets the class"`
	Within    int      `json:"within,omitempty" jsonschema:"maximum marginal cost in points (default 10)"`
	Kind      string   `json:"kind,omitempty" jsonschema:"node kinds, comma-separated: notable, keystone, jewel socket, small, attribute (default notable,keystone)"`
	Query     string   `json:"query,omitempty" jsonschema:"only nodes whose name, stats or theme tag match, e.g. minion, energy shield, fire"`
	Offset    int      `json:"offset,omitempty" jsonschema:"first result to return, from 0 (default 0)"`
	Limit     int      `json:"limit,omitempty" jsonschema:"maximum results, 1-100 (default 15)"`
	Format    string   `json:"format,omitempty" jsonschema:"output form: markdown (default, compact) or json (structured)"`
}

// TreeBuildArgs is the input of tree_build.
type TreeBuildArgs struct {
	Link   string `json:"link" jsonschema:"a poe2db passive tree share link: https://poe2db.tw/us/passive-skill-tree/<code>, or just the code"`
	Points int    `json:"points,omitempty" jsonschema:"passive point budget (default 123)"`
	Format string `json:"format,omitempty" jsonschema:"output form: markdown (default, compact) or json (structured)"`
}

func treeOut(r *TreeResult, format string) (*mcp.CallToolResult, any, error) {
	if isJSON(format) {
		return jsonResult(r)
	}
	return text(r.Markdown), nil, nil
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

	mcp.AddTool(s, tool("tree_overview", "Map the Path of Exile 2 passive tree",
		"Map of the passive skill tree: class starts (shared by class pairs), ascendancies, point budget, and every keystone's point cost from each class start. With class, keystones are sorted by cost from that class. The cheapest way to get your bearings before costing a build."),
		func(ctx context.Context, _ *mcp.CallToolRequest, in TreeOverviewArgs) (*mcp.CallToolResult, any, error) {
			r, err := svc.TreeOverview(ctx, in.Class)
			if err != nil {
				return nil, nil, err
			}
			return treeOut(r, in.Format)
		})

	mcp.AddTool(s, tool("tree_node", "Get a passive tree node",
		"One passive tree node by name or ID (including small nodes such as Spell Damage that have no poe2db page): kind, stats as the given class reads them, ascendancy, gating, anoint recipe, point cost from each class start, and the nearest notables, keystones and jewel sockets. Repeated names list every node."),
		func(ctx context.Context, _ *mcp.CallToolRequest, in TreeNodeArgs) (*mcp.CallToolResult, any, error) {
			r, err := svc.TreeNode(ctx, in.Name, in.Class)
			if err != nil {
				return nil, nil, err
			}
			return treeOut(r, in.Format)
		})

	mcp.AddTool(s, tool("tree_path", "Cost passive tree targets for a build",
		"Point cost to reach passive tree targets from a class start or an allocated build: total points against the budget, the order to take them, each target's marginal cost and band (adjacent ≤5, nearby 6-10, detour 11-20, across the tree >20), and what each path passes (notables, keystones, attribute nodes, themes). Lists targets that cannot be pathed (anoint-only, gated, another ascendancy) with the reason. Use before recommending a passive for a build."),
		func(ctx context.Context, _ *mcp.CallToolRequest, in TreePathArgs) (*mcp.CallToolResult, any, error) {
			r, err := svc.TreePath(ctx, TreePathInput{Class: in.Class, Targets: in.Targets, Allocated: in.Allocated, Points: in.Points})
			if err != nil {
				return nil, nil, err
			}
			return treeOut(r, in.Format)
		})

	mcp.AddTool(s, tool("tree_nearby", "Find passives near a build",
		"Notables and keystones (or other kinds) reachable within a number of points from a class start or an allocated build, cheapest first, with their stats. Filter by a stat or theme such as minion, energy shield or fire. Answers what to pick up near a build, or where the nearest cluster of a theme is. Paginated."),
		func(ctx context.Context, _ *mcp.CallToolRequest, in TreeNearbyArgs) (*mcp.CallToolResult, any, error) {
			r, err := svc.TreeNearby(ctx, TreeNearbyInput{Class: in.Class, Allocated: in.Allocated, Within: in.Within,
				Kind: in.Kind, Query: in.Query, Offset: in.Offset, Limit: in.Limit})
			if err != nil {
				return nil, nil, err
			}
			return treeOut(r, in.Format)
		})

	mcp.AddTool(s, tool("tree_build", "Summarise a passive tree build link",
		"Summarise a poe2db passive tree share link: class and ascendancy, points used against the budget, keystones and the distances between them, notables, theme histogram, and nodes not connected to the start."),
		func(ctx context.Context, _ *mcp.CallToolRequest, in TreeBuildArgs) (*mcp.CallToolResult, any, error) {
			if strings.TrimSpace(in.Link) == "" {
				return nil, nil, fmt.Errorf("link is empty; give a poe2db passive tree share link")
			}
			r, err := svc.TreeBuild(ctx, "", []string{in.Link}, in.Points)
			if err != nil {
				return nil, nil, err
			}
			return treeOut(r, in.Format)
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
