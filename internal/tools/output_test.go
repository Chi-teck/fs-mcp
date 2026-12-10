package tools

import (
	"strings"
	"testing"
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
