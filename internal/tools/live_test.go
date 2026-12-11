package tools

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Chi-teck/fs-mcp/internal/config"
	"github.com/Chi-teck/fs-mcp/internal/freescout"
)

// liveClient returns a client for the test instance named by FREESCOUT_TEST_URL and FREESCOUT_TEST_API_KEY; it skips
// the test when either is unset. It never reads the server's FS_MCP_* variables.
func liveClient(t *testing.T) *freescout.Client {
	t.Helper()
	u, key := os.Getenv("FREESCOUT_TEST_URL"), os.Getenv("FREESCOUT_TEST_API_KEY")
	if u == "" || key == "" {
		t.Skip("set FREESCOUT_TEST_URL and FREESCOUT_TEST_API_KEY to run tests against a FreeScout test instance")
	}
	return freescout.New(config.Config{URL: u, APIKey: key}, "test")
}

// liveServer returns a session with the server for the test instance, acting as the key's owner, and that owner; it
// skips the test when the instance's variables are unset.
func liveServer(t *testing.T) (*mcp.ClientSession, freescout.User) {
	t.Helper()
	return liveServerWithFolders(t, nil, nil)
}

// liveServerWithFolders is liveServer with the attachment and download folders' handles; nil turns a folder off.
func liveServerWithFolders(t *testing.T, attachments, downloads *os.Root) (*mcp.ClientSession, freescout.User) {
	t.Helper()
	client := liveClient(t)
	me, err := client.Me(t.Context())
	if err != nil {
		t.Fatal(err) // the client's sentences hold no names or addresses
	}
	return connect(t, NewServer("test", client, me, attachments, downloads, log.New(io.Discard, "", 0))), me
}

var recordLine = regexp.MustCompile(`^(---|[A-Z][A-Za-z ]*: .*)$`)

// checkShape checks that text is a list: its first line matches first, and every line is a separator or "Key: value".
// Failures name line numbers, never the line.
func checkShape(t *testing.T, text string, first *regexp.Regexp) []string {
	t.Helper()
	all := strings.Split(text, "\n")
	if !first.MatchString(all[0]) {
		t.Errorf("the first line does not match %s", first)
	}
	for i, l := range all {
		if !recordLine.MatchString(l) {
			t.Errorf("line %d is neither a separator nor a field", i+1)
		}
	}
	return all
}

func countMatches(lines []string, re *regexp.Regexp) int {
	n := 0
	for _, l := range lines {
		if re.MatchString(l) {
			n++
		}
	}
	return n
}

// TestLiveListMailboxes checks the shape of the mailbox list on the test instance; it prints nothing from it.
func TestLiveListMailboxes(t *testing.T) {
	cs, _ := liveServer(t)
	text, isError := call(t, cs, "list_mailboxes", nil)
	if isError {
		t.Fatalf("the call failed: %s", text) // an error sentence holds no names or addresses
	}
	all := checkShape(t, text, regexp.MustCompile(`^Mailboxes: [1-9][0-9]*$`))
	if n := countMatches(all, regexp.MustCompile(`^ID: [0-9]+$`)); n == 0 {
		t.Error("no mailbox")
	}
	if n := countMatches(all, regexp.MustCompile(`^Folder: `)); n == 0 {
		t.Error("no folder")
	}
	if n := countMatches(all, regexp.MustCompile(`^Folder error: `)); n != 0 {
		t.Errorf("%d folder requests failed", n)
	}
}

// TestLiveListUsers checks the shape of the user list on the test instance; it prints nothing from it.
func TestLiveListUsers(t *testing.T) {
	cs, me := liveServer(t)
	text, isError := call(t, cs, "list_users", nil)
	if isError {
		t.Fatalf("the call failed: %s", text)
	}
	all := checkShape(t, text, regexp.MustCompile(`^Users: [1-9][0-9]*$`))
	you := regexp.MustCompile(`^ID: [0-9]+ \(you\)$`)
	if n := countMatches(all, you); n != 1 {
		t.Fatalf("%d lines mark the acting user", n)
	}
	for _, l := range all {
		if you.MatchString(l) && l != "ID: "+strconv.Itoa(me.ID)+" (you)" {
			t.Error("the (you) line is not the key owner's")
		}
	}
}

