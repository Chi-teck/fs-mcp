// Command fs-mcp is an MCP server for the FreeScout help desk.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Chi-teck/fs-mcp/internal/config"
	"github.com/Chi-teck/fs-mcp/internal/freescout"
	"github.com/Chi-teck/fs-mcp/internal/tools"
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

	cfg, err := config.Load(os.Getenv)
	if err != nil {
		log.Fatal(err) // one line, exit status 1
	}
	attachments, err := openFolder("FS_MCP_UPLOAD_ROOT", cfg.AttachmentDir)
	if err != nil {
		log.Fatal(err) // one line, exit status 1
	}
	downloads, err := openFolder("FS_MCP_DOWNLOAD_DIR", cfg.DownloadDir)
	if err != nil {
		log.Fatal(err) // one line, exit status 1
	}
	client := freescout.New(cfg, v)
	me, err := checkKey(client)
	if err != nil {
		log.Fatal(err) // one line, exit status 1
	}

	// Signals are caught before the startup line, so that whoever sees the line can stop the server cleanly. After
	// the first signal, a second one ends the process at once.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop)
	log.Printf("started %s as user %d; upload folder: %s; download folder: %s",
		v, me.ID, orOff(cfg.AttachmentDir), orOff(cfg.DownloadDir))

	// Run ends when the client closes stdin, or after a signal once the calls in progress have finished.
	server := tools.NewServer(v, client, me, attachments, downloads, log.Default())
	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		log.Fatal("serving stopped: ", err) // a line on stdin that is not JSON-RPC, a line over 16 MiB, a failed write
	}
}

// openFolder opens dir, a folder config.Load resolved, for the life of the process. Every file the server reads or
// writes there goes through the handle, so that no ".." or symlink, even one created later, leads outside. An unset
// folder gives nil.
func openFolder(variable, dir string) (*os.Root, error) {
	if dir == "" {
		return nil, nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errors.New(variable + " cannot be opened: " + err.Error()) // the error names the path, the user's own
	}
	return root, nil
}

// orOff returns dir, or "off" for a folder that is not set.
func orOff(dir string) string {
	if dir == "" {
		return "off"
	}
	return dir
}

// startupLimit limits the startup check; tests shorten it.
var startupLimit = 10 * time.Second

// checkKey calls GET users/me to check the API key and learn the acting user. Its error is the startup failure's
// line.
func checkKey(client *freescout.Client) (freescout.User, error) {
	ctx, cancel := context.WithTimeout(context.Background(), startupLimit)
	defer cancel()
	me, err := client.Me(ctx)
	if e, ok := errors.AsType[*freescout.Error](err); ok {
		switch e.Status {
		case http.StatusNotImplemented: // what the Global API Key gets
			return me, errors.New("FS_MCP_API_KEY must be a personal API key, not the Global API Key (501)")
		case http.StatusNotFound:
			return me, errors.New("FS_MCP_URL does not lead to the FreeScout API (404): check it, and that the API & Webhooks module is active")
		}
	}
	return me, err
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
