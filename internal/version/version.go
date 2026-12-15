// Package version reports which build of poe2db-mcp is running.
//
// The version comes from, in order: a release build's linker flag
// (-X github.com/Laratechs/poe2-db-mcp/internal/version.version=0.1.0),
// the module version Go records in the binary (`go install ...@v0.1.0`,
// or `go build` in a checkout, which Go stamps from the git tag or a
// pseudo-version), and otherwise "dev".
package version

import (
	"runtime/debug"
	"strings"
	"sync"
)

// version is set at link time by release builds. Leave it empty in source.
var version string

// Dev is reported when the build carries no version.
const Dev = "dev"

var resolved = sync.OnceValue(func() string {
	info, _ := debug.ReadBuildInfo()
	return resolve(version, info)
})

// String returns the version without a leading "v", such as "0.1.0",
// "0.1.1-0.20261214183400-f427fb3a1b2c+dirty" or "dev".
func String() string { return resolved() }

func resolve(linked string, info *debug.BuildInfo) string {
	if v := strings.TrimPrefix(strings.TrimSpace(linked), "v"); v != "" {
		return v
	}
	if info == nil {
		return Dev
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return strings.TrimPrefix(v, "v")
	}
	return Dev
}
