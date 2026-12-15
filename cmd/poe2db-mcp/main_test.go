package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/Laratechs/poe2-db-mcp/internal/version"
)

func TestExitCodes(t *testing.T) {
	t.Setenv("POE2DB_CACHE_DIR", t.TempDir())
	for _, tc := range []struct {
		name   string
		args   []string
		env    map[string]string
		code   int
		stdout string
		stderr string
	}{
		{name: "help", args: []string{"--help"}, code: 0, stdout: "Usage:"},
		{name: "version", args: []string{"version"}, code: 0, stdout: version.String() + "\n"},
		{name: "unknown command", args: []string{"bogus"}, code: 2, stderr: `unknown command "bogus"`},
		{name: "missing argument", args: []string{"search"}, code: 2, stderr: "search takes 1 argument"},
		{name: "extra argument", args: []string{"get", "a", "b"}, code: 2, stderr: "get takes 1 argument"},
		{name: "bad flag", args: []string{"search", "x", "--nope"}, code: 2, stderr: "flag provided but not defined"},
		{name: "subcommand help", args: []string{"section", "--help"}, code: 0, stderr: "Usage: poe2db-mcp section"},
		{name: "bad ttl", args: []string{"cache", "path"}, env: map[string]string{"POE2DB_CACHE_TTL": "soon"}, code: 2, stderr: "POE2DB_CACHE_TTL"},
		{name: "bad log level", args: []string{"cache", "path"}, env: map[string]string{"POE2DB_LOG": "loud"}, code: 2, stderr: "POE2DB_LOG"},
		{name: "cache path", args: []string{"cache", "path"}, code: 0, stdout: "/"},
		{name: "unknown cache command", args: []string{"cache", "nuke"}, code: 2, stderr: `unknown cache command "nuke"`},
		{name: "serve with args", args: []string{"serve", "x"}, code: 2, stderr: "serve takes no arguments"},
		{name: "tree without command", args: []string{"tree"}, code: 2, stderr: "tree needs a command"},
		{name: "unknown tree command", args: []string{"tree", "grow"}, code: 2, stderr: `unknown tree command "grow"`},
		{name: "tree path without targets", args: []string{"tree", "path", "--class", "Witch"}, code: 2, stderr: "tree path takes 1 to 64 arguments"},
		{name: "tree node help", args: []string{"tree", "node", "--help"}, code: 0, stderr: "Usage: poe2db-mcp tree node"},
		{name: "tree help", args: []string{"tree", "--help"}, code: 0, stderr: "tree overview|node|path"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			var out, errOut bytes.Buffer
			code := run(context.Background(), tc.args, &out, &errOut)
			if code != tc.code {
				t.Errorf("exit = %d, want %d; stderr=%s", code, tc.code, errOut.String())
			}
			if !strings.Contains(out.String(), tc.stdout) {
				t.Errorf("stdout = %q, want it to contain %q", out.String(), tc.stdout)
			}
			if !strings.Contains(errOut.String(), tc.stderr) {
				t.Errorf("stderr = %q, want it to contain %q", errOut.String(), tc.stderr)
			}
		})
	}
}

func TestRepeatableFlag(t *testing.T) {
	f := newFlags("tree path", "tree path <target>...", &bytes.Buffer{})
	var allocated stringList
	f.Var(&allocated, "allocated", "")
	pos, err := f.parse([]string{"Chaos Inoculation", "--allocated", "Eldritch Battery", "--allocated", "123", "Iron Reflexes"}, 1, 64)
	if err != nil {
		t.Fatal(err)
	}
	if len(pos) != 2 || len(allocated) != 2 || allocated[1] != "123" {
		t.Errorf("pos=%q allocated=%q", pos, allocated)
	}
}

func TestFlagsMayFollowArguments(t *testing.T) {
	f := newFlags("search", "search <query>", &bytes.Buffer{})
	limit := f.Int("limit", 10, "")
	pos, err := f.parse([]string{"chaos", "--limit", "3", "inoc", "--json"}, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(pos, " ") != "chaos inoc" || *limit != 3 || !f.json {
		t.Errorf("pos=%q limit=%d json=%v", pos, *limit, f.json)
	}
}
