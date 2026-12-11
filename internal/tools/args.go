package tools

// The argument side of the tools: the rules a schema adds to the one inferred from an argument struct, and the
// handlers' reading of shared argument types. Defaults never go into a schema: the SDK would fill them in, and the
// handler could not tell them from a value the model gave.

import (
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
)

// maxPage is the highest page a paged tool takes.
const maxPage = 10000

// assigneePattern is the pattern of an assignee argument: me, nobody, or a user ID as digits.
const assigneePattern = "^(me|nobody|[1-9][0-9]{0,9})$"

// prop returns the schema of the argument name. A name the schema does not have is a programming error that the
// tools/list test catches.
func prop(s *jsonschema.Schema, name string) *jsonschema.Schema {
	p, ok := s.Properties[name]
	if !ok {
		panic("no argument " + name)
	}
	return p
}

// ids makes each named argument an ID: an integer of at least 1, so that no argument can change a request path.
func ids(s *jsonschema.Schema, names ...string) {
	for _, name := range names {
		prop(s, name).Minimum = jsonschema.Ptr(1.0)
	}
}

// between limits an integer argument to min..max; a value out of range is refused, never clamped.
func between(s *jsonschema.Schema, name string, min, max int) {
	p := prop(s, name)
	p.Minimum = jsonschema.Ptr(float64(min))
	p.Maximum = jsonschema.Ptr(float64(max))
}

// length limits a string argument, or each item of a list argument, to min..max characters, not bytes.
func length(s *jsonschema.Schema, name string, min, max int) {
	p := prop(s, name)
	if p.Items != nil {
		p = p.Items
	}
	p.MinLength = jsonschema.Ptr(min)
	p.MaxLength = jsonschema.Ptr(max)
}

// enum limits a string argument, or each item of a list argument, to values.
func enum(s *jsonschema.Schema, name string, values ...string) {
	p := prop(s, name)
	if p.Items != nil {
		p = p.Items
	}
	for _, v := range values {
		p.Enum = append(p.Enum, v)
	}
}

// items limits a list argument to min..max items.
func items(s *jsonschema.Schema, name string, min, max int) {
	p := prop(s, name)
	p.MinItems = jsonschema.Ptr(min)
	p.MaxItems = jsonschema.Ptr(max)
}

// assigneeArg makes an argument an assignee: me, nobody or a user ID.
func assigneeArg(s *jsonschema.Schema, name string) {
	prop(s, name).Pattern = assigneePattern
}

// valueOr returns *p, or def when the argument was not given.
func valueOr[T any](p *T, def T) T {
	if p == nil {
		return def
	}
	return *p
}

// setQuery sets key in q to an optional string argument, unchanged, when it was given.
func setQuery(q url.Values, key string, v *string) {
	if v != nil {
		q.Set(key, *v)
	}
}

// assigneeID returns the user ID an assignee argument names, which the schema limits to me, nobody or a user ID:
// the acting user's for me, "" for nobody, else the digits as sent.
func (h *handlers) assigneeID(a string) string {
	switch a {
	case "me":
		return strconv.Itoa(h.me.ID)
	case "nobody":
		return ""
	}
	return a
}

// sinceArg reads a time argument: RFC 3339 with an offset, or a date, meaning midnight in the machine's time zone
// (TZ changes it). It returns the time in UTC, as the API takes it: the API reads a date without a time in
// FreeScout's own zone, which may differ.
func sinceArg(name, value string) (string, error) {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t, err = time.ParseInLocation(time.DateOnly, value, time.Local)
	}
	if err != nil {
		return "", fmt.Errorf("%s is not a valid time: use RFC 3339 with an offset (2026-12-09T10:00:00+03:00) or a date (2026-12-09).", name)
	}
	return t.UTC().Format(time.RFC3339), nil
}
