package tree_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Laratechs/poe2-db-mcp/internal/sitetest"
	"github.com/Laratechs/poe2-db-mcp/internal/tree"
)

var (
	fixtureOnce  sync.Once
	fixtureGraph *tree.Graph
	fixtureErr   error
)

// graph parses the committed tree 1.0 fixture once per test binary.
func graph(t *testing.T) *tree.Graph {
	t.Helper()
	fixtureOnce.Do(func() {
		var b []byte
		b, fixtureErr = os.ReadFile(filepath.Join(sitetest.Dir(), "data", "passive-skill-tree", "1.0", "data_us.json"))
		if fixtureErr == nil {
			fixtureGraph, fixtureErr = tree.Parse(b, "1.0")
		}
	})
	if fixtureErr != nil {
		t.Fatal(fixtureErr)
	}
	return fixtureGraph
}

func class(t *testing.T, g *tree.Graph, name string) *tree.Build {
	t.Helper()
	c, a, err := g.FindClass(name)
	if err != nil {
		t.Fatal(err)
	}
	return &tree.Build{Class: c, Ascendancy: a}
}

func node(t *testing.T, g *tree.Graph, name string) int {
	t.Helper()
	ids, note, err := g.Find(name, nil)
	if err != nil || note != "" || len(ids) != 1 {
		t.Fatalf("Find(%q) = %v, %q, %v; want one exact node", name, ids, note, err)
	}
	return ids[0]
}

func targets(t *testing.T, g *tree.Graph, names ...string) []tree.Target {
	t.Helper()
	var out []tree.Target
	for _, n := range names {
		ids, _, err := g.Find(n, nil)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, tree.Target{Query: n, IDs: ids})
	}
	return out
}

func TestGraphShape(t *testing.T) {
	g := graph(t)
	counts := map[tree.Kind]int{}
	main := 0
	for _, n := range g.Nodes {
		counts[n.Kind]++
		if n.Ascendancy == "" && n.Kind != tree.Mastery {
			main++
		}
	}
	if counts[tree.Keystone] != 38 || counts[tree.AnointOnly] != 23 || counts[tree.ClassStart] != 6 || len(g.Starts) != 6 {
		t.Errorf("keystones=%d anoint-only=%d class starts=%d", counts[tree.Keystone], counts[tree.AnointOnly], counts[tree.ClassStart])
	}
	if main != 4481 {
		t.Errorf("main-tree nodes = %d, want 4481", main)
	}
	// 27 named ascendancies; the other subtrees in the data are empty placeholders.
	if len(g.Classes) != 12 || len(g.Ascendancies) != 27 {
		t.Errorf("classes=%d ascendancies=%d", len(g.Classes), len(g.Ascendancies))
	}
	var labels []string
	for _, s := range g.Starts {
		labels = append(labels, s.Label)
	}
	if !slices.Contains(labels, "Witch/Sorceress") || !slices.Contains(labels, "Duelist/Mercenary") {
		t.Errorf("start labels = %v", labels)
	}
}

func TestReachability(t *testing.T) {
	g := graph(t)
	all := []tree.Kind{tree.Small, tree.Notable, tree.Keystone, tree.JewelSocket, tree.Attribute}
	count := func(b *tree.Build) int {
		var starts []int
		for _, s := range g.Starts {
			starts = append(starts, s.Node)
		}
		hits, _ := g.Nearby(b, starts, 1000, tree.Matcher(all, ""))
		n := 0
		for id := range b.Allocated {
			if m := g.Nodes[id]; m != nil && m.Ascendancy == "" {
				n++ // Nearby skips what the build already has
			}
		}
		for _, h := range hits {
			if h.Node.Ascendancy == "" {
				n++
			}
		}
		return n
	}
	// Every main-tree node but the 23 anoint-only notables and the 6 starts
	// is reachable once the Oracle's gates are open (4,458 with the starts).
	oracle := class(t, g, "Oracle")
	oracle.Allocated = map[int]bool{}
	for _, n := range g.Nodes {
		if n.Unlock != nil {
			for _, id := range n.Unlock.Nodes {
				oracle.Allocated[id] = true
			}
		}
	}
	if n := count(oracle); n != 4452 {
		t.Errorf("reachable with gates open = %d, want 4452", n)
	}
	// 191 allocatable nodes need the Oracle (197 with their masteries).
	if n := count(&tree.Build{}); n != 4452-191 {
		t.Errorf("reachable with gates closed = %d, want %d", n, 4452-191)
	}
}

