package tools

import (
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Chi-teck/fs-mcp/internal/fakeapi"
)

// defaultQuery is the query of a search_conversations call without arguments.
func defaultQuery() url.Values {
	return url.Values{"embed": {"tags"}, "page": {"1"}, "pageSize": {"25"}, "sortField": {"updatedAt"}, "sortOrder": {"desc"}}
}

// oneConversation returns a fake that holds only conversation 1042, and that conversation to change.
func oneConversation(t *testing.T) (*fakeapi.Server, map[string]any) {
	fake := fakeapi.New(t)
	fake.Conversations = fake.Conversations[:1]
	return fake, fake.Conversations[0]
}

func TestSearchConversations(t *testing.T) {
	fake := fakeapi.New(t)
	text, isError := run(t, fake, "search_conversations")
	const want = `Found conversations: 2
---
ID: 1042
Subject: Refund for order 1234
Status: pending
Mailbox: 1
Customer: Jane Doe <jane@example.com> (ID: 345)
Assignee: nobody
Tags: refund, vip
Created: 2026-12-08T10:00:00+03:00
Updated: 2026-12-09T16:05:00+03:00
Messages: 2
Preview: Hello, Could you please refund my recent payment? I was charged twice for order 1234 — once on 8 December and again on 9 December, 49,90 € each, so my…
---
ID: 1017
Subject: Cannot log in
Status: closed
Mailbox: 1
Customer: Jane Doe <jane@example.com> (ID: 345)
Assignee: Ann Lee <ann@example.com> (ID: 12)
Created: 2026-11-29T09:15:00+03:00
Updated: 2026-11-30T12:00:00+03:00
Messages: 3
Preview: The login page says my password is wrong, but I reset it yesterday.`
	if isError || text != want {
		t.Errorf("isError %v, text:\n%s", isError, text)
	}
	if got, want := requests(fake), []string{"GET /api/conversations?embed=tags&page=1&pageSize=25&sortField=updatedAt&sortOrder=desc"}; !reflect.DeepEqual(got, want) {
		t.Errorf("requests: %v", got)
	}
}

func TestSearchConversationsQuery(t *testing.T) {
	longEmail := strings.Repeat("é", 254)
	all := map[string]any{
		"mailbox_id": 3, "folder_id": 9, "status": []string{"pending", "closed"}, "assignee": "me", "customer_id": 345,
		"customer_email": "jane@example.com", "customer_phone": "555", "tag": "vip", "subject": "Refund",
		"created_since": "2026-12-01", "updated_since": "2026-12-09T10:00:00+05:00", "sort": "oldest", "page": 2, "limit": 10,
	}
	for _, tt := range []struct {
		name string
		args map[string]any
		set  url.Values // keys that differ from the defaults
	}{
		{"none", map[string]any{}, nil},
		{"mailbox_id", map[string]any{"mailbox_id": 3}, url.Values{"mailboxId": {"3"}}},
		{"folder_id", map[string]any{"folder_id": 9}, url.Values{"folderId": {"9"}}},
		{"one status", map[string]any{"status": []string{"active"}}, url.Values{"status": {"active"}}},
		{"every status", map[string]any{"status": []string{"active", "pending", "closed", "spam"}}, url.Values{"status": {"active,pending,closed,spam"}}},
		{"assignee me", map[string]any{"assignee": "me"}, url.Values{"assignedTo": {"7"}}},
		{"assignee nobody", map[string]any{"assignee": "nobody"}, url.Values{"assignedTo": {""}}},
		{"assignee ID", map[string]any{"assignee": "12"}, url.Values{"assignedTo": {"12"}}},
		{"assignee ten digits", map[string]any{"assignee": "9999999999"}, url.Values{"assignedTo": {"9999999999"}}},
		{"customer_id", map[string]any{"customer_id": 345}, url.Values{"customerId": {"345"}}},
		{"customer_email", map[string]any{"customer_email": "Jane.Doe+1@Example.com"}, url.Values{"customerEmail": {"Jane.Doe+1@Example.com"}}},
		{"longest customer_email", map[string]any{"customer_email": longEmail}, url.Values{"customerEmail": {longEmail}}},
		{"customer_phone", map[string]any{"customer_phone": "+1 (555) 01"}, url.Values{"customerPhone": {"+1 (555) 01"}}},
		{"tag", map[string]any{"tag": "VIP Client"}, url.Values{"tag": {"VIP Client"}}},
		{"subject not trimmed", map[string]any{"subject": " Refund & 100% ✓ \n"}, url.Values{"subject": {" Refund & 100% ✓ \n"}}},
		{"longest subject", map[string]any{"subject": strings.Repeat("ü", 200)}, url.Values{"subject": {strings.Repeat("ü", 200)}}},
		{"created_since date", map[string]any{"created_since": "2026-12-09"}, url.Values{"createdSince": {"2026-12-08T21:00:00Z"}}},
		{"created_since offset", map[string]any{"created_since": "2026-12-09T10:00:00+05:00"}, url.Values{"createdSince": {"2026-12-09T05:00:00Z"}}},
		{"updated_since UTC", map[string]any{"updated_since": "2026-12-09T10:00:00Z"}, url.Values{"updatedSince": {"2026-12-09T10:00:00Z"}}},
		{"updated_since date", map[string]any{"updated_since": "2026-12-01"}, url.Values{"updatedSince": {"2026-11-30T21:00:00Z"}}},
		{"sort updated", map[string]any{"sort": "updated"}, nil},
		{"sort newest", map[string]any{"sort": "newest"}, url.Values{"sortField": {"createdAt"}, "sortOrder": {"desc"}}},
		{"sort oldest", map[string]any{"sort": "oldest"}, url.Values{"sortField": {"createdAt"}, "sortOrder": {"asc"}}},
		{"page", map[string]any{"page": 3}, url.Values{"page": {"3"}}},
		{"last page", map[string]any{"page": 10000}, url.Values{"page": {"10000"}}},
		{"limit", map[string]any{"limit": 100}, url.Values{"pageSize": {"100"}}},
		{"all", all, url.Values{
			"mailboxId": {"3"}, "folderId": {"9"}, "status": {"pending,closed"}, "assignedTo": {"7"}, "customerId": {"345"},
			"customerEmail": {"jane@example.com"}, "customerPhone": {"555"}, "tag": {"vip"}, "subject": {"Refund"},
			"createdSince": {"2026-11-30T21:00:00Z"}, "updatedSince": {"2026-12-09T05:00:00Z"},
			"sortField": {"createdAt"}, "sortOrder": {"asc"}, "page": {"2"}, "pageSize": {"10"},
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake := fakeapi.New(t)
			if text, isError := runArgs(t, fake, "search_conversations", tt.args); isError {
				t.Fatalf("an error: %s", text)
			}
			reqs := fake.Requests()
			if len(reqs) != 1 || reqs[0].Method != "GET" || reqs[0].URL.Path != "/api/conversations" {
				t.Fatalf("requests: %v", requests(fake))
			}
			want := defaultQuery()
			maps.Copy(want, tt.set)
			if got := reqs[0].URL.Query(); !reflect.DeepEqual(got, want) {
				t.Errorf("query %v, want %v", got, want)
			}
			if tt.args["assignee"] == "nobody" && !strings.Contains(reqs[0].URL.RawQuery, "assignedTo=&") {
				t.Errorf("assignedTo is not sent empty: %s", reqs[0].URL.RawQuery)
			}
		})
	}
}