// liveCall calls a tool and returns its text, failing the test on an error result. echo says whether the call's
// arguments came from the code: an error sentence of a call whose arguments came from the instance may quote them, so
// it is never printed.
func liveCall(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any, echo bool) string {
	t.Helper()
	text, isError := call(t, cs, tool, args)
	if isError {
		if echo {
			t.Fatalf("%s %v failed: %s", tool, args, text)
		}
		t.Fatalf("%s failed (arguments from the instance's answers)", tool)
	}
	return text
}

// found matches the first line of a search with results.
func found(noun string) *regexp.Regexp {
	return regexp.MustCompile(`^Found ` + noun + `: [1-9][0-9]*( \(page [1-9][0-9]* of [1-9][0-9]*\))?$`)
}

var (
	// timeLine is a time line in the zone TestMain sets.
	timeLine     = regexp.MustCompile(`^(Created|Updated): [0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}\+03:00$`)
	idLine       = regexp.MustCompile(`^ID: [0-9]+$`)
	customerLine = regexp.MustCompile(`^Customer: .*<([^<>]+)> \(ID: ([1-9][0-9]*)\)$`)
	mailboxLine  = regexp.MustCompile(`^Mailbox: ([1-9][0-9]*)$`)
	pastEndLine  = regexp.MustCompile(`^Page [1-9][0-9]* is past the end: there (is 1 page|are [1-9][0-9]* pages)\.$`)
)

// checkList checks a search's result: the empty-result sentence, the past-the-end sentence, or a list. Which of them
// comes depends on the data the instance holds. It returns the lines.
func checkList(t *testing.T, text, noun string) []string {
	t.Helper()
	if text == "No "+noun+" found." || pastEndLine.MatchString(text) {
		return strings.Split(text, "\n")
	}
	return checkShape(t, text, found(noun))
}

// liveCustomer returns the ID and email address of the customer, and the mailbox ID, of the first of the latest 25
// conversations that has a customer with an address. It skips the test when none has. Its values are never printed.
func liveCustomer(t *testing.T, cs *mcp.ClientSession) (customerID, mailboxID, address string) {
	t.Helper()
	text := liveCall(t, cs, "search_conversations", map[string]any{"limit": 25}, true)
	for _, record := range strings.Split(text, "\n---\n") {
		var customer, mailbox []string
		for _, l := range strings.Split(record, "\n") {
			if m := customerLine.FindStringSubmatch(l); m != nil {
				customer = m
			}
			if m := mailboxLine.FindStringSubmatch(l); m != nil {
				mailbox = m
			}
		}
		if customer != nil && mailbox != nil {
			return customer[2], mailbox[1], customer[1]
		}
	}
	t.Skip("none of the latest conversations has a customer with an email address")
	return
}

// TestLiveSearchConversations checks the shape of conversation searches on the test instance; it prints nothing from
// it.
func TestLiveSearchConversations(t *testing.T) {
	cs, _ := liveServer(t)
	text := liveCall(t, cs, "search_conversations", map[string]any{"limit": 25}, true)
	all := checkList(t, text, "conversations")
	ids := countMatches(all, idLine)
	if ids > 25 {
		t.Errorf("%d conversations on a page of 25", ids)
	}
	if n := countMatches(all, timeLine); n != 2*ids {
		t.Errorf("%d time lines for %d conversations", n, ids)
	}
	if n := countMatches(all, regexp.MustCompile(`^Status: (active|pending|closed|spam)$`)); n != ids {
		t.Errorf("%d status lines for %d conversations", n, ids)
	}
	if ids == 0 {
		return
	}

	customerID, mailboxID, address := liveCustomer(t, cs)
	id, _ := strconv.Atoi(customerID)
	mailbox, _ := strconv.Atoi(mailboxID)
	text = liveCall(t, cs, "search_conversations", map[string]any{
		"customer_id": id, "mailbox_id": mailbox, "created_since": "2000-01-01", "updated_since": "2000-01-01T00:00:00+00:00",
		"sort": "oldest", "limit": 1,
	}, false)
	if n := countMatches(checkShape(t, text, found("conversations")), idLine); n != 1 {
		t.Error("the customer's conversation was not found with all the filters")
	}
	checkList(t, liveCall(t, cs, "search_conversations", map[string]any{"customer_email": address}, false), "conversations")

	for _, args := range []map[string]any{
		{"assignee": "me"},
		{"assignee": "nobody", "status": []string{"active", "pending"}},
		{"customer_phone": "555", "sort": "newest"},
		{"subject": "a", "page": 2, "limit": 5},
	} {
		checkList(t, liveCall(t, cs, "search_conversations", args, true), "conversations")
	}
}

