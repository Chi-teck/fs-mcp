// Package fakeapi is a fake FreeScout API for tests: a test HTTP server on 127.0.0.1 that serves made-up data the
// way FreeScout does, records every request, and answers as a test tells it to.
package fakeapi

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// NewThreadID is the ID of the thread that every POST /api/conversations/{id}/threads creates.
const NewThreadID = 4100071

// APIKey is the only API key the fake accepts.
const APIKey = "fake-api-key-1f9c"

// Request is a request the fake got.
type Request struct {
	Method string
	URL    *url.URL // path and query as received
	Header http.Header
	Body   []byte
}

// Server is a running fake API. Set its exported fields before the requests that read them.
type Server struct {
	// URL is the base URL, to use as the FreeScout URL: http://127.0.0.1:<port>.
	URL string

	// Made-up data, served as FreeScout serves it.
	Me    map[string]any   // GET /api/users/me
	Users []map[string]any // GET /api/users, paged
	// Mailboxes serve GET /api/mailboxes, paged; a userId parameter is recorded, not applied.
	Mailboxes []map[string]any
	// Folders serve GET /api/mailboxes/{id}/folders by mailbox ID, paged. A mailbox without an entry answers 404, as
	// FreeScout does for an unknown mailbox.
	Folders map[int][]map[string]any
	// Conversations serve GET /api/conversations, paged under "conversations", and GET /api/conversations/{id}, found
	// by its "id", which must be an int; another ID answers 404. Of the list's filters only number is applied; the
	// others, the sort and embed are recorded, not applied: a conversation always comes with its _embedded data.
	// POST /api/conversations/{id}/threads answers as FreeScout does: 201 and the new thread, NewThreadID, by user 7,
	// to the conversation's customer and with the request's cc. PUT /api/conversations/{id} and PUT
	// /api/conversations/{id}/tags answer 204 No Content. None of them changes a conversation: tests read the request.
	Conversations []map[string]any
	// Customers serve GET /api/customers, paged under "customers" (filters recorded, not applied), and
	// GET /api/customers/{id}, found by its "id", which must be an int. Another ID answers 404, as FreeScout does.
	Customers []map[string]any
	Files     map[string][]byte // attachment files by URL path, served whatever the query

	// When BasicAuthUser is set, the fake acts as a proxy that requires these credentials on every request.
	BasicAuthUser, BasicAuthPassword string
	// Delay holds back every answer by this long, or until the request is canceled.
	Delay time.Duration

	mu        sync.Mutex
	requests  []Request
	overrides *http.ServeMux
	routes    *http.ServeMux
}

