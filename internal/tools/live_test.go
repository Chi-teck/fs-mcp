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
