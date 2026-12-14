package server_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Laratechs/poe2-db-mcp/internal/server"
	"github.com/Laratechs/poe2-db-mcp/internal/tree"
)

func TestTreeOverviewTool(t *testing.T) {
	cs, _ := connect(t)
	out := mustCall(t, cs, "tree_overview", map[string]any{"class": "Mercenary"})
	contains(t, out, "# Passive tree 1.0", "Budget: 123 passive points and 8 ascendancy points",
		"(sorted by Duelist/Mercenary)", "| Bulwark | 12 |", "Witch/Sorceress: Witch",
		"Source: https://poe2db.tw/us/passive-skill-tree/ (tree 1.0, fetched ")
	if i, j := strings.Index(out, "| Bulwark"), strings.Index(out, "| Chaos Inoculation"); i < 0 || j < i {
		t.Errorf("keystones are not sorted by cost from the Duelist start")
	}

	out, isErr := call(t, cs, "tree_overview", map[string]any{"class": "Necromancer"})
	if !isErr || !strings.Contains(out, "Infernalist") {
		t.Errorf("unknown class: isErr=%v out=%s", isErr, out)
	}
}

func TestTreeNodeTool(t *testing.T) {
	cs, _ := connect(t)
	out := mustCall(t, cs, "tree_node", map[string]any{"name": "chaos inoculation"})
	contains(t, out, "# Chaos Inoculation", "keystone · node 56349", "- Maximum Life is 1",
		"Witch/Sorceress 16", "Page: https://poe2db.tw/us/Chaos_Inoculation")

	out = mustCall(t, cs, "tree_node", map[string]any{"name": "Spell Damage", "class": "Witch"})
	contains(t, out, "Spell and Minion Damage", "(as the Witch reads it)", "## Other nodes with this name")

	out = mustCall(t, cs, "tree_node", map[string]any{"name": "Bastion of Light"})
	contains(t, out, "anoint-only notable", "Not pathable", "Anoint: Potent Liquid Contempt")

	out, isErr := call(t, cs, "tree_node", map[string]any{"name": "Xqzvbnm Wplkj"})
	if !isErr || !strings.Contains(out, "no passive named") {
		t.Errorf("unknown node: isErr=%v out=%s", isErr, out)
	}
}

