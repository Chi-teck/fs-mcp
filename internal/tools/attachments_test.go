package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Chi-teck/fs-mcp/internal/fakeapi"
	"github.com/Chi-teck/fs-mcp/internal/freescout"
)

// attachmentSession connects a session to a server over fake whose attachment folder is dir, and returns it with
// what the server logs.
func attachmentSession(t *testing.T, fake *fakeapi.Server, dir string) (*mcp.ClientSession, *bytes.Buffer) {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	server, _, buf := newServerWithFolders(t, newClient(fake), root, nil)
	return connect(t, server), buf
}

func mustWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// sparse creates a file of size bytes, all zero, that takes no disk space.
func sparse(t *testing.T, path string, size int64) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
}

// sent returns the thread request that fake got second, after the read of the conversation.
func sent(t *testing.T, fake *fakeapi.Server) freescout.NewThread {
	t.Helper()
	got := fake.Requests()
	if len(got) != 2 {
		t.Fatalf("requests: %v", requests(fake))
	}
	var thread freescout.NewThread
	if err := json.Unmarshal(got[1].Body, &thread); err != nil {
		t.Fatalf("the thread request is not a thread: %v", err)
	}
	return thread
}

// watchFIFO makes a test fail rather than hang when the code under test opens the FIFO at path and waits for a
// writer, which would block the call, and the session's cleanup after it, until go test's timeout. After 5 s it
// fails the test and opens the FIFO for writing, which lets the waiting open return. Call the result when the call
// is over.
func watchFIFO(t *testing.T, path string) (stop func() bool) {
	return time.AfterFunc(5*time.Second, func() {
		t.Error("the call still runs after 5 s: it waits in an open of the FIFO")
		// A writer's non-blocking open succeeds while a reader waits.
		if f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			f.Close()
		}
	}).Stop
}

// notesText is the text of notes.txt in the tests, 15 bytes.
var notesText = []byte("Made-up notes.\n")

func TestAttachmentsSent(t *testing.T) {
	const total = 20 << 20
	pdf := []byte("%PDF-1.4\n% made-up\n")
	png := []byte("\x89PNG\r\n\x1a\nmade-up")
	readme := []byte("Made-up readme.\n")
	bigSize := int64(total - len(pdf) - len(notesText) - len(png) - len(readme))

	draft := freescout.NewThread{Type: "message", State: "draft", Text: "Hi", User: 7, Status: "pending", CC: []string{"fox@example.com"}}
	reply := freescout.NewThread{Type: "message", Text: "Hi", User: 7, CC: []string{"fox@example.com"}}
	for _, tt := range []struct {
		tool     string
		want     freescout.NewThread
		wantText string
	}{
		{"create_draft", draft, "Draft saved in conversation 1042 (thread 2756871); nothing was sent.\n" +
			"Attachments: report.pdf (19 B), notes.txt (15 B), scan (15 B), readme (16 B), big.bin (20 MB)\nOpen it at {URL}/conversation/1042"},
		{"send_reply", reply, "Reply sent in conversation 1042 (thread 2756871) to jane@example.com, cc fox@example.com; FreeScout emails it from its queue.\n" +
			"Attachments: report.pdf (19 B), notes.txt (15 B), scan (15 B), readme (16 B), big.bin (20 MB)"},
	} {
		t.Run(tt.tool, func(t *testing.T) {
			dir := tempFolder(t)
			mustMkdir(t, filepath.Join(dir, "docs"))
			mustMkdir(t, filepath.Join(dir, "images"))
			mustWrite(t, filepath.Join(dir, "docs", "report.pdf"), pdf)
			mustWrite(t, filepath.Join(dir, "notes.txt"), notesText)
			mustWrite(t, filepath.Join(dir, "images", "pixel"), png)
			mustSymlink(t, "images/pixel", filepath.Join(dir, "scan"))
			mustWrite(t, filepath.Join(dir, "readme"), readme)
			sparse(t, filepath.Join(dir, "big.bin"), bigSize)

			fake := fakeapi.New(t)
			cs, _ := attachmentSession(t, fake, dir)
			text, isError := call(t, cs, tt.tool, map[string]any{
				"conversation_id": 1042, "text": "Hi",
				"attachments": []string{"docs/report.pdf", dir + "/notes.txt", "scan", "readme", "big.bin"},
			})
			if want := strings.ReplaceAll(tt.wantText, "{URL}", fake.URL); isError || text != want {
				t.Errorf("got %q, isError %v, want %q", text, isError, want)
			}
			if got := requests(fake); !reflect.DeepEqual(got, []string{readConversationRequest, postRequest}) {
				t.Fatalf("requests: %v", got)
			}

			got := sent(t, fake)
			files := got.Attachments
			got.Attachments = nil
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("the thread without its files: %+v, want %+v", got, tt.want)
			}
			want := []freescout.NewAttachment{
				{FileName: "report.pdf", MimeType: "application/pdf", Data: pdf},
				{FileName: "notes.txt", MimeType: "text/plain", Data: notesText},
				{FileName: "scan", MimeType: "image/png", Data: png},
				{FileName: "readme", MimeType: "text/plain", Data: readme},
				{FileName: "big.bin", MimeType: "application/octet-stream", Data: make([]byte, bigSize)},
			}
			if len(files) != len(want) {
				t.Fatalf("got %d files, want %d", len(files), len(want))
			}
			for i, f := range files {
				w := want[i]
				if f.FileName != w.FileName || f.MimeType != w.MimeType || !bytes.Equal(f.Data, w.Data) {
					t.Errorf("file %d: name %q, type %q, %d bytes; want %q, %q, %d bytes", i, f.FileName, f.MimeType, len(f.Data), w.FileName, w.MimeType, len(w.Data))
				}
				if strings.Contains(f.MimeType, ";") {
					t.Errorf("file %d: type %q has parameters", i, f.MimeType)
				}
			}
		})
	}
}

