// Package index loads poe2db.tw's own search index (the JSON its search box
// uses) and searches it, so finding an entity never needs a page fetch.
package index

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Laratechs/poe2-db-mcp/internal/fetch"
)

// Entry is one searchable thing on poe2db.tw.
type Entry struct {
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Category string `json:"category"`
}

// URL is the entry's page on the live site.
func (e Entry) URL() string { return fetch.DefaultBaseURL + "/us/" + e.Slug }

// Index is an in-memory, searchable copy of the site's index.
type Index struct {
	Entries   []Entry
	Source    string    // URL the index was loaded from
	FetchedAt time.Time // when that URL was fetched from the site

	norm []string // normalized names, parallel to Entries
}

var (
	headerScriptRe = regexp.MustCompile(`/js/(poedb_header\.[0-9a-f]+\.js)`)
	// Only the "cb" file is Path of Exile 2. autocomplete_us.*.json is PoE1.
	indexFileRe = regexp.MustCompile(`'autocompletecb_us\.json'\s*:\s*'(autocompletecb_us\.[0-9a-f]+\.json)'`)
)

// Discover finds the URL of the current PoE2 search index. Its filename
// carries a content hash that changes when the site deploys, so it is read
// from the site's header script, whose own hashed name is read from a page.
// pageTTL bounds how stale the cached page may be; 0 forces a fresh fetch.
func Discover(ctx context.Context, c *fetch.Client, pageTTL time.Duration) (string, error) {
	page, err := c.Get(ctx, c.BaseURL+"/us/", pageTTL)
	if err != nil {
		return "", fmt.Errorf("discover index: %w", err)
	}
	m := headerScriptRe.FindSubmatch(page.Body)
	if m == nil {
		return "", fmt.Errorf("discover index: no poedb_header script on %s; the site layout may have changed", page.URL)
	}
	script, err := c.Get(ctx, c.CDNURL+"/js/"+string(m[1]), fetch.Forever)
	if err != nil {
		return "", fmt.Errorf("discover index: %w", err)
	}
	m = indexFileRe.FindSubmatch(script.Body)
	if m == nil {
		return "", fmt.Errorf("discover index: no autocompletecb_us entry in %s; the site layout may have changed", script.URL)
	}
	return c.CDNURL + "/json/" + string(m[1]), nil
}

// Load discovers and fetches the current index.
func Load(ctx context.Context, c *fetch.Client, pageTTL time.Duration) (*Index, error) {
	url, err := Discover(ctx, c, pageTTL)
	if err != nil {
		return nil, err
	}
	r, err := c.Get(ctx, url, fetch.Forever)
	if err != nil {
		return nil, fmt.Errorf("load index: %w", err)
	}
	entries, err := Parse(r.Body)
	if err != nil {
		return nil, fmt.Errorf("load index %s: %w", url, err)
	}
	ix := New(entries)
	ix.Source, ix.FetchedAt = url, r.FetchedAt
	return ix, nil
}

