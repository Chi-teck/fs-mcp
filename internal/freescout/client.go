// Package freescout is a client for the FreeScout API ("API & Webhooks" module).
package freescout

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/Chi-teck/fs-mcp/internal/config"
)

// maxBody is the most bytes read from an API response: 32 MB.
const maxBody = 32 << 20

// Client calls the FreeScout API. It is safe for concurrent use once its limits are set.
// It holds the API key and the Basic auth password: never print or log it.
type Client struct {
	// Timeout limits each request, LongTimeout each SendLong and Download. New sets 30 s and 120 s;
	// tests shorten them before the first call.
	Timeout     time.Duration
	LongTimeout time.Duration

	base          *url.URL
	apiKey        string
	basicUser     string
	basicPassword string
	userAgent     string
}

// New returns a client for cfg, whose URL must be one config.Load accepts (tests build a Config directly).
// version goes into the User-Agent.
func New(cfg config.Config, version string) *Client {
	base, err := url.Parse(cfg.URL)
	if err != nil {
		// The parser's error quotes the URL: say nothing of it.
		panic("freescout.New: invalid URL; build the Config with config.Load")
	}
	return &Client{
		Timeout:       30 * time.Second,
		LongTimeout:   120 * time.Second,
		base:          base,
		apiKey:        cfg.APIKey,
		basicUser:     cfg.BasicAuthUser,
		basicPassword: cfg.BasicAuthPassword,
		userAgent:     "fs-mcp/" + version,
	}
}

// Hostname returns the host name of FreeScout's URL, without a port.
func (c *Client) Hostname() string { return c.base.Hostname() }

// WebURL returns the URL of a page of FreeScout's web interface, such as conversation/1042: FreeScout's URL, a
// subfolder included, then path.
func (c *Client) WebURL(path string) string { return c.base.JoinPath(path).String() }

// Get sends GET /api/<path>?<query> and decodes the JSON answer into out.
// path holds only fixed segments and integer IDs, such as "conversations/1042"; arguments go into query.
func (c *Client) Get(ctx context.Context, path string, query url.Values, out any) error {
	return c.do(ctx, c.Timeout, http.MethodGet, path, query, nil, out)
}

// Send sends method /api/<path> with body encoded as JSON, and decodes the answer into out; out nil ignores it
// (for 204). body nil sends the request without a body.
func (c *Client) Send(ctx context.Context, method, path string, body, out any) error {
	return c.do(ctx, c.Timeout, method, path, nil, body, out)
}

// SendLong is Send with LongTimeout, for thread requests that carry attachments.
func (c *Client) SendLong(ctx context.Context, method, path string, body, out any) error {
	return c.do(ctx, c.LongTimeout, method, path, nil, body, out)
}

func (c *Client) do(ctx context.Context, limit time.Duration, method, path string, query url.Values, body, out any) error {
	what := method + " " + path

	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return encodeError(what)
		}
		reader = bytes.NewReader(data)
	}

	u := c.base.JoinPath("api", path)
	u.RawQuery = query.Encode()
	req, err := http.NewRequest(method, u.String(), reader)
	if err != nil {
		return buildError(what)
	}
	req.Header.Set("X-FreeScout-API-Key", c.apiKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	status, data, err := c.send(ctx, req, limit, maxBody, what)
	if err != nil {
		return err
	}
	if out != nil && json.Unmarshal(data, out) != nil {
		return notExpectedError(status, what)
	}
	return nil
}

// Download fetches an attachment's file from its fileUrl and returns its bytes: at most limit bytes, more fails.
// The request goes to the scheme and host of the client's URL with the fileUrl's path and query, never to the host
// the fileUrl names, and carries only User-Agent and Basic auth. Errors never name the fileUrl.
func (c *Client) Download(ctx context.Context, fileURL string, limit int64) ([]byte, error) {
	f, err := url.Parse(fileURL)
	if err != nil {
		return nil, fileURLError()
	}
	u := url.URL{Scheme: c.base.Scheme, Host: c.base.Host, Path: f.Path, RawPath: f.RawPath, RawQuery: f.RawQuery}
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fileURLError()
	}
	_, data, err := c.send(ctx, req, c.LongTimeout, limit, "GET attachment file")
	return data, err
}

// send sends req within limit and returns the status and the body of a successful answer, read up to maxBytes
// bytes. Every failure is an *Error; those that name the request name it as what. It adds User-Agent and Basic auth,
// so every request carries them, downloads included.
func (c *Client) send(ctx context.Context, req *http.Request, limit time.Duration, maxBytes int64, what string) (int, []byte, error) {
	// A shorter deadline of the caller is the limit the timeout sentence names; one already past leaves 0 s.
	if d, ok := ctx.Deadline(); ok {
		limit = max(min(limit, time.Until(d)), 0)
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	req = req.WithContext(ctx)
	req.Header.Set("User-Agent", c.userAgent)
	if c.basicUser != "" {
		req.SetBasicAuth(c.basicUser, c.basicPassword)
	}

	// The transport rather than an http.Client, which follows redirects (sending the API key to whatever host one
	// names) and quotes a Location it cannot parse, path and query included, in its error.
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return 0, nil, transportError(ctx, err, limit)
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 == 3 {
		if loc, err := resp.Location(); err == nil {
			return resp.StatusCode, nil, redirectError(resp.StatusCode, what, loc)
		}
	}

	// One byte more than allowed shows that the body is too long. Every status is limited, error pages included.
	// Go decompresses on its own, so the limit counts decompressed bytes.
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return 0, nil, transportError(ctx, err, limit)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return resp.StatusCode, nil, unauthorizedError(resp.Header, body)
	case resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusNoContent:
		return resp.StatusCode, nil, statusError(resp.StatusCode, what, body)
	case int64(len(body)) > maxBytes:
		return resp.StatusCode, nil, tooLargeError(resp.StatusCode, what, maxBytes)
	}
	return resp.StatusCode, body, nil
}