func TestAttachmentsOutput(t *testing.T) {
	dir := tempFolder(t)
	mustWrite(t, filepath.Join(dir, "notes.txt"), notesText)
	mustWrite(t, filepath.Join(dir, "a\nb.txt"), notesText)

	t.Run("status after the line", func(t *testing.T) {
		fake := fakeapi.New(t)
		cs, _ := attachmentSession(t, fake, dir)
		text, isError := call(t, cs, "send_reply", map[string]any{"conversation_id": 1042, "text": "Hi", "status": "closed", "attachments": []string{"notes.txt"}})
		const want = "Reply sent in conversation 1042 (thread 2756871) to jane@example.com, cc fox@example.com; FreeScout emails it from its queue.\n" +
			"Attachments: notes.txt (15 B)\nStatus: closed."
		if isError || text != want {
			t.Errorf("got %q, isError %v, want %q", text, isError, want)
		}
	})

	t.Run("a line break in a name", func(t *testing.T) {
		fake := fakeapi.New(t)
		cs, _ := attachmentSession(t, fake, dir)
		text, isError := call(t, cs, "create_draft", map[string]any{"conversation_id": 1042, "text": "Hi", "attachments": []string{"a\nb.txt"}})
		if isError || !slices.Contains(strings.Split(text, "\n"), "Attachments: a b.txt (15 B)") || len(strings.Split(text, "\n")) != 3 {
			t.Errorf("got %q, isError %v", text, isError)
		}
	})

	// An empty list or null asks for nothing, with the folder set or not, and sends what no attachments send.
	for _, folder := range []string{"folder unset", "folder set"} {
		for _, list := range []struct {
			name  string
			value any
		}{{"empty list", []string{}}, {"null", nil}} {
			for _, tt := range []struct{ tool, wantBody, wantText string }{
				{"create_draft", `{"type":"message","state":"draft","text":"Hi","user":7,"status":"closed"}`,
					"Draft saved in conversation 1017 (thread 2756871); nothing was sent.\nOpen it at {URL}/conversation/1017"},
				{"send_reply", `{"type":"message","text":"Hi","user":7}`,
					"Reply sent in conversation 1017 (thread 2756871) to jane@example.com; FreeScout emails it from its queue."},
			} {
				t.Run(folder+", "+list.name+", "+tt.tool, func(t *testing.T) {
					fake := fakeapi.New(t)
					var cs *mcp.ClientSession
					if folder == "folder set" {
						cs, _ = attachmentSession(t, fake, dir)
					} else {
						server, _, _ := newServer(t, newClient(fake))
						cs = connect(t, server)
					}
					text, isError := call(t, cs, tt.tool, map[string]any{"conversation_id": 1017, "text": "Hi", "attachments": list.value})
					if want := strings.ReplaceAll(tt.wantText, "{URL}", fake.URL); isError || text != want {
						t.Errorf("got %q, isError %v, want %q", text, isError, want)
					}
					if got := fake.Requests(); len(got) != 2 || string(got[1].Body) != tt.wantBody {
						t.Errorf("requests: %v", requests(fake))
					}
				})
			}
		}
	}
}

