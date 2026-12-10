package tools

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Chi-teck/fs-mcp/internal/fakeapi"
	"github.com/Chi-teck/fs-mcp/internal/freescout"
)

// receiptPath is where the fake serves attachment 71's file, and receiptBytes what it serves.
const receiptPath = "/storage/attachment/1/2/3/receipt.txt"

var receiptBytes = []byte("Made-up receipt: 1 widget, 10.00 EUR.\n")

const conversationRequest = "GET /api/conversations/1042?embed=threads"
const receiptRequest = "GET " + receiptPath + "?id=71&token=fake-token-71a"

// downloadFolder returns a new temporary folder with symlinks resolved, as config.Load gives a download folder.
func downloadFolder(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// downloadSession connects a session to a server over fake whose download folder is dir, and returns it with what
// the server logs.
func downloadSession(t *testing.T, fake *fakeapi.Server, dir string) (*mcp.ClientSession, *bytes.Buffer) {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	server, _, buf := newServerWithDownloads(t, newClient(fake), root)
	return connect(t, server), buf
}

// noFileURL fails the test when text holds any part of an attachment's file URL, as the fake makes them.
func noFileURL(t *testing.T, text string) {
	t.Helper()
	for _, part := range []string{"help.example.com", "storage/attachment", "token", "?id="} {
		if strings.Contains(text, part) {
			t.Errorf("%q holds %q", text, part)
		}
	}
}

// receipt returns attachment 71 as the API sends it, named name.
func receipt(name string) map[string]any {
	return map[string]any{
		"id": 71, "fileName": name, "mimeType": "text/plain", "size": 38,
		"fileUrl": "https://help.example.com/storage/attachment/1/2/3/receipt.txt?id=71&token=fake-token-71a",
	}
}

// setAttachments makes attachments the only attachments of conversation 1042's customer thread 2756852.
func setAttachments(fake *fakeapi.Server, attachments ...map[string]any) {
	list := make([]any, len(attachments))
	for i, a := range attachments {
		list[i] = a
	}
	thread := threadList(fake.Conversations[0])[3].(map[string]any)
	thread["_embedded"] = map[string]any{"attachments": list}
}

// tree lists everything under dir, relative to it: folders end with a slash, symlinks show their target.
func tree(t *testing.T, dir string) []string {
	t.Helper()
	var got []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == dir {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, _ := os.Readlink(path)
			rel += " -> " + target
		case d.IsDir():
			rel += "/"
		}
		got = append(got, rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func mustMode(t *testing.T, path string, want fs.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != want {
		t.Errorf("%s has mode %v, want %v", filepath.Base(path), info.Mode().Perm(), want)
	}
}

func TestFileName(t *testing.T) {
	a := func(n int) string { return strings.Repeat("a", n) }
	for _, tt := range []struct{ name, in, want string }{
		{"plain", "receipt.png", "receipt.png"},
		{"parent folder", "../x", "x"},
		{"deeper", "../../etc/passwd", "passwd"},
		{"backslash", `a\b`, "b"},
		{"windows path", `C:\Users\me\scan.pdf`, "scan.pdf"},
		{"trailing separator", "docs/", "file"},
		{"hidden", ".hidden", "hidden"},
		{"dots and spaces", " . .x.txt", "x.txt"},
		{"dots", "..", "file"},
		{"three dots", "...", "file"},
		{"spaces", "  ", "file"},
		{"empty", "", "file"},
		{"line break", "\n", "file"},
		{"control characters", "a\x00b\tc\x7fd\u0085e.txt", "abcde.txt"},
		{"control before dot", "\x01.env", "env"},
		{"forged lines", "receipt\n---\nID: 1.txt", "receipt---ID: 1.txt"},
		{"line separators", "a\u2028b\u2029c.txt", "abc.txt"},
		{"bidi override", "invoice\u202Efdp.exe", "invoicefdp.exe"},
		{"zero-width space", "\u200B.env", "env"},
		{"100 bytes", a(100), a(100)},
		{"101 bytes", a(101), a(100)},
		{"cut on a character boundary", "a" + strings.Repeat("€", 40) + ".pdf", "a" + strings.Repeat("€", 31) + ".pdf"},
		{"no file type", a(60) + "." + strings.Repeat("b", 60), a(60) + "." + strings.Repeat("b", 39)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := fileName(tt.in)
			if got != tt.want {
				t.Errorf("fileName(%q) = %q, want %q", tt.in, got, tt.want)
			}
			if !utf8.ValidString(got) || len(got) > 100 {
				t.Errorf("fileName(%q) is %d bytes, valid UTF-8: %v", tt.in, len(got), utf8.ValidString(got))
			}
		})
	}
}

func TestDownloadAttachment(t *testing.T) {
	dir := downloadFolder(t)
	fake := fakeapi.New(t)
	cs, buf := downloadSession(t, fake, dir)
	args := map[string]any{"conversation_id": 1042, "attachment_id": 71}

	text, isError := call(t, cs, "download_attachment", args)
	want := "ID: 71\nFile name: receipt.txt\nMIME type: text/plain\nSize: 38 B\nThread: 2756852\nConversation: 1042\n" +
		"Saved to: " + dir + "/1042/71-receipt.txt"
	if isError || text != want {
		t.Errorf("got %q, isError %v", text, isError)
	}
	// The file comes from the fake's origin, though the file URL names another host.
	if got := requests(fake); len(got) != 2 || got[0] != conversationRequest || got[1] != receiptRequest {
		t.Errorf("requests: %v", got)
	}
	path := filepath.Join(dir, "1042", "71-receipt.txt")
	if !bytes.Equal(mustRead(t, path), receiptBytes) {
		t.Error("the file does not hold the fake's bytes")
	}
	mustMode(t, filepath.Dir(path), 0o700)
	mustMode(t, path, 0o600)
	noFileURL(t, text)
	noFileURL(t, buf.String())

	// Saving again replaces the file: shorter bytes, so that an open without truncation would leave the old tail.
	fake = fakeapi.New(t)
	fake.Files[receiptPath] = []byte("New.\n")
	cs, buf = downloadSession(t, fake, dir)
	text, isError = call(t, cs, "download_attachment", args)
	if isError || !strings.HasSuffix(text, "\nSaved to: "+path) {
		t.Errorf("second call: %q, isError %v", text, isError)
	}
	if got := mustRead(t, path); string(got) != "New.\n" {
		t.Errorf("the file holds %q after the second call", got)
	}
	mustMode(t, path, 0o600)
	noFileURL(t, text)
	noFileURL(t, buf.String())
}

func TestDownloadAttachmentOff(t *testing.T) {
	fake := fakeapi.New(t)
	text, isError := runArgs(t, fake, "download_attachment", map[string]any{"conversation_id": 1042, "attachment_id": 71})
	if !isError || text != "Downloading attachments is off: FS_MCP_DOWNLOAD_DIR is not set." {
		t.Errorf("got %q, isError %v", text, isError)
	}
	if got := requests(fake); len(got) != 0 {
		t.Errorf("requests: %v", got)
	}
}

func TestDownloadAttachmentFailures(t *testing.T) {
	for _, tt := range []struct {
		name     string
		args     map[string]any
		setup    func(*fakeapi.Server)
		want     string
		outcome  string
		requests int // how many requests the fake gets
	}{
		{"unknown conversation", map[string]any{"conversation_id": 9999, "attachment_id": 71}, nil,
			"Conversation 9999 not found (404).", "HTTP 404", 1},
		{"conversation refused", map[string]any{"conversation_id": 1042, "attachment_id": 71}, func(f *fakeapi.Server) {
			f.Override("GET /api/conversations/{id}", fakeapi.Respond(403, `{"message":"Made-up refusal"}`))
		}, "FreeScout refused: the key is read-only, or its owner cannot access this mailbox (403).", "HTTP 403", 1},
		{"attachment not listed", map[string]any{"conversation_id": 1042, "attachment_id": 99}, nil,
			"Conversation 1042 has no attachment 99.", "failed", 1},
		{"listed size over the limit", map[string]any{"conversation_id": 1042, "attachment_id": 71}, func(f *fakeapi.Server) {
			a := receipt("receipt.txt")
			a["size"] = 52428801
			setAttachments(f, a)
		}, "Attachment 71 is larger than the 50 MB download limit.", "failed", 1},
		{"file missing", map[string]any{"conversation_id": 1042, "attachment_id": 72}, nil,
			"The file of attachment 72 is missing on the FreeScout server (404).", "HTTP 404", 2},
		{"empty file URL", map[string]any{"conversation_id": 1042, "attachment_id": 71}, func(f *fakeapi.Server) {
			a := receipt("receipt.txt")
			a["fileUrl"] = ""
			setAttachments(f, a)
		}, "FreeScout sent no file URL for attachment 71.", "failed", 1},
		{"null file URL", map[string]any{"conversation_id": 1042, "attachment_id": 71}, func(f *fakeapi.Server) {
			a := receipt("receipt.txt")
			a["fileUrl"] = nil
			setAttachments(f, a)
		}, "FreeScout sent no file URL for attachment 71.", "failed", 1},
		{"file refused", map[string]any{"conversation_id": 1042, "attachment_id": 71}, func(f *fakeapi.Server) {
			f.Override("GET "+receiptPath, fakeapi.Respond(403, "<html><body>Forbidden</body></html>"))
		}, "FreeScout API 403 GET attachment file: no details", "HTTP 403", 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := downloadFolder(t)
			fake := fakeapi.New(t)
			if tt.setup != nil {
				tt.setup(fake)
			}
			cs, buf := downloadSession(t, fake, dir)
			text, isError := call(t, cs, "download_attachment", tt.args)
			if !isError || text != tt.want {
				t.Errorf("got %q, isError %v", text, isError)
			}
			if got := requests(fake); len(got) != tt.requests {
				t.Errorf("requests: %v", got)
			}
			if got := tree(t, dir); len(got) != 0 {
				t.Errorf("the folder holds %v", got)
			}
			if !strings.Contains(buf.String(), "call download_attachment: "+tt.outcome+" in ") {
				t.Errorf("log: %q", buf)
			}
			noFileURL(t, text)
			noFileURL(t, buf.String())
		})
	}
}

func TestDownloadAttachmentNames(t *testing.T) {
	long := "a" + strings.Repeat("€", 40) + ".pdf"
	for _, tt := range []struct {
		name  string // the attachment's fileName
		shown string // the File name: line's value; "" leaves the line out
		saved string // the saved file's name after "71-"
	}{
		{"../x", "../x", "x"},
		{`a\b`, `a\b`, "b"},
		{`..\..\x`, `..\..\x`, "x"},
		{". .hidden", ". .hidden", "hidden"},
		{"a\x01b\x7f.txt", "a\x01b\x7f.txt", "ab.txt"},
		{long, long, "a" + strings.Repeat("€", 31) + ".pdf"},
		{"..", "..", "file"},
		{"/", "/", "file"},
		{"", "", "file"},
		{"receipt\n---\nID: 1.txt", "receipt --- ID: 1.txt", "receipt---ID: 1.txt"},
		{"a\u2028b.txt", "a b.txt", "ab.txt"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			parent := downloadFolder(t)
			dl := filepath.Join(parent, "dl")
			mustMkdir(t, dl)
			fake := fakeapi.New(t)
			setAttachments(fake, receipt(tt.name))
			cs, buf := downloadSession(t, fake, dl)

			text, isError := call(t, cs, "download_attachment", map[string]any{"conversation_id": 1042, "attachment_id": 71})
			// A name adds no line of its own: File name: shows it on one line, Saved to: as cleaned.
			want := "ID: 71\n"
			if tt.shown != "" {
				want += "File name: " + tt.shown + "\n"
			}
			want += "MIME type: text/plain\nSize: 38 B\nThread: 2756852\nConversation: 1042\nSaved to: " + dl + "/1042/71-" + tt.saved
			if isError || text != want {
				t.Errorf("got %q, isError %v", text, isError)
			}
			if !bytes.Equal(mustRead(t, filepath.Join(dl, "1042", "71-"+tt.saved)), receiptBytes) {
				t.Error("the file does not hold the fake's bytes")
			}
			if got := tree(t, parent); len(got) != 3 || got[0] != "dl/" || got[1] != "dl/1042/" || got[2] != "dl/1042/71-"+tt.saved {
				t.Errorf("the temporary folder holds %v", got)
			}
			noFileURL(t, text)
			noFileURL(t, buf.String())
		})
	}
}

