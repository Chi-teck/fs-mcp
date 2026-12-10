// Command fs-mcp is an MCP server for the FreeScout help desk.
package main

import (
	"fmt"
	"log"
	"os"
	"runtime/debug"

	"github.com/Chi-teck/fs-mcp/internal/config"
)

// version is the release tag, set at build time: go build -ldflags "-X main.version=v1.0.0".
var version string

func main() {
	log.SetFlags(0)
	log.SetPrefix("fs-mcp: ")

	info, _ := debug.ReadBuildInfo() // nil when the binary has no build info
	v := buildVersion(version, info)

	args := os.Args[1:]
	if len(args) == 1 && args[0] == "--version" {
		fmt.Println("fs-mcp " + v)
		return
	}
	if len(args) > 0 {
		log.Print("usage: fs-mcp [--version] (configured through FS_MCP_* environment variables)")
		os.Exit(2)
	}

	if _, err := config.Load(os.Getenv); err != nil {
		log.Fatal(err) // one line, exit status 1
	}
	log.Print("configuration is valid; serving is not built yet")
}

// buildVersion returns the version fs-mcp reports, from the first of:
//   - the release tag set at build time;
//   - the first 12 hex digits of the commit a checkout build came from, with "+dirty" when the tree had
//     uncommitted changes;
//   - the module version of a "go install …@version" build;
//   - "unknown".
//
// The commit comes before the module version because a checkout build also records a pseudo-version
// (v0.0.0-<time>-<commit>) as its module version.
func buildVersion(tag string, info *debug.BuildInfo) string {
	if tag != "" {
		return tag
	}
	if info == nil {
		return "unknown"
	}
	var revision string
	var modified bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	if revision != "" {
		v := revision[:min(12, len(revision))]
		if modified {
			v += "+dirty"
		}
		return v
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	return "unknown"
}