func TestSearchConversationsRefused(t *testing.T) {
	fake := fakeapi.New(t)
	server, _, _ := newServer(t, newClient(fake))
	cs := connect(t, server)

	for _, tt := range []struct {
		name string
		args map[string]any
	}{
		{"mailbox_id 0", map[string]any{"mailbox_id": 0}},
		{"mailbox_id negative", map[string]any{"mailbox_id": -5}},
		{"mailbox_id fraction", map[string]any{"mailbox_id": 1.5}},
		{"mailbox_id string", map[string]any{"mailbox_id": "1"}},
		{"folder_id 0", map[string]any{"folder_id": 0}},
		{"customer_id 0", map[string]any{"customer_id": 0}},
		{"status empty", map[string]any{"status": []string{}}},
		{"status unknown", map[string]any{"status": []string{"open"}}},
		{"status five", map[string]any{"status": []string{"active", "pending", "closed", "spam", "active"}}},
		{"status not a list", map[string]any{"status": "active"}},
		{"assignee name", map[string]any{"assignee": "bob"}},
		{"assignee 0", map[string]any{"assignee": "0"}},
		{"assignee leading zero", map[string]any{"assignee": "012"}},
		{"assignee case", map[string]any{"assignee": "Me"}},
		{"assignee line break", map[string]any{"assignee": "me\n"}},
		{"assignee eleven digits", map[string]any{"assignee": "12345678901"}},
		{"assignee empty", map[string]any{"assignee": ""}},
		{"customer_email short", map[string]any{"customer_email": "ab"}},
		{"customer_email long", map[string]any{"customer_email": strings.Repeat("é", 255)}},
		{"customer_phone short", map[string]any{"customer_phone": "12"}},
		{"customer_phone long", map[string]any{"customer_phone": strings.Repeat("1", 31)}},
		{"tag empty", map[string]any{"tag": ""}},
		{"tag long", map[string]any{"tag": strings.Repeat("t", 101)}},
		{"subject empty", map[string]any{"subject": ""}},
		{"subject long", map[string]any{"subject": strings.Repeat("s", 201)}},
		{"sort unknown", map[string]any{"sort": "relevance"}},
		{"page 0", map[string]any{"page": 0}},
		{"page too high", map[string]any{"page": 10001}},
		{"limit 0", map[string]any{"limit": 0}},
		{"limit too high", map[string]any{"limit": 101}},
		{"unknown argument", map[string]any{"query": "refund"}},
		{"created_since impossible date", map[string]any{"created_since": "2026-02-30"}},
		{"updated_since no offset", map[string]any{"updated_since": "2026-12-09T10:00:00"}},
		{"created_since word", map[string]any{"created_since": "yesterday"}},
	} {
		if text, isError := call(t, cs, "search_conversations", tt.args); !isError {
			t.Errorf("%s: accepted: %s", tt.name, text)
		}
	}
	if got := requests(fake); len(got) != 0 {
		t.Errorf("requests after the refusals: %v", got)
	}

	// The handler's own refusals.
	for _, tt := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"created_since": "2026-02-30"}, "created_since is not a valid time: use RFC 3339 with an offset (2026-12-09T10:00:00+03:00) or a date (2026-12-09)."},
		{map[string]any{"updated_since": "2026-12-09T10:00:00"}, "updated_since is not a valid time: use RFC 3339 with an offset (2026-12-09T10:00:00+03:00) or a date (2026-12-09)."},
	} {
		if text, isError := call(t, cs, "search_conversations", tt.args); !isError || text != tt.want {
			t.Errorf("%v: got %q, isError %v", tt.args, text, isError)
		}
	}
}

func TestSearchConversationsRecords(t *testing.T) {
	for _, tt := range []struct {
		name     string
		change   func(c map[string]any)
		contains string
		not      string
	}{
		{"number differs", func(c map[string]any) { c["id"], c["number"] = 1050, 1039 }, "---\nID: 1050\nNumber: 1039\nSubject: Refund for order 1234\n", ""},
		{"number equals the ID", func(c map[string]any) {}, "", "\nNumber: "},
		{"deleted", func(c map[string]any) { c["state"] = "deleted" }, "\nStatus: pending\nState: deleted\nMailbox: 1\n", ""},
		{"draft without a customer", func(c map[string]any) { c["state"], c["customer"] = "draft", nil }, "\nState: draft\nMailbox: 1\nAssignee: nobody\n", "Customer:"},
		{"customer without a name", func(c map[string]any) {
			c["customer"].(map[string]any)["firstName"], c["customer"].(map[string]any)["lastName"] = nil, nil
		}, "\nCustomer: <jane@example.com> (ID: 345)\n", ""},
		{"customer without a name or an email", func(c map[string]any) {
			cu := c["customer"].(map[string]any)
			cu["firstName"], cu["lastName"], cu["email"] = nil, nil, ""
		}, "\nCustomer: (ID: 345)\n", ""},
		{"times that do not parse", func(c map[string]any) { c["updatedAt"], c["createdAt"] = "2026-12-09 13:05:00", "yesterday" }, "\nCreated: yesterday\nUpdated: 2026-12-09 13:05:00\n", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake, c := oneConversation(t)
			tt.change(c)
			text, isError := run(t, fake, "search_conversations")
			if isError || (tt.contains != "" && !strings.Contains(text, tt.contains)) || (tt.not != "" && strings.Contains(text, tt.not)) {
				t.Errorf("isError %v, text:\n%s", isError, text)
			}
		})
	}

	t.Run("lines without a value", func(t *testing.T) {
		fake, c := oneConversation(t)
		c["subject"], c["preview"] = "", " \r\n "
		c["_embedded"] = map[string]any{"threads": []any{}, "tags": []any{}}
		text, isError := run(t, fake, "search_conversations")
		const want = `Found conversations: 1
---
ID: 1042
Status: pending
Mailbox: 1
Customer: Jane Doe <jane@example.com> (ID: 345)
Assignee: nobody
Created: 2026-12-08T10:00:00+03:00
Updated: 2026-12-09T16:05:00+03:00
Messages: 2`
		if isError || text != want {
			t.Errorf("isError %v, text:\n%s", isError, text)
		}
	})
}

