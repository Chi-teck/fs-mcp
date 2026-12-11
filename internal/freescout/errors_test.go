package freescout

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Chi-teck/fs-mcp/internal/config"
	"github.com/Chi-teck/fs-mcp/internal/fakeapi"
)

func TestStatusErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"errors", 400, `{"message":"Error occurred","_embedded":{"errors":[{"path":"text","message":"Made-up text problem","source":"body"},{"path":"user","message":"Made-up user problem"}]}}`,
			"FreeScout API 400 GET users/me: text: Made-up text problem; user: Made-up user problem"},
		{"empty path", 400, `{"message":"Error occurred","_embedded":{"errors":[{"path":"","message":"Made-up problem"}]}}`,
			"FreeScout API 400 GET users/me: Made-up problem"},
		{"message only", 403, `{"message":"Made-up failure"}`, "FreeScout API 403 GET users/me: Made-up failure"},
		{"message and no errors", 404, `{"message":"Not Found","_embedded":{"errors":[]}}`, "FreeScout API 404 GET users/me: Not Found"},
		{"empty message", 405, `{"message":""}`, "FreeScout API 405 GET users/me: no details"},
		{"html", 500, `<html><body>Oops</body></html>`, "FreeScout API 500 GET users/me: no details"},
		{"line breaks", 500, `{"message":"Made-up\nfailure\r\n  twice"}`, "FreeScout API 500 GET users/me: Made-up failure twice"},
		{"plain text", 502, `Bad Gateway`, "FreeScout API 502 GET users/me: no details"},
		{"JSON string", 405, `"Method Not Allowed"`, "FreeScout API 405 GET users/me: no details"},
		{"other success status", 202, `{}`, "FreeScout API 202 GET users/me: no details"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := fakeapi.New(t)
			fake.Override("GET /api/users/me", fakeapi.Respond(tt.status, tt.body))
			_, err := newClient(fake).Me(t.Context())
			wantFailure(t, err, tt.status, tt.want)
		})
	}
}

func TestUnauthorized(t *testing.T) {
	const (
		key   = "FreeScout rejected the API key: it is wrong or revoked, or its owner is disabled or deleted (401)."
		proxy = "The proxy in front of FreeScout refused the request (401); check FS_MCP_BASIC_AUTH_USER and FS_MCP_BASIC_AUTH_PASSWORD."
	)
	ctx := t.Context()

	// The fake's own key check.
	fake := fakeapi.New(t)
	wrong := New(config.Config{URL: fake.URL, APIKey: "wrong-key"}, version)
	_, err := wrong.Me(ctx)
	wantFailure(t, err, 401, key)

	tests := []struct {
		name      string
		challenge string
		body      string
		want      string
	}{
		{"FreeScout", "", `{"message":"Not Authorized"}`, key},
		{"HTML", "", `<html>401</html>`, proxy},
		{"empty", "", ``, proxy},
		{"JSON with a challenge", `Basic realm="x"`, `{"message":"Not Authorized"}`, proxy},
		{"lower case challenge", `basic realm="x"`, `{"message":"Not Authorized"}`, proxy},
		{"other challenge", `Bearer`, `{"message":"Not Authorized"}`, key},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := fakeapi.New(t)
			fake.Override("GET /api/users/me", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tt.challenge != "" {
					w.Header().Set("WWW-Authenticate", tt.challenge)
				}
				w.WriteHeader(401)
				w.Write([]byte(tt.body))
			}))
			_, err := newClient(fake).Me(ctx)
			wantFailure(t, err, 401, tt.want)
		})
	}
}

func TestNotJSON(t *testing.T) {
	ctx := t.Context()
	fake := fakeapi.New(t)
	fake.Override("GET /api/users/me", fakeapi.Respond(200, `<html>Login</html>`))
	fake.Override("POST /api/x", fakeapi.Respond(201, ``))
	fake.Override("PUT /api/x", fakeapi.Respond(204, ``))
	c := newClient(fake)

	_, err := c.Me(ctx)
	wantFailure(t, err, 200, "FreeScout API 200 GET users/me: the response is not the expected JSON")
	var v any
	err = c.Send(ctx, http.MethodPost, "x", map[string]int{}, &v)
	wantFailure(t, err, 201, "FreeScout API 201 POST x: the response is not the expected JSON")
	if err := c.Send(ctx, http.MethodPut, "x", nil, nil); err != nil {
		t.Errorf("204 with no output wanted: %v", err)
	}
}

func TestNetworkError(t *testing.T) {
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	c := New(config.Config{URL: closed.URL, APIKey: fakeapi.APIKey}, version)
	ctx := t.Context()
	secretQuery := url.Values{"customerEmail": {"secret-query@example.com"}}

	var v any
	for name, err := range map[string]error{
		"Get": c.Get(ctx, "conversations/1042", secretQuery, &v),
		"Download": func() error {
			_, err := c.Download(ctx, "/storage/attachment/1/2/3/receipt.txt"+fileURLToken, 1<<20)
			return err
		}(),
	} {
		e := failure(t, err)
		text := e.Error()
		if e.Status != 0 || !strings.HasPrefix(text, "Cannot reach FreeScout: ") || text == "Cannot reach FreeScout: " {
			t.Errorf("%s: got %d %q", name, e.Status, text)
		}
		for _, part := range []string{"/api", "conversations/1042", "storage", "customerEmail"} {
			if strings.Contains(text, part) {
				t.Errorf("%s: %q holds %q", name, text, part)
			}
		}
	}
}

func TestTimeoutSentence(t *testing.T) {
	tests := map[time.Duration]string{
		30 * time.Second:                      "Cannot reach FreeScout: no answer within 30 s",
		120 * time.Second:                     "Cannot reach FreeScout: no answer within 120 s",
		10*time.Second - 200*time.Microsecond: "Cannot reach FreeScout: no answer within 10 s",
		50 * time.Millisecond:                 "Cannot reach FreeScout: no answer within 1 s",
	}
	for limit, want := range tests {
		if got := timeoutError(limit).Error(); got != want {
			t.Errorf("%v: got %q, want %q", limit, got, want)
		}
	}
}
