package tools

import (
	"strings"
)

// field writes the line "key: value", the value made one line by oneLine. A value that is empty, or becomes empty,
// writes nothing: lines without a value are left out.
func field(b *strings.Builder, key, value string) {
	if value = oneLine(value); value != "" {
		b.WriteString(key + ": " + value + "\n")
	}
}

// oneLine returns s with each run of line breaks replaced by one space and line breaks at either end dropped, so
// that text from FreeScout never starts a line of its own in tool output. Line breaks are \n, \r, \v, \f, U+0085,
// U+2028 and U+2029: the characters Unicode says end a line.
func oneLine(s string) string {
	return strings.Join(strings.FieldsFunc(s, isLineBreak), " ")
}

func isLineBreak(r rune) bool {
	switch r {
	case '\n', '\r', '\v', '\f', '\u0085', '\u2028', '\u2029':
		return true
	}
	return false
}

// fullName joins a first and a last name, leaving out an empty part.
func fullName(first, last string) string {
	return strings.TrimSpace(first + " " + last)
}