// TestLiveSearchCustomers checks the shape of customer searches on the test instance; it prints nothing from it.
func TestLiveSearchCustomers(t *testing.T) {
	cs, _ := liveServer(t)
	_, _, address := liveCustomer(t, cs)
	all := checkList(t, liveCall(t, cs, "search_customers", map[string]any{"email": address}, false), "customers")
	if countMatches(all, idLine) == 0 {
		t.Error("the conversation's customer was not found by email")
	}
	checkList(t, liveCall(t, cs, "search_customers", map[string]any{"phone": "555"}, true), "customers")
}

// TestLiveGetCustomer checks the shape of a customer's profile on the test instance; it prints nothing from it.
func TestLiveGetCustomer(t *testing.T) {
	cs, _ := liveServer(t)
	customerID, _, _ := liveCustomer(t, cs)
	id, _ := strconv.Atoi(customerID)
	text := liveCall(t, cs, "get_customer", map[string]any{"customer_id": id}, false)
	lines := strings.Split(text, "\n")
	if lines[0] != "ID: "+customerID {
		t.Error("the first line is not the customer's ID line")
	}
	line := regexp.MustCompile(`^([A-Z][A-Za-z ]*: .*|Notes:|  .*|)$`)
	for i, l := range lines {
		if !line.MatchString(l) {
			t.Errorf("line %d is not a field or a note line", i+1)
		}
	}
	for _, l := range lines {
		if strings.HasPrefix(l, "Created: ") || strings.HasPrefix(l, "Updated: ") {
			if !timeLine.MatchString(l) {
				t.Error("a time line is not RFC 3339 in the test zone")
			}
		}
	}
}

// readFixtureCustomer is the sender of testdata/read-conversation.eml, the conversation TestLiveGetConversation reads.
const readFixtureCustomer = "fs-mcp-read-test@example.com"

// findFixture finds the conversation of customer's fixture file in testdata on the test instance and returns its ID and
// its number; it fails, naming the command that creates the conversation, when the instance has none. The record
// found must carry the customer's address, so that a search that ignored its filter can never lead a test to another
// conversation.
func findFixture(t *testing.T, cs *mcp.ClientSession, customer, file string) (id, number string) {
	t.Helper()
	found := liveCall(t, cs, "search_conversations", map[string]any{"customer_email": customer, "limit": 1}, true)
	if found == "No conversations found." {
		t.Fatalf("the test instance has no conversation from %s: deliver internal/tools/testdata/%s to it, "+
			"for example with: task inject-email -- 1 < internal/tools/testdata/%s", customer, file, file)
	}
	// Only the first record counts, so that its ID, its number and its customer belong to one conversation.
	_, record, _ := strings.Cut(found, "\n---\n")
	record, _, _ = strings.Cut(record, "\n---\n")
	var carriesCustomer bool
	for _, l := range strings.Split(record, "\n") {
		if v, ok := strings.CutPrefix(l, "ID: "); ok && id == "" {
			id = v
		}
		if v, ok := strings.CutPrefix(l, "Number: "); ok && number == "" {
			number = v
		}
		if m := customerLine.FindStringSubmatch(l); m != nil && strings.EqualFold(m[1], customer) {
			carriesCustomer = true
		}
	}
	if !carriesCustomer {
		t.Fatalf("the conversation found is not the fixture's of %s", customer)
	}
	if number == "" {
		number = id
	}
	return id, number
}