// Parse decodes the site's autocomplete JSON.
func Parse(data []byte) ([]Entry, error) {
	var raw []struct {
		Label string `json:"label"`
		Value string `json:"value"`
		Desc  string `json:"desc"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(raw))
	for _, r := range raw {
		name, slug := strings.TrimSpace(r.Label), strings.TrimSpace(r.Value)
		if name == "" || slug == "" {
			continue
		}
		out = append(out, Entry{Name: name, Slug: slug, Category: strings.TrimSpace(r.Desc)})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("index has no entries")
	}
	return out, nil
}

// New builds an index over entries.
func New(entries []Entry) *Index {
	ix := &Index{Entries: entries, norm: make([]string, len(entries))}
	for i, e := range entries {
		ix.norm[i] = Normalize(e.Name)
	}
	return ix
}

// Normalize lowercases s, drops apostrophes and turns other punctuation into
// spaces, so "Precursor's Release" and "precursors release" compare equal.
func Normalize(s string) string {
	var b strings.Builder
	space := true
	for _, r := range strings.ToLower(s) {
		switch {
		case r == '\'' || r == '’':
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			space = false
		default:
			if !space {
				b.WriteByte(' ')
				space = true
			}
		}
	}
	return strings.TrimSpace(b.String())
}

// MatchKind says how a search result matched, best first.
type MatchKind int

const (
	Exact MatchKind = iota
	Prefix
	WordPrefix
	Substring
	Fuzzy
	noMatch
)

func (k MatchKind) String() string {
	return [...]string{"exact", "prefix", "word-prefix", "substring", "fuzzy", "none"}[k]
}

// Match is a search result.
type Match struct {
	Entry
	Kind MatchKind `json:"-"`
}

// Search ranks entries against query: exact name or slug, then name prefix,
// then every query word prefixing a name word, then substring, then names
// within a small edit distance. category, if set, must equal the entry's
// category (case-insensitive). Results are unique by slug.
func (ix *Index) Search(query, category string, limit int) []Match {
	q := Normalize(query)
	if q == "" {
		return nil
	}
	qWords := strings.Fields(q)
	var out []Match
	for i, e := range ix.Entries {
		if category != "" && !strings.EqualFold(e.Category, category) {
			continue
		}
		k := classify(q, qWords, ix.norm[i])
		if k == noMatch && strings.EqualFold(query, e.Slug) {
			k = Exact
		}
		if k != noMatch {
			out = append(out, Match{Entry: e, Kind: k})
		}
	}
	slices.SortStableFunc(out, func(a, b Match) int {
		return cmp.Or(
			cmp.Compare(a.Kind, b.Kind),
			cmp.Compare(len(a.Name), len(b.Name)),
			cmp.Compare(a.Name, b.Name),
			cmp.Compare(a.Slug, b.Slug),
		)
	})
	seen := make(map[string]bool, len(out))
	uniq := out[:0]
	for _, m := range out {
		if !seen[m.Slug] {
			seen[m.Slug] = true
			uniq = append(uniq, m)
		}
	}
	if limit > 0 && len(uniq) > limit {
		uniq = uniq[:limit]
	}
	return uniq
}

func classify(q string, qWords []string, name string) MatchKind {
	switch {
	case name == q:
		return Exact
	case strings.HasPrefix(name, q):
		return Prefix
	}
	nWords := strings.Fields(name)
	if allWordsPrefix(qWords, nWords) {
		return WordPrefix
	}
	if strings.Contains(name, q) {
		return Substring
	}
	if fuzzy(q, qWords, nWords) {
		return Fuzzy
	}
	return noMatch
}

// allWordsPrefix reports whether every query word prefixes a distinct name word.
func allWordsPrefix(qWords, nWords []string) bool {
	if len(qWords) > len(nWords) {
		return false
	}
	used := make([]bool, len(nWords))
	for _, qw := range qWords {
		found := false
		for j, nw := range nWords {
			if !used[j] && strings.HasPrefix(nw, qw) {
				used[j], found = true, true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// fuzzy reports whether the query is within a small edit distance of the
// whole name or of a run of the name's words as long as the query.
func fuzzy(q string, qWords, nWords []string) bool {
	maxDist := 1
	if len([]rune(q)) >= 6 {
		maxDist = 2
	}
	if len([]rune(q)) < 4 {
		return false
	}
	n := len(qWords)
	for i := 0; i+n <= len(nWords); i++ {
		if levenshtein(q, strings.Join(nWords[i:i+n], " "), maxDist) <= maxDist {
			return true
		}
	}
	return false
}

// levenshtein returns the edit distance between a and b, or max+1 once it
// is certain to exceed max.
func levenshtein(a, b string, max int) int {
	ra, rb := []rune(a), []rune(b)
	if d := len(ra) - len(rb); d > max || -d > max {
		return max + 1
	}
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		best := cur[0]
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			best = min(best, cur[j])
		}
		if best > max {
			return max + 1
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// Lookup returns the entry whose name or slug matches s exactly (after
// normalization). When several share a name, the first in index order wins.
func (ix *Index) Lookup(s string) (Entry, bool) {
	q := Normalize(s)
	for i, e := range ix.Entries {
		if ix.norm[i] == q || strings.EqualFold(e.Slug, s) {
			return e, true
		}
	}
	return Entry{}, false
}

// CategoryCount is a category and how many entries it holds.
type CategoryCount struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
}

// Categories lists categories, largest first.
func (ix *Index) Categories() []CategoryCount {
	counts := map[string]int{}
	for _, e := range ix.Entries {
		counts[e.Category]++
	}
	out := make([]CategoryCount, 0, len(counts))
	for c, n := range counts {
		out = append(out, CategoryCount{Category: c, Count: n})
	}
	slices.SortFunc(out, func(a, b CategoryCount) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Category, b.Category))
	})
	return out
}

// InCategory returns the entries in category (case-insensitive), by name.
func (ix *Index) InCategory(category string) []Entry {
	var out []Entry
	for _, e := range ix.Entries {
		if strings.EqualFold(e.Category, category) {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b Entry) int { return cmp.Compare(a.Name, b.Name) })
	return out
}
