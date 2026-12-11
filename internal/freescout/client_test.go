package freescout

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Chi-teck/fs-mcp/internal/config"
	"github.com/Chi-teck/fs-mcp/internal/fakeapi"
)

const (
	version       = "test-version"
	basicUser     = "proxy-user"
	basicPassword = "proxy-password-8d2e"
	fileURLToken  = "?id=71&token=secret-token-4a7b"
)

func newClient(fake *fakeapi.Server) *Client {
	return New(config.Config{URL: fake.URL, APIKey: fakeapi.APIKey}, version)
}

func newBasicClient(fake *fakeapi.Server) *Client {
	return New(config.Config{URL: fake.URL, APIKey: fakeapi.APIKey, BasicAuthUser: basicUser, BasicAuthPassword: basicPassword}, version)
}

// failure checks that err is an *Error whose text holds nothing a request carried, and returns it.
func failure(t *testing.T, err error) *Error {
	t.Helper()
	e, ok := errors.AsType[*Error](err)
	if !ok {
		t.Fatalf("got %v, want an *Error", err)
	}
	token := base64.StdEncoding.EncodeToString([]byte(basicUser + ":" + basicPassword))
	for _, secret := range []string{fakeapi.APIKey, basicPassword, token, "fs-mcp/" + version, "application/json", "?", "secret"} {
		if strings.Contains(e.Error(), secret) {
			t.Errorf("error %q holds %q", e, secret)
		}
	}
	return e
}

// wantFailure checks err's text and status.
func wantFailure(t *testing.T, err error, status int, text string) {
	t.Helper()
	e := failure(t, err)
	if e.Error() != text || e.Status != status {
		t.Errorf("got %d %q, want %d %q", e.Status, e.Error(), status, text)
	}
}

func lastRequest(t *testing.T, fake *fakeapi.Server) fakeapi.Request {
	t.Helper()
	requests := fake.Requests()
	if len(requests) == 0 {
		t.Fatal("the fake got no request")
	}
	return requests[len(requests)-1]
}

func TestNewDefaults(t *testing.T) {
	c := New(config.Config{URL: "https://help.example.com", APIKey: "key"}, version)
	if c.Timeout != 30*time.Second || c.LongTimeout != 120*time.Second {
		t.Errorf("got %v and %v, want 30s and 120s", c.Timeout, c.LongTimeout)
	}
}

func TestHeaders(t *testing.T) {
	type call func(c *Client) error
	created := func(fake *fakeapi.Server) {
		fake.Override("POST /api/conversations/1/threads", fakeapi.Respond(201, `{"id":1}`))
	}
	noContent := func(fake *fakeapi.Server) { fake.Override("PUT /api/conversations/1", fakeapi.Respond(204, "")) }
	ctx := t.Context()
	tests := []struct {
		name     string
		setup    func(*fakeapi.Server)
		call     call
		wantBody string
	}{
		{"Get", nil, func(c *Client) error { var v any; return c.Get(ctx, "users", nil, &v) }, ""},
		{"GetAll", nil, func(c *Client) error { _, err := GetAll[User](ctx, c, "users", nil, "users"); return err }, ""},
		{"Me", nil, func(c *Client) error { _, err := c.Me(ctx); return err }, ""},
		{"Send", created, func(c *Client) error {
			var v any
			return c.Send(ctx, http.MethodPost, "conversations/1/threads", map[string]string{"text": "Hi"}, &v)
		}, `{"text":"Hi"}`},
		{"SendLong", noContent, func(c *Client) error {
			return c.SendLong(ctx, http.MethodPut, "conversations/1", map[string]int{"status": 1}, nil)
		}, `{"status":1}`},
		{"Send without a body", noContent, func(c *Client) error {
			return c.Send(ctx, http.MethodPut, "conversations/1", nil, nil)
		}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := fakeapi.New(t)
			if tt.setup != nil {
				tt.setup(fake)
			}
			if err := tt.call(newClient(fake)); err != nil {
				t.Fatal(err)
			}
			r := lastRequest(t, fake)
			want := map[string]string{
				"X-Freescout-Api-Key": fakeapi.APIKey,
				"Accept":              "application/json",
				"User-Agent":          "fs-mcp/test-version",
			}
			for name, value := range want {
				if got := r.Header.Get(name); got != value {
					t.Errorf("%s = %q, want %q", name, got, value)
				}
			}
			wantType := ""
			if tt.wantBody != "" {
				wantType = "application/json"
			}
			if got := r.Header.Get("Content-Type"); got != wantType {
				t.Errorf("Content-Type = %q, want %q", got, wantType)
			}
			if string(r.Body) != tt.wantBody {
				t.Errorf("body = %q, want %q", r.Body, tt.wantBody)
			}
			if r.Header.Get("Authorization") != "" {
				t.Error("an Authorization header without Basic auth")
			}
		})
	}
}

