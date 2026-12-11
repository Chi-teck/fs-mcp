package tools

// The files that drafts and replies attach. They come only from the attachment folder, through the handle main
// opened at startup, so that no "..", absolute path or symlink, even one created later, leads outside: replies go to
// people outside the company, and a customer's email could ask the model to attach ~/.ssh/… or a project's .env. The
// folder limits which files the server reads; it does not stop the model from putting text it has into a reply. Hard
// links and mounts placed in the folder are not detected: whoever can write there decides what it holds.

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/Chi-teck/fs-mcp/internal/freescout"
)

const (
	// maxAttachments is the most files a draft or a reply takes.
	maxAttachments = 10
	// maxAttachmentBytes is the most bytes of a call's files together: 20 MB. They travel in base64 inside one JSON
	// request and are held in memory.
	maxAttachmentBytes = 20 << 20
	// maxPath is the most characters of an attachment's path.
	maxPath = 1024
)

// errTooLarge refuses files over maxAttachmentBytes in all, whether their sizes say so before reading or the reading
// finds more.
var errTooLarge = errors.New("The attachments are larger than the 20 MB limit in all.")

// attachmentSentence is the last sentence of create_draft's and send_reply's descriptions: the folder files must be
// in, or that attaching is off.
func attachmentSentence(attachments *os.Root) string {
	if attachments == nil {
		return "Attachments are off: the server has no attachment folder."
	}
	return "Attachments: paths of files in " + attachments.Name() + ", at most 10 files and 20 MB in all."
}

// readAttachments checks the files at paths, relative to the attachment folder or absolute under it, then reads them
// through the folder's handle, all before any request: the first problem fails the call and nothing is sent. No
// paths give no files, whether attaching is on or off.
func (h *handlers) readAttachments(paths []string) ([]freescout.NewAttachment, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	if h.attachments == nil {
		return nil, errors.New("Attachments are off: FS_MCP_ATTACHMENT_DIR is not set.")
	}
	dir := h.attachments.Name()
	names := make([]string, len(paths))
	var total int64
	for i, path := range paths {
		name := path
		if filepath.IsAbs(path) {
			// The handle refuses every absolute name, so one under the folder is made relative to it; any ".." or
			// symlink left in it is the handle's to refuse.
			var ok bool
			if name, ok = strings.CutPrefix(path, dir+string(filepath.Separator)); !ok {
				return nil, fmt.Errorf("Cannot attach %s: it is not in the attachment folder %s.", path, dir)
			}
		}
		// Stat rather than open: opening a FIFO would wait for a writer.
		info, err := h.attachments.Stat(name)
		if err != nil {
			return nil, attachError(path, err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("Cannot attach %s: not a regular file.", path)
		}
		if info.Size() == 0 { // FreeScout drops an empty file without a word
			return nil, fmt.Errorf("Cannot attach %s: the file is empty.", path)
		}
		names[i] = name
		// Capped: sizes as large as sparse files can claim would otherwise add up past int64 and wrap the sum.
		total += min(info.Size(), maxAttachmentBytes+1)
	}
	if total > maxAttachmentBytes {
		return nil, errTooLarge
	}
	files := make([]freescout.NewAttachment, len(paths))
	left := int64(maxAttachmentBytes)
	for i, name := range names {
		data, err := readAttachment(h.attachments, paths[i], name, left)
		if err != nil {
			return nil, err
		}
		left -= int64(len(data))
		files[i] = freescout.NewAttachment{FileName: filepath.Base(name), MimeType: mimeType(name, data), Data: data}
	}
	return files, nil
}

// readAttachment reads the file name through root, at most limit bytes: a file that grew since its size was checked
// fails rather than pass the limit. path is the name as the model gave it, for the sentences.
func readAttachment(root *os.Root, path, name string, limit int64) ([]byte, error) {
	// O_NONBLOCK, and the check on the open file: a FIFO put in the file's place since its check would otherwise
	// make the open wait for a writer.
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, attachError(path, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, attachError(path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("Cannot attach %s: not a regular file.", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, attachError(path, err)
	}
	if int64(len(data)) > limit {
		return nil, errTooLarge
	}
	return data, nil
}

// attachError words a failure to find, open or read the file at path, as the model gave it: a missing file as
// missing, any other failure with its cause as Go words it, such as "path escapes from parent" for a ".." or a
// symlink that leads outside the folder.
func attachError(path string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("Cannot attach %s: no such file in the attachment folder.", path)
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err // the sentence names the path as given
	}
	return fmt.Errorf("Cannot attach %s: %v.", path, err)
}

// mimeType is a file's MIME type from its name's extension, else from its first bytes, without parameters such as
// charset. The extensions come from Go's table and the machine's MIME database, so a rare one can get another type,
// or none, on another machine.
func mimeType(name string, data []byte) string {
	t := mime.TypeByExtension(filepath.Ext(name))
	if t == "" {
		t = http.DetectContentType(data)
	}
	t, _, _ = strings.Cut(t, ";")
	return strings.TrimSpace(t)
}

// attachmentsLine is the outputs' line naming the files sent, each with its size, after a line break; "" when there
// are none.
func attachmentsLine(files []freescout.NewAttachment) string {
	if len(files) == 0 {
		return ""
	}
	parts := make([]string, len(files))
	for i, f := range files {
		parts[i] = oneLine(f.FileName) + " (" + sizeText(int64(len(f.Data))) + ")"
	}
	return "\nAttachments: " + strings.Join(parts, ", ")
}
