package tools

import (
	"io"
	"log"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Chi-teck/fs-mcp/internal/config"
	"github.com/Chi-teck/fs-mcp/internal/freescout"
)

// liveServer returns a session with the server for the test instance named by FREESCOUT_TEST_URL and
// FREESCOUT_TEST_API_KEY, acting as the key's owner, and that owner; it skips the test when either is unset. It
// never reads the server's FS_MCP_* variables.
func liveServer(t *testing.T) (*mcp.ClientSession, freescout.User) {
	t.Helper()
	u, key := os.Getenv("FREESCOUT_TEST_URL"), os.Getenv("FREESCOUT_TEST_API_KEY")
	if u == "" || key == "" {
		t.Skip("set FREESCOUT_TEST_URL and FREESCOUT_TEST_API_KEY to run tests against a FreeScout test instance")
	}
	client := freescout.New(config.Config{URL: u, APIKey: key}, "test")
	me, err := client.Me(t.Context())
	if err != nil {
		t.Fatal(err) // the client's sentences hold no names or addresses
	}
	return connect(t, NewServer("test", client, me, log.New(io.Discard, "", 0))), me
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