func TestDownloadHeaders(t *testing.T) {
	fake := fakeapi.New(t)
	data, err := newClient(fake).Download(t.Context(), "/storage/attachment/1/2/3/receipt.txt"+fileURLToken, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, fake.Files["/storage/attachment/1/2/3/receipt.txt"]) {
		t.Errorf("got %q", data)
	}
	h := lastRequest(t, fake).Header
	if h.Get("User-Agent") != "fs-mcp/test-version" {
		t.Errorf("User-Agent = %q", h.Get("User-Agent"))
	}
	for _, name := range []string{"X-Freescout-Api-Key", "Accept", "Content-Type", "Authorization"} {
		if v := h.Get(name); v != "" {
			t.Errorf("%s = %q, want none", name, v)
		}
	}
}

func TestBasicAuth(t *testing.T) {
	fake := fakeapi.New(t)
	fake.BasicAuthUser, fake.BasicAuthPassword = basicUser, basicPassword
	fake.Override("PUT /api/conversations/1", fakeapi.Respond(204, ""))
	ctx := t.Context()
	token := "Basic " + base64.StdEncoding.EncodeToString([]byte(basicUser+":"+basicPassword))

	c := newBasicClient(fake)
	if _, err := c.Me(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.Send(ctx, http.MethodPut, "conversations/1", nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.SendLong(ctx, http.MethodPut, "conversations/1", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Download(ctx, "/storage/attachment/1/2/3/receipt.txt"+fileURLToken, 1<<20); err != nil {
		t.Fatal(err)
	}
	requests := fake.Requests()
	if len(requests) != 4 {
		t.Fatalf("got %d requests, want 4", len(requests))
	}
	for _, r := range requests {
		if got := r.Header.Get("Authorization"); got != token {
			t.Errorf("%s %s: Authorization = %q, want %q", r.Method, r.URL.Path, got, token)
		}
	}

	const proxySentence = "The proxy in front of FreeScout refused the request (401); check FS_MCP_BASIC_AUTH_USER and FS_MCP_BASIC_AUTH_PASSWORD."
	_, err := newClient(fake).Me(ctx)
	wantFailure(t, err, 401, proxySentence)
	_, err = newClient(fake).Download(ctx, "/storage/attachment/1/2/3/receipt.txt"+fileURLToken, 1<<20)
	wantFailure(t, err, 401, proxySentence)
}

func TestURL(t *testing.T) {
	fake := fakeapi.New(t)
	c := newClient(fake)
	query := url.Values{"a": {"x+y&z=1 2"}, "b": {"héllo"}, "page": {"3"}}
	var v any
	if err := c.Get(t.Context(), "users", query, &v); err != nil {
		t.Fatal(err)
	}
	r := lastRequest(t, fake)
	if r.URL.Path != "/api/users" {
		t.Errorf("path = %q", r.URL.Path)
	}
	got := r.URL.Query()
	for name, values := range query {
		if got.Get(name) != values[0] {
			t.Errorf("%s = %q, want %q", name, got.Get(name), values[0])
		}
	}
	if len(got) != len(query) {
		t.Errorf("query = %v", got)
	}

	// A FreeScout installed in a subfolder keeps its path.
	sub := New(config.Config{URL: fake.URL + "/help", APIKey: fakeapi.APIKey}, version)
	failure(t, sub.Get(t.Context(), "users/me", nil, &v)) // the fake has no route there; only the path matters
	if p := lastRequest(t, fake).URL.Path; p != "/help/api/users/me" {
		t.Errorf("path = %q", p)
	}
}

func TestWebURL(t *testing.T) {
	for _, tt := range []struct{ base, want string }{
		{"https://help.example.com", "https://help.example.com/conversation/1042"},
		{"https://help.example.com/help", "https://help.example.com/help/conversation/1042"},
	} {
		c := New(config.Config{URL: tt.base, APIKey: "key"}, version)
		if got := c.WebURL("conversation/1042"); got != tt.want {
			t.Errorf("%s: got %s, want %s", tt.base, got, tt.want)
		}
	}
}

func TestDownloadOrigin(t *testing.T) {
	fake, trap := fakeapi.New(t), fakeapi.New(t)
	ctx := t.Context()
	c := newClient(fake)
	fileURL := trap.URL + "/storage/attachment/1/2/3/receipt.txt" + fileURLToken
	if _, err := c.Download(ctx, fileURL, 1<<20); err != nil {
		t.Fatal(err)
	}
	r := lastRequest(t, fake)
	if r.URL.Path != "/storage/attachment/1/2/3/receipt.txt" || r.URL.RawQuery != "id=71&token=secret-token-4a7b" {
		t.Errorf("got %s?%s", r.URL.Path, r.URL.RawQuery)
	}

	// A file name with escapes keeps them.
	fake.Files["/storage/attachment/1/2/3/a b%c.txt"] = []byte("x")
	if _, err := c.Download(ctx, trap.URL+"/storage/attachment/1/2/3/a%20b%25c.txt"+fileURLToken, 1<<20); err != nil {
		t.Fatal(err)
	}
	if p := lastRequest(t, fake).URL.EscapedPath(); p != "/storage/attachment/1/2/3/a%20b%25c.txt" {
		t.Errorf("path = %q", p)
	}

	// The path of a subfolder install is the fileUrl's, not added to.
	sub := New(config.Config{URL: fake.URL + "/help", APIKey: fakeapi.APIKey}, version)
	_, err := sub.Download(ctx, trap.URL+"/help/storage/attachment/1/2/3/receipt.txt"+fileURLToken, 1<<20)
	failure(t, err) // the fake has no file there; only the path matters
	if p := lastRequest(t, fake).URL.Path; p != "/help/storage/attachment/1/2/3/receipt.txt" {
		t.Errorf("path = %q", p)
	}

	// A fileUrl Go cannot parse fails before any request.
	n := len(fake.Requests())
	_, err = c.Download(ctx, "http://x/%zz?token=secret-token-4a7b", 1<<20)
	wantFailure(t, err, 0, "The attachment's file URL is not valid.")
	if len(fake.Requests()) != n {
		t.Error("a request went out")
	}
	if len(trap.Requests()) != 0 {
		t.Errorf("the host the fileUrl names got %d requests", len(trap.Requests()))
	}
}

func TestRedirect(t *testing.T) {
	trap := fakeapi.New(t)
	ctx := t.Context()
	want := func(what string) string {
		return "FreeScout redirected " + what + " to " + trap.URL + "; check FS_MCP_URL."
	}
	for _, code := range []int{301, 302} {
		fake := fakeapi.New(t)
		fake.Override("GET /api/users/me", http.RedirectHandler(trap.URL+"/api/users/me?x=1", code))
		_, err := newClient(fake).Me(ctx)
		wantFailure(t, err, code, want("GET users/me"))
	}

	fake := fakeapi.New(t)
	fake.Override("POST /api/conversations/1/threads", http.RedirectHandler(trap.URL+"/api/x?x=1", 307))
	err := newClient(fake).Send(ctx, http.MethodPost, "conversations/1/threads", map[string]string{"text": "Hi"}, nil)
	wantFailure(t, err, 307, want("POST conversations/1/threads"))

	fake = fakeapi.New(t)
	fake.Override("GET /storage/", http.RedirectHandler(trap.URL+"/login?next=secret", 302))
	_, err = newClient(fake).Download(ctx, "/storage/attachment/1/2/3/receipt.txt"+fileURLToken, 1<<20)
	wantFailure(t, err, 302, want("GET attachment file"))

	// A Location that does not parse, such as one that echoes a decoded file name, is never quoted: it holds the
	// fileUrl's token. It fails as a status without details.
	fake = fakeapi.New(t)
	fake.Override("GET /storage/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", trap.URL+"/storage/attachment/1/2/3/50% off.txt"+fileURLToken)
		w.WriteHeader(302)
	}))
	_, err = newClient(fake).Download(ctx, "/storage/attachment/1/2/3/50%25%20off.txt"+fileURLToken, 1<<20)
	wantFailure(t, err, 302, "FreeScout API 302 GET attachment file: no details")

	// A relative Location names the host it was resolved against; a 3xx without one fails as a status.
	fake = fakeapi.New(t)
	fake.Override("GET /api/users/me", http.RedirectHandler("/login?next=secret", 302))
	fake.Override("GET /api/users", fakeapi.Respond(300, ""))
	_, err = newClient(fake).Me(ctx)
	wantFailure(t, err, 302, "FreeScout redirected GET users/me to "+fake.URL+"; check FS_MCP_URL.")
	_, err = GetAll[User](ctx, newClient(fake), "users", nil, "users")
	wantFailure(t, err, 300, "FreeScout API 300 GET users: no details")
	if n := len(fake.Requests()); n != 2 {
		t.Errorf("got %d requests, want 2", n)
	}

	if n := len(trap.Requests()); n != 0 {
		t.Errorf("a redirect's target got %d requests", n)
	}
}