// TestLiveGetConversation reads the conversation of testdata/read-conversation.eml on the test instance, by ID and by
// number, and checks the structure of the answer; it prints nothing from the instance.
func TestLiveGetConversation(t *testing.T) {
	cs, _ := liveServer(t)
	id, number := findFixture(t, cs, readFixtureCustomer, "read-conversation.eml")
	idArg, _ := strconv.Atoi(id)
	numberArg, _ := strconv.Atoi(number)

	byID := liveCall(t, cs, "get_conversation", map[string]any{"conversation_id": idArg}, false)
	byNumber := liveCall(t, cs, "get_conversation", map[string]any{"number": numberArg}, false)
	if byID != byNumber {
		t.Error("the outputs by ID and by number differ")
	}

	lines := strings.Split(byID, "\n")
	if lines[0] != "ID: "+id {
		t.Error("the first line is not the conversation's ID line")
	}
	if countMatches(lines, regexp.MustCompile(`^Subject: .`)) != 1 {
		t.Error("no single Subject line")
	}
	if countMatches(lines, regexp.MustCompile(`^Threads: [1-9][0-9]* \((oldest first|page 1 of [1-9][0-9]*, oldest first)\)$`)) != 1 {
		t.Error("no single Threads line")
	}
	line := regexp.MustCompile(`^(---|[A-Z][A-Za-z ]*: .*|Body:|  .*|)$`)
	quoted, inBody := false, false
	for i, l := range lines {
		if !line.MatchString(l) {
			t.Errorf("line %d is not a field, a separator or an indented body line", i+1)
		}
		switch {
		case l == "Body:":
			inBody = true
		case l == "---":
			inBody = false
		case inBody && strings.HasPrefix(l, "  > "):
			quoted = true
		}
	}
	if !quoted {
		t.Error("no quoted line under a Body:")
	}
	if countMatches(lines, regexp.MustCompile(`^Attachment: .+ \(ID: [1-9][0-9]*, .+\)$`)) == 0 {
		t.Error("no Attachment line with an ID")
	}

	// The conversation as the API sends it: none of its attachments' fileUrl values, nor their tokens, may show.
	var raw struct {
		Embedded struct {
			Threads []struct {
				Embedded struct {
					Attachments []struct {
						FileURL string `json:"fileUrl"`
					} `json:"attachments"`
				} `json:"_embedded"`
			} `json:"threads"`
		} `json:"_embedded"`
	}
	if err := liveClient(t).Get(t.Context(), "conversations/"+id, url.Values{"embed": {"threads"}}, &raw); err != nil {
		t.Fatal(err)
	}
	urls := 0
	for _, th := range raw.Embedded.Threads {
		for _, a := range th.Embedded.Attachments {
			urls++
			u, err := url.Parse(a.FileURL)
			if err != nil || a.FileURL == "" {
				t.Error("an attachment has no usable fileUrl")
				continue
			}
			if strings.Contains(byID, a.FileURL) {
				t.Error("the output holds an attachment's fileUrl")
			}
			if token := u.Query().Get("token"); token != "" && strings.Contains(byID, token) {
				t.Error("the output holds an attachment's token")
			}
		}
	}
	if urls == 0 {
		t.Error("the conversation has no attachment with a fileUrl")
	}
}

// fixtureAttachment returns the bytes of the attachment named name in testdata/read-conversation.eml.
func fixtureAttachment(t *testing.T, name string) []byte {
	t.Helper()
	f, err := os.Open("testdata/read-conversation.eml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	msg, err := mail.ReadMessage(f)
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	parts := multipart.NewReader(msg.Body, params["boundary"])
	for {
		part, err := parts.NextPart()
		if err != nil {
			t.Fatalf("the fixture has no attachment %s: %v", name, err)
		}
		if part.FileName() != name {
			continue
		}
		encoded, err := io.ReadAll(part)
		if err != nil {
			t.Fatal(err)
		}
		data, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(encoded)), ""))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
}

