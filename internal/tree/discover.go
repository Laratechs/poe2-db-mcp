package tree

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
	"time"

	"github.com/Laratechs/poe2-db-mcp/internal/fetch"
)

// PageSlug is the tree tool's page under /us/.
const PageSlug = "passive-skill-tree/"

// PageURL is the tree tool on the live site, for citations.
const PageURL = fetch.DefaultBaseURL + "/us/" + PageSlug

// FallbackVersion is used when discovery fails and no tree was loaded yet.
const FallbackVersion = "1.0"

var (
	canvasRe  = regexp.MustCompile(`/js/(passive-skill-tree-canvas\.[0-9a-f]+\.js)`)
	versionRe = regexp.MustCompile(`poe2version\s*:\s*"([0-9][0-9.]*)"`)
	prevRe    = regexp.MustCompile(`poe2prevPassive\s*:\s*\{[^}]*?ver\s*:\s*"([0-9][0-9.]*)"`)
)

// CanvasScript is the hashed name of the tree page's canvas script, or ""
// when the page has none.
func CanvasScript(page []byte) string {
	if m := canvasRe.FindSubmatch(page); m != nil {
		return string(m[1])
	}
	return ""
}

// Source names a tree version and where its data lives.
type Source struct {
	Version  string `json:"version"`
	Previous string `json:"previous,omitempty"`
	URL      string `json:"url"`
}

// DataURL is the JSON for a tree version, on the site (not the CDN).
func DataURL(base, version string) string {
	return base + "/data/passive-skill-tree/" + version + "/data_us.json"
}

// Discover reads the current tree version from the tree page's canvas
// script, whose hashed name changes when the site deploys. Note that the
// first data URL in that script is the previous version's; the current one
// is the poe2version literal.
func Discover(ctx context.Context, c *fetch.Client, pageTTL time.Duration) (Source, error) {
	page, err := c.Page(ctx, PageSlug, pageTTL)
	if err != nil {
		return Source{}, fmt.Errorf("discover tree: %w", err)
	}
	name := CanvasScript(page.Body)
	if name == "" {
		return Source{}, fmt.Errorf("discover tree: no passive-skill-tree-canvas script on %s; the site layout may have changed", page.URL)
	}
	script, err := c.Get(ctx, c.CDNURL+"/js/"+name, fetch.Forever)
	if err != nil {
		return Source{}, fmt.Errorf("discover tree: %w", err)
	}
	m := versionRe.FindSubmatch(script.Body)
	if m == nil {
		return Source{}, fmt.Errorf("discover tree: no poe2version in %s; the site layout may have changed", script.URL)
	}
	s := Source{Version: string(m[1]), URL: DataURL(c.BaseURL, string(m[1]))}
	if p := prevRe.FindSubmatch(script.Body); p != nil {
		s.Previous = string(p[1])
	}
	return s, nil
}

// Loaded is a parsed tree and where it came from.
type Loaded struct {
	*Graph
	Source    Source
	FetchedAt time.Time // when the site last served or confirmed the data
	Sum       [32]byte  // SHA-256 of the raw JSON, to notice changes
}

// Load fetches and parses the tree for src. The JSON is cached for ttl and
// revalidated with a conditional GET after that. If prev holds the same
// bytes, it is returned with the new fetch time instead of parsing again.
func Load(ctx context.Context, c *fetch.Client, src Source, ttl time.Duration, prev *Loaded) (*Loaded, error) {
	r, err := c.Get(ctx, src.URL, ttl)
	if err != nil {
		return nil, fmt.Errorf("load tree %s: %w", src.Version, err)
	}
	sum := sha256.Sum256(r.Body)
	if prev != nil && prev.Sum == sum && prev.Source.Version == src.Version {
		l := *prev
		l.FetchedAt, l.Source = r.FetchedAt, src
		return &l, nil
	}
	g, err := Parse(r.Body, src.Version)
	if err != nil {
		return nil, err
	}
	return &Loaded{Graph: g, Source: src, FetchedAt: r.FetchedAt, Sum: sum}, nil
}