// New starts a fake with the default data; it stops when the test ends.
func New(t testing.TB) *Server {
	s := &Server{
		Me: map[string]any{
			"id":              7,
			"firstName":       "Alex",
			"lastName":        "Rivera",
			"email":           "alex@example.com",
			"role":            "user",
			"alternateEmails": nil,
			"jobTitle":        "Support agent",
			"phone":           nil,
			"timezone":        "UTC",
			"photoUrl":        "",
			"language":        "en",
			"available":       true,
			"createdAt":       "2026-01-05T09:00:00Z",
			"updatedAt":       "2026-01-05T09:00:00Z",
		},
		Users: []map[string]any{
			{"id": 7, "firstName": "Alex", "lastName": "Rivera", "email": "alex@example.com", "role": "user", "jobTitle": "Support agent"},
			{"id": 12, "firstName": "Ann", "lastName": "Lee", "email": "ann@example.com", "role": "admin", "jobTitle": "Support lead"},
			{"id": 40, "firstName": "Billing", "lastName": "Team", "email": "billing@example.com", "role": "user", "jobTitle": nil},
		},
		Mailboxes: []map[string]any{
			{"id": 1, "name": "Support", "email": "support@example.com", "createdAt": "2026-01-05T09:00:00Z", "updatedAt": "2026-01-05T09:00:00Z"},
			{"id": 2, "name": "Billing", "email": "billing@example.com", "createdAt": "2026-01-05T09:00:00Z", "updatedAt": "2026-01-05T09:00:00Z"},
		},
		Folders: map[int][]map[string]any{
			1: {
				folder(1, "Unassigned", 1, nil, 4, 12),
				folder(101, "Mine", 20, 7, 0, 0),
				folder(103, "Mine", 20, 12, 2, 30),
				folder(102, "Starred", 25, 7, 0, 0),
				folder(2, "Drafts", 30, nil, 0, 1),
				folder(3, "Assigned", 40, nil, 9, 340),
				folder(4, "Closed", 60, nil, 0, 5120),
				folder(5, "Spam", 80, nil, 0, 17),
				folder(6, "Deleted", 70, nil, 0, 3),
				folder(104, "Billing Team", 185, 40, 1, 8),
			},
			2: {
				folder(7, "Unassigned", 1, nil, 1, 2),
				folder(105, "Mine", 20, 7, 0, 0),
				folder(106, "Starred", 25, 7, 0, 0),
				folder(8, "Drafts", 30, nil, 0, 0),
				folder(9, "Assigned", 40, nil, 0, 4),
				folder(10, "Closed", 60, nil, 0, 910),
				folder(11, "Spam", 80, nil, 0, 0),
				folder(12, "Deleted", 70, nil, 0, 0),
			},
		},
		Conversations: []map[string]any{
			{
				"id": 1042, "number": 1042, "threadsCount": 2, "type": "email", "folderId": 1, // threadsCount: the customer message and the reply, as FreeScout counts
				"status": "pending", "state": "published", "priority": map[string]any{"id": 2, "name": "Normal"},
				"subject":   "Refund for order 1234",
				"preview":   "Hello,\n\nCould you please refund my recent payment?  I was charged twice for order 1234 — once on 8 December and again on 9 December, 49,90 € each, so my bank shows two payments.\r\nThank you, Jane",
				"mailboxId": 1,
				"assignee":  nil,
				"createdBy": person("customer", 345, "Jane", "Doe", "jane@example.com"),
				"createdAt": "2026-12-08T07:00:00Z", "updatedAt": "2026-12-09T13:05:00Z",
				"closedBy": nil, "closedByUser": nil, "closedAt": nil, "userUpdatedAt": "2026-12-09T13:05:00Z",
				"customerWaitingSince": map[string]any{"time": "2026-12-09T10:00:00Z", "friendly": "3 hours ago", "latestReplyFrom": "customer"},
				"source":               map[string]any{"type": "email", "via": "customer"},
				"cc":                   []any{"fox@example.com"},
				"bcc":                  []any{},
				"customer":             person("customer", 345, "Jane", "Doe", "jane@example.com"),
				"_embedded": map[string]any{"threads": []any{
					withKeys(thread(4100062, "message", "2026-12-09T13:05:00Z", person("user", 12, "Ann", "Lee", "ann@example.com"),
						"<p>Hello Jane,</p><p>&nbsp;</p><p>We have refunded the second payment.</p><blockquote>On 8 December Jane wrote:<br>I was charged twice for order 1234.</blockquote>"),
						map[string]any{"to": []any{"jane@example.com"}}),
					thread(4100060, "note", "2026-12-08T08:21:00Z", person("user", 7, "Alex", "Rivera", "alex@example.com"),
						"Two charges confirmed in the payment system."),
					withKeys(thread(4100055, "lineitem", "2026-12-08T08:20:00Z", person("user", 7, "Alex", "Rivera", "alex@example.com"), ""),
						map[string]any{"body": nil, "action": map[string]any{
							"type": "changed-ticket-assignee", "text": "Alex Rivera assigned the conversation to Ann Lee", "associatedEntities": []any{},
						}}),
					withKeys(thread(4100052, "customer", "2026-12-08T07:00:00Z", person("customer", 345, "Jane", "Doe", "jane@example.com"),
						"Hello,<br />\r\nI was charged twice for order 1234. Could you please refund one payment?<br />\r\n"),
						map[string]any{"to": []any{"support@example.com"}, "_embedded": map[string]any{"attachments": []any{
							map[string]any{"id": 71, "fileName": "receipt.txt", "fileUrl": "https://help.example.com/storage/attachment/1/2/3/receipt.txt?id=71&token=fake-token-71a", "mimeType": "text/plain", "size": 38},
							map[string]any{"id": 72, "fileName": "scan.pdf", "fileUrl": "https://help.example.com/storage/attachment/4/5/6/scan.pdf?id=72&token=fake-token-72b", "mimeType": "application/pdf", "size": 3565158},
						}}}),
				}, "tags": []any{
					map[string]any{"id": 57, "name": "refund"}, map[string]any{"id": 39, "name": "vip"},
				}},
			},
			{
				"id": 1017, "number": 1017, "threadsCount": 3, "type": "email", "folderId": 4,
				"status": "closed", "state": "published", "priority": map[string]any{"id": 2, "name": "Normal"},
				"subject":   "Cannot log in",
				"preview":   "The login page says my password is wrong, but I reset it yesterday.",
				"mailboxId": 1,
				"assignee":  person("user", 12, "Ann", "Lee", "ann@example.com"),
				"createdBy": person("customer", 345, "Jane", "Doe", "jane@example.com"),
				"createdAt": "2026-11-29T06:15:00Z", "updatedAt": "2026-11-30T09:00:00Z",
				"closedBy": 12, "closedByUser": person("user", 12, "Ann", "Lee", "ann@example.com"),
				"closedAt": "2026-11-30T09:00:00Z", "userUpdatedAt": "2026-11-30T09:00:00Z",
				"customerWaitingSince": map[string]any{"time": "2026-11-29T06:15:00Z", "friendly": "11 days ago", "latestReplyFrom": "user"},
				"source":               map[string]any{"type": "email", "via": "customer"},
				"cc":                   []any{},
				"bcc":                  []any{},
				"customer":             person("customer", 345, "Jane", "Doe", "jane@example.com"),
				"_embedded":            map[string]any{"threads": []any{}, "tags": []any{}},
			},
		},
		Customers: []map[string]any{{
			"id": 345, "firstName": "Jane", "lastName": "Doe", "jobTitle": "Office manager", "company": "Example Inc",
			"photoType": "unknown", "photoUrl": "", "notes": "Prefers email.",
			"createdAt": "2025-03-01T06:00:00Z", "updatedAt": "2026-12-08T07:00:00Z",
			"_embedded": map[string]any{
				"emails": []any{
					map[string]any{"id": 1, "value": "jane@example.com", "type": "work"},
					map[string]any{"id": 2, "value": "jane.doe@example.org", "type": "home"},
				},
				"phones":          []any{map[string]any{"id": 0, "value": "+1 555 0100", "type": "mobile"}},
				"social_profiles": []any{map[string]any{"id": 0, "value": "@janedoe", "type": "twitter"}},
				"websites":        []any{map[string]any{"id": 0, "value": "https://example.org"}},
				"address":         map[string]any{"city": "Springfield", "state": nil, "zip": "12345", "country": "US", "address": "1 Main St"},
			},
		}},
		Files: map[string][]byte{
			"/storage/attachment/1/2/3/receipt.txt": []byte("Made-up receipt: 1 widget, 10.00 EUR.\n"),
		},
		overrides: http.NewServeMux(),
		routes:    http.NewServeMux(),
	}
	s.routes.HandleFunc("GET /api/users/me", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.Me)
	})
	s.routes.HandleFunc("GET /api/users", func(w http.ResponseWriter, r *http.Request) {
		writePage(w, r, "users", s.Users)
	})
	s.routes.HandleFunc("GET /api/mailboxes", func(w http.ResponseWriter, r *http.Request) {
		writePage(w, r, "mailboxes", s.Mailboxes)
	})
	s.routes.HandleFunc("GET /api/mailboxes/{id}/folders", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		folders, ok := s.Folders[id]
		if !ok {
			writeNotFound(w)
			return
		}
		writePage(w, r, "folders", folders)
	})
	s.routes.HandleFunc("GET /api/conversations", func(w http.ResponseWriter, r *http.Request) {
		conversations := s.Conversations
		if n, err := strconv.Atoi(r.URL.Query().Get("number")); err == nil {
			conversations = nil
			for _, c := range s.Conversations {
				if c["number"] == n {
					conversations = append(conversations, c)
				}
			}
		}
		writePage(w, r, "conversations", conversations)
	})
	s.routes.HandleFunc("GET /api/conversations/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		for _, c := range s.Conversations {
			if c["id"] == id {
				writeJSON(w, http.StatusOK, c)
				return
			}
		}
		writeNotFound(w)
	})
	s.routes.HandleFunc("POST /api/conversations/{id}/threads", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		var c map[string]any
		for _, x := range s.Conversations {
			if x["id"] == id {
				c = x
			}
		}
		if c == nil {
			writeNotFound(w)
			return
		}
		var in struct {
			Type  string   `json:"type"`
			State string   `json:"state"`
			Text  string   `json:"text"`
			CC    []string `json:"cc"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		t := thread(NewThreadID, in.Type, "2026-12-10T09:00:00Z", person("user", 7, "Alex", "Rivera", "alex@example.com"), in.Text)
		t["source"] = map[string]any{"type": "api", "via": "user"}
		if in.State != "" {
			t["state"] = in.State
		}
		if customer, ok := c["customer"].(map[string]any); ok {
			t["to"] = []any{customer["email"]}
		}
		if in.CC != nil {
			t["cc"] = in.CC
		}
		writeJSON(w, http.StatusCreated, t)
	})
	update := func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		for _, c := range s.Conversations {
			if c["id"] == id {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		writeNotFound(w)
	}
	s.routes.HandleFunc("PUT /api/conversations/{id}", update)
	s.routes.HandleFunc("PUT /api/conversations/{id}/tags", update)
	s.routes.HandleFunc("GET /api/customers", func(w http.ResponseWriter, r *http.Request) {
		writePage(w, r, "customers", s.Customers)
	})
	s.routes.HandleFunc("GET /api/customers/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		for _, c := range s.Customers {
			if c["id"] == id {
				writeJSON(w, http.StatusOK, c)
				return
			}
		}
		writeNotFound(w)
	})

	ts := httptest.NewServer(s)
	t.Cleanup(ts.Close)
	s.URL = ts.URL
	return s
}

// folder returns a folder as FreeScout lists it. userID is nil for a shared folder, else a user's ID.
func folder(id int, name string, typ int, userID any, active, total int) map[string]any {
	return map[string]any{"id": id, "name": name, "type": typ, "userId": userID, "totalCount": total, "activeCount": active, "meta": nil}
}

// person returns a user or a customer as FreeScout embeds one in a conversation; kind is "user" or "customer".
func person(kind string, id int, first, last, email string) map[string]any {
	p := map[string]any{"id": id, "type": kind, "firstName": first, "lastName": last, "photoUrl": "", "email": email}
	if kind == "user" {
		p["available"] = true
	}
	return p
}

// thread returns a thread as FreeScout formats one in a conversation, published, with no recipients and no
// attachments; by is its creator. New sets what differs with withKeys.
func thread(id int, typ, created string, by map[string]any, body string) map[string]any {
	return map[string]any{
		"id": id, "type": typ, "status": "active", "state": "published",
		"action": map[string]any{"type": nil, "text": "", "associatedEntities": []any{}},
		"body":   body, "source": map[string]any{"type": "email", "via": "customer"}, "customer": nil, "createdBy": by,
		"assignedTo": nil, "to": []any{}, "cc": []any{}, "bcc": []any{}, "createdAt": created, "openedAt": nil,
		"_embedded": map[string]any{"attachments": []any{}},
	}
}

// withKeys sets keys in m and returns it.
func withKeys(m, keys map[string]any) map[string]any {
	maps.Copy(m, keys)
	return m
}

// Requests returns the requests received so far, oldest first.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// Override answers requests matching pattern (an http.ServeMux pattern such as "GET /api/users/me") with h instead
// of the fake data and the API key check. Basic auth and Delay still apply. A pattern can be overridden once per
// fake (http.ServeMux panics on a duplicate), so a table test of overrides starts a fake per case.
func (s *Server) Override(pattern string, h http.Handler) {
	s.overrides.Handle(pattern, h)
}

// Respond returns a handler that answers with status and body; a JSON body gets Content-Type application/json, any
// other body text/html.
func Respond(status int, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if json.Valid([]byte(body)) {
			w.Header().Set("Content-Type", "application/json")
		} else {
			w.Header().Set("Content-Type", "text/html")
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	})
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	s.mu.Lock()
	s.requests = append(s.requests, Request{Method: r.Method, URL: new(*r.URL), Header: r.Header.Clone(), Body: body})
	s.mu.Unlock()

	if s.Delay > 0 {
		timer := time.NewTimer(s.Delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-r.Context().Done():
			return
		}
	}

	if s.BasicAuthUser != "" {
		if user, password, ok := r.BasicAuth(); !ok || user != s.BasicAuthUser || password != s.BasicAuthPassword {
			w.Header().Set("WWW-Authenticate", `Basic realm="fake proxy"`)
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, "<html><body>401 Authorization Required</body></html>")
			return
		}
	}

	if _, pattern := s.overrides.Handler(r); pattern != "" {
		s.overrides.ServeHTTP(w, r)
		return
	}

	isAPI := strings.HasPrefix(r.URL.Path, "/api/")
	if isAPI && r.Header.Get("X-FreeScout-API-Key") != APIKey {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Not Authorized"})
		return
	}

	if _, pattern := s.routes.Handler(r); pattern != "" {
		s.routes.ServeHTTP(w, r)
		return
	}
	if file, ok := s.Files[r.URL.Path]; ok && r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(file)
		return
	}
	if isAPI {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"message": ""})
		return
	}
	http.NotFound(w, r)
}

// writeJSON answers with status and v encoded as JSON.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// writeNotFound answers 404 as FreeScout does for an unknown mailbox or customer.
func writeNotFound(w http.ResponseWriter) {
	writeJSON(w, http.StatusNotFound, map[string]any{"message": "Not Found", "_embedded": map[string]any{"errors": []any{}}})
}

// writePage answers with one page of items, as FreeScout pages a list: pageSize is 50 and page is 1 when missing or
// below 1, totalPages is at least 1, and a page past the end is empty (never null).
func writePage[T any](w http.ResponseWriter, r *http.Request, key string, items []T) {
	size := intParam(r, "pageSize", 50)
	number := intParam(r, "page", 1)
	totalPages := max((len(items)+size-1)/size, 1)
	from := min((number-1)*size, len(items))
	to := min(from+size, len(items))
	pageItems := append([]T{}, items[from:to]...)
	writeJSON(w, http.StatusOK, map[string]any{
		"_embedded": map[string]any{key: pageItems},
		"page": map[string]int{
			"size":          size,
			"totalElements": len(items),
			"totalPages":    totalPages,
			"number":        number,
		},
	})
}

// intParam returns the integer query parameter name, or fallback when it is missing, not a number or below 1.
func intParam(r *http.Request, name string, fallback int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil || n < 1 {
		return fallback
	}
	return n
}
