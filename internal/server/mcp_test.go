package server_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Laratechs/poe2-db-mcp/internal/server"
	"github.com/Laratechs/poe2-db-mcp/internal/sitetest"
)

// connect starts the MCP server against the fake site and returns a
// connected client session.
func connect(t *testing.T) (*mcp.ClientSession, *sitetest.Site) {
	t.Helper()
	site := sitetest.New(t)
	svc := server.NewService(site.Client(t), time.Hour)
	srv := server.NewMCPServer(svc, nil)

	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs, site
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: protocol error: %v", name, err)
	}
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String(), res.IsError
}

func mustCall(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	out, isErr := call(t, cs, name, args)
	if isErr {
		t.Fatalf("%s(%v) returned an error: %s", name, args, out)
	}
	return out
}

func contains(t *testing.T, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("output lacks %q:\n%s", w, out)
		}
	}
}

func TestInitializeAndListTools(t *testing.T) {
	cs, _ := connect(t)
	init := cs.InitializeResult()
	if init.ServerInfo.Name != server.Name || !strings.Contains(init.Instructions, "cite the Source URL") {
		t.Errorf("initialize: info=%+v instructions=%q", init.ServerInfo, init.Instructions)
	}

	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not marked read-only", tool.Name)
		}
		if tool.Description == "" {
			t.Errorf("%s has no description", tool.Name)
		}
	}
	slices.Sort(names)
	if want := []string{"get_entity", "get_section", "list_categories", "list_category", "search",
		"tree_build", "tree_nearby", "tree_node", "tree_overview", "tree_path"}; !slices.Equal(names, want) {
		t.Fatalf("tools = %v, want %v", names, want)
	}

	schema := func(name string) map[string]any {
		for _, tool := range res.Tools {
			if tool.Name == name {
				b, _ := json.Marshal(tool.InputSchema)
				var m map[string]any
				_ = json.Unmarshal(b, &m)
				return m
			}
		}
		return nil
	}
	path := schema("tree_path")
	if req, _ := path["required"].([]any); len(req) != 1 || req[0] != "targets" {
		t.Errorf("tree_path required = %v, want [targets]", req)
	}
	if props, _ := path["properties"].(map[string]any); props["allocated"] == nil || props["class"] == nil || props["points"] == nil {
		t.Errorf("tree_path schema properties = %v", props)
	}
	if !strings.Contains(init.Instructions, "tree_path") {
		t.Error("instructions do not mention tree_path")
	}

	sec := schema("get_section")
	req, _ := sec["required"].([]any)
	if len(req) != 2 || !slices.Contains(req, any("name")) || !slices.Contains(req, any("section")) {
		t.Errorf("get_section required = %v, want [name section]", req)
	}
	props, _ := sec["properties"].(map[string]any)
	for _, p := range []string{"name", "section", "offset", "limit", "format"} {
		if _, ok := props[p]; !ok {
			t.Errorf("get_section schema lacks %q", p)
		}
	}
}

func TestSearchTool(t *testing.T) {
	cs, _ := connect(t)
	out := mustCall(t, cs, "search", map[string]any{"query": "commet"})
	contains(t, out, "- Comet (Skill Gems) — slug Comet")

	out = mustCall(t, cs, "search", map[string]any{"query": "quarterstaff", "category": "quarterstaves", "limit": 3})
	contains(t, out, `in Quarterstaves`, "Long Quarterstaff")
	if n := strings.Count(out, "\n- "); n != 3 {
		t.Errorf("%d results, want 3:\n%s", n, out)
	}

	out = mustCall(t, cs, "search", map[string]any{"query": "zzzqqq"})
	contains(t, out, "No matches")

	out, isErr := call(t, cs, "search", map[string]any{"query": "comet", "category": "Skill Gem"})
	if !isErr {
		t.Fatalf("unknown category was not an error: %s", out)
	}
	contains(t, out, "Did you mean", "Skill Gems")

	out = mustCall(t, cs, "search", map[string]any{"query": "exalted", "format": "json"})
	var r server.SearchResult
	if err := json.Unmarshal([]byte(out), &r); err != nil || len(r.Matches) == 0 || r.Matches[0].Slug != "Exalted_Orb" {
		t.Errorf("json search: err=%v result=%+v", err, r)
	}
}

