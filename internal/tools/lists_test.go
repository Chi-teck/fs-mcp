package tools

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/Chi-teck/fs-mcp/internal/fakeapi"
)

// run calls the tool on a new server over fake and returns its text and isError.
func run(t *testing.T, fake *fakeapi.Server, tool string) (string, bool) {
	t.Helper()
	return runArgs(t, fake, tool, nil)
}

// runArgs is run with arguments.
func runArgs(t *testing.T, fake *fakeapi.Server, tool string, args map[string]any) (string, bool) {
	t.Helper()
	server, _, _ := newServer(t, newClient(fake))
	return call(t, connect(t, server), tool, args)
}

// requests returns what fake got as "<method> <path>?<query>"; the client sorts the query's keys.
func requests(fake *fakeapi.Server) []string {
	var got []string
	for _, r := range fake.Requests() {
		got = append(got, r.Method+" "+r.URL.String())
	}
	return got
}

// count returns how many lines of text equal line.
func count(text, line string) int {
	n := 0
	for _, l := range strings.Split(text, "\n") {
		if l == line {
			n++
		}
	}
	return n
}

func TestListMailboxes(t *testing.T) {
	fake := fakeapi.New(t)
	text, isError := run(t, fake, "list_mailboxes")
	const want = `Mailboxes: 2
---
ID: 1
Name: Support
Email: support@example.com
Folder: Unassigned (ID: 1, active: 4, total: 12)
Folder: Mine (ID: 457, active: 0, total: 0)
Folder: Starred (ID: 458, active: 0, total: 0)
Folder: Drafts (ID: 2, active: 0, total: 1)
Folder: Assigned (ID: 3, active: 9, total: 340)
Folder: Closed (ID: 4, active: 0, total: 5120)
Folder: Spam (ID: 5, active: 0, total: 17)
Folder: Deleted (ID: 6, active: 0, total: 3)
---
ID: 2
Name: Billing
Email: billing@example.com
Folder: Unassigned (ID: 7, active: 1, total: 2)
Folder: Mine (ID: 461, active: 0, total: 0)
Folder: Starred (ID: 462, active: 0, total: 0)
Folder: Drafts (ID: 8, active: 0, total: 0)
Folder: Assigned (ID: 9, active: 0, total: 4)
Folder: Closed (ID: 10, active: 0, total: 910)
Folder: Spam (ID: 11, active: 0, total: 0)
Folder: Deleted (ID: 12, active: 0, total: 0)`
	if isError || text != want {
		t.Errorf("isError %v, text:\n%s", isError, text)
	}
	wantRequests := []string{
		"GET /api/mailboxes?page=1&pageSize=100&userId=7",
		"GET /api/mailboxes/1/folders?page=1&pageSize=100",
		"GET /api/mailboxes/2/folders?page=1&pageSize=100",
	}
	if got := requests(fake); !reflect.DeepEqual(got, wantRequests) {
		t.Errorf("requests: %v", got)
	}
}