// TestLiveDownloadAttachment saves the attachment of testdata/read-conversation.eml from the test instance into a
// temporary folder, and checks the output's structure, the saved bytes and the modes; it prints nothing from the
// instance.
func TestLiveDownloadAttachment(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	cs, _ := liveServerWithFolders(t, nil, root)
	id, _ := findFixture(t, cs, readFixtureCustomer, "read-conversation.eml")
	idArg, _ := strconv.Atoi(id)

	conversation := liveCall(t, cs, "get_conversation", map[string]any{"conversation_id": idArg}, false)
	var attachment string
	attachmentLine := regexp.MustCompile(`^Attachment: receipt\.txt \(ID: ([1-9][0-9]*), `)
	for _, l := range strings.Split(conversation, "\n") {
		if m := attachmentLine.FindStringSubmatch(l); m != nil {
			attachment = m[1]
		}
	}
	if attachment == "" {
		t.Fatal("the conversation lists no attachment receipt.txt")
	}
	attachmentArg, _ := strconv.Atoi(attachment)

	want := fixtureAttachment(t, "receipt.txt")
	text := liveCall(t, cs, "download_attachment", map[string]any{"conversation_id": idArg, "attachment_id": attachmentArg}, false)
	saved := dir + "/" + id + "/" + attachment + "-receipt.txt"
	lines := strings.Split(text, "\n")
	patterns := []string{
		"^ID: " + attachment + "$", `^File name: receipt\.txt$`, `^MIME type: text/plain$`, "^Size: " + regexp.QuoteMeta(sizeText(int64(len(want)))) + "$",
		"^Thread: [1-9][0-9]*$", "^Conversation: " + id + "$", "^Saved to: " + regexp.QuoteMeta(saved) + "$",
	}
	if len(lines) != len(patterns) {
		t.Fatalf("%d lines, want %d", len(lines), len(patterns))
	}
	for i, p := range patterns {
		if !regexp.MustCompile(p).MatchString(lines[i]) {
			t.Errorf("line %d does not match %s", i+1, p)
		}
	}
	if strings.Contains(text, "token") || strings.Contains(text, "?id=") {
		t.Error("the output holds a part of a file URL")
	}
	if !bytes.Equal(mustRead(t, saved), want) {
		t.Error("the saved bytes differ from the attachment in the .eml")
	}
	mustMode(t, filepath.Dir(saved), 0o700)
	mustMode(t, saved, 0o600)
}

// writeFixtureCustomer is the sender of testdata/write-conversation.eml. Its conversation is the one the write tests
// add threads to, and the only one they write to.
const writeFixtureCustomer = "fs-mcp-write-test@example.com"

// headerLine returns the value of the first line of a get_conversation result that starts with key and ": ", before
// the first thread; "" when there is none.
func headerLine(text, key string) string {
	header, _, _ := strings.Cut(text, "\n---\n")
	for _, l := range strings.Split(header, "\n") {
		if v, ok := strings.CutPrefix(l, key+": "); ok {
			return v
		}
	}
	return ""
}