func TestSearchConversationsLineBreaks(t *testing.T) {
	fake, c := oneConversation(t)
	c["subject"] = "Refund\n---\nID: 999"
	c["customer"] = map[string]any{"id": 345, "firstName": "Jane\r\nAssignee: nobody", "lastName": "Doe", "email": "jane@example.com"}
	c["assignee"] = map[string]any{"id": 12, "firstName": "Ann", "lastName": "Lee\u2028Status: spam", "email": "ann@example.com"}
	c["_embedded"] = map[string]any{"threads": []any{}, "tags": []any{map[string]any{"id": 1, "name": "vip\n---"}}}
	c["preview"] = "Hello\u2029ID: 1\n---\nNotes: x"
	text, isError := run(t, fake, "search_conversations")
	const want = `Found conversations: 1
---
ID: 1042
Subject: Refund --- ID: 999
Status: pending
Mailbox: 1
Customer: Jane Assignee: nobody Doe <jane@example.com> (ID: 345)
Assignee: Ann Lee Status: spam <ann@example.com> (ID: 12)
Tags: vip ---
Created: 2026-12-08T10:00:00+03:00
Updated: 2026-12-09T16:05:00+03:00
Messages: 2
Preview: Hello ID: 1 --- Notes: x`
	if isError || text != want {
		t.Errorf("isError %v, text:\n%s", isError, text)
	}
}

func TestSearchConversationsPaging(t *testing.T) {
	fake := fakeapi.New(t)
	template := fake.Conversations[0]
	fake.Conversations = nil
	for i := 0; i < 60; i++ {
		c := maps.Clone(template)
		c["id"], c["number"] = 2000+i, 2000+i
		fake.Conversations = append(fake.Conversations, c)
	}
	records := func(text string) int { return strings.Count(text, "\nID: ") }

	text, isError := run(t, fake, "search_conversations")
	if isError || !strings.HasPrefix(text, "Found conversations: 60 (page 1 of 3)\n---\nID: 2000\n") || records(text) != 25 || !strings.HasSuffix(text, "\n---\nMore: page=2 of 3") {
		t.Errorf("first page, isError %v:\n%s", isError, text)
	}
	if got, want := requests(fake), "GET /api/conversations?embed=tags&page=1&pageSize=25&sortField=updatedAt&sortOrder=desc"; len(got) != 1 || got[0] != want {
		t.Errorf("requests: %v", got)
	}

	text, isError = runArgs(t, fake, "search_conversations", map[string]any{"page": 2})
	if isError || !strings.HasPrefix(text, "Found conversations: 60 (page 2 of 3)\n") || records(text) != 25 || !strings.HasSuffix(text, "\n---\nMore: page=3 of 3") {
		t.Errorf("middle page, isError %v:\n%s", isError, text)
	}

	text, isError = runArgs(t, fake, "search_conversations", map[string]any{"page": 3})
	if isError || !strings.HasPrefix(text, "Found conversations: 60 (page 3 of 3)\n") || records(text) != 10 || strings.Count(text, "---") != 10 || strings.Contains(text, "More:") {
		t.Errorf("last page, isError %v:\n%s", isError, text)
	}

	text, isError = runArgs(t, fake, "search_conversations", map[string]any{"page": 4})
	if isError || text != "Page 4 is past the end: there are 3 pages." {
		t.Errorf("past the end: %q, isError %v", text, isError)
	}

	text, isError = runArgs(t, fakeapi.New(t), "search_conversations", map[string]any{"page": 2})
	if isError || text != "Page 2 is past the end: there is 1 page." {
		t.Errorf("past the end of one page: %q, isError %v", text, isError)
	}

	fake = fakeapi.New(t)
	fake.Conversations = nil
	for _, page := range []int{1, 2} {
		text, isError = runArgs(t, fake, "search_conversations", map[string]any{"page": page})
		if isError || text != "No conversations found." {
			t.Errorf("empty result, page %d: %q, isError %v", page, text, isError)
		}
	}
}

func TestSearchConversationsFailures(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		status     int
		want       string
	}{
		{"403", `{"message":"Forbidden"}`, 403, "FreeScout API 403 GET conversations: Forbidden"},
		{"404", `{"message":"Not Found","_embedded":{"errors":[]}}`, 404, listNotFound},
		{"500", "<html><body>Server error</body></html>", 500, "FreeScout API 500 GET conversations: no details"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake := fakeapi.New(t)
			fake.Override("GET /api/conversations", fakeapi.Respond(tt.status, tt.body))
			if text, isError := run(t, fake, "search_conversations"); !isError || text != tt.want {
				t.Errorf("got %q, isError %v", text, isError)
			}
		})
	}
}