func TestBodyLimit(t *testing.T) {
	ctx := t.Context()
	const user = `{"id":7,"firstName":"A","lastName":"B"}`
	pad := func(n int) string { return user + strings.Repeat(" ", n-len(user)) }

	fake := fakeapi.New(t)
	fake.Override("GET /api/users/me", fakeapi.Respond(200, pad(maxBody)))
	if _, err := newClient(fake).Me(ctx); err != nil {
		t.Errorf("a body of exactly %d bytes: %v", maxBody, err)
	}
	fake = fakeapi.New(t)
	fake.Override("GET /api/users/me", fakeapi.Respond(200, pad(maxBody+1)))
	_, err := newClient(fake).Me(ctx)
	wantFailure(t, err, 200, "FreeScout API 200 GET users/me: the response is larger than 32 MB")

	// An error page is limited too, and reports its status.
	fake = fakeapi.New(t)
	fake.Override("GET /api/users/me", fakeapi.Respond(500, strings.Repeat("x", maxBody+1)))
	_, err = newClient(fake).Me(ctx)
	wantFailure(t, err, 500, "FreeScout API 500 GET users/me: no details")

	fake = fakeapi.New(t)
	fake.Files["/storage/a"] = bytes.Repeat([]byte("a"), 1<<20)
	fake.Files["/storage/b"] = bytes.Repeat([]byte("a"), 1<<20+1)
	c := newClient(fake)
	data, err := c.Download(ctx, "/storage/a"+fileURLToken, 1<<20)
	if err != nil || !bytes.Equal(data, fake.Files["/storage/a"]) {
		t.Errorf("a file of exactly the limit: %d bytes, %v", len(data), err)
	}
	_, err = c.Download(ctx, "/storage/b"+fileURLToken, 1<<20)
	wantFailure(t, err, 200, "FreeScout API 200 GET attachment file: the response is larger than 1 MB")
}

