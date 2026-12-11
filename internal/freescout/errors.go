package freescout

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Error is a failed call. Its text is one sentence for a tool result or the startup line; it never holds the API
// key, the Basic auth password, a request header or a query string.
type Error struct {
	// Status is the HTTP status of FreeScout's answer, or 0 when none came: a network failure, a timeout, a
	// cancelled call, or a request that could not be built.
	Status int
	msg    string
}

// Error returns the sentence. Error has no Unwrap on purpose: the errors it replaces, such as *url.Error, hold the
// request's full URL.
func (e *Error) Error() string { return e.msg }

// All the sentences the client writes are built here, so that one file shows what can reach a user. what names the
// request: its method and its API path, never the host or the query.

func statusError(status int, what string, body []byte) *Error {
	return &Error{status, fmt.Sprintf("FreeScout API %d %s: %s", status, what, details(body))}
}

// details is the useful part of a failure's body: the "errors" entries as "<path>: <message>", else "message", else
// "no details" (a body that is not FreeScout's JSON, such as a proxy's error page, or FreeScout's empty message).
func details(body []byte) string {
	var e struct {
		Message  string `json:"message"`
		Embedded struct {
			Errors []struct {
				Path    string `json:"path"`
				Message string `json:"message"`
			} `json:"errors"`
		} `json:"_embedded"`
	}
	if json.Unmarshal(body, &e) != nil {
		return "no details"
	}
	var parts []string
	for _, entry := range e.Embedded.Errors {
		if entry.Path == "" {
			parts = append(parts, entry.Message)
		} else {
			parts = append(parts, entry.Path+": "+entry.Message)
		}
	}
	text := strings.Join(parts, "; ")
	if text == "" {
		text = e.Message
	}
	text = strings.Join(strings.Fields(text), " ") // one line
	if text == "" {
		return "no details"
	}
	return text
}

// unauthorizedError tells a 401 from FreeScout, which answers JSON, from one of a proxy, which answers anything
// else or asks for Basic auth.
func unauthorizedError(header http.Header, body []byte) *Error {
	var e struct {
		Message string `json:"message"`
	}
	proxy := json.Unmarshal(body, &e) != nil
	for _, challenge := range header.Values("WWW-Authenticate") {
		if len(challenge) >= 5 && strings.EqualFold(challenge[:5], "Basic") {
			proxy = true
		}
	}
	if proxy {
		return &Error{http.StatusUnauthorized, "The proxy in front of FreeScout refused the request (401); check FS_MCP_BASIC_AUTH_USER and FS_MCP_BASIC_AUTH_PASSWORD."}
	}
	return &Error{http.StatusUnauthorized, "FreeScout rejected the API key: it is wrong or revoked, or its owner is disabled or deleted (401)."}
}

// redirectError names only the scheme and host of the redirect's target: its path and query may hold secrets.
func redirectError(status int, what string, target *url.URL) *Error {
	return &Error{status, fmt.Sprintf("FreeScout redirected %s to %s://%s; check FS_MCP_URL.", what, target.Scheme, target.Host)}
}

func tooLargeError(status int, what string, maxBytes int64) *Error {
	return &Error{status, fmt.Sprintf("FreeScout API %d %s: the response is larger than %g MB", status, what, float64(maxBytes)/(1<<20))}
}

// notExpectedError is for a success whose body is not the JSON the call needs, such as a proxy's login page.
func notExpectedError(status int, what string) *Error {
	return &Error{status, fmt.Sprintf("FreeScout API %d %s: the response is not the expected JSON", status, what)}
}

// timeoutError names limit in whole seconds, rounded up.
func timeoutError(limit time.Duration) *Error {
	return &Error{0, fmt.Sprintf("Cannot reach FreeScout: no answer within %d s", (limit+time.Second-1)/time.Second)}
}

// transportError words a failure without an answer: ctx tells a timeout (of limit) or a cancellation from a
// network failure. The transport's errors, unlike the *url.Error of an http.Client, never hold the request's URL.
func transportError(ctx context.Context, err error, limit time.Duration) *Error {
	switch ctx.Err() {
	case context.DeadlineExceeded:
		return timeoutError(limit)
	case context.Canceled:
		return &Error{0, "The request to FreeScout was cancelled."}
	}
	return &Error{0, "Cannot reach FreeScout: " + err.Error()}
}

// The failures before any request. Their causes are dropped: the errors of url.Parse and http.NewRequest quote the
// URL, query and token included.

func encodeError(what string) *Error { return &Error{0, "Cannot encode the request for " + what + "."} }

func buildError(what string) *Error { return &Error{0, "Cannot build the request for " + what + "."} }

func fileURLError() *Error { return &Error{0, "The attachment's file URL is not valid."} }