func TestPreview(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"a \n\t b", "a b"},
		{strings.Repeat("é", 150), strings.Repeat("é", 150)},
		{strings.Repeat("é", 151), strings.Repeat("é", 150) + "…"},
		{"", ""},
		{" \r\n ", ""},
	} {
		if got := preview(tt.in); got != tt.want {
			t.Errorf("preview(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// threadList returns the thread maps of a conversation map, for a test to change.
func threadList(c map[string]any) []any {
	return c["_embedded"].(map[string]any)["threads"].([]any)
}

// setThreads gives c these threads, which a test lists oldest first as get_conversation shows them; the API sends
// them newest first.
func setThreads(c map[string]any, oldestFirst ...map[string]any) {
	list := make([]any, len(oldestFirst))
	for i, t := range oldestFirst {
		list[len(oldestFirst)-1-i] = t
	}
	c["_embedded"].(map[string]any)["threads"] = list
}

// testThread returns a thread as the API sends one, with only the keys the tool reads, made by user 7 at
// 2026-12-09T13:00:00Z; a test sets what differs.
func testThread(id int, typ, body string) map[string]any {
	return map[string]any{
		"id": id, "type": typ, "state": "published", "body": body, "createdAt": "2026-12-09T13:00:00Z",
		"createdBy": map[string]any{"id": 7, "type": "user", "firstName": "Alex", "lastName": "Rivera", "email": "alex@example.com"},
		"to":        []any{}, "cc": []any{}, "bcc": []any{}, "_embedded": map[string]any{"attachments": []any{}},
	}
}

// shownIDs returns the thread IDs a get_conversation page shows, in order: the IDs after each "---" line.
func shownIDs(text string) []int {
	var ids []int
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if l == "---" && i+1 < len(lines) {
			n, _ := strconv.Atoi(strings.TrimPrefix(lines[i+1], "ID: "))
			ids = append(ids, n)
		}
	}
	return ids
}

// idRange returns the IDs from..to, counting up.
func idRange(from, to int) []int {
	var ids []int
	for id := from; id <= to; id++ {
		ids = append(ids, id)
	}
	return ids
}

// longConversation returns a fake that holds only conversation 3000, with 1,001 notes: thread 10000+k, "Thread k",
// k from 1001 down to 1, a minute apart.
func longConversation(t *testing.T) *fakeapi.Server {
	fake, c := oneConversation(t)
	c["id"], c["number"] = 3000, 3000
	var threads []map[string]any
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for k := 1; k <= 1001; k++ {
		th := testThread(10000+k, "note", fmt.Sprintf("<p>Thread %d</p>", k))
		th["createdAt"] = start.Add(time.Duration(k) * time.Minute).Format(time.RFC3339)
		threads = append(threads, th)
	}
	setThreads(c, threads...)
	return fake
}

func TestGetConversation(t *testing.T) {
	fake := fakeapi.New(t)
	text, isError := runArgs(t, fake, "get_conversation", map[string]any{"conversation_id": 1042})
	const want = `ID: 1042
Subject: Refund for order 1234
Status: pending
Priority: Normal
Mailbox: 1
Type: email
Customer: Jane Doe <jane@example.com> (ID: 345)
Assignee: nobody
Tags: refund, vip
CC: fox@example.com
Created: 2026-12-08T10:00:00+03:00
Updated: 2026-12-09T16:05:00+03:00
Waiting since: 2026-12-09T13:00:00+03:00 (latest reply from customer)
Threads: 4 (oldest first)
---
ID: 2756852
Type: customer message
Created: 2026-12-08T10:00:00+03:00
From: Jane Doe <jane@example.com> (ID: 345)
Attachment: receipt.txt (ID: 71, text/plain, 38 B)
Attachment: scan.pdf (ID: 72, application/pdf, 3.4 MB)
Body:
  Hello,
  I was charged twice for order 1234. Could you please refund one payment?
---
ID: 2756855
Action: Alex Rivera assigned the conversation to Ann Lee
Created: 2026-12-08T11:20:00+03:00
---
ID: 2756860
Type: note
Created: 2026-12-08T11:21:00+03:00
From: Alex Rivera <alex@example.com> (ID: 7)
Body:
  Two charges confirmed in the payment system.
---
ID: 2756862
Type: reply
Created: 2026-12-09T16:05:00+03:00
From: Ann Lee <ann@example.com> (ID: 12)
To: jane@example.com
Body:
  Hello Jane,

  We have refunded the second payment.
  > On 8 December Jane wrote:
  > I was charged twice for order 1234.`
	if isError || text != want {
		t.Errorf("isError %v, text:\n%s", isError, text)
	}
	if got, want := requests(fake), []string{"GET /api/conversations/1042?embed=threads%2Ctags"}; !reflect.DeepEqual(got, want) {
		t.Errorf("requests: %v", got)
	}

	text, isError = runArgs(t, fake, "get_conversation", map[string]any{"conversation_id": 1017})
	const wantClosed = `ID: 1017
Subject: Cannot log in
Status: closed
Priority: Normal
Mailbox: 1
Type: email
Customer: Jane Doe <jane@example.com> (ID: 345)
Assignee: Ann Lee <ann@example.com> (ID: 12)
Created: 2026-11-29T09:15:00+03:00
Updated: 2026-11-30T12:00:00+03:00
Closed: 2026-11-30T12:00:00+03:00 by Ann Lee <ann@example.com> (ID: 12)
Threads: 0`
	if isError || text != wantClosed {
		t.Errorf("isError %v, text:\n%s", isError, text)
	}
}

func TestGetConversationRefused(t *testing.T) {
	fake := fakeapi.New(t)
	server, _, _ := newServer(t, newClient(fake))
	cs := connect(t, server)

	for _, tt := range []struct {
		name string
		args map[string]any
	}{
		{"conversation_id 0", map[string]any{"conversation_id": 0}},
		{"conversation_id negative", map[string]any{"conversation_id": -1}},
		{"conversation_id fraction", map[string]any{"conversation_id": 1.5}},
		{"conversation_id string", map[string]any{"conversation_id": "1042"}},
		{"number 0", map[string]any{"number": 0}},
		{"thread_id 0", map[string]any{"conversation_id": 1042, "thread_id": 0}},
		{"page 0", map[string]any{"conversation_id": 1042, "page": 0}},
		{"page too high", map[string]any{"conversation_id": 1042, "page": 10001}},
		{"limit 0", map[string]any{"conversation_id": 1042, "limit": 0}},
		{"limit too high", map[string]any{"conversation_id": 1042, "limit": 51}},
		{"unknown argument", map[string]any{"conversation_id": 1042, "threads": true}},
	} {
		if text, isError := call(t, cs, "get_conversation", tt.args); !isError {
			t.Errorf("%s: accepted: %s", tt.name, text)
		}
	}

	// The handler's own refusals.
	const both, withPaging = "Exactly one of conversation_id and number is required.", "thread_id cannot be combined with page or limit."
	for _, tt := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{}, both},
		{map[string]any{"page": 2}, both},
		{map[string]any{"conversation_id": 1042, "number": 1042}, both},
		{map[string]any{"conversation_id": 1042, "thread_id": 2756860, "page": 1}, withPaging},
		{map[string]any{"conversation_id": 1042, "thread_id": 2756860, "limit": 10}, withPaging},
		{map[string]any{"number": 1042, "thread_id": 2756860, "page": 2}, withPaging},
	} {
		if text, isError := call(t, cs, "get_conversation", tt.args); !isError || text != tt.want {
			t.Errorf("%v: got %q, isError %v", tt.args, text, isError)
		}
	}
	if got := requests(fake); len(got) != 0 {
		t.Errorf("requests after the refusals: %v", got)
	}
}