func TestAttachmentsRefused(t *testing.T) {
	const (
		escape = "path escapes from parent"
		isFIFO = "Cannot attach fifo: not a regular file."
		large  = "The attachments are larger than the 20 MB limit in all."
	)
	missing := "Cannot attach missing.txt: no such file in the attachment folder."
	linkEscape := "Cannot attach link.txt: " + escape + "."
	makeFIFO := func(t *testing.T, dir, _ string) {
		if err := syscall.Mkfifo(filepath.Join(dir, "fifo"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := func(target string) func(*testing.T, string, string) {
		return func(t *testing.T, dir, out string) {
			mustSymlink(t, strings.NewReplacer("{DIR}", dir, "{OUT}", out).Replace(target), filepath.Join(dir, "link.txt"))
		}
	}
	// lock places locked.txt, 15 B that only the reading fails on: its size can be checked without read permission.
	lock := func(t *testing.T, dir string) {
		if os.Geteuid() == 0 {
			t.Skip("root reads every file")
		}
		mustWrite(t, filepath.Join(dir, "locked.txt"), notesText)
		if err := os.Chmod(filepath.Join(dir, "locked.txt"), 0); err != nil {
			t.Fatal(err)
		}
	}

	for _, tt := range []struct {
		name  string
		place func(t *testing.T, dir, out string) // sets the folder up; "after startup" cases run it after the server starts
		after bool
		off   bool // a server without an attachment folder
		paths []string
		want  string // {DIR} and {OUT} stand for the two folders
		fifo  bool
		noLog bool // the SDK refuses the call before the tool runs: no log line
	}{
		{name: "off", off: true, paths: []string{"notes.txt"}, want: "Attachments are off: FS_MCP_ATTACHMENT_DIR is not set."},
		{name: "absolute outside", paths: []string{"{OUT}/secret"}, want: "Cannot attach {OUT}/secret: it is not in the attachment folder {DIR}."},
		{name: "absolute in a sibling named like the folder", place: func(t *testing.T, dir, _ string) {
			mustMkdir(t, dir+"2")
			mustWrite(t, filepath.Join(dir+"2", "secret"), []byte("made-up secret"))
		}, paths: []string{"{DIR}2/secret"}, want: "Cannot attach {DIR}2/secret: it is not in the attachment folder {DIR}."},
		{name: "dot dot", paths: []string{"../outside/secret"}, want: "Cannot attach ../outside/secret: " + escape + "."},
		{name: "absolute with dot dot", paths: []string{"{DIR}/../outside/secret"}, want: "Cannot attach {DIR}/../outside/secret: " + escape + "."},
		{name: "relative symlink out, before", place: link("../outside/secret"), paths: []string{"link.txt"}, want: linkEscape},
		{name: "relative symlink out, after", place: link("../outside/secret"), after: true, paths: []string{"link.txt"}, want: linkEscape},
		{name: "absolute symlink out, before", place: link("{OUT}/secret"), paths: []string{"link.txt"}, want: linkEscape},
		{name: "absolute symlink out, after", place: link("{OUT}/secret"), after: true, paths: []string{"link.txt"}, want: linkEscape},
		{name: "absolute symlink inside", place: link("{DIR}/notes.txt"), paths: []string{"link.txt"}, want: linkEscape},
		{name: "directory", place: func(t *testing.T, dir, _ string) { mustMkdir(t, filepath.Join(dir, "docs")) }, paths: []string{"docs"}, want: "Cannot attach docs: not a regular file."},
		{name: "FIFO", place: makeFIFO, paths: []string{"fifo"}, want: isFIFO, fifo: true},
		{name: "missing", paths: []string{"missing.txt"}, want: missing},
		{name: "missing folder", paths: []string{"nope/missing.txt"}, want: "Cannot attach nope/missing.txt: no such file in the attachment folder."},
		{name: "empty", place: func(t *testing.T, dir, _ string) { mustWrite(t, filepath.Join(dir, "empty.txt"), nil) }, paths: []string{"empty.txt"}, want: "Cannot attach empty.txt: the file is empty."},
		{name: "unreadable", place: func(t *testing.T, dir, _ string) { lock(t, dir) }, paths: []string{"locked.txt"}, want: "Cannot attach locked.txt: permission denied."},
		{name: "over 20 MB in all", place: func(t *testing.T, dir, _ string) {
			sparse(t, filepath.Join(dir, "a.bin"), 10<<20)
			sparse(t, filepath.Join(dir, "b.bin"), 10<<20+1)
		}, paths: []string{"a.bin", "b.bin"}, want: large},
		// 15 B and twice 4 EiB add up past int64: a sum that wrapped would pass, and the reading would fail on
		// locked.txt instead.
		{name: "sizes past int64", place: func(t *testing.T, dir, _ string) {
			lock(t, dir)
			for _, name := range []string{"a.bin", "b.bin"} {
				path := filepath.Join(dir, name)
				mustWrite(t, path, nil)
				if err := os.Truncate(path, 1<<62); err != nil {
					t.Skipf("the file system takes no file of 4 EiB: %v", err)
				}
			}
		}, paths: []string{"locked.txt", "a.bin", "b.bin"}, want: large},
		{name: "good before missing", paths: []string{"notes.txt", "missing.txt"}, want: missing},
		{name: "good before FIFO", place: makeFIFO, paths: []string{"notes.txt", "fifo"}, want: isFIFO, fifo: true},
		{name: "good before escape", paths: []string{"notes.txt", "../outside/secret"}, want: "Cannot attach ../outside/secret: " + escape + "."},
		{name: "11 paths", paths: slices.Repeat([]string{"notes.txt"}, 11), noLog: true},
	} {
		for _, tool := range []string{"create_draft", "send_reply"} {
			t.Run(tool+", "+tt.name, func(t *testing.T) {
				parent := tempFolder(t)
				dir, out := filepath.Join(parent, "att"), filepath.Join(parent, "outside")
				mustMkdir(t, dir)
				mustMkdir(t, out)
				mustWrite(t, filepath.Join(dir, "notes.txt"), notesText)
				mustWrite(t, filepath.Join(out, "secret"), []byte("made-up secret"))
				if tt.place != nil && !tt.after {
					tt.place(t, dir, out)
				}

				fake := fakeapi.New(t)
				var cs *mcp.ClientSession
				var buf *bytes.Buffer
				if tt.off {
					server, _, b := newServer(t, newClient(fake))
					cs, buf = connect(t, server), b
				} else {
					cs, buf = attachmentSession(t, fake, dir)
				}
				if tt.place != nil && tt.after {
					tt.place(t, dir, out)
				}

				if tt.fifo {
					defer watchFIFO(t, filepath.Join(dir, "fifo"))()
				}
				expand := strings.NewReplacer("{DIR}", dir, "{OUT}", out)
				paths := make([]string, len(tt.paths))
				for i, p := range tt.paths {
					paths[i] = expand.Replace(p)
				}
				text, isError := call(t, cs, tool, map[string]any{"conversation_id": 1042, "text": "Hi", "attachments": paths})
				if tt.noLog {
					if !isError {
						t.Errorf("accepted, got %q", text)
					}
				} else if want := expand.Replace(tt.want); !isError || text != want {
					t.Errorf("got %q, isError %v, want %q", text, isError, want)
				}
				if got := requests(fake); len(got) != 0 {
					t.Errorf("requests: %v", got)
				}
				log := buf.String()
				if tt.noLog {
					if log != "" {
						t.Errorf("log: %q", log)
					}
				} else if !strings.HasPrefix(log, "fs-mcp: call "+tool+": failed in ") || strings.Count(log, "\n") != 1 {
					t.Errorf("log: %q", log)
				}
				if strings.Contains(log, parent) {
					t.Error("the log holds the folder's path")
				}
			})
		}
	}
}

func TestReadAttachment(t *testing.T) {
	dir := tempFolder(t)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })

	// A file that grew since its size was checked: the limit is what is left of the budget.
	mustWrite(t, filepath.Join(dir, "grew.txt"), []byte("0123456789a"))
	if _, err := readAttachment(root, "grew.txt", "grew.txt", 10); err != errTooLarge {
		t.Errorf("11 bytes against a limit of 10: %v", err)
	}
	if data, err := readAttachment(root, "grew.txt", "grew.txt", 11); err != nil || string(data) != "0123456789a" {
		t.Errorf("11 bytes against a limit of 11: %d bytes, %v", len(data), err)
	}

	// A FIFO put in a file's place after its check.
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	stop := watchFIFO(t, fifo)
	_, err = readAttachment(root, "fifo", "fifo", 10)
	stop()
	if err == nil || err.Error() != "Cannot attach fifo: not a regular file." {
		t.Errorf("FIFO: %v", err)
	}
}

func TestMimeType(t *testing.T) {
	for _, tt := range []struct {
		name string
		data []byte
		want string
	}{
		{"a.png", nil, "image/png"},
		{"A.PDF", nil, "application/pdf"},
		{"a.txt", nil, "text/plain"},
		{"a.html", nil, "text/html"},
		{"scan", []byte("\x89PNG\r\n\x1a\nmade-up"), "image/png"},
		{"readme", []byte("Made-up readme.\n"), "text/plain"},
		{"data", []byte{0, 1, 2}, "application/octet-stream"},
	} {
		if got := mimeType(tt.name, tt.data); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

// slowPost makes fake answer the thread request after 500 ms, or when the request is done.
func slowPost(fake *fakeapi.Server) {
	ok := fakeapi.Respond(201, `{"id":2756871}`)
	fake.Override("POST /api/conversations/{id}/threads", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(500 * time.Millisecond):
			ok.ServeHTTP(w, r)
		case <-r.Context().Done():
		}
	}))
}