// TestLiveWrites adds a note, a draft and a reply to the conversation of testdata/write-conversation.eml on the test
// instance, and reads each thread back; it prints nothing from the instance. The reply goes to the fixture's
// made-up customer and CC list, and reaches the instance's mail catcher only.
func TestLiveWrites(t *testing.T) {
	cs, me := liveServer(t)
	id, _ := findFixture(t, cs, writeFixtureCustomer, "write-conversation.eml")
	idArg, _ := strconv.Atoi(id)
	stamp := time.Now().Format(time.RFC3339Nano) // tells this run's threads and mail from earlier ones
	read := func() string {
		return liveCall(t, cs, "get_conversation", map[string]any{"conversation_id": idArg}, false)
	}
	before := read()
	cc, status := headerLine(before, "CC"), headerLine(before, "Status")
	if cc == "" {
		t.Fatal("the fixture's conversation has no CC list, which the writes must keep")
	}

	link := "^Open it at " + regexp.QuoteMeta(strings.TrimRight(os.Getenv("FREESCOUT_TEST_URL"), "/")+"/conversation/"+id) + "$"
	thread := `\(thread ([1-9][0-9]*)\)`
	for _, w := range []struct {
		tool       string
		args       map[string]any
		lines      []string // what the result's lines must match; the first holds the thread ID
		threadType string   // as get_conversation shows it
		body       string
		status     string // the conversation's status after the call; "" is the one before it
	}{
		{"add_note", map[string]any{"text": "<p>fs-mcp live test " + stamp + ": a note.</p>"},
			[]string{`^Note added to conversation ` + id + ` ` + thread + `\.$`},
			"note", "a note.", ""},
		{"create_draft", map[string]any{"text": "<p>fs-mcp live test " + stamp + ": a draft, never sent.</p>"},
			[]string{`^Draft saved in conversation ` + id + ` ` + thread + `; nothing was sent\.$`, link},
			"draft reply, not sent", "a draft, never sent.", ""},
		{"send_reply", map[string]any{"text": "<p>fs-mcp live test " + stamp + ": a reply.</p>", "status": "active"},
			[]string{`^Reply sent in conversation ` + id + ` ` + thread + ` to ` + regexp.QuoteMeta(writeFixtureCustomer) + `, cc [^;]+; FreeScout emails it from its queue\.$`, `^Status: active\.$`},
			"reply", "a reply.", "active"},
	} {
		w.args["conversation_id"] = idArg
		lines := strings.Split(liveCall(t, cs, w.tool, w.args, true), "\n")
		if len(lines) != len(w.lines) {
			t.Fatalf("%s: %d lines, want %d", w.tool, len(lines), len(w.lines))
		}
		var threadID string
		for i, p := range w.lines {
			m := regexp.MustCompile(p).FindStringSubmatch(lines[i])
			if m == nil {
				t.Fatalf("%s: line %d does not match %s", w.tool, i+1, p)
			}
			if i == 0 {
				threadID = m[1]
			}
		}

		// The conversation keeps its CC list; a note and a draft leave its status alone.
		after := read()
		if got := headerLine(after, "CC"); got != cc {
			t.Errorf("%s: the conversation's CC list changed", w.tool)
		}
		if w.status != "" {
			status = w.status
		}
		if got := headerLine(after, "Status"); got != status {
			t.Errorf("%s: the conversation's status is %q, want %q", w.tool, got, status)
		}

		// The new thread, read back by its ID.
		threadArg, _ := strconv.Atoi(threadID)
		shown := liveCall(t, cs, "get_conversation", map[string]any{"conversation_id": idArg, "thread_id": threadArg}, false)
		_, one, _ := strings.Cut(shown, "\n---\n")
		threadLines := strings.Split(one, "\n")
		if countMatches(threadLines, regexp.MustCompile("^ID: "+threadID+"$")) != 1 {
			t.Errorf("%s: the thread shown is not thread %s", w.tool, threadID)
		}
		if countMatches(threadLines, regexp.MustCompile("^Type: "+regexp.QuoteMeta(w.threadType)+"$")) != 1 {
			t.Errorf("%s: the thread is not shown as %q", w.tool, w.threadType)
		}
		if countMatches(threadLines, regexp.MustCompile(`^From: .* \(ID: `+strconv.Itoa(me.ID)+`\)$`)) != 1 {
			t.Errorf("%s: the thread is not from the acting user", w.tool)
		}
		if countMatches(threadLines, regexp.MustCompile("^  fs-mcp live test "+regexp.QuoteMeta(stamp)+": "+regexp.QuoteMeta(w.body)+"$")) != 1 {
			t.Errorf("%s: the thread's body is not shown once as written", w.tool)
		}
	}
}

