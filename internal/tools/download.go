package tools

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/Chi-teck/fs-mcp/internal/freescout"
)

const (
	// maxDownload is the largest attachment download_attachment saves: 50 MB.
	maxDownload = 50 << 20
	// maxName is the most bytes of a saved file's name after its "<attachment ID>-" prefix.
	maxName = 100
)

type downloadAttachmentArgs struct {
	ConversationID int `json:"conversation_id" jsonschema:"Conversation the attachment is in"`
	AttachmentID   int `json:"attachment_id" jsonschema:"Attachment, from get_conversation"`
}

// downloadAttachmentSchema returns download_attachment's input schema, its argument rules added.
func downloadAttachmentSchema() *jsonschema.Schema {
	s := schemaFor[downloadAttachmentArgs]()
	ids(s, "conversation_id", "attachment_id")
	return s
}

// downloadAttachmentDescription names the download folder, or says that downloading is off.
func downloadAttachmentDescription(downloads *os.Root) string {
	if downloads == nil {
		return "Downloading attachments is off: the server has no download folder."
	}
	return "Download one attachment of a conversation to the folder " + downloads.Name() + " and return the file's path; open the file with your own tools. " +
		"Any file type, up to 50 MB. " +
		"Find attachment IDs with get_conversation. " +
		"Attachments may hold scans of personal documents: download only what the task needs."
}

// downloadAttachment saves one attachment of a conversation as <download folder>/<conversation ID>/<attachment
// ID>-<name> and shows where. The file's URL comes from the conversation and never reaches a result, an error or a
// log line.
func (h *handlers) downloadAttachment(ctx context.Context, a downloadAttachmentArgs) (string, error) {
	if h.downloads == nil {
		return "", errors.New("Downloading attachments is off: FS_MCP_DOWNLOAD_DIR is not set.")
	}
	var c freescout.Conversation
	if err := h.client.Get(ctx, "conversations/"+strconv.Itoa(a.ConversationID), url.Values{"embed": {"threads"}}, &c); err != nil {
		return "", restate(err, conversationNotFound(a.ConversationID))
	}
	var att freescout.Attachment
	var threadID int
	found := false
search:
	for _, t := range c.Embedded.Threads {
		for _, x := range t.Embedded.Attachments {
			if x.ID == a.AttachmentID {
				att, threadID, found = x, t.ID, true
				break search
			}
		}
	}
	if !found {
		return "", fmt.Errorf("Conversation %d has no attachment %d.", a.ConversationID, a.AttachmentID)
	}
	if att.Size != nil && *att.Size > maxDownload {
		return "", fmt.Errorf("Attachment %d is larger than the 50 MB download limit.", a.AttachmentID)
	}
	if att.FileURL == "" {
		// Download would otherwise request the origin's own page.
		return "", fmt.Errorf("FreeScout sent no file URL for attachment %d.", a.AttachmentID)
	}
	data, err := h.client.Download(ctx, att.FileURL, maxDownload)
	if err != nil {
		if e, ok := errors.AsType[*freescout.Error](err); ok && e.Status == http.StatusNotFound {
			return "", &restated{fmt.Sprintf("The file of attachment %d is missing on the FreeScout server (404).", a.AttachmentID), err}
		}
		// A 403 here means a file name or token that does not match, not the key's rights: restate would misname it.
		return "", err
	}

	dir := strconv.Itoa(a.ConversationID)
	name := filepath.Join(dir, strconv.Itoa(a.AttachmentID)+"-"+fileName(att.FileName))
	path := filepath.Join(h.downloads.Name(), name)
	if err := saveFile(h.downloads, dir, name, data); err != nil {
		if pe, ok := errors.AsType[*fs.PathError](err); ok {
			err = pe.Err // the sentence names the path itself
		}
		return "", fmt.Errorf("Cannot save attachment %d to %s: %v.", a.AttachmentID, path, err)
	}

	var b strings.Builder
	field(&b, "ID", strconv.Itoa(att.ID))
	field(&b, "File name", att.FileName)
	field(&b, "MIME type", att.MimeType)
	field(&b, "Size", sizeText(int64(len(data))))
	field(&b, "Thread", strconv.Itoa(threadID))
	field(&b, "Conversation", strconv.Itoa(c.ID))
	field(&b, "Saved to", path)
	return strings.TrimSuffix(b.String(), "\n"), nil
}

// saveFile writes data to name, a file in the subfolder dir, through root, so that no ".." or symlink leads outside
// the download folder. A new subfolder gets mode 0700 and a new file 0600; an earlier copy is replaced in place. If
// writing fails after the file was opened, the file is removed, so that no partial copy stays.
func saveFile(root *os.Root, dir, name string, data []byte) error {
	if err := root.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err // nothing of ours is there: remove nothing
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		root.Remove(name)
	}
	return err
}

// fileName turns the name a sender chose into one that is safe to save under. It keeps the text after the last "/"
// or "\"; removes control, format and line-separator characters, which could forge lines in output or make a name
// display differently from what it is; removes leading dots and spaces, so that the file is never hidden; cuts a
// name over maxName bytes on a character boundary, keeping its extension; and gives "file" when nothing is left.
func fileName(s string) string {
	s = s[strings.LastIndexAny(s, `/\`)+1:]
	s = strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimLeft(s, ". ")
	if len(s) > maxName {
		ext := filepath.Ext(s)
		if len(ext) > maxName/2 { // no file type: cut the whole name
			ext = ""
		}
		cut := maxName - len(ext)
		for !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + ext
	}
	if s == "" {
		return "file"
	}
	return s
}
