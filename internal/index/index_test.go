package index_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Laratechs/poe2-db-mcp/internal/fetch"
	"github.com/Laratechs/poe2-db-mcp/internal/index"
	"github.com/Laratechs/poe2-db-mcp/internal/sitetest"
)

var (
	fixtureOnce sync.Once
	fixture     *index.Index
)

func loadFixture(t *testing.T) *index.Index {
	t.Helper()
	fixtureOnce.Do(func() {
		b, err := os.ReadFile(fixtureIndexFile(t))
		if err != nil {
			t.Fatal(err)
		}
		entries, err := index.Parse(b)
		if err != nil {
			t.Fatal(err)
		}
		fixture = index.New(entries)
	})
	return fixture
}

// fixtureIndexFile is the saved index; its hashed name changes on refresh.
func fixtureIndexFile(t *testing.T) string {
	t.Helper()
	m, _ := filepath.Glob(filepath.Join(sitetest.Dir(), "cdn", "json", "autocompletecb_us.*.json"))
	if len(m) != 1 {
		t.Fatalf("want one saved autocompletecb_us index, found %v", m)
	}
	return m[0]
}

func TestDiscoverPicksThePoE2IndexFile(t *testing.T) {
	site := sitetest.New(t)
	c := site.Client(t)

	url, err := index.Discover(context.Background(), c, fetch.DefaultPageTTL)
	if err != nil {
		t.Fatal(err)
	}
	if want := c.CDNURL + "/json/" + filepath.Base(fixtureIndexFile(t)); url != want {
		t.Fatalf("url = %q, want %q", url, want)
	}
}

func TestDiscoverNeverPicksThePoE1File(t *testing.T) {
	// A header script that lists the PoE1 file first must still yield the cb file.
	js := `let gets = {
      'autocomplete_us.json': 'autocomplete_us.1111.json',
      'autocompletecb_us.json': 'autocompletecb_us.2222.json',
    };`
	c := fakeSite(t, `<script src="https://cdn.poe2db.tw/js/poedb_header.abc123.js"></script>`, js)
	url, err := index.Discover(context.Background(), c, fetch.DefaultPageTTL)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(url, "/json/autocompletecb_us.2222.json") {
		t.Fatalf("url = %q, want the autocompletecb_us file", url)
	}
}

