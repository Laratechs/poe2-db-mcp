// Command fixtures refreshes testdata/site from the live poe2db.tw, through
// the same polite client the server uses. Run it with `make fixtures` when
// the live drift test fails, then review the golden-file diff.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Laratechs/poe2-db-mcp/internal/fetch"
	"github.com/Laratechs/poe2-db-mcp/internal/index"
	"github.com/Laratechs/poe2-db-mcp/internal/tree"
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
	pages := flag.Bool("pages", true, "refresh the entity pages, header script and search index")
	trees := flag.Bool("tree", true, "refresh the passive tree page, canvas script and (stripped) tree data")
	flag.Parse()
	if err := run(context.Background(), *pages, *trees); err != nil {
		fmt.Fprintln(os.Stderr, "fixtures:", err)
		os.Exit(1)
	}
}

type saver struct {
	ctx  context.Context
	c    *fetch.Client
	root string
}

// save fetches url into root/rel, passing the body through edit if given.
func (s saver) save(rel, url string, edit func([]byte) ([]byte, error)) error {
	r, err := s.c.Get(s.ctx, url, 0)
	if err != nil {
		return err
	}
	body := r.Body
	if edit != nil {
		if body, err = edit(body); err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
	}
	path := filepath.Join(s.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	fmt.Printf("%8d  %s\n", len(body), rel)
	return os.WriteFile(path, body, 0o644)
}

// removeGlob deletes fixtures replaced by newly hashed or versioned files.
func (s saver) removeGlob(glob string) error {
	old, _ := filepath.Glob(filepath.Join(s.root, filepath.FromSlash(glob)))
	for _, f := range old {
		if err := os.RemoveAll(f); err != nil {
			return err
		}
	}
	return nil
}

func run(ctx context.Context, withPages, withTree bool) error {
	root := filepath.Join("testdata", "site")
	if _, err := os.Stat(root); err != nil {
		return fmt.Errorf("run from the repository root: %w", err)
	}
	s := saver{ctx: ctx, c: fetch.New(nil), root: root}
	if withPages {
		if err := savePages(s); err != nil {
			return err
		}
	}
	if withTree {
		return saveTree(s)
	}
	return nil
}

// saveTree saves the tree page, its canvas script and the current tree's
// data, stripped to what the parser reads (about a fifth of the size).
func saveTree(s saver) error {
	c := s.c
	if err := s.save("us/passive-skill-tree.html", c.BaseURL+"/us/"+tree.PageSlug, nil); err != nil {
		return err
	}
	page, err := os.ReadFile(filepath.Join(s.root, "us", "passive-skill-tree.html"))
	if err != nil {
		return err
	}
	script := tree.CanvasScript(page)
	if script == "" {
		return fmt.Errorf("no passive-skill-tree-canvas script on the tree page")
	}
	if err := s.removeGlob("cdn/js/passive-skill-tree-canvas.*.js"); err != nil {
		return err
	}
	if err := s.save("cdn/js/"+script, c.CDNURL+"/js/"+script, nil); err != nil {
		return err
	}
	src, err := tree.Discover(s.ctx, c, 0)
	if err != nil {
		return err
	}
	if err := s.removeGlob("data/passive-skill-tree/*"); err != nil {
		return err
	}
	return s.save("data/passive-skill-tree/"+src.Version+"/data_us.json", src.URL, tree.Strip)
}

func savePages(s saver) error {
	ctx, c, root := s.ctx, s.c, s.root
	save := func(rel, url string) error { return s.save(rel, url, nil) }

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
		if err := s.removeGlob(glob); err != nil {
			return err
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
