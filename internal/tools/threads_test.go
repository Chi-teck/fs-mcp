package tools

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chi-teck/fs-mcp/internal/config"
	"github.com/Chi-teck/fs-mcp/internal/fakeapi"
	"github.com/Chi-teck/fs-mcp/internal/freescout"
)

// sentHTML is a text as a model may send it: surrounding whitespace, non-ASCII, a script tag, an entity and line
// breaks, all of which must reach FreeScout unchanged.
const sentHTML = " \n<p>Grüße, Jane — 谢谢!</p><script>alert(1)</script>\r\n<p>A &amp; B</p>\t "

const (
	readConversationRequest = "GET /api/conversations/1042"
	postRequest             = "POST /api/conversations/1042/threads"
)

func TestWriteRequests(t *testing.T) {
	longText := strings.Repeat("é", 100000)
	cc := []any{"fox@example.com"}
	const reply = "Reply sent in conversation 1042 (thread 2756871) to jane@example.com, cc fox@example.com; FreeScout emails it from its queue."
	for _, tt := range []struct {
		name, tool string
		args       map[string]any
		wantBody   map[string]any // user is a float64: it is decoded from JSON
		wantText   string
	}{
		{"note", "add_note", map[string]any{"conversation_id": 1042, "text": sentHTML},
			map[string]any{"type": "note", "text": sentHTML, "user": 7.0, "cc": cc},
			"Note added to conversation 1042 (thread 2756871)."},
		{"long note", "add_note", map[string]any{"conversation_id": 1042, "text": longText},
			map[string]any{"type": "note", "text": longText, "user": 7.0, "cc": cc},
			"Note added to conversation 1042 (thread 2756871)."},
		{"draft", "create_draft", map[string]any{"conversation_id": 1042, "text": sentHTML},
			map[string]any{"type": "message", "state": "draft", "text": sentHTML, "user": 7.0, "status": "pending", "cc": cc},
			"Draft saved in conversation 1042 (thread 2756871); nothing was sent.\nOpen it at {URL}/conversation/1042"},
		{"long draft", "create_draft", map[string]any{"conversation_id": 1042, "text": longText},
			map[string]any{"type": "message", "state": "draft", "text": longText, "user": 7.0, "status": "pending", "cc": cc},
			"Draft saved in conversation 1042 (thread 2756871); nothing was sent.\nOpen it at {URL}/conversation/1042"},
		{"reply", "send_reply", map[string]any{"conversation_id": 1042, "text": sentHTML},
			map[string]any{"type": "message", "text": sentHTML, "user": 7.0, "cc": cc}, reply},
		{"long reply", "send_reply", map[string]any{"conversation_id": 1042, "text": longText},
			map[string]any{"type": "message", "text": longText, "user": 7.0, "cc": cc}, reply},
		{"reply, active", "send_reply", map[string]any{"conversation_id": 1042, "text": "Hi", "status": "active"},
			map[string]any{"type": "message", "text": "Hi", "user": 7.0, "status": "active", "cc": cc}, reply + "\nStatus: active."},
		{"reply, pending", "send_reply", map[string]any{"conversation_id": 1042, "text": "Hi", "status": "pending"},
			map[string]any{"type": "message", "text": "Hi", "user": 7.0, "status": "pending", "cc": cc}, reply + "\nStatus: pending."},
		{"reply, closed", "send_reply", map[string]any{"conversation_id": 1042, "text": "Hi", "status": "closed"},
			map[string]any{"type": "message", "text": "Hi", "user": 7.0, "status": "closed", "cc": cc}, reply + "\nStatus: closed."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake := fakeapi.New(t)
			text, isError := runArgs(t, fake, tt.tool, tt.args)
			if want := strings.ReplaceAll(tt.wantText, "{URL}", fake.URL); isError || text != want {
				t.Errorf("got %q, isError %v, want %q", text, isError, want)
			}
			if got := requests(fake); !reflect.DeepEqual(got, []string{readConversationRequest, postRequest}) {
				t.Fatalf("requests: %v", got)
			}
			r := fake.Requests()[1]
			if r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("Content-Type = %q", r.Header.Get("Content-Type"))
			}
			var body map[string]any
			if err := json.Unmarshal(r.Body, &body); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(body, tt.wantBody) {
				t.Errorf("the body has the wrong keys or values: %d keys, want %d", len(body), len(tt.wantBody))
			}
		})
	}
}

