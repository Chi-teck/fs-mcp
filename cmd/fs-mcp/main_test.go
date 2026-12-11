package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Chi-teck/fs-mcp/internal/fakeapi"
)

func TestBuildVersion(t *testing.T) {
	const revision = "0123456789abcdef0123456789abcdef01234567"
	vcs := func(modified string) []debug.BuildSetting {
		return []debug.BuildSetting{
			{Key: "vcs", Value: "git"},
			{Key: "vcs.revision", Value: revision},
			{Key: "vcs.modified", Value: modified},
		}
	}
	module := func(version string, settings []debug.BuildSetting) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Version: version}, Settings: settings}
	}

	tests := []struct {
		name string
		tag  string
		info *debug.BuildInfo
		want string
	}{
		{"release tag wins", "v1.0.0", module("v0.0.0-20261210120000-0123456789ab+dirty", vcs("true")), "v1.0.0"},
		{"release tag, no build info", "v1.0.0", nil, "v1.0.0"},
		{"clean checkout", "", module("v0.0.0-20261210120000-0123456789ab", vcs("false")), "0123456789ab"},
		{"dirty checkout", "", module("v0.0.0-20261210120000-0123456789ab+dirty", vcs("true")), "0123456789ab+dirty"},
		{"go install at a version", "", module("v1.2.3", nil), "v1.2.3"},
		{"devel build", "", module("(devel)", nil), "unknown"},
		{"no module version", "", &debug.BuildInfo{}, "unknown"},
		{"no build info", "", nil, "unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := buildVersion(tt.tag, tt.info); got != tt.want {
				t.Errorf("buildVersion() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestMain runs fs-mcp's main instead of the tests when RUN_MAIN_FOR_TEST is set, so that tests can start fs-mcp as
// a child process (the variable is the test's own, not one fs-mcp reads).
func TestMain(m *testing.M) {
	if os.Getenv("RUN_MAIN_FOR_TEST") != "" {
		startupLimit = 500 * time.Millisecond
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runMain returns a command that runs main with exactly env (plus RUN_MAIN_FOR_TEST), so that the shell's FS_MCP_*
// variables never reach it. The environment has no HOME, so the rule against the home folder is skipped. Stdin is
// empty and stdout is collected.
func runMain(stdout *bytes.Buffer, env ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0]) // no arguments: main refuses any
	cmd.Env = append(env, "RUN_MAIN_FOR_TEST=1")
	// With go test -cover, a child without GOCOVERDIR prints a warning to stderr at exit.
	if dir := os.Getenv("GOCOVERDIR"); dir != "" {
		cmd.Env = append(cmd.Env, "GOCOVERDIR="+dir)
	}
	cmd.Stdout = stdout
	return cmd
}

func testVersion() string {
	info, _ := debug.ReadBuildInfo()
	return buildVersion(version, info)
}

func TestStartupFailures(t *testing.T) {
	refused := func() string { // an address nothing listens on
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		return "http://" + l.Addr().String()
	}
	tests := []struct {
		name  string
		setup func(*fakeapi.Server) (url, key string)
		want  string // the line without its "fs-mcp:" prefix; a ... in it stands for any text
	}{
		{"global key", func(f *fakeapi.Server) (string, string) {
			f.Override("GET /api/users/me", fakeapi.Respond(501, `{"message":"Made-up refusal of the Global API Key","_embedded":{"errors":[]}}`))
			return f.URL, fakeapi.APIKey
		}, "FS_MCP_API_KEY must be a personal API key, not the Global API Key (501)"},
		{"wrong key", func(f *fakeapi.Server) (string, string) { return f.URL, "wrong-key-0b3d" },
			"FreeScout rejected the API key: it is wrong or revoked, or its owner is disabled or deleted (401)."},
		{"proxy", func(f *fakeapi.Server) (string, string) {
			f.BasicAuthUser, f.BasicAuthPassword = "proxy-user", "proxy-password-8e2a"
			return f.URL, fakeapi.APIKey
		}, "The proxy in front of FreeScout refused the request (401); check FS_MCP_BASIC_AUTH_USER and FS_MCP_BASIC_AUTH_PASSWORD."},
		{"wrong subfolder", func(f *fakeapi.Server) (string, string) { return f.URL + "/freescout", fakeapi.APIKey },
			"FS_MCP_URL does not lead to the FreeScout API (404): check it, and that the API & Webhooks module is active"},
		{"server error", func(f *fakeapi.Server) (string, string) {
			f.Override("GET /api/users/me", fakeapi.Respond(500, "<html><body>Server error</body></html>"))
			return f.URL, fakeapi.APIKey
		}, "FreeScout API 500 GET users/me: no details"},
		{"refused", func(f *fakeapi.Server) (string, string) { return refused(), fakeapi.APIKey },
			"Cannot reach FreeScout: ...connection refused"},
		{"no answer", func(f *fakeapi.Server) (string, string) {
			f.Delay = 5 * time.Second
			return f.URL, fakeapi.APIKey
		}, "Cannot reach FreeScout: no answer within 1 s"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := fakeapi.New(t)
			url, key := tt.setup(fake)
			fake.Requests() // takes the fake's lock, so that the race detector sees the setup before the child's request
			var stdout, stderr bytes.Buffer
			cmd := runMain(&stdout, "FS_MCP_URL="+url, "FS_MCP_API_KEY="+key)
			cmd.Stderr = &stderr
			err := cmd.Run()
			if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 {
				t.Errorf("want exit status 1, got %v", err)
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout holds %d bytes", stdout.Len())
			}
			line := stderr.String()
			if strings.Count(line, "\n") != 1 || !strings.HasSuffix(line, "\n") || !strings.HasPrefix(line, "fs-mcp: ") {
				t.Fatalf("want one line starting fs-mcp: , got %q", line)
			}
			line = strings.TrimSuffix(strings.TrimPrefix(line, "fs-mcp: "), "\n")
			if prefix, suffix, ok := strings.Cut(tt.want, "..."); ok {
				if !strings.HasPrefix(line, prefix) || !strings.HasSuffix(line, suffix) {
					t.Errorf("got %q, want %q", line, tt.want)
				}
			} else if line != tt.want {
				t.Errorf("got %q, want %q", line, tt.want)
			}
			if strings.Contains(stderr.String(), key) {
				t.Error("the line holds the API key")
			}
		})
	}
}

func TestServeUntilStdinCloses(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fake := fakeapi.New(t)
	var stdout, stderr bytes.Buffer
	cmd := runMain(&stdout, "FS_MCP_URL="+fake.URL, "FS_MCP_API_KEY="+fakeapi.APIKey, "FS_MCP_UPLOAD_ROOT="+dir)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Errorf("want exit status 0, got %v", err)
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout holds %d bytes", stdout.Len())
	}
	want := fmt.Sprintf("fs-mcp: started %s as user 7; upload folder: %s; download folder: off\n", testVersion(), dir)
	if stderr.String() != want {
		t.Errorf("stderr:\n%s", stderr.String())
	}
}

func TestSignals(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			fake := fakeapi.New(t)
			stdin, hold, err := os.Pipe() // hold keeps stdin open
			if err != nil {
				t.Fatal(err)
			}
			defer stdin.Close()
			defer hold.Close()
			var stdout bytes.Buffer
			cmd := runMain(&stdout, "FS_MCP_URL="+fake.URL, "FS_MCP_API_KEY="+fakeapi.APIKey)
			cmd.Stdin = stdin
			stderr, err := cmd.StderrPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			// The startup line is printed once signals are caught, so a signal after it ends the server cleanly.
			reader := bufio.NewReader(stderr)
			first, err := reader.ReadString('\n')
			if err != nil || !strings.HasPrefix(first, "fs-mcp: started ") {
				cmd.Process.Kill()
				t.Fatalf("first line %q, error %v", first, err)
			}
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			rest, _ := io.ReadAll(reader)
			if err := cmd.Wait(); err != nil {
				t.Errorf("want exit status 0, got %v", err)
			}
			if len(rest) != 0 || stdout.Len() != 0 {
				t.Errorf("output after the startup line: stderr %d bytes, stdout %d bytes", len(rest), stdout.Len())
			}
		})
	}
}