func TestDiscoverExplainsLayoutChanges(t *testing.T) {
	for name, tc := range map[string]struct{ page, js, want string }{
		"no header script": {`<html></html>`, ``, "no poedb_header script"},
		"no PoE2 entry": {
			`<script src="/js/poedb_header.abc123.js"></script>`,
			`'autocomplete_us.json': 'autocomplete_us.1111.json'`,
			"no autocompletecb_us entry",
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := index.Discover(context.Background(), fakeSite(t, tc.page, tc.js), fetch.DefaultPageTTL)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func fakeSite(t *testing.T, page, js string) *fetch.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/us/":
			_, _ = w.Write([]byte(page))
		case strings.HasPrefix(r.URL.Path, "/js/poedb_header."):
			_, _ = w.Write([]byte(js))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := fetch.New(nil)
	c.BaseURL, c.CDNURL, c.Interval = srv.URL, srv.URL, 0
	return c
}

func TestLoadFromFakeSite(t *testing.T) {
	site := sitetest.New(t)
	ix, err := index.Load(context.Background(), site.Client(t), fetch.DefaultPageTTL)
	if err != nil {
		t.Fatal(err)
	}
	if len(ix.Entries) != 7782 {
		t.Errorf("entries = %d, want 7782", len(ix.Entries))
	}
	if len(ix.Categories()) != 69 {
		t.Errorf("categories = %d, want 69", len(ix.Categories()))
	}
	if ix.FetchedAt.IsZero() || !strings.Contains(ix.Source, "autocompletecb_us") {
		t.Errorf("Source=%q FetchedAt=%v", ix.Source, ix.FetchedAt)
	}
}

func TestSearchRanking(t *testing.T) {
	ix := loadFixture(t)
	for _, tc := range []struct {
		query, category string
		wantFirst       string // slug
		wantKind        index.MatchKind
	}{
		{"comet", "", "Comet", index.Exact},
		{"Comet", "", "Comet", index.Exact},
		{"exalt", "", "Exalted_Orb", index.Prefix},
		{"chaos inoc", "", "Chaos_Inoculation", index.Prefix},
		{"inoculation chaos", "", "Chaos_Inoculation", index.WordPrefix},
		{"commet", "", "Comet", index.Fuzzy},
		{"exalted orb", "", "Exalted_Orb", index.Exact},
		{"Exalted_Orb", "", "Exalted_Orb", index.Exact},
		{"ingenuity", "Unique", "Ingenuity", index.Exact},
		{"quarterstaff", "", "Quarterstaff_Strike", index.Prefix},
		{"quarterstaff", "Quarterstaves", "Long_Quarterstaff", index.WordPrefix},
		{"adonias ego", "", "Adonias_Ego", index.Exact},
		{"Adonia's Ego", "", "Adonias_Ego", index.Exact},
	} {
		t.Run(tc.query, func(t *testing.T) {
			got := ix.Search(tc.query, tc.category, 5)
			if len(got) == 0 {
				t.Fatal("no results")
			}
			if got[0].Slug != tc.wantFirst || got[0].Kind != tc.wantKind {
				t.Errorf("first = %s (%v), want %s (%v); all: %v", got[0].Slug, got[0].Kind, tc.wantFirst, tc.wantKind, got)
			}
		})
	}
}

func TestSearchCategoryFilterAndLimit(t *testing.T) {
	ix := loadFixture(t)
	got := ix.Search("quarterstaff", "quarterstaves", 3)
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	for _, m := range got {
		if m.Category != "Quarterstaves" {
			t.Errorf("%s has category %q", m.Name, m.Category)
		}
	}
	if got := ix.Search("zzzzqqq", "", 10); len(got) != 0 {
		t.Errorf("nonsense query matched %v", got)
	}
	if got := ix.Search("  ", "", 10); len(got) != 0 {
		t.Errorf("blank query matched %v", got)
	}
}

func TestSearchResultsAreUniqueBySlug(t *testing.T) {
	ix := index.New([]index.Entry{
		{Name: "Ingenuity", Slug: "Ingenuity", Category: "Unique"},
		{Name: "Ingenuity", Slug: "Ingenuity", Category: "Keywords"},
	})
	if got := ix.Search("ingenuity", "", 10); len(got) != 1 {
		t.Fatalf("got %v, want one result", got)
	}
}

func TestLookup(t *testing.T) {
	ix := loadFixture(t)
	for _, s := range []string{"Comet", "comet", "Exalted_Orb", "exalted orb"} {
		if _, ok := ix.Lookup(s); !ok {
			t.Errorf("Lookup(%q) failed", s)
		}
	}
	if _, ok := ix.Lookup("Comett"); ok {
		t.Error("Lookup matched a misspelling")
	}
}

func TestCategoriesAndInCategory(t *testing.T) {
	ix := loadFixture(t)
	cats := ix.Categories()
	if cats[0].Category != "Passive" || cats[0].Count != 1529 {
		t.Errorf("largest category = %+v, want Passive 1529", cats[0])
	}
	staves := ix.InCategory("QUARTERSTAVES")
	if len(staves) != 37 {
		t.Errorf("quarterstaves = %d, want 37", len(staves))
	}
	for i := 1; i < len(staves); i++ {
		if staves[i-1].Name > staves[i].Name {
			t.Fatalf("not sorted: %q before %q", staves[i-1].Name, staves[i].Name)
		}
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"Precursor's Release":   "precursors release",
		"...and I Shall Rage":   "and i shall rage",
		"Atziri, the Red Queen": "atziri the red queen",
		"  Exalted   Orb ":      "exalted orb",
	} {
		if got := index.Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}
