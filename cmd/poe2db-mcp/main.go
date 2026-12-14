// Command poe2db-mcp is an MCP server (stdio) that answers Path of Exile 2
// questions from poe2db.tw, plus debug subcommands that run the same lookups
// from the shell.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Laratechs/poe2-db-mcp/internal/fetch"
	"github.com/Laratechs/poe2-db-mcp/internal/render"
	"github.com/Laratechs/poe2-db-mcp/internal/server"
)

const usage = `poe2db-mcp: Path of Exile 2 data from poe2db.tw, as an MCP server and a CLI.

Usage:
  poe2db-mcp [serve]                         run the MCP server on stdio (default)
  poe2db-mcp search <query> [--category C] [--limit N]
                                             search entity names
  poe2db-mcp get <name>                      show an entity's card and sections
  poe2db-mcp section <name> <section> [--offset N] [--limit N]
                                             show rows of one section
  poe2db-mcp categories                      list index categories
  poe2db-mcp category <category> [--offset N] [--limit N]
                                             list entities in a category
  poe2db-mcp tree overview [--class C]       class starts, ascendancies, keystone costs
  poe2db-mcp tree node <name> [--class C]    one passive tree node and what is near it
  poe2db-mcp tree path <target>... [--class C] [--allocated A]... [--points N]
                                             point cost to reach targets from a build
  poe2db-mcp tree nearby [--class C] [--allocated A]... [--within N] [--kind K] [--query Q]
                                             notables and keystones close to a build
  poe2db-mcp tree build <share-link>         summarise a poe2db passive tree link
  poe2db-mcp tree refresh                    re-discover and reload the passive tree
  poe2db-mcp index refresh                   re-discover and reload the search index
  poe2db-mcp cache clear                     delete cached pages
  poe2db-mcp cache path                      print the cache directory
  poe2db-mcp version                         print the version

Every lookup command takes --json for structured output.

Environment:
  POE2DB_CACHE_DIR   cache directory (default: $XDG_CACHE_HOME/poe2db-mcp or the OS cache dir)
  POE2DB_CACHE_TTL   how long cached pages stay fresh, as a Go duration (default 6h)
  POE2DB_LOG         log level on stderr: debug, info, warn or error (default warn)

Register with Claude Code:
  claude mcp add poe2db -- /absolute/path/to/poe2db-mcp
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

// errUsage marks errors caused by bad arguments (exit status 2).
var errUsage = errors.New("usage")

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	err := dispatch(ctx, args, stdout, stderr)
	switch {
	case err == nil:
		return 0
	case errors.Is(err, flag.ErrHelp):
		return 0
	case errors.Is(err, errUsage):
		_, _ = fmt.Fprintf(stderr, "poe2db-mcp: %v\nRun 'poe2db-mcp --help' for usage.\n", err)
		return 2
	default:
		_, _ = fmt.Fprintf(stderr, "poe2db-mcp: %v\n", err)
		return 1
	}
}

type env struct {
	stderr    io.Writer
	cacheDir  string
	ttl       time.Duration
	logger    *slog.Logger
	sdkLogger *slog.Logger // the MCP SDK warns on routine disconnects; keep it quieter
}

func loadEnv(stderr io.Writer) (env, error) {
	e := env{stderr: stderr}
	e.cacheDir = os.Getenv("POE2DB_CACHE_DIR")
	if e.cacheDir == "" {
		d, err := fetch.DefaultCacheDir()
		if err != nil {
			return e, fmt.Errorf("finding a cache directory: %w (set POE2DB_CACHE_DIR)", err)
		}
		e.cacheDir = d
	}
	e.ttl = fetch.DefaultPageTTL
	if v := os.Getenv("POE2DB_CACHE_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < 0 {
			return e, fmt.Errorf("%w: POE2DB_CACHE_TTL=%q is not a duration like 6h or 30m", errUsage, v)
		}
		e.ttl = d
	}
	level := slog.LevelWarn
	if v := os.Getenv("POE2DB_LOG"); v != "" {
		if err := level.UnmarshalText([]byte(v)); err != nil {
			return e, fmt.Errorf("%w: POE2DB_LOG=%q is not debug, info, warn or error", errUsage, v)
		}
	}
	e.logger = slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level}))
	sdkLevel := level
	if level > slog.LevelInfo {
		sdkLevel = slog.LevelError // unless asked for info or debug
	}
	e.sdkLogger = slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: sdkLevel}))
	return e, nil
}

func (e env) service() *server.Service {
	c := fetch.New(&fetch.Cache{Dir: e.cacheDir})
	c.Logger = e.logger
	return server.NewService(c, e.ttl)
}

func dispatch(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	cmd := "serve"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "-h", "-help", "--help", "help":
		_, err := fmt.Fprint(stdout, usage)
		return err
	case "version", "--version":
		_, err := fmt.Fprintln(stdout, server.Version)
		return err
	}
	e, err := loadEnv(stderr)
	if err != nil {
		return err
	}
	switch cmd {
	case "serve":
		if len(args) > 0 {
			return fmt.Errorf("%w: serve takes no arguments", errUsage)
		}
		return serve(ctx, e)
	case "search":
		return cmdSearch(ctx, e, args, stdout)
	case "get":
		return cmdGet(ctx, e, args, stdout)
	case "section":
		return cmdSection(ctx, e, args, stdout)
	case "categories":
		return cmdCategories(ctx, e, args, stdout)
	case "category":
		return cmdCategory(ctx, e, args, stdout)
	case "tree":
		return cmdTree(ctx, e, args, stdout)
	case "index":
		return cmdIndex(ctx, e, args, stdout)
	case "cache":
		return cmdCache(e, args, stdout)
	default:
		return fmt.Errorf("%w: unknown command %q", errUsage, cmd)
	}
}

func serve(ctx context.Context, e env) error {
	srv := server.NewMCPServer(e.service(), &mcp.ServerOptions{Logger: e.sdkLogger})
	e.logger.Info("serving MCP on stdio", "cache", e.cacheDir, "ttl", e.ttl)
	err := srv.Run(ctx, &mcp.StdioTransport{})
	if ctx.Err() != nil {
		return nil
	}
	return err
}

// flags parses args with flags allowed before, between and after
// positional arguments, and checks the positional count.
type flags struct {
	*flag.FlagSet
	json bool
	help io.Writer // where --help prints usage
}

func newFlags(name, synopsis string, help io.Writer) *flags {
	f := &flags{FlagSet: flag.NewFlagSet(name, flag.ContinueOnError), help: help}
	f.SetOutput(io.Discard) // errors are reported once, by run
	f.BoolVar(&f.json, "json", false, "print structured JSON instead of Markdown")
	f.Usage = func() {
		_, _ = fmt.Fprintf(f.Output(), "Usage: poe2db-mcp %s\n\nFlags:\n", synopsis)
		f.PrintDefaults()
	}
	return f
}

func (f *flags) parse(args []string, minPos, maxPos int) ([]string, error) {
	var pos []string
	for {
		if err := f.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				f.SetOutput(f.help)
				f.Usage()
				return nil, err
			}
			return nil, fmt.Errorf("%w: %w", errUsage, err)
		}
		if f.NArg() == 0 {
			break
		}
		pos = append(pos, f.Arg(0))
		args = f.Args()[1:]
	}
	if len(pos) < minPos || len(pos) > maxPos {
		return nil, fmt.Errorf("%w: %s takes %s", errUsage, f.Name(), argCount(minPos, maxPos))
	}
	return pos, nil
}

func argCount(lo, hi int) string {
	if lo == hi {
		return fmt.Sprintf("%d argument(s)", lo)
	}
	return fmt.Sprintf("%d to %d arguments", lo, hi)
}

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func cmdSearch(ctx context.Context, e env, args []string, w io.Writer) error {
	f := newFlags("search", "search <query> [--category C] [--limit N] [--json]", e.stderr)
	category := f.String("category", "", "only entries in this category")
	limit := f.Int("limit", 10, "maximum results (1-50)")
	pos, err := f.parse(args, 1, 1)
	if err != nil {
		return err
	}
	r, err := e.service().Search(ctx, pos[0], *category, *limit)
	if err != nil {
		return err
	}
	if f.json {
		return printJSON(w, r)
	}
	_, err = fmt.Fprint(w, server.SearchMarkdown(r))
	return err
}

func cmdGet(ctx context.Context, e env, args []string, w io.Writer) error {
	f := newFlags("get", "get <name> [--json]", e.stderr)
	pos, err := f.parse(args, 1, 1)
	if err != nil {
		return err
	}
	r, err := e.service().Entity(ctx, pos[0])
	if err != nil {
		return err
	}
	if f.json {
		return printJSON(w, r)
	}
	_, err = fmt.Fprint(w, render.Entity(r.Page, r.Meta(), 0))
	return err
}

func cmdSection(ctx context.Context, e env, args []string, w io.Writer) error {
	f := newFlags("section", "section <name> <section> [--offset N] [--limit N] [--json]", e.stderr)
	offset := f.Int("offset", 0, "first row to show, from 0")
	limit := f.Int("limit", 25, "maximum rows (1-200)")
	pos, err := f.parse(args, 2, 2)
	if err != nil {
		return err
	}
	r, md, err := e.service().Section(ctx, pos[0], pos[1], *offset, *limit)
	if err != nil {
		return err
	}
	if f.json {
		return printJSON(w, r)
	}
	_, err = fmt.Fprint(w, md)
	return err
}

func cmdCategories(ctx context.Context, e env, args []string, w io.Writer) error {
	f := newFlags("categories", "categories [--json]", e.stderr)
	if _, err := f.parse(args, 0, 0); err != nil {
		return err
	}
	ix, err := e.service().Index(ctx)
	if err != nil {
		return err
	}
	if f.json {
		return printJSON(w, ix.Categories())
	}
	for _, c := range ix.Categories() {
		if _, err := fmt.Fprintf(w, "%5d  %s\n", c.Count, c.Category); err != nil {
			return err
		}
	}
	return nil
}

func cmdCategory(ctx context.Context, e env, args []string, w io.Writer) error {
	f := newFlags("category", "category <category> [--offset N] [--limit N] [--json]", e.stderr)
	offset := f.Int("offset", 0, "first entry to show, from 0")
	limit := f.Int("limit", 50, "maximum entries (1-500)")
	pos, err := f.parse(args, 1, 1)
	if err != nil {
		return err
	}
	r, err := e.service().Category(ctx, pos[0], *offset, *limit)
	if err != nil {
		return err
	}
	if f.json {
		return printJSON(w, r)
	}
	_, err = fmt.Fprint(w, server.CategoryMarkdown(r))
	return err
}

func cmdIndex(ctx context.Context, e env, args []string, w io.Writer) error {
	f := newFlags("index", "index refresh [--json]", e.stderr)
	pos, err := f.parse(args, 1, 1)
	if err != nil {
		return err
	}
	if pos[0] != "refresh" {
		return fmt.Errorf("%w: unknown index command %q (want refresh)", errUsage, pos[0])
	}
	ix, err := e.service().RefreshIndex(ctx)
	if err != nil {
		return err
	}
	info := map[string]any{"source": ix.Source, "entries": len(ix.Entries), "categories": len(ix.Categories()), "fetched_at": ix.FetchedAt}
	if f.json {
		return printJSON(w, info)
	}
	_, err = fmt.Fprintf(w, "Loaded %d entries in %d categories from %s\n", len(ix.Entries), len(ix.Categories()), ix.Source)
	return err
}

func cmdCache(e env, args []string, w io.Writer) error {
	f := newFlags("cache", "cache clear|path", e.stderr)
	pos, err := f.parse(args, 1, 1)
	if err != nil {
		return err
	}
	switch pos[0] {
	case "path":
		_, err = fmt.Fprintln(w, e.cacheDir)
		return err
	case "clear":
		n, err := (&fetch.Cache{Dir: e.cacheDir}).Clear()
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "Removed %d cached files from %s\n", n, e.cacheDir)
		return err
	default:
		return fmt.Errorf("%w: unknown cache command %q (want clear or path)", errUsage, strings.TrimSpace(pos[0]))
	}
}

// stringList is a repeatable string flag.
type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, ", ") }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

const treeUsage = "tree overview|node|path|nearby|build|refresh ..."

func cmdTree(ctx context.Context, e env, args []string, w io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: tree needs a command: overview, node, path, nearby, build or refresh", errUsage)
	}
	sub, args := args[0], args[1:]
	if sub == "-h" || sub == "--help" || sub == "help" {
		_, err := fmt.Fprintf(e.stderr, "Usage: poe2db-mcp %s\nRun 'poe2db-mcp tree <command> --help' for a command's flags.\n", treeUsage)
		return err
	}
	svc := e.service()
	var (
		r   *server.TreeResult
		err error
		f   *flags
	)
	switch sub {
	case "overview":
		f = newFlags("tree overview", "tree overview [--class C] [--json]", e.stderr)
		class := f.String("class", "", "sort keystones by cost from this class's start")
		if _, err := f.parse(args, 0, 0); err != nil {
			return err
		}
		r, err = svc.TreeOverview(ctx, *class)
	case "node":
		f = newFlags("tree node", "tree node <name or ID> [--class C] [--json]", e.stderr)
		class := f.String("class", "", "class or ascendancy, for class-specific node text")
		pos, perr := f.parse(args, 1, 1)
		if perr != nil {
			return perr
		}
		r, err = svc.TreeNode(ctx, pos[0], *class)
	case "path":
		f = newFlags("tree path", "tree path <target>... [--class C] [--allocated A]... [--points N] [--json]", e.stderr)
		class := f.String("class", "", "class or ascendancy the build starts from")
		var allocated stringList
		f.Var(&allocated, "allocated", "a node the build has (name or ID), or a share link; repeatable")
		pts := f.Int("points", 0, "passive point budget (default 123)")
		pos, perr := f.parse(args, 1, 64)
		if perr != nil {
			return perr
		}
		r, err = svc.TreePath(ctx, server.TreePathInput{Class: *class, Targets: pos, Allocated: allocated, Points: *pts})
	case "nearby":
		f = newFlags("tree nearby", "tree nearby [--class C] [--allocated A]... [--within N] [--kind K] [--query Q] [--offset N] [--limit N] [--json]", e.stderr)
		class := f.String("class", "", "class or ascendancy to search from")
		var allocated stringList
		f.Var(&allocated, "allocated", "a node the build has (name or ID), or a share link; repeatable")
		within := f.Int("within", 10, "maximum marginal cost in points")
		kind := f.String("kind", "", "node kinds, comma-separated: notable, keystone, jewel socket, small, attribute")
		query := f.String("query", "", "only nodes whose name, stats or theme match, e.g. minion")
		offset := f.Int("offset", 0, "first result to show, from 0")
		limit := f.Int("limit", 15, "maximum results (1-100)")
		if _, perr := f.parse(args, 0, 0); perr != nil {
			return perr
		}
		r, err = svc.TreeNearby(ctx, server.TreeNearbyInput{Class: *class, Allocated: allocated, Within: *within,
			Kind: *kind, Query: *query, Offset: *offset, Limit: *limit})
	case "build":
		f = newFlags("tree build", "tree build <share-link> [--points N] [--json]", e.stderr)
		pts := f.Int("points", 0, "passive point budget (default 123)")
		pos, perr := f.parse(args, 1, 1)
		if perr != nil {
			return perr
		}
		r, err = svc.TreeBuild(ctx, "", pos, *pts)
	case "refresh":
		f = newFlags("tree refresh", "tree refresh [--json]", e.stderr)
		if _, perr := f.parse(args, 0, 0); perr != nil {
			return perr
		}
		l, lerr := svc.RefreshTree(ctx)
		if lerr != nil {
			return lerr
		}
		info := map[string]any{"version": l.Source.Version, "previous": l.Source.Previous, "url": l.Source.URL,
			"nodes": len(l.Nodes), "fetched_at": l.FetchedAt}
		if f.json {
			return printJSON(w, info)
		}
		_, err = fmt.Fprintf(w, "Loaded tree %s (%d nodes) from %s\n", l.Source.Version, len(l.Nodes), l.Source.URL)
		return err
	default:
		return fmt.Errorf("%w: unknown tree command %q (want overview, node, path, nearby, build or refresh)", errUsage, sub)
	}
	if err != nil {
		return err
	}
	if f.json {
		return printJSON(w, r)
	}
	_, err = fmt.Fprint(w, r.Markdown)
	return err
}