// TestWriteConversationWithoutCC checks a conversation that has no CC list: no cc is sent, a draft takes the
// conversation's status, and a reply names no cc recipient.
func TestWriteConversationWithoutCC(t *testing.T) {
	for _, tt := range []struct {
		tool     string
		wantBody string
		wantText string
	}{
		{"add_note", `{"type":"note","text":"Hi","user":7}`, "Note added to conversation 1017 (thread 2756871)."},
		{"create_draft", `{"type":"message","state":"draft","text":"Hi","user":7,"status":"closed"}`,
			"Draft saved in conversation 1017 (thread 2756871); nothing was sent.\nOpen it at {URL}/conversation/1017"},
		{"send_reply", `{"type":"message","text":"Hi","user":7}`,
			"Reply sent in conversation 1017 (thread 2756871) to jane@example.com; FreeScout emails it from its queue."},
	} {
		t.Run(tt.tool, func(t *testing.T) {
			fake := fakeapi.New(t)
			text, isError := runArgs(t, fake, tt.tool, map[string]any{"conversation_id": 1017, "text": "Hi"})
			if want := strings.ReplaceAll(tt.wantText, "{URL}", fake.URL); isError || text != want {
				t.Errorf("got %q, isError %v, want %q", text, isError, want)
			}
			got := fake.Requests()
			if len(got) != 2 || string(got[1].Body) != tt.wantBody {
				t.Errorf("requests: %v", requests(fake))
			}
		})
	}
}

func TestWriteRefused(t *testing.T) {
	fake := fakeapi.New(t)
	server, _, _ := newServer(t, newClient(fake))
	cs := connect(t, server)
	longText := strings.Repeat("é", 100001)

	for _, tool := range []string{"add_note", "create_draft", "send_reply"} {
		for _, args := range []map[string]any{
			{"text": "Hi"},
			{"conversation_id": 0, "text": "Hi"},
			{"conversation_id": -1, "text": "Hi"},
			{"conversation_id": 1.5, "text": "Hi"},
			{"conversation_id": "1042", "text": "Hi"},
			{"conversation_id": 1042},
			{"conversation_id": 1042, "text": ""},
			{"conversation_id": 1042, "text": longText},
			{"conversation_id": 1042, "text": "Hi", "user": 7},
			{"conversation_id": 1042, "text": "Hi", "attachments": []string{"a.txt"}},
			{"conversation_id": 1042, "text": "Hi", "attachments": slices.Repeat([]string{"a.txt"}, 11)},
			{"conversation_id": 1042, "text": "Hi", "attachments": []string{""}},
			{"conversation_id": 1042, "text": "Hi", "attachments": []string{strings.Repeat("a", 1025)}},
			{"conversation_id": 1042, "text": "Hi", "attachments": []any{1}},
			{"conversation_id": 1042, "text": "Hi", "attachments": "a.txt"},
			{"conversation_id": 1042, "text": "Hi", "x": 1},
		} {
			if text, isError := call(t, cs, tool, args); !isError {
				t.Errorf("%s %v: accepted, got %q", tool, args, text)
			}
		}
		for _, text := range []string{" ", "\t\r\n ", "\u00a0\u3000"} { // a no-break space and an ideographic space
			got, isError := call(t, cs, tool, map[string]any{"conversation_id": 1042, "text": text})
			if !isError || got != "text cannot be only whitespace." {
				t.Errorf("%s %q: got %q, isError %v", tool, text, got, isError)
			}
		}
	}
	for _, status := range []string{"spam", "", "Closed"} {
		if text, isError := call(t, cs, "send_reply", map[string]any{"conversation_id": 1042, "text": "Hi", "status": status}); !isError {
			t.Errorf("send_reply with status %q: accepted, got %q", status, text)
		}
	}
	if got := requests(fake); len(got) != 0 {
		t.Errorf("requests: %v", got)
	}
}

func TestSendReplyRecipients(t *testing.T) {
	const tail = "; FreeScout emails it from its queue."
	for _, tt := range []struct{ name, body, want string }{
		{"one", `{"id":2756871,"to":["jane@example.com"]}`, " to jane@example.com" + tail},
		{"several", `{"id":2756871,"to":["jane@example.com","lee@example.com"]}`, " to jane@example.com, lee@example.com" + tail},
		{"to and cc", `{"id":2756871,"to":["jane@example.com"],"cc":["fox@example.com","kim@example.com"]}`,
			" to jane@example.com, cc fox@example.com, kim@example.com" + tail},
		{"cc only", `{"id":2756871,"cc":["fox@example.com"]}`, " cc fox@example.com" + tail},
		{"empty to", `{"id":2756871,"to":[],"cc":[]}`, tail},
		{"no to", `{"id":2756871}`, tail},
		{"null to", `{"id":2756871,"to":null,"cc":null}`, tail},
		{"indexed", `{"id":2756871,"to":{"0":"jane@example.com","2":"lee@example.com"},"cc":{"1":"fox@example.com"}}`,
			" to jane@example.com, lee@example.com, cc fox@example.com" + tail},
		{"line break", `{"id":2756871,"to":["jane@example.com\nStatus: closed."]}`, " to jane@example.com Status: closed." + tail},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake := fakeapi.New(t)
			fake.Override("POST /api/conversations/{id}/threads", fakeapi.Respond(201, tt.body))
			text, isError := runArgs(t, fake, "send_reply", map[string]any{"conversation_id": 1042, "text": "Hi"})
			if want := "Reply sent in conversation 1042 (thread 2756871)" + tt.want; isError || text != want {
				t.Errorf("got %q, isError %v, want %q", text, isError, want)
			}
		})
	}
}