func TestStartDistances(t *testing.T) {
	g := graph(t)
	want := map[string]map[string]int{
		"Chaos Inoculation":  {"Marauder/Warrior": 31, "Templar/Druid": 23, "Witch/Sorceress": 16, "Duelist/Mercenary": 30, "Shadow/Monk": 16, "Ranger/Huntress": 22},
		"Eldritch Battery":   {"Marauder/Warrior": 29, "Witch/Sorceress": 14, "Duelist/Mercenary": 29},
		"Resolute Technique": {"Marauder/Warrior": 13, "Shadow/Monk": 31},
		"Arcane Archery":     {"Shadow/Monk": 11, "Ranger/Huntress": 11, "Templar/Druid": 26},
		"Iron Reflexes":      {"Duelist/Mercenary": 15, "Witch/Sorceress": 34},
	}
	for ks, row := range want {
		id := node(t, g, ks)
		for _, s := range g.Starts {
			if w, ok := row[s.Label]; ok {
				if got := g.StartDistance(s.Node, id); got != w {
					t.Errorf("%s from %s = %d, want %d", ks, s.Label, got, w)
				}
			}
		}
	}
}

func TestPlanPath(t *testing.T) {
	g := graph(t)
	witch := class(t, g, "Witch")

	r, err := g.PlanPath(witch, targets(t, g, "Chaos Inoculation"), 0, 0)
	if err != nil || r.Points != 16 || len(r.Steps) != 1 || r.Estimate {
		t.Fatalf("Witch → CI: err=%v points=%d steps=%d", err, r.Points, len(r.Steps))
	}

	r, _ = g.PlanPath(witch, targets(t, g, "Chaos Inoculation", "Eldritch Battery"), 0, 0)
	if r.Points != 19 || r.Steps[0].Node.Name != "Eldritch Battery" || r.Steps[0].Cost != 14 ||
		r.Steps[1].Cost != 5 || r.Steps[1].Band != "adjacent" || r.Steps[0].Band != "detour" || !r.Estimate {
		t.Errorf("Witch → CI+EB: points=%d steps=%+v", r.Points, r.Steps)
	}
	if !strings.Contains(r.Steps[1].After, "Eldritch Battery") {
		t.Errorf("CI branches from %q, want after Eldritch Battery", r.Steps[1].After)
	}
	if r.Attributes != 16 || r.Steps[0].Passes.Attributes == 0 {
		t.Errorf("attribute nodes = %d (step 1: %d), want 16", r.Attributes, r.Steps[0].Passes.Attributes)
	}
	if !r.Overrides {
		t.Error("Witch has overrides; report says none applied")
	}

	r, _ = g.PlanPath(witch, targets(t, g, "Mind Over Matter", "Eldritch Battery"), 0, 0)
	if r.Points != 26 {
		t.Errorf("Witch → MoM+EB = %d, want 26", r.Points)
	}

	// Equal-length paths come out the same on every run.
	first, _ := g.PlanPath(witch, targets(t, g, "Iron Reflexes", "Resolute Technique"), 0, 0)
	for range 5 {
		again, _ := g.PlanPath(witch, targets(t, g, "Iron Reflexes", "Resolute Technique"), 0, 0)
		if !slices.Equal(first.Nodes, again.Nodes) {
			t.Fatal("path differs between runs")
		}
	}
}

func TestPlanPathUnreachable(t *testing.T) {
	g := graph(t)
	r, err := g.PlanPath(class(t, g, "Witch"), targets(t, g, "Bastion of Light", "Heat of the Forge", "Chaos Inoculation"), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Steps) != 1 || len(r.Unreachable) != 2 {
		t.Fatalf("steps=%d unreachable=%+v", len(r.Steps), r.Unreachable)
	}
	bastion, forge := r.Unreachable[0], r.Unreachable[1]
	if !strings.Contains(bastion.Reason, "anointed") || len(bastion.Recipe) != 3 {
		t.Errorf("Bastion of Light: %+v", bastion)
	}
	if !strings.Contains(forge.Reason, "Smith of Kitava") {
		t.Errorf("Heat of the Forge: %+v", forge)
	}

	// Inside its own ascendancy it is reachable, on the ascendancy budget.
	r, _ = g.PlanPath(class(t, g, "Smith of Kitava"), targets(t, g, "Heat of the Forge"), 0, 0)
	if len(r.Steps) != 1 || !r.Steps[0].Ascendancy || r.AscPoints == 0 || r.Points != 0 {
		t.Errorf("Smith → Heat of the Forge: %+v", r)
	}

	// Abyssal Lich has no subtree of its own: it allocates in the Lich's,
	// where its overrides rename nodes.
	r, _ = g.PlanPath(class(t, g, "Abyssal Lich"), targets(t, g, "Rupture the Soul"), 0, 0)
	if len(r.Steps) != 1 || r.Steps[0].Node.Name != "Rupture the Flesh" || r.Steps[0].Node.Ascendancy != "Abyssal Lich" || r.AscPoints == 0 {
		t.Errorf("Abyssal Lich → Rupture the Soul: steps=%+v unreachable=%+v", r.Steps, r.Unreachable)
	}

	if _, err := g.PlanPath(&tree.Build{}, targets(t, g, "Chaos Inoculation"), 0, 0); err == nil {
		t.Error("no class was not an error")
	}
}

