package render_test

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Laratechs/poe2-db-mcp/internal/parse"
	"github.com/Laratechs/poe2-db-mcp/internal/render"
	"github.com/Laratechs/poe2-db-mcp/internal/sitetest"
)

var update = flag.Bool("update", false, "rewrite golden files")

var fetchedAt = time.Date(2026, 12, 14, 11, 8, 0, 0, time.UTC)

var fixtures = []struct{ slug, category string }{
	{"Comet", "Skill Gems"},
	{"Ingenuity", "Unique"},
	{"Exalted_Orb", "Stackable Currency"},
	{"Quarterstaves", "Keywords"},
	{"Sorceress", "Character"},
	{"Keystone", ""},
	{"Chaos_Inoculation", "Keywords"},
}

func load(t *testing.T, slug string) (*parse.Page, int) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(sitetest.Dir(), "us", slug+".html"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := parse.Parse(b, slug)
	if err != nil {
		t.Fatal(err)
	}
	return p, len(b)
}

func meta(slug, category string) render.Meta {
	return render.Meta{URL: "https://poe2db.tw/us/" + slug, Category: category, FetchedAt: fetchedAt}
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join(sitetest.Dir(), "..", "golden", name+".md")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/render -update to create it)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs from golden file %s (run with -update if the change is intended)\n--- got ---\n%s", name, path, got)
	}
}

func TestEntityGolden(t *testing.T) {
	for _, f := range fixtures {
		t.Run(f.slug, func(t *testing.T) {
			p, _ := load(t, f.slug)
			golden(t, "entity_"+f.slug, render.Entity(p, meta(f.slug, f.category), 0))
		})
	}
}

func TestSectionGolden(t *testing.T) {
	for _, tc := range []struct {
		slug, section string
		offset, limit int
	}{
		{"Comet", "Level Effect", 0, 30},
		{"Comet", "Supported By", 10, 5},
		{"Ingenuity", "Vaal Orb Corrupted Enchantment", 0, 25},
		{"Quarterstaves", "Quarterstaves Item", 0, 10},
		{"Keystone", "Keystone Passive", 0, 10},
	} {
		name := "section_" + tc.slug + "_" + strings.ReplaceAll(tc.section, " ", "_")
		t.Run(name, func(t *testing.T) {
			p, _ := load(t, tc.slug)
			s, ok := p.FindSection(tc.section)
			if !ok {
				t.Fatalf("no section %q", tc.section)
			}
			out, _ := render.Section(p.Title, s, meta(tc.slug, ""), tc.offset, tc.limit, 0)
			golden(t, name, out)
		})
	}
}

// Token budget: an entity summary must stay small whatever the page size.
func TestEntityStaysWithinBudget(t *testing.T) {
	for _, f := range fixtures {
		p, raw := load(t, f.slug)
		out := render.Entity(p, meta(f.slug, f.category), 0)
		if len(out) > 3000 {
			t.Errorf("%s: entity output %d chars, want <= 3000", f.slug, len(out))
		}
		t.Logf("%-14s page %8d bytes → entity %5d chars (%.0fx smaller)", f.slug, raw, len(out), float64(raw)/float64(len(out)))
	}
}

func TestEntityTruncatesToBudget(t *testing.T) {
	p, _ := load(t, "Comet")
	out := render.Entity(p, meta("Comet", "Skill Gems"), 600)
	if len(out) > 1200 { // the section list and source line are always kept
		t.Errorf("len = %d", len(out))
	}
	if !strings.Contains(out, "(card truncated)") || !strings.Contains(out, "Source: https://poe2db.tw/us/Comet") {
		t.Errorf("truncated output lacks marker or source:\n%s", out)
	}
}

func TestSectionPagination(t *testing.T) {
	p, _ := load(t, "Comet")
	s, _ := p.FindSection("Supported By")
	m := meta("Comet", "")

	seen := 0
	offset := 0
	for range 100 {
		out, pg := render.Section("Comet", s, m, offset, 50, 0)
		if !strings.HasSuffix(out, "Source: https://poe2db.tw/us/Comet (fetched 2026-12-14 11:08 UTC)\n") {
			t.Fatalf("missing source line:\n%s", out)
		}
		if len(out) > render.SectionBudget {
			t.Fatalf("page at offset %d is %d chars, over budget", offset, len(out))
		}
		seen += pg.Shown
		if pg.Next < 0 {
			break
		}
		if !strings.Contains(out, "offset=") {
			t.Fatalf("no continuation hint:\n%s", out)
		}
		offset = pg.Next
	}
	if seen != 199 {
		t.Errorf("paged through %d entries, want 199", seen)
	}

	out, pg := render.Section("Comet", s, m, 500, 10, 0)
	if pg.Shown != 0 || !strings.Contains(out, "past the last row") {
		t.Errorf("offset past end: shown=%d\n%s", pg.Shown, out)
	}
}

func TestSectionEscapesPipes(t *testing.T) {
	s := parse.Section{Title: "T", Columns: []string{"a|b"}, Rows: [][]string{{"x|y"}}}
	out, _ := render.Section("E", s, meta("E", ""), 0, 10, 0)
	if !strings.Contains(out, `| a\|b |`) || !strings.Contains(out, `| x\|y |`) {
		t.Errorf("pipes not escaped:\n%s", out)
	}
}