func TestAttachmentsLongTimeout(t *testing.T) {
	dir := tempFolder(t)
	mustWrite(t, filepath.Join(dir, "notes.txt"), notesText)
	for _, tt := range []struct {
		tool, withoutFiles, withFiles string
	}{
		{"create_draft", "Cannot reach FreeScout: no answer within 1 s; the draft may have been saved anyway: check with get_conversation before trying again.",
			"Draft saved in conversation 1042 (thread 2756871); nothing was sent.\nAttachments: notes.txt (15 B)\nOpen it at {URL}/conversation/1042"},
		{"send_reply", "Cannot reach FreeScout: no answer within 1 s; the reply may have been sent anyway: check with get_conversation before trying again.",
			"Reply sent in conversation 1042 (thread 2756871); FreeScout emails it from its queue.\nAttachments: notes.txt (15 B)"},
	} {
		for _, withFiles := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, with files %v", tt.tool, withFiles), func(t *testing.T) {
				fake := fakeapi.New(t)
				slowPost(fake)
				client := newClient(fake)
				client.Timeout = 100 * time.Millisecond
				client.LongTimeout = 5 * time.Second
				root, err := os.OpenRoot(dir)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { root.Close() })
				server, _, _ := newServerWithFolders(t, client, root, nil)
				args := map[string]any{"conversation_id": 1042, "text": "Hi"}
				want := tt.withoutFiles
				if withFiles {
					args["attachments"] = []string{"notes.txt"}
					want = strings.ReplaceAll(tt.withFiles, "{URL}", fake.URL)
				}
				text, isError := call(t, connect(t, server), tt.tool, args)
				if text != want || isError == withFiles {
					t.Errorf("got %q, isError %v, want %q", text, isError, want)
				}
			})
		}
	}
}