func TestNearbyFromBuild(t *testing.T) {
	g := graph(t)
	witch := class(t, g, "Witch")
	plan, _ := g.PlanPath(witch, targets(t, g, "Chaos Inoculation", "Eldritch Battery"), 0, 0)
	witch.Allocated = map[int]bool{}
	for _, id := range plan.Nodes {
		witch.Allocated[id] = true
	}
	hits, _ := g.Nearby(witch, witch.Sources(), 100, tree.Matcher([]tree.Kind{tree.Keystone}, ""))
	got := map[string]int{}
	for _, h := range hits {
		got[h.Node.Name] = h.Dist
	}
	for ks, want := range map[string]int{"Ritual Cadence": 3, "Withering Disintegration": 4, "Embrace the Night": 5, "Bulwark": 27, "Giant's Blood": 28} {
		if got[ks] != want {
			t.Errorf("%s from Witch CI+EB = %d, want %d", ks, got[ks], want)
		}
	}
	if hits[0].Node.Name != "Ritual Cadence" {
		t.Errorf("nearest keystone = %s", hits[0].Node.Name)
	}

	// A stat or tag query finds themed notables; none in range gives the
	// nearest beyond it.
	hits, _ = g.Nearby(witch, witch.Sources(), 10, tree.Matcher(nil, "minion"))
	if len(hits) == 0 {
		t.Error("no Minion notables within 10 of a Witch build")
	}
	hits, nearest := g.Nearby(&tree.Build{}, []int{g.Classes[0].Start}, 1, tree.Matcher(nil, "energy shield"))
	if len(hits) != 0 || nearest == nil || nearest.Dist <= 1 {
		t.Errorf("within 1: hits=%d nearest=%+v", len(hits), nearest)
	}
}

func TestDuelistClosestKeystones(t *testing.T) {
	g := graph(t)
	o := g.Overview(g.Classes[3])
	if o.SortedBy != "Duelist/Mercenary" {
		t.Fatalf("sorted by %q", o.SortedBy)
	}
	col := slices.IndexFunc(o.Starts, func(s tree.StartInfo) bool { return s.Label == o.SortedBy })
	var first []string
	for _, k := range o.Keystones {
		if k.Points[col] == o.Keystones[0].Points[col] {
			first = append(first, k.Name)
		}
	}
	if o.Keystones[0].Points[col] != 12 || !slices.Equal(first, []string{"Bulwark", "Crimson Assault", "Trarthan Ingenuity"}) {
		t.Errorf("closest to Duelist: %v at %d", first, o.Keystones[0].Points[col])
	}
	if len(o.Keystones) != 38 || o.Budget != 123 || o.AscBudget != 8 {
		t.Errorf("keystones=%d budget=%d/%d", len(o.Keystones), o.Budget, o.AscBudget)
	}
}