// TestFoldersThroughMain runs the server with both folders set, the download folder through a symlink, then saves an
// attachment and attaches a file to a draft over stdio, as a client would.
func TestFoldersThroughMain(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	attachDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attachDir, "notes.txt"), []byte("Made-up notes.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fake := fakeapi.New(t)
	cmd := runMain(nil, "FS_MCP_URL="+fake.URL, "FS_MCP_API_KEY="+fakeapi.APIKey, "FS_MCP_DOWNLOAD_DIR="+link, "FS_MCP_UPLOAD_ROOT="+attachDir)
	cmd.Stdout = nil // read through a pipe
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	io.WriteString(stdin, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`+"\n"+
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n"+
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"download_attachment","arguments":{"conversation_id":1042,"attachment_id":71}}}`+"\n"+
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"create_draft","arguments":{"conversation_id":1042,"text":"Hi","attachments":["notes.txt"]}}}`+"\n")

	type answer struct {
		ID     int `json:"id"`
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	answers := map[int]answer{}
	reader := bufio.NewReader(stdout)
	for answers[2].ID == 0 || answers[3].ID == 0 {
		line, err := reader.ReadString('\n')
		if err != nil {
			cmd.Process.Kill()
			t.Fatalf("no answer to the calls: %v", err)
		}
		var a answer
		if err := json.Unmarshal([]byte(line), &a); err != nil {
			cmd.Process.Kill()
			t.Fatalf("stdout holds a line that is not JSON: %v", err)
		}
		answers[a.ID] = a
	}
	stdin.Close()
	io.Copy(io.Discard, reader)
	if err := cmd.Wait(); err != nil {
		t.Errorf("want exit status 0, got %v", err)
	}

	saved := filepath.Join(dir, "1042", "71-receipt.txt")
	if a := answers[2].Result; len(a.Content) != 1 || a.IsError || !strings.HasSuffix(a.Content[0].Text, "\nSaved to: "+saved) {
		t.Errorf("the download's answer: %+v", a)
	}
	if data, err := os.ReadFile(saved); err != nil || !bytes.Contains(data, []byte("Made-up receipt")) {
		t.Errorf("the saved file: %q, %v", data, err)
	}
	if a := answers[3].Result; len(a.Content) != 1 || a.IsError || !strings.Contains(a.Content[0].Text, "\nAttachments: notes.txt (15 B)\n") {
		t.Errorf("the draft's answer: %+v", a)
	}
	if want := "upload folder: " + attachDir + "; download folder: " + dir + "\n"; !strings.Contains(stderr.String(), want) || strings.Contains(stderr.String(), "token") {
		t.Errorf("stderr:\n%s", stderr.String())
	}
}

// TestFolderCannotBeOpened starts the server with a folder that passes validation but that os.OpenRoot cannot open,
// as a folder without read permission is.
func TestFolderCannotBeOpened(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root opens any folder")
	}
	for _, variable := range []string{"FS_MCP_UPLOAD_ROOT", "FS_MCP_DOWNLOAD_DIR"} {
		t.Run(variable, func(t *testing.T) {
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(dir, 0o300); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(dir, 0o700) }) // so that the temporary folder can be removed

			fake := fakeapi.New(t)
			var stdout, stderr bytes.Buffer
			cmd := runMain(&stdout, "FS_MCP_URL="+fake.URL, "FS_MCP_API_KEY="+fakeapi.APIKey, variable+"="+dir)
			cmd.Stderr = &stderr
			err = cmd.Run()
			if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 {
				t.Errorf("want exit status 1, got %v", err)
			}
			if want := "fs-mcp: " + variable + " cannot be opened: open " + dir + ": permission denied\n"; stderr.String() != want {
				t.Errorf("stderr: %q", stderr.String())
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout holds %d bytes", stdout.Len())
			}
			if got := fake.Requests(); len(got) != 0 {
				t.Errorf("%d requests reached the fake", len(got))
			}
		})
	}
}
