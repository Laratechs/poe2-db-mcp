// Package server exposes poe2db.tw lookups as MCP tools. Service holds the
// logic, shared with the command-line debug subcommands.
package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Laratechs/poe2-db-mcp/internal/fetch"
	"github.com/Laratechs/poe2-db-mcp/internal/index"
	"github.com/Laratechs/poe2-db-mcp/internal/parse"
	"github.com/Laratechs/poe2-db-mcp/internal/render"
	"github.com/Laratechs/poe2-db-mcp/internal/tree"
)

// Service answers lookups against poe2db.tw.
type Service struct {
	Client  *fetch.Client
	PageTTL time.Duration // how long pages and the index stay fresh
	Now     func() time.Time

	mu       sync.Mutex
	ix       *index.Index
	ixLoaded time.Time

	treeMu      sync.Mutex
	tree        *tree.Loaded
	treeChecked time.Time
}

// NewService returns a Service using c, with pages fresh for pageTTL.
func NewService(c *fetch.Client, pageTTL time.Duration) *Service {
	return &Service{Client: c, PageTTL: pageTTL, Now: time.Now}
}

// Index returns the search index, loading it on first use and reloading it
// once it is older than PageTTL (to notice site deploys).
func (s *Service) Index(ctx context.Context) (*index.Index, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ix != nil && s.Now().Sub(s.ixLoaded) < s.PageTTL {
		return s.ix, nil
	}
	ix, err := index.Load(ctx, s.Client, s.PageTTL)
	if err != nil {
		if s.ix != nil {
			return s.ix, nil // keep serving the old index if the reload fails
		}
		return nil, err
	}
	s.ix, s.ixLoaded = ix, s.Now()
	return ix, nil
}

// RefreshIndex re-discovers and reloads the index, bypassing the page cache.
func (s *Service) RefreshIndex(ctx context.Context) (*index.Index, error) {
	ix, err := index.Load(ctx, s.Client, 0)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.ix, s.ixLoaded = ix, s.Now()
	s.mu.Unlock()
	return ix, nil
}

// SearchResult is the answer to a search.
type SearchResult struct {
	Query    string        `json:"query"`
	Category string        `json:"category,omitempty"`
	Matches  []index.Match `json:"matches"`
}

// Search ranks index entries against query.
func (s *Service) Search(ctx context.Context, query, category string, limit int) (*SearchResult, error) {
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("query is empty; give a name or part of one, such as \"comet\"")
	}
	ix, err := s.Index(ctx)
	if err != nil {
		return nil, err
	}
	if category != "" {
		if category, err = canonicalCategory(ix, category); err != nil {
			return nil, err
		}
	}
	if limit <= 0 {
		limit = 10
	}
	return &SearchResult{Query: query, Category: category, Matches: ix.Search(query, category, min(limit, 50))}, nil
}

func canonicalCategory(ix *index.Index, category string) (string, error) {
	cats := ix.Categories()
	for _, c := range cats {
		if strings.EqualFold(c.Category, category) {
			return c.Category, nil
		}
	}
	var near []string
	q := index.Normalize(category)
	for _, c := range cats {
		n := index.Normalize(c.Category)
		if strings.Contains(n, q) || strings.Contains(q, n) || (len(q) >= 4 && strings.HasPrefix(n, q[:4])) {
			near = append(near, c.Category)
		}
	}
	msg := fmt.Sprintf("no category %q", category)
	if len(near) > 0 {
		msg += fmt.Sprintf(". Did you mean: %s?", strings.Join(near, ", "))
	}
	return "", errors.New(msg + " Call list_categories for all categories.")
}

// EntityResult is a resolved, fetched and parsed page.
type EntityResult struct {
	Entry     index.Entry `json:"entry"`
	URL       string      `json:"url"`
	FetchedAt time.Time   `json:"fetched_at"`
	Note      string      `json:"note,omitempty"`
	Tree      string      `json:"tree,omitempty"` // cost from each class start, for passives
	Page      *parse.Page `json:"page"`
}

// Meta is the render metadata for this result.
func (r *EntityResult) Meta() render.Meta {
	return render.Meta{URL: r.URL, Category: r.Entry.Category, FetchedAt: r.FetchedAt, Note: r.Note, Tree: r.Tree}
}

// treeCategories are index categories whose pages can be passive tree
// nodes (keystones are filed under Keywords).
var treeCategories = []string{"Passive", "Keywords", "Ascendancy"}

// Entity resolves name (a name or slug) and returns its parsed page.
// Names not exactly in the index are resolved by search; names not in the
// index at all are tried as a page slug, since some pages are not indexed.
func (s *Service) Entity(ctx context.Context, name string) (*EntityResult, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("name is empty; give an entity name such as \"Comet\", or call search first")
	}
	ix, err := s.Index(ctx)
	if err != nil {
		return nil, err
	}
	entry, note, err := s.resolve(ctx, ix, name)
	if err != nil {
		return nil, err
	}
	resp, err := s.Client.Page(ctx, entry.Slug, s.PageTTL)
	if err != nil {
		if errors.Is(err, fetch.ErrNotFound) {
			return nil, fmt.Errorf("poe2db.tw has no page %q%s", entry.Slug, didYouMean(ix, name))
		}
		return nil, fmt.Errorf("fetching %s: %w", entry.Slug, err)
	}
	page, err := parse.Parse(resp.Body, entry.Slug)
	if err != nil {
		return nil, err
	}
	r := &EntityResult{
		Entry: entry, URL: fetch.DefaultBaseURL + "/us/" + entry.Slug,
		FetchedAt: resp.FetchedAt, Note: note, Page: page,
	}
	if slices.Contains(treeCategories, entry.Category) {
		r.Tree = s.treeLine(ctx, entry.Name)
	}
	return r, nil
}

