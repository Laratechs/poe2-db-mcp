package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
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
		{name: "version", args: []string{"version"}, code: 0, stdout: "0."},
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
