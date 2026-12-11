package tools

import (
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Chi-teck/fs-mcp/internal/fakeapi"
	"github.com/Chi-teck/fs-mcp/internal/freescout"
)

const nothingChanged = "Conversation 1042 already has these values; nothing changed."

// assignTo makes the fake conversation's assignee user id.
func assignTo(id int) func(map[string]any) {
	return func(c map[string]any) { c["assignee"] = map[string]any{"id": id, "type": "user"} }
}

func TestUpdateConversation(t *testing.T) {
	longSubject := strings.Repeat("é", 255)
	for _, tt := range []struct {
		name     string
		id       int
		args     map[string]any
		change   func(map[string]any) // changes the fake conversation; nil leaves it as it is
		wantPUT  string               // the raw body of PUT conversations/{id}; "" when none is sent
		wantTags string               // the raw body of PUT conversations/{id}/tags; "" when none is sent
		wantText string
	}{
		{"status, assignee and tags", 1042,
			map[string]any{"status": "closed", "assignee": "12", "priority": "normal", "add_tags": []string{"urgent"}, "remove_tags": []string{"old"}}, nil,
			`{"byUser":7,"status":"closed","assignTo":12}`, `{"tags":["refund","vip","urgent"]}`,
			"Conversation 1042 updated.\nChanged: status pending → closed; assignee nobody → user 12; tags added: urgent.\n" +
				"Unchanged: priority already Normal; tag old was not there."},
		{"every field", 1042,
			map[string]any{"subject": "Refund for order 1235", "priority": "High", "status": "spam", "assignee": "me", "mailbox_id": 2}, nil,
			`{"byUser":7,"subject":"Refund for order 1235","priority":"High","status":"spam","assignTo":7,"mailboxId":2}`, "",
			"Conversation 1042 updated.\nChanged: subject \"Refund for order 1234\" → \"Refund for order 1235\"; priority Normal → High; status pending → spam; " +
				"assignee nobody → user 7; mailbox 1 → 2."},
		{"nobody", 1017, map[string]any{"assignee": "nobody"}, nil,
			`{"byUser":7,"assignTo":null}`, "", "Conversation 1017 updated.\nChanged: assignee user 12 → nobody."},
		{"priority by ID", 1042, map[string]any{"priority": "3"}, nil,
			`{"byUser":7,"priority":"3"}`, "", "Conversation 1042 updated.\nChanged: priority Normal → ID 3."},
		{"current priority by ID", 1042, map[string]any{"priority": "02", "status": "active"}, nil,
			`{"byUser":7,"status":"active"}`, "", "Conversation 1042 updated.\nChanged: status pending → active.\nUnchanged: priority already Normal."},
		{"all unchanged but tags", 1042,
			map[string]any{"subject": "Refund for order 1234", "priority": "Normal", "status": "pending", "assignee": "nobody", "mailbox_id": 1, "add_tags": []string{"urgent"}}, nil,
			"", `{"tags":["refund","vip","urgent"]}`,
			"Conversation 1042 updated.\nChanged: tags added: urgent.\n" +
				"Unchanged: subject already \"Refund for order 1234\"; priority already Normal; status already pending; assignee already nobody; mailbox already 1."},
		{"assignee already set", 1017, map[string]any{"assignee": "12", "add_tags": []string{"new"}}, nil,
			"", `{"tags":["new"]}`, "Conversation 1017 updated.\nChanged: tags added: new.\nUnchanged: assignee already user 12."},
		{"tag in mixed case", 1042, map[string]any{"add_tags": []string{"MCP-Check"}}, nil,
			"", `{"tags":["refund","vip","MCP-Check"]}`, "Conversation 1042 updated.\nChanged: tags added: MCP-Check."},
		{"remove in another case", 1042, map[string]any{"remove_tags": []string{"VIP"}}, nil,
			"", `{"tags":["refund"]}`, "Conversation 1042 updated.\nChanged: tags removed: VIP."},
		{"remove every tag", 1042, map[string]any{"remove_tags": []string{"refund", "vip"}}, nil,
			"", `{"tags":[]}`, "Conversation 1042 updated.\nChanged: tags removed: refund, vip."},
		{"add and remove", 1042,
			map[string]any{"status": "closed", "add_tags": []string{"urgent", "Refund"}, "remove_tags": []string{"vip", "old"}}, nil,
			`{"byUser":7,"status":"closed"}`, `{"tags":["refund","urgent"]}`,
			"Conversation 1042 updated.\nChanged: status pending → closed; tags added: urgent; tags removed: vip.\n" +
				"Unchanged: tag Refund already there; tag old was not there."},
		{"case variants in one list", 1042, map[string]any{"add_tags": []string{"New", "new"}}, nil,
			"", `{"tags":["refund","vip","New"]}`, "Conversation 1042 updated.\nChanged: tags added: New.\nUnchanged: tag new already there."},
		{"tags unchanged", 1042, map[string]any{"status": "closed", "add_tags": []string{"VIP"}, "remove_tags": []string{"old"}}, nil,
			`{"byUser":7,"status":"closed"}`, "",
			"Conversation 1042 updated.\nChanged: status pending → closed.\nUnchanged: tag VIP already there; tag old was not there."},
		{"empty lists", 1042, map[string]any{"status": "closed", "add_tags": []string{}, "remove_tags": []string{}}, nil,
			`{"byUser":7,"status":"closed"}`, "", "Conversation 1042 updated.\nChanged: status pending → closed."},
		{"nothing changes", 1042,
			map[string]any{"status": "pending", "assignee": "nobody", "priority": "NORMAL", "subject": "Refund for order 1234", "mailbox_id": 1, "add_tags": []string{"VIP"}, "remove_tags": []string{"old"}}, nil,
			"", "", nothingChanged},
		{"me, already assigned", 1042, map[string]any{"assignee": "me"}, assignTo(7), "", "", nothingChanged},
		{"own ID, already assigned", 1042, map[string]any{"assignee": "7"}, assignTo(7), "", "", nothingChanged},
		{"line breaks", 1042, map[string]any{"subject": "New\r\nAssignee: nobody", "priority": "High\nStatus: open", "add_tags": []string{"a\nb"}},
			func(c map[string]any) {
				c["subject"] = "Refund\nStatus: closed"
				c["priority"] = map[string]any{"id": 2, "name": "Normal\nTags: none"}
			},
			`{"byUser":7,"subject":"New\r\nAssignee: nobody","priority":"High\nStatus: open"}`, `{"tags":["refund","vip","a\nb"]}`,
			"Conversation 1042 updated.\nChanged: subject \"Refund Status: closed\" → \"New Assignee: nobody\"; priority Normal Tags: none → High Status: open; tags added: a b."},
		{"line breaks in unchanged values", 1042,
			map[string]any{"subject": "Refund\nStatus: closed", "priority": "2", "add_tags": []string{"new"}, "remove_tags": []string{"old\nStatus: open"}},
			func(c map[string]any) {
				c["subject"] = "Refund\nStatus: closed"
				c["priority"] = map[string]any{"id": 2, "name": "Normal\nTags: none"}
			},
			"", `{"tags":["refund","vip","new"]}`,
			"Conversation 1042 updated.\nChanged: tags added: new.\n" +
				"Unchanged: subject already \"Refund Status: closed\"; priority already Normal Tags: none; tag old Status: open was not there."},
		{"long subject", 1042, map[string]any{"subject": longSubject}, nil,
			`{"byUser":7,"subject":"` + longSubject + `"}`, "",
			"Conversation 1042 updated.\nChanged: subject \"Refund for order 1234\" → \"" + longSubject + "\"."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake := fakeapi.New(t)
			if tt.change != nil {
				for _, c := range fake.Conversations {
					if c["id"] == tt.id {
						tt.change(c)
					}
				}
			}
			tt.args["conversation_id"] = tt.id
			text, isError := runArgs(t, fake, "update_conversation", tt.args)
			if isError || text != tt.wantText {
				t.Errorf("got %q, isError %v, want %q", text, isError, tt.wantText)
			}

			path := "/api/conversations/" + strconv.Itoa(tt.id)
			want := []string{"GET " + path + "?embed=tags"}
			var bodies []string
			if tt.wantPUT != "" {
				want = append(want, "PUT "+path)
				bodies = append(bodies, tt.wantPUT)
			}
			if tt.wantTags != "" {
				want = append(want, "PUT "+path+"/tags")
				bodies = append(bodies, tt.wantTags)
			}
			if got := requests(fake); !reflect.DeepEqual(got, want) {
				t.Fatalf("requests: %v, want %v", got, want)
			}
			for i, r := range fake.Requests()[1:] {
				if r.Header.Get("Content-Type") != "application/json" {
					t.Errorf("%s: Content-Type = %q", r.URL.Path, r.Header.Get("Content-Type"))
				}
				if string(r.Body) != bodies[i] {
					t.Errorf("%s: body %s, want %s", r.URL.Path, r.Body, bodies[i])
				}
			}
		})
	}
}

