package tools

import (
	"maps"
	"net/url"
	"reflect"
	"strings"
	"testing"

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
Threads: 4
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
Threads: 3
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
Threads: 4`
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
Threads: 4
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
		{"403", `{"message":"Made-up refusal"}`, 403, "FreeScout refused: the key is read-only, or its owner cannot access this mailbox (403)."},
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