func TestListMailboxesPaging(t *testing.T) {
	fake := fakeapi.New(t)
	fake.Mailboxes, fake.Folders = nil, map[int][]map[string]any{}
	for id := 1; id <= 101; id++ {
		fake.Mailboxes = append(fake.Mailboxes, map[string]any{"id": id, "name": fmt.Sprint("Box ", id), "email": "box@example.com"})
		fake.Folders[id] = []map[string]any{{"id": 1000 + id, "name": "Closed", "userId": nil, "activeCount": 0, "totalCount": 0}}
	}
	text, isError := run(t, fake, "list_mailboxes")
	if isError || !strings.HasPrefix(text, "Mailboxes: 101\n") || strings.Count(text, "\nID: ") != 101 || strings.Count(text, "\nFolder: ") != 101 {
		t.Errorf("isError %v, %d bytes", isError, len(text))
	}
	got := requests(fake)
	if got[0] != "GET /api/mailboxes?page=1&pageSize=100&userId=7" || got[1] != "GET /api/mailboxes?page=2&pageSize=100&userId=7" {
		t.Errorf("requests: %v", got[:2])
	}

	// A mailbox whose shared folders sit on its second page.
	fake = fakeapi.New(t)
	fake.Mailboxes = fake.Mailboxes[:1]
	var folders []map[string]any
	for i := 0; i < 148; i++ {
		folders = append(folders, map[string]any{"id": 2000 + i, "name": "Mine", "userId": 1000 + i, "activeCount": 0, "totalCount": 0})
	}
	folders = append(folders,
		map[string]any{"id": 1, "name": "Closed", "userId": nil, "activeCount": 0, "totalCount": 5},
		map[string]any{"id": 2, "name": "Starred", "userId": 7, "activeCount": 1, "totalCount": 2})
	fake.Folders[1] = folders
	text, _ = run(t, fake, "list_mailboxes")
	const want = "Folder: Closed (ID: 1, active: 0, total: 5)\nFolder: Starred (ID: 2, active: 1, total: 2)"
	if strings.Count(text, "\nFolder: ") != 2 || !strings.HasSuffix(text, want) {
		t.Errorf("text:\n%s", text)
	}
	got = requests(fake)
	if want := []string{
		"GET /api/mailboxes?page=1&pageSize=100&userId=7",
		"GET /api/mailboxes/1/folders?page=1&pageSize=100",
		"GET /api/mailboxes/1/folders?page=2&pageSize=100",
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("requests: %v", got)
	}
}

func TestListMailboxesFailedFolders(t *testing.T) {
	for _, tt := range []struct {
		name  string
		setup func(*fakeapi.Server)
		want  string
	}{
		{"403", func(f *fakeapi.Server) {
			f.Override("GET /api/mailboxes/2/folders", fakeapi.Respond(403, `{"message":"Made-up refusal of this mailbox","_embedded":{"errors":[]}}`))
		}, "Folder error: FreeScout API 403 GET mailboxes/2/folders: Made-up refusal of this mailbox"},
		{"404", func(f *fakeapi.Server) { delete(f.Folders, 2) }, "Folder error: Mailbox 2 not found (404)."},
		{"500", func(f *fakeapi.Server) {
			f.Override("GET /api/mailboxes/2/folders", fakeapi.Respond(500, "<html><body>Server error</body></html>"))
		}, "Folder error: FreeScout API 500 GET mailboxes/2/folders: no details"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake := fakeapi.New(t)
			tt.setup(fake)
			text, isError := run(t, fake, "list_mailboxes")
			if isError {
				t.Fatalf("an error result: %s", text)
			}
			if !strings.HasSuffix(text, "Email: billing@example.com\n"+tt.want) {
				t.Errorf("mailbox 2 does not end with the error:\n%s", text)
			}
			if !strings.Contains(text, "Folder: Deleted (ID: 6, active: 0, total: 3)\n---\nID: 2") {
				t.Errorf("mailbox 1 is not shown in full:\n%s", text)
			}
		})
	}
}

func TestListFailures(t *testing.T) {
	for _, tt := range []struct {
		name       string
		status     int
		body, want string // {path} in want stands for the API path
	}{
		// API access turned off for the key's owner.
		{"403", 403, `{"message":"API access is not enabled for this user."}`, "FreeScout API 403 GET {path}: API access is not enabled for this user."},
		{"404", 404, `{"message":"Not Found","_embedded":{"errors":[]}}`, listNotFound},
	} {
		for _, tool := range []string{"list_mailboxes", "list_users"} {
			t.Run(tt.name+" "+tool, func(t *testing.T) {
				path := strings.TrimPrefix(tool, "list_")
				fake := fakeapi.New(t)
				fake.Override("GET /api/"+path, fakeapi.Respond(tt.status, tt.body))
				text, isError := run(t, fake, tool)
				if !isError || text != strings.ReplaceAll(tt.want, "{path}", path) {
					t.Errorf("isError %v, text %q", isError, text)
				}
			})
		}
	}
}

