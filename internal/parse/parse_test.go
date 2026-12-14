package parse_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Laratechs/poe2-db-mcp/internal/parse"
	"github.com/Laratechs/poe2-db-mcp/internal/sitetest"
)

func load(t *testing.T, slug string) *parse.Page {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(sitetest.Dir(), "us", slug+".html"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := parse.Parse(b, slug)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func lines(c *parse.Card, kind string) []string {
	var out []string
	for _, b := range c.Blocks {
		for _, l := range b.Lines {
			if l.Kind == kind {
				out = append(out, l.Text)
			}
		}
	}
	return out
}

func section(t *testing.T, p *parse.Page, title string) parse.Section {
	t.Helper()
	s, ok := p.FindSection(title)
	if !ok {
		t.Fatalf("%s: no section %q; have %v", p.Slug, title, p.SectionTitles())
	}
	return s
}

func TestCometSkillGem(t *testing.T) {
	p := load(t, "Comet")
	if p.Card == nil || p.Card.Name != "Comet" || p.Card.TypeLine != "Spell" {
		t.Fatalf("card = %+v", p.Card)
	}
	props := lines(p.Card, "property")
	for _, want := range []string{"AoE, Cold, Repeatable", "Cast Time: 2.40 sec", "Critical Hit Chance: 13.00%", "Cost: (67—173) Mana"} {
		if !slices.Contains(props, want) {
			t.Errorf("properties %q missing %q", props, want)
		}
	}
	if got := lines(p.Card, "requirements"); !slices.Equal(got, []string{"Requires: Level (41—90), (74—157) Int"}) {
		t.Errorf("requirements = %q", got)
	}
	if got := lines(p.Card, "explicit"); !slices.Contains(got, "Deals (212—787) to (318—1181) Cold Damage") {
		t.Errorf("explicit = %q", got)
	}
	var headings []string
	for _, b := range p.Card.Blocks {
		headings = append(headings, b.Heading)
	}
	if !slices.Equal(headings, []string{"", "Comet", "Fire-Infused"}) {
		t.Errorf("block headings = %q", headings)
	}

	lvl := section(t, p, "Level Effect")
	if lvl.Count != 30 || len(lvl.Rows) != 30 || lvl.Columns[0] != "Level" {
		t.Errorf("Level Effect: count=%d rows=%d cols=%q", lvl.Count, len(lvl.Rows), lvl.Columns)
	}
	if !slices.Equal(lvl.Rows[0][:4], []string{"11", "41", "74", "67"}) {
		t.Errorf("Level Effect row 1 = %q", lvl.Rows[0])
	}
	rec := section(t, p, "Recommended Support Gems")
	if !slices.Equal(rec.Rows[0], []string{"1", "Unleash, Hourglass, Spell Cascade"}) {
		t.Errorf("Recommended row 1 = %q", rec.Rows[0])
	}
	sup := section(t, p, "Supported By")
	if sup.Count != 199 || len(sup.Text) != 199 || !strings.HasPrefix(sup.Text[0], "Fire Attunement · Tier: 1 · ") {
		t.Errorf("Supported By: count=%d entries=%d first=%q", sup.Count, len(sup.Text), sup.Text[0])
	}
}

func TestIngenuityUnique(t *testing.T) {
	p := load(t, "Ingenuity")
	if p.Card.Name != "Ingenuity" || p.Card.TypeLine != "Utility Belt" {
		t.Fatalf("card = %q / %q", p.Card.Name, p.Card.TypeLine)
	}
	if got := lines(p.Card, "requirements"); !slices.Equal(got, []string{"Requires: Level 55"}) {
		t.Errorf("requirements = %q", got)
	}
	if got := lines(p.Card, "implicit"); !slices.Contains(got, "Has (1—3) Charm Slots") {
		t.Errorf("implicit = %q", got)
	}
	if got := lines(p.Card, "explicit"); !slices.Contains(got, "(20—30)% increased bonuses gained from left Equipped Ring") {
		t.Errorf("explicit = %q", got)
	}
	if got := lines(p.Card, "flavour"); len(got) != 1 || !strings.HasPrefix(got[0], "Experiments with geomancy") {
		t.Errorf("flavour = %q", got)
	}
	// The site repeats Version history in two tabs; only one copy is kept.
	n := 0
	for _, s := range p.Sections {
		if strings.HasPrefix(s.Title, "Version history") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("Version history sections = %d, want 1", n)
	}
	// Mod lists inside hidden dialogs become one line per mod.
	vaal := section(t, p, "Vaal Orb Corrupted Enchantment")
	if len(vaal.Text) != 12 || vaal.Text[0] != "+(30—40) to maximum Life (Life, tiers 1, iLvL 1, weight 1)" {
		t.Errorf("Vaal mods: %d, first %q", len(vaal.Text), vaal.Text)
	}
}

func TestExaltedOrbCurrency(t *testing.T) {
	p := load(t, "Exalted_Orb")
	if p.Card.Name != "Exalted Orb" {
		t.Errorf("name = %q (single-line header should become the name)", p.Card.Name)
	}
	if got := lines(p.Card, "property"); !slices.Equal(got, []string{"Stackable Currency", "Stack Size: 1 / 20"}) {
		t.Errorf("properties = %q", got)
	}
	if got := lines(p.Card, "explicit"); !slices.Equal(got, []string{"Augments a Rare item with a new random modifier"}) {
		t.Errorf("explicit = %q", got)
	}
}

func TestQuarterstavesCategory(t *testing.T) {
	p := load(t, "Quarterstaves")
	items := section(t, p, "Quarterstaves Item")
	if len(items.Text) != 39 || !strings.HasPrefix(items.Text[0], "Wrapped Quarterstaff · Physical Damage: 7-12") {
		t.Errorf("items: %d, first %q", len(items.Text), items.Text[0])
	}
	// Twelve per-weapon tables merge into one Group/Entry table.
	ws := section(t, p, "Warstaff")
	if !slices.Equal(ws.Columns, []string{"Group", "Entry"}) || len(ws.Rows) < 55 {
		t.Errorf("Warstaff: cols=%q rows=%d", ws.Columns, len(ws.Rows))
	}
	gems := section(t, p, "Skill Gems Gemcutting")
	if gems.Rows[0][1] != "Falling Thunder; Frozen Locus; Killing Palm; Glacial Cascade" {
		t.Errorf("gem cell = %q (block items in a cell should be separated)", gems.Rows[0][1])
	}
}

func TestKeystoneWikiPage(t *testing.T) {
	p := load(t, "Keystone")
	if p.Card != nil {
		t.Errorf("unexpected card %+v", p.Card)
	}
	ks := section(t, p, "keystone passive")
	if len(ks.Text) != 38 || ks.Text[0] != "Resolute Technique · Accuracy Rating is Doubled · Never deal Critical Hits" {
		t.Errorf("keystones: %d, first %q", len(ks.Text), ks.Text[0])
	}
}

func TestChaosInoculationSplitsBrokenLines(t *testing.T) {
	p := load(t, "Chaos_Inoculation")
	want := []string{"Maximum Life is 1", "Immune to Chaos Damage and Bleeding"}
	if got := lines(p.Card, "implicit"); !slices.Equal(got, want) {
		t.Errorf("implicit = %q, want %q (mods separated by <br> are separate lines)", got, want)
	}
}

func TestSorceressClass(t *testing.T) {
	p := load(t, "Sorceress")
	if p.Card == nil || p.Card.Name != "Sorceress" {
		t.Fatalf("card = %+v", p.Card)
	}
	if got := lines(p.Card, "property"); !slices.Contains(got, "Intelligence: 15") {
		t.Errorf("properties = %q", got)
	}
}

func TestFindSection(t *testing.T) {
	p := load(t, "Comet")
	for q, want := range map[string]string{
		"Level Effect":   "Level Effect",
		"level effect":   "Level Effect",
		"level":          "Level Effect",
		"supported":      "Supported By",
		"support gems":   "Recommended Support Gems",
		"rec supp":       "Recommended Support Gems",
		"version":        "Version history",
		"  Comet  Mon  ": "Comet Monster",
	} {
		if s, ok := p.FindSection(q); !ok || s.Title != want {
			t.Errorf("FindSection(%q) = %q, %v; want %q", q, s.Title, ok, want)
		}
	}
	if _, ok := p.FindSection("nonexistent"); ok {
		t.Error("FindSection matched nonsense")
	}
}

func TestParseRejectsNonPages(t *testing.T) {
	if _, err := parse.Parse([]byte("<html><body>nothing</body></html>"), "X"); err == nil {
		t.Error("want an error for a page with no content")
	}
}