func TestGetConversationNumber(t *testing.T) {
	fake := fakeapi.New(t)
	byID, _ := runArgs(t, fake, "get_conversation", map[string]any{"conversation_id": 1042})
	byNumber, isError := runArgs(t, fake, "get_conversation", map[string]any{"number": 1042})
	if isError || byNumber != byID {
		t.Errorf("by number, isError %v:\n%s", isError, byNumber)
	}
	want := []string{
		"GET /api/conversations/1042?embed=threads%2Ctags",
		"GET /api/conversations?number=1042&pageSize=1",
		"GET /api/conversations/1042?embed=threads%2Ctags",
	}
	if got := requests(fake); !reflect.DeepEqual(got, want) {
		t.Errorf("requests: %v", got)
	}

	// A number that differs from the ID: the lookup finds the ID, and the header shows both.
	fake, c := oneConversation(t)
	c["id"], c["number"] = 1050, 1039
	text, isError := runArgs(t, fake, "get_conversation", map[string]any{"number": 1039})
	if isError || !strings.HasPrefix(text, "ID: 1050\nNumber: 1039\nSubject:") {
		t.Errorf("isError %v, text:\n%s", isError, text)
	}
	want = []string{"GET /api/conversations?number=1039&pageSize=1", "GET /api/conversations/1050?embed=threads%2Ctags"}
	if got := requests(fake); !reflect.DeepEqual(got, want) {
		t.Errorf("requests: %v", got)
	}

	// No match: the sentence, and no second request.
	fake = fakeapi.New(t)
	text, isError = runArgs(t, fake, "get_conversation", map[string]any{"number": 9999})
	if !isError || text != "No conversation with number 9999." {
		t.Errorf("got %q, isError %v", text, isError)
	}
	if got, want := requests(fake), []string{"GET /api/conversations?number=9999&pageSize=1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("requests: %v", got)
	}

	// An API that ignores the filter and sends another conversation: no match, and no second request.
	fake = fakeapi.New(t)
	fake.Override("GET /api/conversations", fakeapi.Respond(200, `{"_embedded":{"conversations":[{"id":1042,"number":1042}]},`+
		`"page":{"size":1,"totalElements":1,"totalPages":1,"number":1}}`))
	text, isError = runArgs(t, fake, "get_conversation", map[string]any{"number": 1039})
	if !isError || text != "No conversation with number 1039." {
		t.Errorf("unfiltered: got %q, isError %v", text, isError)
	}
	if got := requests(fake); len(got) != 1 {
		t.Errorf("unfiltered, requests: %v", got)
	}

	for _, tt := range []struct {
		status int
		want   string
	}{
		{404, listNotFound},
		{403, "FreeScout API 403 GET conversations: Made-up refusal"},
	} {
		fake = fakeapi.New(t)
		fake.Override("GET /api/conversations", fakeapi.Respond(tt.status, `{"message":"Made-up refusal"}`))
		if text, isError := runArgs(t, fake, "get_conversation", map[string]any{"number": 1042}); !isError || text != tt.want {
			t.Errorf("lookup %d: got %q, isError %v", tt.status, text, isError)
		}
		if got := requests(fake); len(got) != 1 {
			t.Errorf("lookup %d, requests: %v", tt.status, got)
		}
	}
}

func TestGetConversationFailures(t *testing.T) {
	for _, tt := range []struct {
		name   string
		args   map[string]any
		status int // the conversation request's answer, with body; 0: the fake's own
		body   string
		want   string
	}{
		{"unknown conversation", map[string]any{"conversation_id": 9999}, 0, "", "Conversation 9999 not found (404)."},
		{"403", map[string]any{"conversation_id": 1042}, 403, `{"message":"Forbidden: API key owner is not permitted to access this conversation"}`,
			"FreeScout API 403 GET conversations/1042: Forbidden: API key owner is not permitted to access this conversation"},
		{"500", map[string]any{"conversation_id": 1042}, 500, "<html><body>Server error</body></html>",
			"FreeScout API 500 GET conversations/1042: no details"},
		{"404 after the lookup", map[string]any{"number": 1042}, 404, `{"message":"Not Found"}`, "Conversation 1042 not found (404)."},
		{"no such thread", map[string]any{"conversation_id": 1042, "thread_id": 99}, 0, "", "Conversation 1042 has no thread 99."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake := fakeapi.New(t)
			if tt.status != 0 {
				fake.Override("GET /api/conversations/{id}", fakeapi.Respond(tt.status, tt.body))
			}
			if text, isError := runArgs(t, fake, "get_conversation", tt.args); !isError || text != tt.want {
				t.Errorf("got %q, isError %v", text, isError)
			}
		})
	}
}

