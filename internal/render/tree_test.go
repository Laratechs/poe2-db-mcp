package render_test

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Laratechs/poe2-db-mcp/internal/render"
	"github.com/Laratechs/poe2-db-mcp/internal/sitetest"
	"github.com/Laratechs/poe2-db-mcp/internal/tree"
)

var (
	treeOnce sync.Once
	treeG    *tree.Graph
	treeErr  error
)

func fixtureTree(t *testing.T) *tree.Graph {
	t.Helper()
	treeOnce.Do(func() {
		var b []byte
		b, treeErr = os.ReadFile(filepath.Join(sitetest.Dir(), "data", "passive-skill-tree", "1.0", "data_us.json"))
		if treeErr == nil {
			treeG, treeErr = tree.Parse(b, "1.0")
		}
	})
	if treeErr != nil {
		t.Fatal(treeErr)
	}
	return treeG
}

var treeMeta = render.TreeMeta{Version: "1.0", FetchedAt: fetchedAt}

func build(t *testing.T, g *tree.Graph, class string) *tree.Build {
	t.Helper()
	c, a, err := g.FindClass(class)
	if err != nil {
		t.Fatal(err)
	}
	return &tree.Build{Class: c, Ascendancy: a}
}

func pathTo(t *testing.T, g *tree.Graph, b *tree.Build, names ...string) *tree.PathReport {
	t.Helper()
	var ts []tree.Target
	for _, n := range names {
		ids, _, err := g.Find(n, nil)
		if err != nil {
			t.Fatal(err)
		}
		ts = append(ts, tree.Target{Query: n, IDs: ids})
	}
	r, err := g.PlanPath(b, ts, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func nodeReports(t *testing.T, g *tree.Graph, name string, b *tree.Build) []tree.NodeReport {
	t.Helper()
	ids, _, err := g.Find(name, nil)
	if err != nil {
		t.Fatal(err)
	}
	var rs []tree.NodeReport
	for _, id := range ids {
		rs = append(rs, g.Describe(id, b))
	}
	return rs
}

// budget checks an output's size against the plan's token budgets.
func budget(t *testing.T, name, out string, max int) {
	t.Helper()
	if len(out) > max {
		t.Errorf("%s: %d chars, want <= %d", name, len(out), max)
	}
}

func TestTreeGolden(t *testing.T) {
	g := fixtureTree(t)
	none := &tree.Build{}

	out := render.TreeOverview(g.Overview(nil), treeMeta)
	golden(t, "tree_overview", out)
	budget(t, "overview", out, 4000)

	ci := nodeReports(t, g, "Chaos Inoculation", none)
	ci[0].Page = "https://poe2db.tw/us/Chaos_Inoculation"
	out = render.TreeNode(ci, "", treeMeta)
	golden(t, "tree_node_Chaos_Inoculation", out)
	budget(t, "node keystone", out, 2000)

	out = render.TreeNode(nodeReports(t, g, "Devastation", none), "", treeMeta)
	golden(t, "tree_node_Devastation", out)
	budget(t, "node duplicate name", out, 2500)

	out = render.TreeNode(nodeReports(t, g, "Heat of the Forge", none), "", treeMeta)
	golden(t, "tree_node_Heat_of_the_Forge", out)

	witch := build(t, g, "Witch")
	out = render.TreeNode(nodeReports(t, g, "Spell Damage", witch)[:1], "Witch", treeMeta)
	golden(t, "tree_node_Spell_Damage_Witch", out)

	out = render.TreePath(pathTo(t, g, witch, "Chaos Inoculation"), treeMeta)
	golden(t, "tree_path_Witch_CI", out)
	budget(t, "path single", out, 2000)

	out = render.TreePath(pathTo(t, g, witch, "Chaos Inoculation", "Eldritch Battery"), treeMeta)
	golden(t, "tree_path_Witch_CI_EB", out)
	budget(t, "path several", out, 2000)

	out = render.TreePath(pathTo(t, g, witch, "Bastion of Light", "Heat of the Forge", "Iron Reflexes"), treeMeta)
	golden(t, "tree_path_unreachable", out)
	budget(t, "path unreachable", out, 2000)

	hits, nearest := g.Nearby(witch, witch.Sources(), 8, tree.Matcher(nil, "minion"))
	out = render.TreeNearby(tree.NearbyReport{From: "the Witch/Sorceress start", Within: 8, Kinds: []tree.Kind{tree.Notable, tree.Keystone},
		Query: "minion", Hits: hits, Total: len(hits), Next: -1, Nearest: nearest}, treeMeta)
	golden(t, "tree_nearby_Witch_minion", out)

	b := build(t, g, "Witch")
	b.Allocated = map[int]bool{}
	for _, id := range pathTo(t, g, b, "Chaos Inoculation", "Eldritch Battery").Nodes {
		b.Allocated[id] = true
	}
	out = render.TreeBuild(g.Summarize(b, 0, 0), "", treeMeta)
	golden(t, "tree_build_Witch_CI_EB", out)
}