func TestTimeout(t *testing.T) {
	fake := fakeapi.New(t)
	fake.Delay = 300 * time.Millisecond
	fake.Override("POST /api/conversations/1/threads", fakeapi.Respond(201, `{"id":1}`))
	c := newClient(fake)
	c.Timeout, c.LongTimeout = 50*time.Millisecond, 5*time.Second
	ctx := t.Context()

	start := time.Now()
	_, err := c.Me(ctx)
	wantFailure(t, err, 0, "Cannot reach FreeScout: no answer within 1 s")
	if d := time.Since(start); d > 280*time.Millisecond {
		t.Errorf("the call took %v", d)
	}
	err = c.Send(ctx, http.MethodPost, "conversations/1/threads", map[string]string{"text": "Hi"}, nil)
	wantFailure(t, err, 0, "Cannot reach FreeScout: no answer within 1 s")
	// The long limit outlasts the short one.
	var thread struct{ ID int }
	if err := c.SendLong(ctx, http.MethodPost, "conversations/1/threads", map[string]string{"text": "Hi"}, &thread); err != nil || thread.ID != 1 {
		t.Errorf("SendLong: %v", err)
	}
	if _, err := c.Download(ctx, "/storage/attachment/1/2/3/receipt.txt"+fileURLToken, 1<<20); err != nil {
		t.Errorf("Download: %v", err)
	}

	// A body that stalls halfway times out too.
	stalled := fakeapi.New(t)
	stalled.Override("GET /api/users/me", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.Write([]byte(`{"id":7,`))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	c = newClient(stalled)
	c.Timeout = 50 * time.Millisecond
	_, err = c.Me(ctx)
	wantFailure(t, err, 0, "Cannot reach FreeScout: no answer within 1 s")
}

func TestCallerDeadline(t *testing.T) {
	fake := fakeapi.New(t)
	fake.Delay = time.Second
	c := newClient(fake)
	c.Timeout = 5 * time.Second // the caller's 100 ms comes first
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err := c.Me(ctx)
	wantFailure(t, err, 0, "Cannot reach FreeScout: no answer within 1 s")

	// A deadline already past ends the call before any request.
	fake = fakeapi.New(t)
	past, cancelPast := context.WithDeadline(t.Context(), time.Now().Add(-time.Hour))
	defer cancelPast()
	_, err = newClient(fake).Me(past)
	wantFailure(t, err, 0, "Cannot reach FreeScout: no answer within 0 s")
	if n := len(fake.Requests()); n != 0 {
		t.Errorf("got %d requests, want none", n)
	}
}

func TestCancel(t *testing.T) {
	fake := fakeapi.New(t)
	fake.Delay = 10 * time.Second
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)
	start := time.Now()
	_, err := newClient(fake).Me(ctx)
	wantFailure(t, err, 0, "The request to FreeScout was canceled.")
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("the call took %v", d)
	}
}