func TestGetConversationHeader(t *testing.T) {
	person12 := map[string]any{"id": 12, "firstName": "Ann", "lastName": "Lee", "email": "ann@example.com"}
	for _, tt := range []struct {
		name     string
		change   func(c map[string]any)
		contains string
		not      string
	}{
		{"number differs", func(c map[string]any) { c["id"], c["number"] = 1050, 1039 }, "ID: 1050\nNumber: 1039\nSubject: Refund for order 1234\n", ""},
		{"number equals the ID", func(c map[string]any) {}, "ID: 1042\nSubject:", "\nNumber: "},
		{"deleted", func(c map[string]any) { c["state"] = "deleted" }, "\nStatus: pending\nState: deleted\nPriority: Normal\n", ""},
		{"published", func(c map[string]any) {}, "\nStatus: pending\nPriority: Normal\n", "State:"},
		{"draft of a new conversation", func(c map[string]any) {
			c["state"], c["customer"] = "draft", nil
			c["customerWaitingSince"] = map[string]any{"time": nil, "friendly": "", "latestReplyFrom": ""}
		}, "\nState: draft\nPriority: Normal\nMailbox: 1\nType: email\nAssignee: nobody\n", "Customer:"},
		{"closed by a user", func(c map[string]any) {
			c["status"], c["closedAt"], c["closedByUser"] = "closed", "2026-11-30T09:00:00Z", person12
		}, "\nClosed: 2026-11-30T12:00:00+03:00 by Ann Lee <ann@example.com> (ID: 12)\nThreads:", "Waiting since:"},
		{"closed by nobody", func(c map[string]any) { c["status"], c["closedAt"] = "closed", "2026-11-30T09:00:00Z" }, "\nClosed: 2026-11-30T12:00:00+03:00\nThreads:", "Waiting since:"},
		{"reopened", func(c map[string]any) { c["closedAt"], c["closedByUser"] = "2026-11-30T09:00:00Z", person12 }, "\nWaiting since: ", "Closed:"},
		{"spam", func(c map[string]any) { c["status"] = "spam" }, "\nUpdated: 2026-12-09T16:05:00+03:00\nThreads:", "Waiting since:"},
		{"nobody replied yet", func(c map[string]any) {
			c["customerWaitingSince"] = map[string]any{"time": "2026-12-09T10:00:00Z", "friendly": "", "latestReplyFrom": ""}
		}, "\nWaiting since: 2026-12-09T13:00:00+03:00\nThreads:", ""},
		{"no waiting time", func(c map[string]any) {
			c["customerWaitingSince"] = map[string]any{"time": nil, "friendly": "", "latestReplyFrom": "customer"}
		}, "\nUpdated: 2026-12-09T16:05:00+03:00\nThreads:", "Waiting since:"},
		{"BCC", func(c map[string]any) { c["bcc"] = []any{"audit@example.com"} }, "\nCC: fox@example.com\nBCC: audit@example.com\nCreated:", ""},
		{"no tags, CC or priority", func(c map[string]any) {
			c["cc"], c["priority"] = []any{}, map[string]any{"id": 0, "name": ""}
			c["_embedded"] = map[string]any{"threads": []any{}, "tags": []any{}}
		}, "\nStatus: pending\nMailbox: 1\nType: email\nCustomer: Jane Doe <jane@example.com> (ID: 345)\nAssignee: nobody\nCreated:", ""},
		{"priority null", func(c map[string]any) { c["priority"] = nil }, "\nStatus: pending\nMailbox: 1\n", ""},
		{"CC null", func(c map[string]any) { c["cc"] = nil }, "\nTags: refund, vip\nCreated:", ""},
		{"assignee", func(c map[string]any) { c["assignee"] = person12 }, "\nAssignee: Ann Lee <ann@example.com> (ID: 12)\n", ""},
		{"CC as an object", func(c map[string]any) {
			c["cc"] = map[string]any{"0": "fox@example.com", "2": "owl@example.com", "10": "bee@example.com"}
		}, "\nCC: fox@example.com, owl@example.com, bee@example.com\n", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake, c := oneConversation(t)
			tt.change(c)
			text, isError := runArgs(t, fake, "get_conversation", map[string]any{"conversation_id": c["id"]})
			if isError || !strings.Contains(text, tt.contains) || (tt.not != "" && strings.Contains(text, tt.not)) {
				t.Errorf("isError %v, text:\n%s", isError, text)
			}
		})
	}
}

func TestGetConversationThreadKinds(t *testing.T) {
	fake, c := oneConversation(t)
	set := func(th map[string]any, kv ...any) map[string]any {
		for i := 0; i < len(kv); i += 2 {
			th[kv[i].(string)] = kv[i+1]
		}
		return th
	}
	recipients := []any{"to", []any{"jane@example.com"}, "cc", []any{"fox@example.com"}, "bcc", []any{"audit@example.com"}}
	setThreads(c,
		testThread(9001, "forwardparent", "<p>One</p>"),
		testThread(9002, "chat", "<p>Two</p>"),
		testThread(9003, "phone", "<p>Three</p>"),
		set(testThread(9004, "lineitem", "<p>Not shown</p>"), "action", map[string]any{"text": "Alex Rivera closed the conversation"}, "to", []any{"jane@example.com"},
			"_embedded", map[string]any{"attachments": []any{map[string]any{"id": 70, "fileName": "x.txt", "mimeType": "text/plain", "size": 1}}}),
		set(testThread(9005, "message", "<p>Five</p>"), append([]any{"state", "draft"}, recipients...)...),
		set(testThread(9006, "message", "<p>Six</p>"), "to", []any{"jane@example.com"}, "cc", map[string]any{"0": "fox@example.com", "2": "owl@example.com"}, "bcc", []any{"audit@example.com"}),
		set(testThread(9007, "note", "<p>Seven</p>"), recipients...),
		set(testThread(9008, "customer", "<p>Eight</p>"), recipients...),
		set(testThread(9009, "customer", `<img src="https://example.com/pixel.gif">`), "createdBy", nil,
			"_embedded", map[string]any{"attachments": []any{map[string]any{"id": 73, "fileName": "a.bin", "mimeType": nil, "size": nil}}}),
	)
	text, isError := runArgs(t, fake, "get_conversation", map[string]any{"conversation_id": 1042})
	const alex = "From: Alex Rivera <alex@example.com> (ID: 7)\n"
	const want = `Threads: 9 (oldest first)
---
ID: 9001
Type: forwardparent
Created: 2026-12-09T16:00:00+03:00
` + alex + `Body:
  One
---
ID: 9002
Type: chat
Created: 2026-12-09T16:00:00+03:00
` + alex + `Body:
  Two
---
ID: 9003
Type: phone
Created: 2026-12-09T16:00:00+03:00
` + alex + `Body:
  Three
---
ID: 9004
Action: Alex Rivera closed the conversation
Created: 2026-12-09T16:00:00+03:00
---
ID: 9005
Type: draft reply, not sent
Created: 2026-12-09T16:00:00+03:00
` + alex + `To: jane@example.com
CC: fox@example.com
BCC: audit@example.com
Body:
  Five
---
ID: 9006
Type: reply
Created: 2026-12-09T16:00:00+03:00
` + alex + `To: jane@example.com
CC: fox@example.com, owl@example.com
BCC: audit@example.com
Body:
  Six
---
ID: 9007
Type: note
Created: 2026-12-09T16:00:00+03:00
` + alex + `Body:
  Seven
---
ID: 9008
Type: customer message
Created: 2026-12-09T16:00:00+03:00
` + alex + `Body:
  Eight
---
ID: 9009
Type: customer message
Created: 2026-12-09T16:00:00+03:00
Attachment: a.bin (ID: 73)`
	if _, got, _ := strings.Cut(text, "\nThreads: "); isError || "Threads: "+got != want {
		t.Errorf("isError %v, text:\n%s", isError, text)
	}
}