func (s *Service) resolve(ctx context.Context, ix *index.Index, name string) (index.Entry, string, error) {
	if e, ok := ix.Lookup(name); ok {
		return e, "", nil
	}
	m := ix.Search(name, "", 4)
	if len(m) > 0 && m[0].Kind <= index.Prefix {
		return m[0].Entry, resolvedNote(name, m), nil
	}
	// Some pages (e.g. "Keystone") exist without an index entry. Try the
	// name as a page before settling for a weak fuzzy match.
	slug := strings.ReplaceAll(name, " ", "_")
	if _, err := s.Client.Page(ctx, slug, s.PageTTL); err == nil {
		return index.Entry{Name: name, Slug: slug}, "", nil
	} else if !errors.Is(err, fetch.ErrNotFound) {
		return index.Entry{}, "", fmt.Errorf("fetching %s: %w", slug, err)
	}
	if len(m) > 0 {
		return m[0].Entry, resolvedNote(name, m), nil
	}
	return index.Entry{}, "", fmt.Errorf("no entity %q on poe2db.tw%s", name, didYouMean(ix, name))
}

func resolvedNote(name string, m []index.Match) string {
	note := fmt.Sprintf("%q is not an exact name; showing the best match, %s (%s).", name, m[0].Name, m[0].Category)
	if len(m) > 1 {
		var others []string
		for _, o := range m[1:] {
			others = append(others, fmt.Sprintf("%s (%s)", o.Name, o.Category))
		}
		note += " Other matches: " + strings.Join(others, "; ") + "."
	}
	return note
}

func didYouMean(ix *index.Index, name string) string {
	words := strings.Fields(index.Normalize(name))
	var sugg []string
	seen := map[string]bool{}
	for _, w := range words {
		if len(w) < 3 {
			continue
		}
		for _, m := range ix.Search(w, "", 3) {
			if !seen[m.Slug] {
				seen[m.Slug] = true
				sugg = append(sugg, fmt.Sprintf("%s (%s)", m.Name, m.Category))
			}
		}
	}
	if len(sugg) == 0 {
		return ". Try search with a shorter or different name."
	}
	return ". Did you mean: " + strings.Join(sugg[:min(len(sugg), 5)], "; ") + "?"
}

// SectionResult is one window of one section of a page.
type SectionResult struct {
	Entity  *EntityResult `json:"-"`
	Section parse.Section `json:"section"`
	Offset  int           `json:"offset"`
	Next    int           `json:"next_offset"` // -1 when there is no more
	Total   int           `json:"total"`
	URL     string        `json:"url"`
	Fetched time.Time     `json:"fetched_at"`
	Note    string        `json:"note,omitempty"`
}

// Section returns rows [offset, offset+limit) of the named section.
func (s *Service) Section(ctx context.Context, name, section string, offset, limit int) (*SectionResult, string, error) {
	if strings.TrimSpace(section) == "" {
		return nil, "", errors.New("section is empty; call get_entity to list the page's sections")
	}
	e, err := s.Entity(ctx, name)
	if err != nil {
		return nil, "", err
	}
	sec, ok := e.Page.FindSection(section)
	if !ok {
		return nil, "", fmt.Errorf("%s has no section %q. Its sections are: %s",
			e.Page.Title, section, strings.Join(e.Page.SectionTitles(), "; "))
	}
	if limit <= 0 {
		limit = 25
	}
	limit = min(limit, 200)
	md, pg := render.Section(e.Page.Title, sec, e.Meta(), offset, limit, 0)

	// The structured form carries only the rows that were rendered.
	window := sec
	if sec.Columns != nil {
		window.Rows = sec.Rows[pg.Offset : pg.Offset+pg.Shown]
	} else {
		window.Text = sec.Text[pg.Offset : pg.Offset+pg.Shown]
	}
	return &SectionResult{
		Entity: e, Section: window, Offset: pg.Offset, Next: pg.Next, Total: pg.Total,
		URL: e.URL, Fetched: e.FetchedAt, Note: e.Note,
	}, md, nil
}

// CategoryResult is one window of one category's entries.
type CategoryResult struct {
	Category string        `json:"category"`
	Entries  []index.Entry `json:"entries"`
	Offset   int           `json:"offset"`
	Next     int           `json:"next_offset"`
	Total    int           `json:"total"`
}

// Category lists entries in a category, from the index alone.
func (s *Service) Category(ctx context.Context, category string, offset, limit int) (*CategoryResult, error) {
	ix, err := s.Index(ctx)
	if err != nil {
		return nil, err
	}
	if category, err = canonicalCategory(ix, category); err != nil {
		return nil, err
	}
	all := ix.InCategory(category)
	if limit <= 0 {
		limit = 50
	}
	offset = max(0, min(offset, len(all)))
	end := min(len(all), offset+min(limit, 500))
	r := &CategoryResult{Category: category, Entries: all[offset:end], Offset: offset, Next: -1, Total: len(all)}
	if end < len(all) {
		r.Next = end
	}
	return r, nil
}
