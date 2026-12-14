// Command fixtures refreshes testdata/site from the live poe2db.tw, through
// the same polite client the server uses. Run it with `make fixtures` when
// the live drift test fails, then review the golden-file diff.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Laratechs/poe2-db-mcp/internal/fetch"
	"github.com/Laratechs/poe2-db-mcp/internal/index"
)

// Pages saved as fixtures; each covers a different page shape.
var pages = []string{
	"Comet",             // skill gem: card with variants, level table, entry lists
	"Ingenuity",         // unique: implicit/explicit mods, mod lists in dialogs
	"Exalted_Orb",       // currency: single-line card header
	"Quarterstaves",     // weapon class: merged per-weapon tables
	"Sorceress",         // character class
	"Keystone",          // wiki-style page with no index entry
	"Chaos_Inoculation", // mods separated by <br>
}

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "fixtures:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	root := filepath.Join("testdata", "site")
	if _, err := os.Stat(root); err != nil {
		return fmt.Errorf("run from the repository root: %w", err)
	}
	c := fetch.New(nil)

	save := func(rel, url string) error {
		r, err := c.Get(ctx, url, 0)
		if err != nil {
			return err
		}
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		fmt.Printf("%8d  %s\n", len(r.Body), rel)
		return os.WriteFile(path, r.Body, 0o644)
	}

	if err := save("us/index.html", c.BaseURL+"/us/"); err != nil {
		return err
	}
	for _, slug := range pages {
		if err := save("us/"+slug+".html", c.BaseURL+"/us/"+slug); err != nil {
			return err
		}
	}

	// Replace the hashed header script and index with the current ones.
	for _, glob := range []string{"cdn/js/poedb_header.*.js", "cdn/json/autocompletecb_us.*.json"} {
		old, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(glob)))
		for _, f := range old {
			if err := os.Remove(f); err != nil {
				return err
			}
		}
	}
	page, err := os.ReadFile(filepath.Join(root, "us", "index.html"))
	if err != nil {
		return err
	}
	script := headerScript(string(page))
	if script == "" {
		return fmt.Errorf("no poedb_header script on the index page")
	}
	if err := save("cdn/js/"+script, c.CDNURL+"/js/"+script); err != nil {
		return err
	}
	url, err := index.Discover(ctx, c, 0)
	if err != nil {
		return err
	}
	return save("cdn/json/"+url[strings.LastIndex(url, "/")+1:], url)
}

func headerScript(page string) string {
	i := strings.Index(page, "/js/poedb_header.")
	if i < 0 {
		return ""
	}
	rest := page[i+len("/js/"):]
	if j := strings.Index(rest, ".js"); j >= 0 {
		return rest[:j+len(".js")]
	}
	return ""
}