func TestAttachments413(t *testing.T) {
	dir := tempFolder(t)
	mustWrite(t, filepath.Join(dir, "notes.txt"), notesText)
	for _, tool := range []string{"create_draft", "send_reply"} {
		for _, tt := range []struct {
			name        string
			attachments []string
			want, log   string
		}{
			{"with files", []string{"notes.txt"}, "The attachments are too large for this FreeScout server (413).", "HTTP 413"},
			{"without files", nil, "FreeScout API 413 POST conversations/1042/threads: no details", "HTTP 413"},
		} {
			t.Run(tool+", "+tt.name, func(t *testing.T) {
				fake := fakeapi.New(t)
				fake.Override("POST /api/conversations/{id}/threads", fakeapi.Respond(413,
					"<html><head><title>413 Request Entity Too Large</title></head><body>made-up</body></html>"))
				cs, buf := attachmentSession(t, fake, dir)
				args := map[string]any{"conversation_id": 1042, "text": "Hi"}
				if tt.attachments != nil {
					args["attachments"] = tt.attachments
				}
				text, isError := call(t, cs, tool, args)
				if !isError || text != tt.want {
					t.Errorf("got %q, isError %v, want %q", text, isError, tt.want)
				}
				if got := requests(fake); !reflect.DeepEqual(got, []string{readConversationRequest, postRequest}) {
					t.Errorf("requests: %v", got) // no retry
				}
				if !strings.Contains(buf.String(), tt.log+" in ") {
					t.Errorf("log: %q", buf)
				}
			})
		}
	}
}