func TestOverridesAndText(t *testing.T) {
	g := graph(t)
	witch := class(t, g, "Witch")
	ids, _, _ := g.Find("Spell Damage", nil)
	overridden := 0
	for _, id := range ids {
		v := g.View(g.Nodes[id], witch)
		if v.Overridden {
			overridden++
			if v.Name != "Spell and Minion Damage" || !slices.Contains(v.Tags, "Minion") {
				t.Errorf("Witch Spell Damage override: %+v", v)
			}
		}
	}
	if overridden == 0 {
		t.Error("no Spell Damage node is overridden for the Witch")
	}

	ci := g.Describe(node(t, g, "Chaos Inoculation"), &tree.Build{})
	if !slices.Equal(ci.Node.Stats, []string{"Maximum Life is 1", "Immune to Chaos Damage and Bleeding"}) ||
		!slices.Contains(ci.Node.Tags, "Bleeding") {
		t.Errorf("CI stats=%q tags=%q", ci.Node.Stats, ci.Node.Tags)
	}
	if len(ci.FromStarts) != 6 || len(ci.Nearest) == 0 {
		t.Errorf("CI report: %+v", ci)
	}

	bastion := g.Describe(node(t, g, "Bastion of Light"), &tree.Build{})
	if bastion.Node.Kind != tree.AnointOnly || bastion.Unreachable == "" || len(bastion.Recipe) != 3 {
		t.Errorf("Bastion of Light: %+v", bastion)
	}

	mom, eb := node(t, g, "Mind Over Matter"), node(t, g, "Eldritch Battery")
	if d := g.Distance(mom, eb, &tree.Build{}); d != 15 {
		t.Errorf("MoM ↔ EB = %d, want 15", d)
	}

	for _, dup := range []string{"Devastation", "Strike True"} {
		if ids, _, _ := g.Find(dup, nil); len(ids) != 2 {
			t.Errorf("%s: %d nodes, want 2", dup, len(ids))
		}
	}
	if _, note, err := g.Find("chaos inoculaton", nil); err != nil || !strings.Contains(note, "Chaos Inoculation") {
		t.Errorf("fuzzy find: note=%q err=%v", note, err)
	}
	if got := tree.RecipeNames([]string{"PotentLiquidContempt"}); got[0] != "Potent Liquid Contempt" {
		t.Errorf("recipe = %q", got)
	}
}

func TestFindClass(t *testing.T) {
	g := graph(t)
	for q, want := range map[string]string{"witch": "Witch/", "Lich": "Witch/Lich", "abyssal lich": "Witch/Abyssal Lich", "Druid1": "Druid/Oracle", "Shadow/Monk": "Shadow/"} {
		c, a, err := g.FindClass(q)
		got := ""
		if err == nil {
			got = c.Name + "/"
			if a != nil {
				got += a.Name
			}
		}
		if got != want {
			t.Errorf("FindClass(%q) = %q (%v), want %q", q, got, err, want)
		}
	}
	if _, _, err := g.FindClass("Necromancer"); err == nil || !strings.Contains(err.Error(), "Infernalist") {
		t.Errorf("unknown class error: %v", err)
	}
}

func TestLinkRoundTrip(t *testing.T) {
	g := graph(t)
	b := class(t, g, "Blood Mage")
	plan, _ := g.PlanPath(b, targets(t, g, "Eldritch Battery"), 0, 0)
	l := g.Link(b, plan.Nodes)
	l.WeaponSet = map[int]int{plan.Nodes[0]: 2}
	s := l.Encode()

	for _, in := range []string{s, l.URL(), strings.TrimRight(s, "=")} {
		if !tree.IsLink(in) {
			t.Errorf("IsLink(%q) = false", in)
		}
		got, err := tree.DecodeLink(in)
		if err != nil {
			t.Fatalf("DecodeLink(%q): %v", in, err)
		}
		if got.Version != 7 || got.Class != b.Class.Index || got.Ascendancy != 2 || !slices.Equal(got.Nodes, plan.Nodes) || got.WeaponSet[plan.Nodes[0]] != 2 {
			t.Errorf("round trip: %+v", got)
		}
		back, unknown, err := g.BuildFromLink(got)
		if err != nil || len(unknown) != 0 || back.Ascendancy.Name != "Blood Mage" || len(back.Allocated) != len(plan.Nodes) {
			t.Errorf("BuildFromLink: %+v unknown=%v err=%v", back, unknown, err)
		}
	}
	for _, notLink := range []string{"Chaos Inoculation", "Bulwark", "Infernalist", "Eldritch_Battery"} {
		if tree.IsLink(notLink) {
			t.Errorf("IsLink(%q) = true", notLink)
		}
	}
	// Abyssal Lich is the Witch's fourth ascendancy; the site writes 4 into
	// the ascendancy byte, and the round trip keeps it.
	al := class(t, g, "Abyssal Lich")
	back, _, err := g.BuildFromLink(mustDecode(t, g.Link(al, plan.Nodes).Encode()))
	if err != nil || back.Ascendancy == nil || back.Ascendancy.Name != "Abyssal Lich" {
		t.Errorf("Abyssal Lich round trip: %+v err=%v", back, err)
	}

	if _, err := tree.DecodeLink("https://poe2db.tw/us/passive-skill-tree/"); err == nil {
		t.Error("empty link was not an error")
	}
	if _, err := tree.DecodeLink("AAAABwM"); err == nil {
		t.Error("truncated link was not an error")
	}
}