func TestConcurrent(t *testing.T) {
	fake := fakeapi.New(t)
	for i := range 250 {
		fake.Users = append(fake.Users, map[string]any{"id": 100 + i, "firstName": "U", "lastName": fmt.Sprint(i)})
	}
	c := newClient(fake)
	const callers = 20
	var wg sync.WaitGroup
	errs := make(chan error, callers)
	for range callers {
		wg.Go(func() {
			ctx := t.Context()
			me, err := c.Me(ctx)
			if err == nil && me.ID != 7 {
				err = fmt.Errorf("c.Me returned user %d", me.ID)
			}
			if err == nil {
				var users []User
				if users, err = GetAll[User](ctx, c, "users", nil, "users"); err == nil && len(users) != 253 {
					err = fmt.Errorf("GetAll returned %d users", len(users))
				}
			}
			if err == nil {
				var data []byte
				if data, err = c.Download(ctx, "/storage/attachment/1/2/3/receipt.txt"+fileURLToken, 1<<20); err == nil && !bytes.Equal(data, fake.Files["/storage/attachment/1/2/3/receipt.txt"]) {
					err = errors.New("c.Download returned other bytes")
				}
			}
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	// Me, three pages of the list and Download, for each caller.
	if n := len(fake.Requests()); n != callers*5 {
		t.Errorf("got %d requests, want %d", n, callers*5)
	}
}