func TestCreateDraftSubfolder(t *testing.T) {
	fake := fakeapi.New(t)
	fake.Override("GET /help/api/conversations/{id}", fakeapi.Respond(200, `{"id":1042,"status":"active"}`))
	fake.Override("POST /help/api/conversations/{id}/threads", fakeapi.Respond(201, `{"id":2756871}`))
	client := freescout.New(config.Config{URL: fake.URL + "/help", APIKey: fakeapi.APIKey}, "test-version")
	server, _, _ := newServer(t, client)
	text, isError := call(t, connect(t, server), "create_draft", map[string]any{"conversation_id": 1042, "text": "Hi"})
	want := "Draft saved in conversation 1042 (thread 2756871); nothing was sent.\nOpen it at " + fake.URL + "/help/conversation/1042"
	if isError || text != want {
		t.Errorf("got %q, isError %v, want %q", text, isError, want)
	}
	if got := requests(fake); !reflect.DeepEqual(got, []string{"GET /help/api/conversations/1042", "POST /help/api/conversations/1042/threads"}) {
		t.Errorf("requests: %v", got)
	}
	if body := string(fake.Requests()[1].Body); body != `{"type":"message","state":"draft","text":"Hi","user":7,"status":"active"}` {
		t.Errorf("body: %s", body)
	}
}

func TestWriteFailures(t *testing.T) {
	const (
		again  = " anyway: check with get_conversation before trying again."
		noUser = "FreeScout API 400 POST conversations/1042/threads: user: `user` parameter is required"
	)
	respond := func(method, pattern string, status int, body string) func(*fakeapi.Server, *freescout.Client) {
		return func(f *fakeapi.Server, _ *freescout.Client) {
			f.Override(method+" "+pattern, fakeapi.Respond(status, body))
		}
	}
	post := func(status int, body string) func(*fakeapi.Server, *freescout.Client) {
		return respond("POST", "/api/conversations/{id}/threads", status, body)
	}
	get := func(status int, body string) func(*fakeapi.Server, *freescout.Client) {
		return respond("GET", "/api/conversations/{id}", status, body)
	}
	for _, tool := range []struct{ name, what string }{
		{"add_note", "the note may have been added"},
		{"create_draft", "the draft may have been saved"},
		{"send_reply", "the reply may have been sent"},
	} {
		for _, tt := range []struct {
			name     string
			id       int
			setup    func(*fakeapi.Server, *freescout.Client)
			want     string
			requests int // how many requests the fake gets
		}{
			{"unknown conversation", 9999, nil, "Conversation 9999 not found (404).", 1},
			{"read refused", 1042, get(403, `{"message":"Made-up refusal"}`), "FreeScout API 403 GET conversations/1042: Made-up refusal", 1},
			{"read fails", 1042, get(500, "<html><body>Server error</body></html>"), "FreeScout API 500 GET conversations/1042: no details", 1},
			{"read key", 1042, post(403, `{"message":"Provided API key allows only read-operations."}`),
				"FreeScout API 403 POST conversations/1042/threads: Provided API key allows only read-operations.", 2},
			{"no mailbox access", 1042, post(403, `{"message":"Forbidden: Provided API key is not permitted to access this mailbox"}`),
				"FreeScout API 403 POST conversations/1042/threads: Forbidden: Provided API key is not permitted to access this mailbox", 2},
			{"thread refused", 1042, post(400, `{"message":"Error occurred","_embedded":{"errors":[{"path":"user","message":"`+"`user` parameter is required"+`","source":"JSON"}]}}`), noUser, 2},
			{"server error", 1042, post(500, "<html><body>Server error</body></html>"),
				"FreeScout API 500 POST conversations/1042/threads: no details; " + tool.what + again, 2},
			{"created, not JSON", 1042, post(201, "<html><body>Created</body></html>"),
				"FreeScout API 201 POST conversations/1042/threads: the response is not the expected JSON; " + tool.what + again, 2},
			{"created, no ID", 1042, post(201, `{"type":"note"}`),
				"FreeScout API 201 POST conversations/1042/threads: the response is not the expected JSON; " + tool.what + again, 2},
			{"no answer", 1042, func(f *fakeapi.Server, c *freescout.Client) {
				f.Override("POST /api/conversations/{id}/threads", http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
					<-r.Context().Done()
				}))
				c.Timeout = 100 * time.Millisecond
			}, "Cannot reach FreeScout: no answer within 1 s; " + tool.what + again, 2},
		} {
			t.Run(tool.name+", "+tt.name, func(t *testing.T) {
				fake := fakeapi.New(t)
				client := newClient(fake)
				if tt.setup != nil {
					tt.setup(fake, client)
				}
				server, _, _ := newServer(t, client)
				text, isError := call(t, connect(t, server), tool.name, map[string]any{"conversation_id": tt.id, "text": "Hi"})
				if !isError || text != tt.want {
					t.Errorf("got %q, isError %v, want %q", text, isError, tt.want)
				}
				if got := requests(fake); len(got) != tt.requests {
					t.Errorf("requests: %v", got) // one attempt each: nothing is retried
				}
			})
		}
	}
}