func TestDownloadAttachmentSymlinks(t *testing.T) {
	secret := []byte("Made-up secret.\n")
	for _, tt := range []struct {
		name  string
		place func(t *testing.T, dl, outside string)
	}{
		{"subfolder, relative", func(t *testing.T, dl, outside string) {
			mustSymlink(t, "../outside", filepath.Join(dl, "1042"))
		}},
		{"subfolder, absolute", func(t *testing.T, dl, outside string) {
			mustSymlink(t, outside, filepath.Join(dl, "1042"))
		}},
		{"file, existing target", func(t *testing.T, dl, outside string) {
			mustMkdir(t, filepath.Join(dl, "1042"))
			mustSymlink(t, "../../outside/secret", filepath.Join(dl, "1042", "71-receipt.txt"))
		}},
		{"file, missing target", func(t *testing.T, dl, outside string) {
			mustMkdir(t, filepath.Join(dl, "1042"))
			mustSymlink(t, "../../outside/new", filepath.Join(dl, "1042", "71-receipt.txt"))
		}},
	} {
		for _, when := range []string{"before startup", "after startup"} {
			t.Run(tt.name+", "+when, func(t *testing.T) {
				parent := downloadFolder(t)
				dl, outside := filepath.Join(parent, "dl"), filepath.Join(parent, "outside")
				mustMkdir(t, dl)
				mustMkdir(t, outside)
				if err := os.WriteFile(filepath.Join(outside, "secret"), secret, 0o600); err != nil {
					t.Fatal(err)
				}
				fake := fakeapi.New(t)
				if when == "before startup" {
					tt.place(t, dl, outside)
				}
				cs, buf := downloadSession(t, fake, dl)
				if when == "after startup" {
					tt.place(t, dl, outside)
				}

				text, isError := call(t, cs, "download_attachment", map[string]any{"conversation_id": 1042, "attachment_id": 71})
				want := "Cannot save attachment 71 to " + dl + "/1042/71-receipt.txt: path escapes from parent."
				if !isError || text != want {
					t.Errorf("got %q, isError %v", text, isError)
				}
				if got := tree(t, outside); len(got) != 1 || got[0] != "secret" || !bytes.Equal(mustRead(t, filepath.Join(outside, "secret")), secret) {
					t.Errorf("outside holds %v", got)
				}
				noFileURL(t, text)
				noFileURL(t, buf.String())
			})
		}
	}

	t.Run("a folder at the file's path is not deleted", func(t *testing.T) {
		dl := downloadFolder(t)
		path := filepath.Join(dl, "1042", "71-receipt.txt")
		mustMkdir(t, filepath.Dir(path))
		mustMkdir(t, path)
		cs, buf := downloadSession(t, fakeapi.New(t), dl)
		text, isError := call(t, cs, "download_attachment", map[string]any{"conversation_id": 1042, "attachment_id": 71})
		if want := "Cannot save attachment 71 to " + path + ": is a directory."; !isError || text != want {
			t.Errorf("got %q, isError %v", text, isError)
		}
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			t.Errorf("the folder is gone: %v", err)
		}
		noFileURL(t, text)
		noFileURL(t, buf.String())
	})
}

func mustSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestDownloadAttachmentLimits(t *testing.T) {
	args := map[string]any{"conversation_id": 1042, "attachment_id": 71}

	t.Run("exactly 50 MB", func(t *testing.T) {
		dir := downloadFolder(t)
		fake := fakeapi.New(t)
		fake.Files[receiptPath] = bytes.Repeat([]byte("x"), 50<<20)
		a := receipt("receipt.txt")
		a["size"] = 50 << 20
		setAttachments(fake, a)
		cs, buf := downloadSession(t, fake, dir)
		text, isError := call(t, cs, "download_attachment", args)
		if isError || !strings.Contains(text, "\nSize: 50 MB\n") {
			t.Errorf("got %q, isError %v", text, isError)
		}
		if info, err := os.Stat(filepath.Join(dir, "1042", "71-receipt.txt")); err != nil || info.Size() != 50<<20 {
			t.Errorf("the saved file: %v, %v", info, err)
		}
		noFileURL(t, text)
		noFileURL(t, buf.String())
	})

	for _, tt := range []struct {
		name  string
		setup func(*fakeapi.Server)
		want  string
	}{
		{"a byte over 50 MB", func(f *fakeapi.Server) {
			f.Files[receiptPath] = bytes.Repeat([]byte("x"), 50<<20+1) // listed as 38 B
		}, "FreeScout API 200 GET attachment file: the response is larger than 50 MB"},
		{"cut short", func(f *fakeapi.Server) {
			f.Override("GET "+receiptPath, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Length", "38")
				w.Write([]byte("Cut."))
			}))
		}, "Cannot reach FreeScout: unexpected EOF"},
		{"server error", func(f *fakeapi.Server) {
			f.Override("GET "+receiptPath, fakeapi.Respond(500, "<html><body>Server error</body></html>"))
		}, "FreeScout API 500 GET attachment file: no details"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := downloadFolder(t)
			fake := fakeapi.New(t)
			tt.setup(fake)
			cs, buf := downloadSession(t, fake, dir)
			text, isError := call(t, cs, "download_attachment", args)
			if !isError || text != tt.want {
				t.Errorf("got %q, isError %v", text, isError)
			}
			if got := tree(t, dir); len(got) != 0 {
				t.Errorf("the folder holds %v", got)
			}
			noFileURL(t, text)
			noFileURL(t, buf.String())
		})
	}

	t.Run("cancelled", func(t *testing.T) {
		dir := downloadFolder(t)
		fake := fakeapi.New(t)
		started := make(chan struct{})
		fake.Override("GET "+receiptPath, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte("Part."))
			w.(http.Flusher).Flush()
			close(started)
			<-r.Context().Done()
		}))
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { root.Close() })
		// Called directly: through the SDK the handler would still run after the call returned.
		h := &handlers{client: newClient(fake), downloads: root}
		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			<-started
			cancel()
		}()
		_, err = h.downloadAttachment(ctx, downloadAttachmentArgs{ConversationID: 1042, AttachmentID: 71})
		var e *freescout.Error
		if !errors.As(err, &e) || err.Error() != "The request to FreeScout was cancelled." {
			t.Errorf("got %v", err)
		}
		if got := tree(t, dir); len(got) != 0 {
			t.Errorf("the folder holds %v", got)
		}
		noFileURL(t, err.Error())
	})
}