func TestTreePathTool(t *testing.T) {
	cs, _ := connect(t)
	out := mustCall(t, cs, "tree_path", map[string]any{"class": "Witch", "targets": []string{"Chaos Inoculation"}})
	contains(t, out, "# Path: Witch → Chaos Inoculation", "16 points of 123", "detour band", "Share link")

	out = mustCall(t, cs, "tree_path", map[string]any{"class": "Witch", "targets": []string{"Chaos Inoculation", "Eldritch Battery"}, "format": "json"})
	var r struct {
		Data tree.PathReport `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	if r.Data.Points != 19 || len(r.Data.Steps) != 2 || !r.Data.Estimate || r.Data.Link == "" {
		t.Fatalf("Witch → CI+EB: %+v", r.Data)
	}

	// A share link as allocated sets the class and the nodes: from a Witch
	// with Eldritch Battery, Chaos Inoculation is 5 more points.
	ebOnly := mustCall(t, cs, "tree_path", map[string]any{"class": "Witch", "targets": []string{"Eldritch Battery"}, "format": "json"})
	var eb struct {
		Data tree.PathReport `json:"data"`
	}
	if err := json.Unmarshal([]byte(ebOnly), &eb); err != nil {
		t.Fatal(err)
	}
	out = mustCall(t, cs, "tree_path", map[string]any{"targets": []string{"Chaos Inoculation"}, "allocated": []string{eb.Data.Link}})
	contains(t, out, "# Path: Witch → Chaos Inoculation", "5 points of 123 (14 already spent, 104 left after)", "adjacent band")

	// Allocated names are connected to the start first.
	out = mustCall(t, cs, "tree_path", map[string]any{"class": "Witch", "targets": []string{"Giant's Blood"}, "allocated": []string{"Eldritch Battery"}})
	contains(t, out, "Allocated Eldritch Battery by their shortest connections to the start: 14 points.", "across the tree band")

	out = mustCall(t, cs, "tree_path", map[string]any{"class": "Witch", "targets": []string{"Bastion of Light", "Heat of the Forge"}})
	contains(t, out, "Cannot path:", "can only be anointed", "Smith of Kitava")

	out, isErr := call(t, cs, "tree_path", map[string]any{"targets": []string{"Chaos Inoculation"}})
	if !isErr || !strings.Contains(out, "class is needed") {
		t.Errorf("no class: isErr=%v out=%s", isErr, out)
	}
	if _, isErr := call(t, cs, "tree_path", map[string]any{"class": "Witch"}); !isErr {
		t.Error("missing targets was not an error")
	}
}

func TestTreeNearbyAndBuildTools(t *testing.T) {
	cs, _ := connect(t)
	out := mustCall(t, cs, "tree_nearby", map[string]any{"class": "Witch", "allocated": []string{"Chaos Inoculation", "Eldritch Battery"}, "kind": "keystone", "within": 5})
	contains(t, out, "- 3 · Ritual Cadence (keystone)", "- 4 · Withering Disintegration", "Embrace the Night")

	out = mustCall(t, cs, "tree_nearby", map[string]any{"class": "Witch", "query": "minion", "limit": 2})
	contains(t, out, "matching \"minion\"", "Results 1–2 of", "offset=2")

	out = mustCall(t, cs, "tree_nearby", map[string]any{"class": "Witch", "query": "zzzqqq"})
	contains(t, out, "None that close", "Nothing on the tree matches")

	out, isErr := call(t, cs, "tree_nearby", map[string]any{"class": "Witch", "kind": "gem"})
	if !isErr || !strings.Contains(out, `unknown kind "gem"`) {
		t.Errorf("bad kind: isErr=%v out=%s", isErr, out)
	}

	path := mustCall(t, cs, "tree_path", map[string]any{"class": "Lich", "targets": []string{"Chaos Inoculation", "Eldritch Battery"}, "format": "json"})
	var r struct {
		Data tree.PathReport `json:"data"`
	}
	if err := json.Unmarshal([]byte(path), &r); err != nil {
		t.Fatal(err)
	}
	out = mustCall(t, cs, "tree_build", map[string]any{"link": r.Data.Link})
	contains(t, out, "# Build: Lich (Witch)", "19 of 123 passive points", "Keystones: Chaos Inoculation, Eldritch Battery",
		"Chaos Inoculation ↔ Eldritch Battery")

	out, isErr = call(t, cs, "tree_build", map[string]any{"link": "Chaos Inoculation"})
	if !isErr || !strings.Contains(out, "not a poe2db passive tree share link") {
		t.Errorf("non-link: isErr=%v out=%s", isErr, out)
	}
}

func TestGetEntityTreeLine(t *testing.T) {
	cs, site := connect(t)
	out := mustCall(t, cs, "get_entity", map[string]any{"name": "Chaos Inoculation"})
	contains(t, out, "Tree: points from each class start: Witch/Sorceress 16, Shadow/Monk 16,", "call tree_path with the build's class and allocated nodes")

	// Entities that are not passives never load the tree.
	cs2, site2 := connect(t)
	before := site2.Requests.Load()
	mustCall(t, cs2, "get_entity", map[string]any{"name": "Comet"})
	out = mustCall(t, cs2, "get_entity", map[string]any{"name": "Exalted Orb", "format": "json"})
	var e server.EntityResult
	if err := json.Unmarshal([]byte(out), &e); err != nil || e.Tree != "" {
		t.Errorf("Exalted Orb has a tree line %q (err=%v)", e.Tree, err)
	}
	if n := site2.Requests.Load() - before; n > 6 {
		t.Errorf("non-passive lookups made %d requests; the tree was probably loaded", n)
	}

	// The tree loads once per process: a second tree call makes no requests.
	n := site.Requests.Load()
	mustCall(t, cs, "tree_node", map[string]any{"name": "Eldritch Battery"})
	if site.Requests.Load() != n {
		t.Errorf("tree_node after get_entity made %d requests, want 0", site.Requests.Load()-n)
	}
}

// A name tree_nearby prints for a class can be passed back to tree_path,
// tree_node and tree_nearby's allocated for that class.
func TestTreeOverrideNameRoundTrip(t *testing.T) {
	cs, _ := connect(t)
	out := mustCall(t, cs, "tree_nearby", map[string]any{"class": "Witch", "query": "minion", "within": 10})
	contains(t, out, "Raw Destruction (notable)", "Power of the Dead (notable)")

	for name, header := range map[string]string{"Raw Destruction": "Raw Destruction", "Power of the Dead": "Power of the Dead", "51184": "Raw Destruction"} {
		out = mustCall(t, cs, "tree_path", map[string]any{"class": "Witch", "targets": []string{name}})
		contains(t, out, "# Path: Witch → "+header)
		if strings.Contains(out, "Raw Power") {
			t.Errorf("Witch path to %s prints the base name Raw Power:\n%s", name, out)
		}
	}

	out = mustCall(t, cs, "tree_node", map[string]any{"name": "Raw Destruction", "class": "Witch"})
	contains(t, out, "# Raw Destruction", "node 51184", "(as the Witch reads it)", "Base name: Raw Power")

	out = mustCall(t, cs, "tree_nearby", map[string]any{"class": "Witch", "allocated": []string{"Raw Destruction"}, "within": 3})
	contains(t, out, "Allocated Raw Destruction by their shortest connections")

	// Without the Witch, the name still resolves, and the note says whose it is.
	out = mustCall(t, cs, "tree_node", map[string]any{"name": "Raw Destruction"})
	contains(t, out, "# Raw Power", "Raw Destruction is what the Witch calls Raw Power (node 51184)")
}