func TestGetEntityTool(t *testing.T) {
	cs, _ := connect(t)
	out := mustCall(t, cs, "get_entity", map[string]any{"name": "Comet"})
	contains(t, out, "# Comet", "Skill Gems · Spell", "Cast Time: 2.40 sec",
		"- Level Effect (30 rows)", "Source: https://poe2db.tw/us/Comet (fetched ")
	if len(out) > 3000 {
		t.Errorf("get_entity output is %d chars", len(out))
	}

	out = mustCall(t, cs, "get_entity", map[string]any{"name": "exalted orb"})
	contains(t, out, "# Exalted Orb", "Augments a Rare item")

	// A misspelling resolves to the best match and says so.
	out = mustCall(t, cs, "get_entity", map[string]any{"name": "ingenuty"})
	contains(t, out, "# Ingenuity", `"ingenuty" is not an exact name`)

	// A page with no index entry is fetched by slug.
	out = mustCall(t, cs, "get_entity", map[string]any{"name": "Keystone"})
	contains(t, out, "# Keystone", "Keystone Passive (38 entries)")
	if strings.Contains(out, "not an exact name") {
		t.Errorf("Keystone was resolved by fuzzy search instead of its page:\n%s", out)
	}

	out = mustCall(t, cs, "get_entity", map[string]any{"name": "Comet", "format": "json"})
	var r server.EntityResult
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.Page.Card.Name != "Comet" || r.URL != "https://poe2db.tw/us/Comet" {
		t.Errorf("json entity: err=%v url=%q", err, r.URL)
	}
}

func TestGetEntityErrors(t *testing.T) {
	cs, _ := connect(t)
	out, isErr := call(t, cs, "get_entity", map[string]any{"name": "Xqzvbnm Wplkj"})
	if !isErr {
		t.Fatalf("nonsense name was not an error: %s", out)
	}
	contains(t, out, `no entity "Xqzvbnm Wplkj"`)

	out, isErr = call(t, cs, "get_entity", map[string]any{"name": "  "})
	if !isErr || !strings.Contains(out, "name is empty") {
		t.Errorf("blank name: isErr=%v out=%s", isErr, out)
	}

	// The input schema rejects a missing required argument.
	if _, isErr := call(t, cs, "get_entity", map[string]any{}); !isErr {
		t.Error("missing name was not an error")
	}
}

func TestGetSectionTool(t *testing.T) {
	cs, _ := connect(t)
	out := mustCall(t, cs, "get_section", map[string]any{"name": "Comet", "section": "level effect", "limit": 3})
	contains(t, out, "# Comet — Level Effect", "Rows 1–3 of 30", "offset=3",
		"| Level | Requires Level | Int | Mana |", "| 11 | 41 | 74 | 67 |", "Source: https://poe2db.tw/us/Comet")

	out = mustCall(t, cs, "get_section", map[string]any{"name": "Comet", "section": "Supported By", "offset": 195})
	contains(t, out, "Rows 196–199 of 199")
	if strings.Contains(out, "offset=") {
		t.Errorf("last page offers more rows:\n%s", out)
	}

	out, isErr := call(t, cs, "get_section", map[string]any{"name": "Comet", "section": "Nonexistent Thing"})
	if !isErr {
		t.Fatalf("unknown section was not an error: %s", out)
	}
	contains(t, out, "Its sections are:", "Level Effect", "Supported By")

	out = mustCall(t, cs, "get_section", map[string]any{"name": "Comet", "section": "Level Effect", "offset": 28, "format": "json"})
	var r server.SectionResult
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	if r.Total != 30 || r.Offset != 28 || len(r.Section.Rows) != 2 || r.Next != -1 || r.Section.Rows[1][0] != "40" {
		t.Errorf("json section: total=%d offset=%d rows=%v next=%d", r.Total, r.Offset, r.Section.Rows, r.Next)
	}
}

func TestCategoryTools(t *testing.T) {
	cs, site := connect(t)
	out := mustCall(t, cs, "list_categories", nil)
	contains(t, out, "# Categories (69)", "- Passive (1529)", "- Unique (527)")

	before := site.Requests.Load()
	out = mustCall(t, cs, "list_category", map[string]any{"category": "quarterstaves", "limit": 5})
	contains(t, out, "# Quarterstaves", "Entries 1–5 of 37", "offset=5", "- Aegis Quarterstaff")
	if site.Requests.Load() != before {
		t.Error("list_category fetched pages; it should use the index only")
	}

	out, isErr := call(t, cs, "list_category", map[string]any{"category": "Quarterstaff"})
	if !isErr || !strings.Contains(out, "Did you mean: Quarterstaves") {
		t.Errorf("near-miss category: isErr=%v out=%s", isErr, out)
	}
}

func TestPagesAreCached(t *testing.T) {
	cs, site := connect(t)
	mustCall(t, cs, "get_entity", map[string]any{"name": "Comet"})
	n := site.Requests.Load()
	mustCall(t, cs, "get_entity", map[string]any{"name": "Comet"})
	mustCall(t, cs, "get_section", map[string]any{"name": "Comet", "section": "Level Effect"})
	if site.Requests.Load() != n {
		t.Errorf("repeat lookups made %d more requests, want 0", site.Requests.Load()-n)
	}
}