func TestUpdateConversationRefused(t *testing.T) {
	fake := fakeapi.New(t)
	server, _, _ := newServer(t, newClient(fake))
	cs := connect(t, server)
	tags := func(n int) []string {
		var l []string
		for i := range n {
			l = append(l, "tag"+strconv.Itoa(i))
		}
		return l
	}

	var refused []map[string]any
	add := func(name string, values ...any) {
		for _, v := range values {
			refused = append(refused, map[string]any{"conversation_id": 1042, name: v})
		}
	}
	refused = append(refused,
		map[string]any{"status": "closed"},
		map[string]any{"conversation_id": 0, "status": "closed"},
		map[string]any{"conversation_id": -1, "status": "closed"},
		map[string]any{"conversation_id": 1.5, "status": "closed"},
		map[string]any{"conversation_id": "1042", "status": "closed"},
		map[string]any{"conversation_id": 1042, "status": "closed", "user": 7},
		map[string]any{"conversation_id": 1042, "status": "closed", "x": 1},
	)
	add("status", "open", "Closed", "", 1)
	add("assignee", "Me", "NOBODY", "0", "012", "12345678901", "", "user 12", 12)
	add("priority", "", strings.Repeat("a", 51))
	add("subject", "", strings.Repeat("é", 256))
	add("mailbox_id", 0, -1, 1.5, "2")
	for _, name := range []string{"add_tags", "remove_tags"} {
		add(name, tags(21), []string{"a", "a"}, []string{""}, []string{strings.Repeat("a", 101)}, "vip", []any{1})
	}
	for _, args := range refused {
		if text, isError := call(t, cs, "update_conversation", args); !isError {
			t.Errorf("%v: accepted, got %q", args, text)
		}
	}

	for _, tt := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"nothing given", map[string]any{"conversation_id": 1042},
			"At least one of status, assignee, priority, subject, mailbox_id, add_tags and remove_tags is required."},
		{"empty lists", map[string]any{"conversation_id": 1042, "add_tags": []string{}, "remove_tags": []string{}},
			"At least one of status, assignee, priority, subject, mailbox_id, add_tags and remove_tags is required."},
		{"null list", map[string]any{"conversation_id": 1042, "add_tags": nil},
			"At least one of status, assignee, priority, subject, mailbox_id, add_tags and remove_tags is required."},
		{"tag in both lists", map[string]any{"conversation_id": 1042, "add_tags": []string{"vip"}, "remove_tags": []string{"VIP"}},
			"Tag vip is in both add_tags and remove_tags."},
		{"second tag in both lists", map[string]any{"conversation_id": 1042, "add_tags": []string{"a", "Vip"}, "remove_tags": []string{"vip", "b"}},
			"Tag Vip is in both add_tags and remove_tags."},
		{"line break in a tag in both lists", map[string]any{"conversation_id": 1042, "add_tags": []string{"a\nStatus: open"}, "remove_tags": []string{"A\nStatus: open"}},
			"Tag a Status: open is in both add_tags and remove_tags."},
	} {
		if text, isError := call(t, cs, "update_conversation", tt.args); !isError || text != tt.want {
			t.Errorf("%s: got %q, isError %v, want %q", tt.name, text, isError, tt.want)
		}
	}
	if got := requests(fake); len(got) != 0 {
		t.Errorf("requests: %v", got)
	}
}