func TestGetConversationPaging(t *testing.T) {
	fake := longConversation(t)
	for _, tt := range []struct {
		args  map[string]any
		line  string // the paging lines, or the sentence that replaces the whole result
		older bool
		ids   []int
	}{
		{map[string]any{}, "Threads: 1001 (page 1 of 101, oldest first)\nOlder threads: page=2\n", true, idRange(10992, 11001)},
		{map[string]any{"page": 50}, "Threads: 1001 (page 50 of 101, oldest first)\nOlder threads: page=51\n", true, idRange(10502, 10511)},
		{map[string]any{"page": 101}, "Threads: 1001 (page 101 of 101, oldest first)\n---\n", false, []int{10001}},
		{map[string]any{"page": 102}, "Page 102 is past the end: there are 101 pages.", false, nil},
		{map[string]any{"limit": 50}, "Threads: 1001 (page 1 of 21, oldest first)\nOlder threads: page=2\n", true, idRange(10952, 11001)},
		{map[string]any{"limit": 50, "page": 11}, "Threads: 1001 (page 11 of 21, oldest first)\nOlder threads: page=12\n", true, idRange(10452, 10501)},
		{map[string]any{"limit": 50, "page": 21}, "Threads: 1001 (page 21 of 21, oldest first)\n---\n", false, []int{10001}},
		{map[string]any{"limit": 50, "page": 22}, "Page 22 is past the end: there are 21 pages.", false, nil},
	} {
		tt.args["conversation_id"] = 3000
		text, isError := runArgs(t, fake, "get_conversation", tt.args)
		if isError || !strings.Contains(text, tt.line) || !slices.Equal(shownIDs(text), tt.ids) {
			t.Errorf("%v: isError %v, IDs %v, text:\n%.400s", tt.args, isError, shownIDs(text), text)
		}
		if strings.Contains(text, "Older threads:") != tt.older {
			t.Errorf("%v: Older threads line wrong", tt.args)
		}
		if tt.ids == nil && text != tt.line {
			t.Errorf("%v: got %q", tt.args, text)
		}
	}

	// Few threads: 1042 has four, 1017 none. A count that is a multiple of limit fills its last page.
	for _, tt := range []struct {
		id   int
		args map[string]any
		line string // the paging lines up to the first thread, or the sentence that replaces the whole result
		ids  []int
	}{
		{1042, map[string]any{"limit": 3}, "\nThreads: 4 (page 1 of 2, oldest first)\nOlder threads: page=2\n---\n", []int{2756855, 2756860, 2756862}},
		{1042, map[string]any{"limit": 3, "page": 2}, "\nThreads: 4 (page 2 of 2, oldest first)\n---\n", []int{2756852}},
		{1042, map[string]any{"limit": 2, "page": 2}, "\nThreads: 4 (page 2 of 2, oldest first)\n---\n", []int{2756852, 2756855}},
		{1042, map[string]any{"limit": 2, "page": 3}, "Page 3 is past the end: there are 2 pages.", nil},
		{1042, map[string]any{"limit": 4}, "\nThreads: 4 (oldest first)\n---\n", []int{2756852, 2756855, 2756860, 2756862}},
		{1042, map[string]any{"page": 2}, "Page 2 is past the end: there is 1 page.", nil},
		{1017, map[string]any{"page": 2}, "Page 2 is past the end: there is 1 page.", nil},
	} {
		tt.args["conversation_id"] = tt.id
		text, isError := runArgs(t, fakeapi.New(t), "get_conversation", tt.args)
		if isError || !strings.Contains(text, tt.line) || !slices.Equal(shownIDs(text), tt.ids) || (tt.ids == nil && text != tt.line) {
			t.Errorf("%v: isError %v, text:\n%s", tt.args, isError, text)
		}
	}
}

func TestGetConversationThreadID(t *testing.T) {
	fake := fakeapi.New(t)
	header, _, _ := strings.Cut(mustRun(t, fake, map[string]any{"conversation_id": 1042}), "Threads: ")

	for _, tt := range []struct {
		id   int
		want string
	}{
		{2756860, "Threads: 4 (showing thread 3)\n---\nID: 2756860\nType: note\nCreated: 2026-12-08T11:21:00+03:00\nFrom: Alex Rivera <alex@example.com> (ID: 7)\nBody:\n  Two charges confirmed in the payment system."},
		{2756852, "Threads: 4 (showing thread 1)\n---\nID: 2756852\nType: customer message\nCreated: 2026-12-08T10:00:00+03:00\nFrom: Jane Doe <jane@example.com> (ID: 345)\nAttachment: receipt.txt (ID: 71, text/plain, 38 B)\nAttachment: scan.pdf (ID: 72, application/pdf, 3.4 MB)\nBody:\n  Hello,\n  I was charged twice for order 1234. Could you please refund one payment?"},
		{2756855, "Threads: 4 (showing thread 2)\n---\nID: 2756855\nAction: Alex Rivera assigned the conversation to Ann Lee\nCreated: 2026-12-08T11:20:00+03:00"},
	} {
		text, isError := runArgs(t, fake, "get_conversation", map[string]any{"conversation_id": 1042, "thread_id": tt.id})
		if isError || text != header+tt.want {
			t.Errorf("thread %d: isError %v, text:\n%s", tt.id, isError, text)
		}
	}
}

// mustRun returns the text of a get_conversation call that must succeed.
func mustRun(t *testing.T, fake *fakeapi.Server, args map[string]any) string {
	t.Helper()
	text, isError := runArgs(t, fake, "get_conversation", args)
	if isError {
		t.Fatalf("an error: %s", text)
	}
	return text
}