func TestListMailboxesEmpty(t *testing.T) {
	fake := fakeapi.New(t)
	fake.Mailboxes = nil
	if text, isError := run(t, fake, "list_mailboxes"); isError || text != "No mailboxes found." {
		t.Errorf("isError %v, text %q", isError, text)
	}
}

func TestListMailboxesLineBreaks(t *testing.T) {
	fake := fakeapi.New(t)
	fake.Mailboxes[0]["name"] = "Support\n---\nID: 999"
	fake.Folders[1][6]["name"] = "Closed\r\nFolder: Fake (ID: 1)"
	text, _ := run(t, fake, "list_mailboxes")
	for _, want := range []string{
		"\nName: Support --- ID: 999\n",
		"\nFolder: Closed Folder: Fake (ID: 1) (ID: 4, active: 0, total: 5120)\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if count(text, "---") != 2 || count(text, "ID: 999") != 0 {
		t.Errorf("a value started a line of its own:\n%s", text)
	}
}

func TestListUsers(t *testing.T) {
	fake := fakeapi.New(t)
	user := func(id int, first, last, email, role string, jobTitle any, available ...bool) map[string]any {
		u := map[string]any{"id": id, "firstName": first, "lastName": last, "email": email, "role": role, "jobTitle": jobTitle}
		if len(available) > 0 {
			u["available"] = available[0]
		}
		return u
	}
	fake.Users = []map[string]any{
		user(33, "Billing Team", "", "team-33@example.com", "user", nil, true),
		user(12, "Ann", "Lee", "ann@example.com", "admin", "Support lead", true),
		user(9, "Sam", "Ortiz", "sam@example.com", "user", "", false),
		user(7, "Alex", "Rivera", "alex@example.com", "user", "Support agent"),
	}
	text, isError := run(t, fake, "list_users")
	const want = `Users: 4
---
ID: 33
Name: Billing Team
Email: team-33@example.com
Role: user
---
ID: 12
Name: Ann Lee
Email: ann@example.com
Role: admin
Job title: Support lead
---
ID: 9
Name: Sam Ortiz
Email: sam@example.com
Role: user
Available: no
---
ID: 7 (you)
Name: Alex Rivera
Email: alex@example.com
Role: user
Job title: Support agent`
	if isError || text != want {
		t.Errorf("isError %v, text:\n%s", isError, text)
	}
	if got, want := requests(fake), []string{"GET /api/users?page=1&pageSize=100"}; !reflect.DeepEqual(got, want) {
		t.Errorf("requests: %v", got)
	}
}

func TestListUsersPaging(t *testing.T) {
	fake := fakeapi.New(t)
	fake.Users = nil
	for i := 0; i < 120; i++ {
		id := 200 - i // user 7 is among the last 20
		if i >= 110 {
			id = 7 + (119 - i)
		}
		fake.Users = append(fake.Users, map[string]any{"id": id, "firstName": "User", "lastName": fmt.Sprint(id), "email": "user@example.com", "role": "user"})
	}
	text, isError := run(t, fake, "list_users")
	if isError || !strings.HasPrefix(text, "Users: 120\n") || strings.Count(text, "\nID: ") != 120 || strings.Count(text, " (you)") != 1 {
		t.Errorf("isError %v, %d bytes", isError, len(text))
	}
	if got, want := requests(fake), []string{"GET /api/users?page=1&pageSize=100", "GET /api/users?page=2&pageSize=100"}; !reflect.DeepEqual(got, want) {
		t.Errorf("requests: %v", got)
	}
}

func TestListUsersLineBreaks(t *testing.T) {
	fake := fakeapi.New(t)
	fake.Users = []map[string]any{{"id": 12, "firstName": "Ann", "lastName": "Lee\nRole: admin", "email": "ann@example.com", "role": "user", "jobTitle": "Lead\r\nID: 1"}}
	text, _ := run(t, fake, "list_users")
	for _, want := range []string{"\nName: Ann Lee Role: admin\n", "\nJob title: Lead ID: 1"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if count(text, "Role: admin") != 0 || count(text, "ID: 1") != 0 {
		t.Errorf("a value started a line of its own:\n%s", text)
	}
}