func mustDecode(t *testing.T, s string) tree.Link {
	t.Helper()
	l, err := tree.DecodeLink(s)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// Links written by poe2db.tw itself, captured on 2026-12-14: a Witch with
// Eldritch Battery and Chaos Inoculation (19 points, as the site counts),
// after choosing Lich, then Abyssal Lich, in the site's ascendancy menu.
const (
	siteLinkLich        = "https://poe2db.tw/us/passive-skill-tree/AAAABwEDABOvRwAA25gAACUNAADtDQAApvAAABBrAAC_lgAAIXkAALPSAACgRQAAY9UAANl0AAByOAAA4KkAAA_bAAAojgAAvmAAAO_bAADcHQAA"
	siteLinkAbyssalLich = "https://poe2db.tw/us/passive-skill-tree/AAAABwEEABOvRwAA25gAACUNAADtDQAApvAAABBrAAC_lgAAIXkAALPSAACgRQAAY9UAANl0AAByOAAA4KkAAA_bAAAojgAAvmAAAO_bAADcHQAA"
)

func TestDecodeSiteLinks(t *testing.T) {
	g := graph(t)
	for link, asc := range map[string]string{siteLinkLich: "Lich", siteLinkAbyssalLich: "Abyssal Lich"} {
		b, unknown, err := g.BuildFromLink(mustDecode(t, link))
		if err != nil || len(unknown) != 0 {
			t.Fatalf("%s: unknown=%v err=%v", asc, unknown, err)
		}
		if b.Class.Name != "Witch" || b.Ascendancy == nil || b.Ascendancy.Name != asc {
			t.Errorf("%s link: class=%s ascendancy=%+v", asc, b.Class.Name, b.Ascendancy)
		}
		r := g.Summarize(b, 0, 0)
		if r.Points != 19 || !slices.Equal(r.Keystones, []string{"Chaos Inoculation", "Eldritch Battery"}) || len(r.Disconnected) != 0 {
			t.Errorf("%s link: points=%d keystones=%v disconnected=%v", asc, r.Points, r.Keystones, r.Disconnected)
		}
	}
}

func TestSummarize(t *testing.T) {
	g := graph(t)
	b := class(t, g, "Witch")
	plan, _ := g.PlanPath(b, targets(t, g, "Chaos Inoculation", "Eldritch Battery"), 0, 0)
	b.Allocated = map[int]bool{}
	for _, id := range plan.Nodes {
		b.Allocated[id] = true
	}
	b.Allocated[node(t, g, "Iron Reflexes")] = true
	r := g.Summarize(b, 0, 0)
	if r.Points != 20 || !slices.Equal(r.Keystones, []string{"Chaos Inoculation", "Eldritch Battery", "Iron Reflexes"}) {
		t.Errorf("summary: points=%d keystones=%v", r.Points, r.Keystones)
	}
	if !slices.Equal(r.Disconnected, []string{"Iron Reflexes"}) {
		t.Errorf("disconnected = %v", r.Disconnected)
	}
	if len(r.Distances) != 3 || r.Distances[0].Points <= 0 {
		t.Errorf("distances = %+v", r.Distances)
	}
}

func TestDiscoverAndLoad(t *testing.T) {
	site := sitetest.New(t)
	c := site.Client(t)
	ctx := context.Background()
	src, err := tree.Discover(ctx, c, 0)
	if err != nil {
		t.Fatal(err)
	}
	if src.Version != "1.0" || src.Previous != "0.5" || src.URL != site.URL+"/data/passive-skill-tree/1.0/data_us.json" {
		t.Errorf("source = %+v", src)
	}
	l, err := tree.Load(ctx, c, src, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	again, err := tree.Load(ctx, c, src, 0, l)
	if err != nil || again.Graph != l.Graph {
		t.Errorf("unchanged data was parsed again (err=%v)", err)
	}
}

// Every name a tool prints for a class resolves back to the same node for
// that class, and class-aware output never mixes in the base name.
func TestOverrideNamesRoundTrip(t *testing.T) {
	g := graph(t)
	witch := class(t, g, "Witch")

	// The reported flow: tree_nearby prints Raw Destruction, tree_path takes it.
	hits, _ := g.Nearby(witch, witch.Sources(), 6, tree.Matcher(nil, "minion"))
	var rd *tree.Hit
	for i := range hits {
		if hits[i].Node.Name == "Raw Destruction" {
			rd = &hits[i]
		}
	}
	if rd == nil || rd.Node.ID != 51184 || !rd.Node.Overridden || rd.Node.BaseName != "Raw Power" {
		t.Fatalf("Witch nearby minion: Raw Destruction hit = %+v", rd)
	}
	for _, name := range []string{"Raw Destruction", "Power of the Dead", "raw destruction"} {
		ids, note, err := g.Find(name, witch)
		if err != nil || note != "" || len(ids) != 1 {
			t.Errorf("Find(%q, Witch) = %v, %q, %v; want one node, no note", name, ids, note, err)
		}
	}
	r, err := g.PlanPath(witch, targets(t, g, "Raw Destruction"), 0, 0)
	if err != nil || len(r.Steps) != 1 || r.Steps[0].Node.ID != 51184 || r.Steps[0].Cost != rd.Dist {
		t.Fatalf("Witch → Raw Destruction: err=%v report=%+v", err, r)
	}

	// Each Witch and Abyssal Lich override name, through Find and PlanPath.
	for _, who := range []string{"Witch", "Abyssal Lich"} {
		b := class(t, g, who)
		over := b.Class.Overrides
		if b.Ascendancy != nil {
			over = b.Ascendancy.Overrides
		}
		renamed := map[string]bool{} // base names this build reads differently
		var names []string
		for id, o := range over {
			if o.Name == g.Nodes[id].Name {
				continue
			}
			renamed[g.Nodes[id].Name] = true
			names = append(names, o.Name)
			ids, _, err := g.Find(o.Name, b)
			if err != nil || !slices.Contains(ids, id) {
				t.Errorf("%s: Find(%q) = %v, %v; want node %d", who, o.Name, ids, err, id)
			}
		}
		if len(names) == 0 {
			t.Fatalf("%s has no renaming overrides", who)
		}
		r, err := g.PlanPath(b, targets(t, g, slices.Sorted(slices.Values(names))...), 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, st := range r.Steps {
			label := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(st.After, "after "), "off the path to "), "from ")
			printed := append([]string{st.Node.Name, label}, slices.Concat(st.Passes.Notables, st.Passes.Keystones)...)
			for _, s := range st.Passes.Small {
				printed = append(printed, strings.Split(s, " ×")[0])
			}
			for _, p := range printed {
				if renamed[p] && !slices.Contains(names, p) {
					t.Errorf("%s path to %s prints base name %q (step: %+v)", who, st.Target, p, st)
				}
			}
		}
	}
}

func TestOverrideNamesAcrossClasses(t *testing.T) {
	g := graph(t)
	// No class: the override name resolves, and the note says whose it is.
	ids, note, err := g.Find("Raw Destruction", nil)
	if err != nil || !slices.Equal(ids, []int{51184}) || !strings.Contains(note, "Witch") || !strings.Contains(note, "Raw Power") {
		t.Errorf("Find(Raw Destruction, no class) = %v, %q, %v", ids, note, err)
	}
	// Another class: the same, with that class's reading.
	ids, note, err = g.Find("Raw Destruction", class(t, g, "Ranger"))
	if err != nil || !slices.Equal(ids, []int{51184}) || !strings.Contains(note, "Pass class Witch") {
		t.Errorf("Find(Raw Destruction, Ranger) = %v, %q, %v", ids, note, err)
	}
	// The base name still resolves for the Witch, with a note naming her reading.
	ids, note, err = g.Find("Raw Power", class(t, g, "Witch"))
	if err != nil || !slices.Equal(ids, []int{51184}) || !strings.Contains(note, "Raw Destruction") {
		t.Errorf("Find(Raw Power, Witch) = %v, %q, %v", ids, note, err)
	}
	// A typo of an override name goes through the fuzzy index to the right node.
	ids, note, err = g.Find("Raw Destructon", class(t, g, "Witch"))
	if err != nil || !slices.Equal(ids, []int{51184}) || !strings.Contains(note, "using Raw Destruction") {
		t.Errorf("Find(Raw Destructon, Witch) = %v, %q, %v", ids, note, err)
	}
}