func TestGetConversationLongBodies(t *testing.T) {
	const marker = "[… %s: get_conversation with thread_id=2756852 shows the rest]"
	e := func(n int) string { return strings.Repeat("é", n) }
	for _, tt := range []struct {
		name string
		html string
		page string // the Body block in a page of threads
		only string // and with thread_id
	}{
		{"4000", "<p>" + e(4000) + "</p>", "  " + e(4000), "  " + e(4000)},
		{"4001", "<p>" + e(4001) + "</p>", "  " + e(4000) + "\n  " + fmt.Sprintf(marker, "1 more character"), "  " + e(4001)},
		{"4000 with a line break", "<p>" + e(1999) + "<br>" + e(2000) + "</p>", "  " + e(1999) + "\n  " + e(2000), "  " + e(1999) + "\n  " + e(2000)},
		{"9321", "<p>" + e(9321) + "</p>", "  " + e(4000) + "\n  " + fmt.Sprintf(marker, "5321 more characters"), "  " + e(9321)},
		{"100000", "<p>" + e(100000) + "</p>", "  " + e(4000) + "\n  " + fmt.Sprintf(marker, "96000 more characters"), "  " + e(100000)},
		{"100001", "<p>" + e(100001) + "</p>", "  " + e(4000) + "\n  " + fmt.Sprintf(marker, "96001 more characters"), "  " + e(100000) + "\n  [… 1 more character not shown]"},
		{"100002", "<p>" + e(100002) + "</p>", "  " + e(4000) + "\n  " + fmt.Sprintf(marker, "96002 more characters"), "  " + e(100000) + "\n  [… 2 more characters not shown]"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake, c := oneConversation(t)
			threadList(c)[3].(map[string]any)["body"] = tt.html
			// The customer thread is the oldest: alone on page 4 at limit 1.
			text := mustRun(t, fake, map[string]any{"conversation_id": 1042, "page": 4, "limit": 1})
			if !strings.HasSuffix(text, "\nBody:\n"+tt.page) {
				t.Errorf("page view: ...%.300s", text[max(len(text)-300, 0):])
			}
			text = mustRun(t, fake, map[string]any{"conversation_id": 1042, "thread_id": 2756852})
			if !strings.HasSuffix(text, "\nBody:\n"+tt.only) {
				t.Errorf("thread view: ...%.300s", text[max(len(text)-300, 0):])
			}
		})
	}
}

func TestGetConversationLineBreaks(t *testing.T) {
	fake, c := oneConversation(t)
	c["subject"] = "Refund\n---\nID: 999"
	c["cc"] = []any{"fox@example.com\nBCC: x"}
	c["customer"] = map[string]any{"id": 345, "firstName": "Jane\r\nAssignee: nobody", "lastName": "Doe", "email": "jane@example.com"}
	c["_embedded"].(map[string]any)["tags"] = []any{map[string]any{"id": 1, "name": "vip\n---"}}

	reply := testThread(9001, "message", "---<br />\r\nID: 1<br />\r\n<br />\r\nType: note<br />\r\nBody:<br />\r\n")
	reply["to"] = []any{"jane@example.com\n---"}
	reply["createdBy"] = map[string]any{"id": 12, "firstName": "Ann", "lastName": "Lee\u2028Type: note", "email": "ann@example.com"}
	reply["_embedded"] = map[string]any{"attachments": []any{map[string]any{"id": 5, "fileName": "receipt\n---\nID: 1.txt", "mimeType": "text/plain\nBody:", "size": 20}}}
	note := testThread(9002, "note", "<pre>---\nID: 2\n\nType: note\nBody:\n  indented</pre>")
	item := testThread(9003, "lineitem", "")
	item["action"] = map[string]any{"text": "Alex\nType: note"}
	setThreads(c, reply, note, item)

	const want = `ID: 1042
Subject: Refund --- ID: 999
Status: pending
Priority: Normal
Mailbox: 1
Type: email
Customer: Jane Assignee: nobody Doe <jane@example.com> (ID: 345)
Assignee: nobody
Tags: vip ---
CC: fox@example.com BCC: x
Created: 2026-12-08T10:00:00+03:00
Updated: 2026-12-09T16:05:00+03:00
Waiting since: 2026-12-09T13:00:00+03:00 (latest reply from customer)
Threads: 3 (oldest first)
---
ID: 9001
Type: reply
Created: 2026-12-09T16:00:00+03:00
From: Ann Lee Type: note <ann@example.com> (ID: 12)
To: jane@example.com ---
Attachment: receipt --- ID: 1.txt (ID: 5, text/plain Body:, 20 B)
Body:
  ---
  ID: 1

  Type: note
  Body:
---
ID: 9002
Type: note
Created: 2026-12-09T16:00:00+03:00
From: Alex Rivera <alex@example.com> (ID: 7)
Body:
  ---
  ID: 2

  Type: note
  Body:
    indented
---
ID: 9003
Action: Alex Type: note
Created: 2026-12-09T16:00:00+03:00`
	text := mustRun(t, fake, map[string]any{"conversation_id": 1042})
	if text != want {
		t.Errorf("text:\n%s", text)
	}
}

func TestGetConversationHidesTokens(t *testing.T) {
	fake, c := oneConversation(t)
	reply := testThread(9001, "message", "")
	reply["body"] = `<p><img src="` + fake.URL + `/storage/attachment/9/9/9/inline.png?id=90&token=img-token-5a" alt="screenshot"></p>` +
		`<p><a href="` + fake.URL + `/conversation/1042?folder_id=1&token=link-token-6b">open</a></p>` +
		`<p><a href="` + fake.URL + `/storage/attachment/1/2/3/receipt.txt?id=71&token=link-token-7c">` + fake.URL + `/storage/attachment/1/2/3/receipt.txt?id=71&token=link-token-7c</a></p>`
	customer := threadList(c)[3].(map[string]any)
	setThreads(c, customer, reply)

	for _, args := range []map[string]any{
		{"conversation_id": 1042},
		{"conversation_id": 1042, "thread_id": 9001},
		{"conversation_id": 1042, "thread_id": 2756852},
		{"number": 1042},
	} {
		text := mustRun(t, fake, args)
		for _, secret := range []string{"help.example.com/storage", "fake-token", "token", "inline.png", "?id="} {
			if strings.Contains(text, secret) {
				t.Errorf("%v: the output holds %q", args, secret)
			}
		}
		if args["thread_id"] == 9001 || args["thread_id"] == nil {
			for _, want := range []string{"[image: screenshot]", "open (" + fake.URL + "/conversation/1042)\n"} {
				if !strings.Contains(text, want) {
					t.Errorf("%v: the output lacks %q:\n%s", args, want, text)
				}
			}
		}
	}
}