// TestLiveAttachments saves a draft and sends a reply, each with a text file and a PNG from a temporary attachment
// folder, in the conversation of testdata/write-conversation.eml, and reads each thread back. It prints nothing from
// the instance, but logs the IDs of the draft's conversation and thread and the stamp of the texts, to find the draft
// in the web UI and the reply in the mail catcher.
func TestLiveAttachments(t *testing.T) {
	dir := tempFolder(t)
	note := []byte("Made-up note for fs-mcp's live test.\n")
	mustWrite(t, filepath.Join(dir, "fs-mcp-note.txt"), note)
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: 200, A: 255})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatal(err)
	}
	pixel := encoded.Bytes()
	mustWrite(t, filepath.Join(dir, "fs-mcp-pixel.png"), pixel)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })

	cs, _ := liveServerWithFolders(t, root, nil)
	id, _ := findFixture(t, cs, writeFixtureCustomer, "write-conversation.eml")
	idArg, _ := strconv.Atoi(id)
	stamp := time.Now().Format(time.RFC3339Nano)
	attachments := []any{"fs-mcp-note.txt", filepath.Join(dir, "fs-mcp-pixel.png")} // one relative, one absolute
	noteSize, pixelSize := sizeText(int64(len(note))), sizeText(int64(len(pixel)))
	attachmentsRe := "^Attachments: fs-mcp-note\\.txt \\(" + regexp.QuoteMeta(noteSize) + "\\), fs-mcp-pixel\\.png \\(" + regexp.QuoteMeta(pixelSize) + "\\)$"

	thread := `\(thread ([1-9][0-9]*)\)`
	link := "^Open it at " + regexp.QuoteMeta(strings.TrimRight(os.Getenv("FREESCOUT_TEST_URL"), "/")+"/conversation/"+id) + "$"
	threadIDs := map[string]string{}
	for _, w := range []struct {
		tool       string
		args       map[string]any
		lines      []string // what the result's lines must match; the first holds the thread ID
		threadType string   // as get_conversation shows it
	}{
		{"create_draft", map[string]any{"text": "<p>fs-mcp live test " + stamp + ": a draft with attachments, never sent.</p>"},
			[]string{`^Draft saved in conversation ` + id + ` ` + thread + `; nothing was sent\.$`, attachmentsRe, link},
			"draft reply, not sent"},
		{"send_reply", map[string]any{"text": "<p>fs-mcp live test " + stamp + ": a reply with attachments.</p>", "status": "active"},
			[]string{`^Reply sent in conversation ` + id + ` ` + thread + ` to ` + regexp.QuoteMeta(writeFixtureCustomer) + `, cc [^;]+; FreeScout emails it from its queue\.$`, attachmentsRe, `^Status: active\.$`},
			"reply"},
	} {
		w.args["conversation_id"] = idArg
		w.args["attachments"] = attachments
		lines := strings.Split(liveCall(t, cs, w.tool, w.args, true), "\n")
		if len(lines) != len(w.lines) {
			t.Fatalf("%s: %d lines, want %d", w.tool, len(lines), len(w.lines))
		}
		var threadID string
		for i, p := range w.lines {
			m := regexp.MustCompile(p).FindStringSubmatch(lines[i])
			if m == nil {
				t.Fatalf("%s: line %d does not match %s", w.tool, i+1, p)
			}
			if i == 0 {
				threadID = m[1]
			}
		}
		threadIDs[w.tool] = threadID

		// The new thread, read back by its ID, lists both files.
		threadArg, _ := strconv.Atoi(threadID)
		shown := liveCall(t, cs, "get_conversation", map[string]any{"conversation_id": idArg, "thread_id": threadArg}, false)
		_, one, _ := strings.Cut(shown, "\n---\n")
		threadLines := strings.Split(one, "\n")
		if countMatches(threadLines, regexp.MustCompile("^Type: "+regexp.QuoteMeta(w.threadType)+"$")) != 1 {
			t.Errorf("%s: the thread is not shown as %q", w.tool, w.threadType)
		}
		for _, f := range []struct{ name, mime, size string }{
			{`fs-mcp-note\.txt`, "text/plain", noteSize},
			{`fs-mcp-pixel\.png`, "image/png", pixelSize},
		} {
			re := regexp.MustCompile(`^Attachment: ` + f.name + ` \(ID: [1-9][0-9]*, ` + regexp.QuoteMeta(f.mime) + `, ` + regexp.QuoteMeta(f.size) + `\)$`)
			if countMatches(threadLines, re) != 1 {
				t.Errorf("%s: the thread does not list %s once", w.tool, f.name)
			}
		}
	}
	t.Logf("draft with attachments: conversation %s, thread %s; reply: thread %s; stamp %s", id, threadIDs["create_draft"], threadIDs["send_reply"], stamp)
}

// liveTag is the tag TestLiveUpdateConversation adds or removes, in mixed case: FreeScout stores it in lower case.
const liveTag = "FS-MCP-Live-Test"

