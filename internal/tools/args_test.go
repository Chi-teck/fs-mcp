package tools

import (
	"testing"

	"github.com/Chi-teck/fs-mcp/internal/freescout"
)

// The tests run in a zone three hours east of UTC (see TestMain).
func TestSinceArg(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"2026-12-09T10:00:00+03:00", "2026-12-09T07:00:00Z"},
		{"2026-12-09T10:00:00Z", "2026-12-09T10:00:00Z"},
		{"2026-12-09T10:00:00.5-02:00", "2026-12-09T12:00:00Z"},
		{"2026-12-09", "2026-12-08T21:00:00Z"},
	} {
		got, err := sinceArg("created_since", tt.in)
		if err != nil || got != tt.want {
			t.Errorf("sinceArg(%q) = %q, %v, want %q", tt.in, got, err, tt.want)
		}
	}

	const want = "created_since is not a valid time: use RFC 3339 with an offset (2026-12-09T10:00:00+03:00) or a date (2026-12-09)."
	for _, in := range []string{"2026-02-30", "2026-12-09T10:00:00", "2026-12-09 10:00:00+03:00", "2026-12-09t10:00:00z", "09.12.2026", "yesterday", "", " 2026-12-09"} {
		got, err := sinceArg("created_since", in)
		if err == nil || err.Error() != want || got != "" {
			t.Errorf("sinceArg(%q) = %q, %v, want the refusal", in, got, err)
		}
	}
}

func TestAssigneeID(t *testing.T) {
	h := &handlers{me: freescout.User{ID: 7}}
	for _, tt := range []struct{ in, want string }{{"me", "7"}, {"nobody", ""}, {"12", "12"}} {
		if got := h.assigneeID(tt.in); got != tt.want {
			t.Errorf("assigneeID(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
