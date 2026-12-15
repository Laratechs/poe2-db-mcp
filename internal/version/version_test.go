package version

import (
	"runtime/debug"
	"testing"
)

func TestResolve(t *testing.T) {
	mod := func(v string) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Path: "github.com/Laratechs/poe2-db-mcp", Version: v}}
	}
	for _, tc := range []struct {
		name   string
		linked string
		info   *debug.BuildInfo
		want   string
	}{
		{"linker flag wins", "0.2.0", mod("v0.1.0"), "0.2.0"},
		{"linker flag with v", "v0.2.0", nil, "0.2.0"},
		{"go install at a tag", "", mod("v0.1.0"), "0.1.0"},
		{"untagged checkout", "", mod("v0.1.1-0.20261214183400-f427fb3a1b2c+dirty"), "0.1.1-0.20261214183400-f427fb3a1b2c+dirty"},
		{"no VCS info", "", mod("(devel)"), Dev},
		{"empty module version", "", mod(""), Dev},
		{"no build info", "", nil, Dev},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolve(tc.linked, tc.info); got != tc.want {
				t.Errorf("resolve(%q) = %q, want %q", tc.linked, got, tc.want)
			}
		})
	}
}

func TestStringIsStable(t *testing.T) {
	if a, b := String(), String(); a == "" || a != b {
		t.Errorf("String() = %q then %q, want the same non-empty value", a, b)
	}
}
