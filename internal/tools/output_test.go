package tools

import (
	"strings"
	"testing"

	"github.com/Chi-teck/fs-mcp/internal/freescout"
)

func TestOneLine(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"Ann Lee", "Ann Lee"},
		{"Ann\nLee", "Ann Lee"},
		{"Ann\r\nLee", "Ann Lee"},
		{"Ann\n\n\rLee", "Ann Lee"},
		{"Ann\vLee", "Ann Lee"},
		{"Ann\fLee", "Ann Lee"},
		{"Ann\u0085Lee", "Ann Lee"},
		{"Ann\u2028Lee", "Ann Lee"},
		{"Ann\u2029Lee", "Ann Lee"},
		{"\nAnn\n", "Ann"},
		{"Ann \n Lee", "Ann   Lee"}, // only line breaks collapse
		{"", ""},
		{"\n\r", ""},
		{"Ann\tLee", "Ann\tLee"},
	} {
		if got := oneLine(tt.in); got != tt.want {
			t.Errorf("oneLine(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestField(t *testing.T) {
	for _, tt := range []struct{ value, want string }{
		{"Ann\nLee", "Name: Ann Lee\n"},
		{"Ann", "Name: Ann\n"},
		{"", ""},
		{"\n", ""},
	} {
		var b strings.Builder
		field(&b, "Name", tt.value)
		if b.String() != tt.want {
			t.Errorf("field(%q) wrote %q, want %q", tt.value, b.String(), tt.want)
		}
	}
}

func TestFullName(t *testing.T) {
	for _, tt := range []struct{ first, last, want string }{
		{"Ann", "Lee", "Ann Lee"},
		{"Billing Team", "", "Billing Team"},
		{"", "Lee", "Lee"},
		{"", "", ""},
	} {
		if got := fullName(tt.first, tt.last); got != tt.want {
			t.Errorf("fullName(%q, %q) = %q, want %q", tt.first, tt.last, got, tt.want)
		}
	}
}

func TestBlock(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"Prefers email.", "Notes:\n  Prefers email.\n"},
		{"a\r\nb", "Notes:\n  a\n  b\n"},
		{"a\n\nb", "Notes:\n  a\n\n  b\n"},
		{"\na\n", "Notes:\n  a\n"},
		{"a\rb", "Notes:\n  a\n  b\n"},
		{"a\vb", "Notes:\n  a\n  b\n"},
		{"a\fb", "Notes:\n  a\n  b\n"},
		{"a\u0085b", "Notes:\n  a\n  b\n"},
		{"a\u2028b", "Notes:\n  a\n  b\n"},
		{"a\u2029b", "Notes:\n  a\n  b\n"},
		{"---\nID: 9", "Notes:\n  ---\n  ID: 9\n"},
		{"  indented", "Notes:\n    indented\n"},
		{"", ""},
		{"\n\r\n", ""},
		{" \n ", ""},
	} {
		var b strings.Builder
		block(&b, "Notes", tt.in)
		if b.String() != tt.want {
			t.Errorf("block(%q) wrote %q, want %q", tt.in, b.String(), tt.want)
		}
	}
}

// The tests run in a zone three hours east of UTC (see TestMain).
func TestLocalTime(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"2026-12-08T07:00:00Z", "2026-12-08T10:00:00+03:00"},
		{"2026-12-09 13:05:00", "2026-12-09 13:05:00"},
		{"", ""},
	} {
		if got := localTime(tt.in); got != tt.want {
			t.Errorf("localTime(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestPerson(t *testing.T) {
	for _, tt := range []struct {
		p    freescout.Person
		want string
	}{
		{freescout.Person{ID: 345, FirstName: "Jane", LastName: "Doe", Email: "jane@example.com"}, "Jane Doe <jane@example.com> (ID: 345)"},
		{freescout.Person{ID: 346, Email: "kim@example.com"}, "<kim@example.com> (ID: 346)"},
		{freescout.Person{ID: 345, FirstName: "Jane", Email: "jane@example.com"}, "Jane <jane@example.com> (ID: 345)"},
		{freescout.Person{ID: 12, FirstName: "Ann", LastName: "Lee"}, "Ann Lee (ID: 12)"},
		{freescout.Person{ID: 9}, "(ID: 9)"},
	} {
		if got := person(tt.p); got != tt.want {
			t.Errorf("person(%+v) = %q, want %q", tt.p, got, tt.want)
		}
	}
	if got := assigneeText(nil); got != "nobody" {
		t.Errorf("assigneeText(nil) = %q", got)
	}
}

func TestPastEnd(t *testing.T) {
	if got := pastEnd(5, 3); got != "Page 5 is past the end: there are 3 pages." {
		t.Errorf("got %q", got)
	}
	if got := pastEnd(2, 1); got != "Page 2 is past the end: there is 1 page." {
		t.Errorf("got %q", got)
	}
}

func TestSizeText(t *testing.T) {
	for _, tt := range []struct {
		in   int64
		want string
	}{
		{0, "0 B"},
		{37, "37 B"},
		{1023, "1023 B"},
		{1024, "1.0 KB"},
		{10188, "9.9 KB"},
		{10189, "10 KB"},
		{12288, "12 KB"},
		{49152, "48 KB"},
		{1048063, "1023 KB"},
		{1048064, "1.0 MB"},
		{1048575, "1.0 MB"},
		{1048576, "1.0 MB"},
		{3565158, "3.4 MB"},
		{52428800, "50 MB"},
		{4294967295, "4096 MB"},
	} {
		if got := sizeText(tt.in); got != tt.want {
			t.Errorf("sizeText(%d) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestCutText(t *testing.T) {
	for _, tt := range []struct {
		in    string
		limit int
		want  string
		more  int
	}{
		{"abc", 3, "abc", 0},
		{"abcd", 3, "abc", 1},
		{strings.Repeat("é", 4001), 4000, strings.Repeat("é", 4000), 1},
		{"", 5, "", 0},
	} {
		if got, more := cutText(tt.in, tt.limit); got != tt.want || more != tt.more {
			t.Errorf("cutText(%.10q, %d) = %.10q, %d; want %.10q, %d", tt.in, tt.limit, got, more, tt.want, tt.more)
		}
	}
	if got := moreCharacters(1); got != "1 more character" {
		t.Errorf("got %q", got)
	}
	if got := moreCharacters(5321); got != "5321 more characters" {
		t.Errorf("got %q", got)
	}
}
