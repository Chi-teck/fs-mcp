// Package fakeapi is a fake FreeScout API for tests: an httptest server on 127.0.0.1 that serves made-up data the
// way FreeScout does, records every request, and answers as a test tells it to.
package fakeapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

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
	// Mailboxes is GET /api/mailboxes, paged; a userId parameter is recorded, not applied.
	Mailboxes []map[string]any
	// Folders is GET /api/mailboxes/{id}/folders by mailbox ID, paged. A mailbox without an entry answers 404, as
	// FreeScout does for an unknown mailbox.
	Folders map[int][]map[string]any
	Files   map[string][]byte // attachment files by URL path, served whatever the query

	// When BasicAuthUser is set, the fake acts as a proxy that requires these credentials on every request.
	BasicAuthUser, BasicAuthPassword string
	// Delay holds back every answer by this long, or until the request is cancelled.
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
			{"id": 33, "firstName": "Billing", "lastName": "Team", "email": "billing@example.com", "role": "user", "jobTitle": nil},
		},
		Mailboxes: []map[string]any{
			{"id": 1, "name": "Support", "email": "support@example.com", "createdAt": "2026-01-05T09:00:00Z", "updatedAt": "2026-01-05T09:00:00Z"},
			{"id": 2, "name": "Billing", "email": "billing@example.com", "createdAt": "2026-01-05T09:00:00Z", "updatedAt": "2026-01-05T09:00:00Z"},
		},
		Folders: map[int][]map[string]any{
			1: {
				folder(1, "Unassigned", 1, nil, 4, 12),
				folder(457, "Mine", 20, 7, 0, 0),
				folder(459, "Mine", 20, 12, 2, 30),
				folder(458, "Starred", 25, 7, 0, 0),
				folder(2, "Drafts", 30, nil, 0, 1),
				folder(3, "Assigned", 40, nil, 9, 340),
				folder(4, "Closed", 60, nil, 0, 5120),
				folder(5, "Spam", 80, nil, 0, 17),
				folder(6, "Deleted", 70, nil, 0, 3),
				folder(460, "Billing Team", 185, 33, 1, 8),
			},
			2: {
				folder(7, "Unassigned", 1, nil, 1, 2),
				folder(461, "Mine", 20, 7, 0, 0),
				folder(462, "Starred", 25, 7, 0, 0),
				folder(8, "Drafts", 30, nil, 0, 0),
				folder(9, "Assigned", 40, nil, 0, 4),
				folder(10, "Closed", 60, nil, 0, 910),
				folder(11, "Spam", 80, nil, 0, 0),
				folder(12, "Deleted", 70, nil, 0, 0),
			},
		},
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
			writeJSON(w, http.StatusNotFound, map[string]any{"message": "Not Found", "_embedded": map[string]any{"errors": []any{}}})
			return
		}
		writePage(w, r, "folders", folders)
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
	u := *r.URL
	s.mu.Lock()
	s.requests = append(s.requests, Request{Method: r.Method, URL: &u, Header: r.Header.Clone(), Body: body})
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