// TestLiveUpdateConversation changes the status, the assignee and a tag of the conversation of
// testdata/write-conversation.eml on the test instance, reads each change back, repeats the call, and puts back what
// it read first, also when a check fails. It prints nothing from the instance.
func TestLiveUpdateConversation(t *testing.T) {
	cs, me := liveServer(t)
	id, _ := findFixture(t, cs, writeFixtureCustomer, "write-conversation.eml")
	idArg, _ := strconv.Atoi(id)
	read := func() string {
		return liveCall(t, cs, "get_conversation", map[string]any{"conversation_id": idArg}, false)
	}
	tagNames := func(header string) []string {
		var names []string
		for _, n := range strings.Split(headerLine(header, "Tags"), ", ") {
			if n != "" {
				names = append(names, strings.ToLower(n))
			}
		}
		slices.Sort(names)
		return names
	}

	before := read()
	status, assignee := headerLine(before, "Status"), headerLine(before, "Assignee")
	oldAssignee, oldID := "nobody", "" // the conversation's assignee as the tool words it, and as an argument
	if assignee != "nobody" {
		m := regexp.MustCompile(`\(ID: ([1-9][0-9]*)\)$`).FindStringSubmatch(assignee)
		if m == nil {
			t.Fatal("the fixture's conversation has an assignee with no ID")
		}
		oldAssignee, oldID = "user "+m[1], m[1]
	}
	if status == "" {
		t.Fatal("the fixture's conversation has no status")
	}
	hadTag := slices.Contains(tagNames(before), strings.ToLower(liveTag))

	// Whatever happens next, put back the status, the assignee and the tag as they were.
	defer func() {
		args := map[string]any{"conversation_id": idArg, "status": status, "assignee": "nobody"}
		if oldID != "" {
			args["assignee"] = oldID
		}
		if hadTag {
			args["add_tags"] = []string{liveTag}
		} else {
			args["remove_tags"] = []string{liveTag}
		}
		if _, isError := call(t, cs, "update_conversation", args); isError {
			t.Error("putting back the conversation's values failed")
		}
		after := read()
		if headerLine(after, "Status") != status || headerLine(after, "Assignee") != assignee || !slices.Equal(tagNames(after), tagNames(before)) {
			t.Error("the conversation's status, assignee or tags are not as they were")
		}
	}()

	// Values that differ from the conversation's, which earlier runs and tests leave in either state.
	newStatus, newAssignee, newAssigneeText := "active", "me", "user "+strconv.Itoa(me.ID)
	if status == "active" {
		newStatus = "pending"
	}
	if oldID != "" {
		newAssignee, newAssigneeText = "nobody", "nobody"
	}
	args := map[string]any{"conversation_id": idArg, "status": newStatus, "assignee": newAssignee}
	tagVerb := "added"
	if hadTag {
		args["remove_tags"], tagVerb = []string{liveTag}, "removed"
	} else {
		args["add_tags"] = []string{liveTag}
	}

	lines := strings.Split(liveCall(t, cs, "update_conversation", args, true), "\n")
	want := []string{
		"^Conversation " + id + ` updated\.$`,
		"^Changed: status " + regexp.QuoteMeta(status+" → "+newStatus+"; assignee "+oldAssignee+" → "+newAssigneeText+"; tags "+tagVerb+": "+liveTag) + `\.$`,
	}
	if len(lines) != len(want) {
		t.Fatalf("update_conversation: %d lines, want %d", len(lines), len(want))
	}
	for i, p := range want {
		if !regexp.MustCompile(p).MatchString(lines[i]) {
			t.Errorf("update_conversation: line %d does not match %s", i+1, p)
		}
	}

	// Each change, read back.
	after := read()
	if got := headerLine(after, "Status"); got != newStatus {
		t.Errorf("the status is %q, want %q", got, newStatus)
	}
	if got := headerLine(after, "Assignee"); newAssignee == "nobody" && got != "nobody" || newAssignee == "me" && !strings.HasSuffix(got, "(ID: "+strconv.Itoa(me.ID)+")") {
		t.Error("the assignee is not the new one")
	}
	// The tag is shown as FreeScout stores it, in lower case.
	if has := slices.Contains(strings.Split(headerLine(after, "Tags"), ", "), strings.ToLower(liveTag)); has == hadTag {
		t.Error("the tag was not changed")
	}

	// The same call again changes nothing.
	if got := liveCall(t, cs, "update_conversation", args, true); got != "Conversation "+id+" already has these values; nothing changed." {
		t.Errorf("the repeated call: %q", got)
	}
}