func TestUpdateConversationFailures(t *testing.T) {
	const (
		noPriority = `{"message":"Error occurred","_embedded":{"errors":[{"path":"priority","message":"Invalid priority: unknown priority level.","source":"JSON"}]}}`
	)
	respond := func(pattern string, status int, body string) func(*fakeapi.Server, *freescout.Client) {
		return func(f *fakeapi.Server, _ *freescout.Client) { f.Override(pattern, fakeapi.Respond(status, body)) }
	}
	const (
		get     = "GET /api/conversations/{id}"
		put     = "PUT /api/conversations/{id}"
		putTags = "PUT /api/conversations/{id}/tags"
	)
	for _, tt := range []struct {
		name     string
		id       int
		args     map[string]any
		setup    func(*fakeapi.Server, *freescout.Client)
		want     string
		requests int    // how many requests the fake gets
		wantLog  string // the log line's outcome; "" when not checked
	}{
		{"unknown conversation", 9999, map[string]any{"status": "closed"}, nil, "Conversation 9999 not found (404).", 1, "HTTP 404"},
		{"read refused", 1042, map[string]any{"status": "closed"}, respond(get, 403, `{"message":"Made-up refusal"}`), "FreeScout API 403 GET conversations/1042: Made-up refusal", 1, ""},
		{"read fails", 1042, map[string]any{"status": "closed"}, respond(get, 500, "<html><body>Server error</body></html>"),
			"FreeScout API 500 GET conversations/1042: no details", 1, ""},
		{"unknown priority", 1042, map[string]any{"priority": "Critical", "add_tags": []string{"urgent"}}, respond(put, 400, noPriority),
			"FreeScout API 400 PUT conversations/1042: priority: Invalid priority: unknown priority level.", 2, ""},
		{"read key", 1042, map[string]any{"status": "closed"}, respond(put, 403, `{"message":"Provided API key allows only read-operations."}`),
			"FreeScout API 403 PUT conversations/1042: Provided API key allows only read-operations.", 2, ""},
		{"gone after the read", 1042, map[string]any{"status": "closed"}, respond(put, 404, `{"message":"Not Found"}`), "Conversation 1042 not found (404).", 2, ""},
		{"no answer", 1042, map[string]any{"status": "closed"}, func(f *fakeapi.Server, c *freescout.Client) {
			f.Override(put, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
			c.Timeout = 100 * time.Millisecond
		}, "Cannot reach FreeScout: no answer within 1 s", 2, "failed"},
		{"tags fail after the update", 1042, map[string]any{"status": "closed", "add_tags": []string{"urgent"}},
			respond(putTags, 500, "<html><body>Server error</body></html>"),
			"Changed: status pending → closed.\nChanging the tags failed: FreeScout API 500 PUT conversations/1042/tags: no details", 3, "HTTP 500"},
		{"tags refused after the update", 1042, map[string]any{"status": "closed", "add_tags": []string{"urgent"}},
			respond(putTags, 403, `{"message":"Made-up refusal"}`),
			"Changed: status pending → closed.\nChanging the tags failed: FreeScout API 403 PUT conversations/1042/tags: Made-up refusal", 3, "HTTP 403"},
		{"tags fail alone", 1042, map[string]any{"add_tags": []string{"urgent"}}, respond(putTags, 500, "<html><body>Server error</body></html>"),
			"FreeScout API 500 PUT conversations/1042/tags: no details", 2, "HTTP 500"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake := fakeapi.New(t)
			client := newClient(fake)
			if tt.setup != nil {
				tt.setup(fake, client)
			}
			server, _, logs := newServer(t, client)
			tt.args["conversation_id"] = tt.id
			text, isError := call(t, connect(t, server), "update_conversation", tt.args)
			if !isError || text != tt.want {
				t.Errorf("got %q, isError %v, want %q", text, isError, tt.want)
			}
			if got := requests(fake); len(got) != tt.requests {
				t.Errorf("requests: %v", got) // one attempt each: nothing is retried
			}
			if tt.wantLog != "" && !strings.HasPrefix(strings.TrimPrefix(logs.String(), "fs-mcp: call update_conversation: "), tt.wantLog+" in ") {
				t.Errorf("log: %q, want the outcome %q", logs, tt.wantLog)
			}
		})
	}
}
