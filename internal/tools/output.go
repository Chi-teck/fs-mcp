package tools

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Chi-teck/fs-mcp/internal/freescout"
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

// block writes a multi-line value: key alone on its line, then each line of value indented by two spaces, blank
// lines left empty, so that no text from FreeScout starts a line of its own. Lines break where oneLine joins them,
// "\r\n" counting as one break; breaks at either end are dropped, and a value of only whitespace writes nothing.
func block(b *strings.Builder, key, value string) {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.Map(func(r rune) rune {
		if isLineBreak(r) {
			return '\n'
		}
		return r
	}, value)
	value = strings.Trim(value, "\n")
	if strings.TrimSpace(value) == "" {
		return
	}
	b.WriteString(key + ":\n")
	for _, line := range strings.Split(value, "\n") {
		if line != "" {
			b.WriteString("  " + line)
		}
		b.WriteString("\n")
	}
}

// localTime shows an API time, UTC RFC 3339, as RFC 3339 in the machine's time zone (TZ changes it), so that it can
// be passed back as created_since. A time that does not parse is shown as sent.
func localTime(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.Local().Format(time.RFC3339)
}

// person shows a user or a customer as "Jane Doe <jane@example.com> (ID: 345)", leaving out the parts the API left
// empty: "<jane@example.com> (ID: 345)" without a name, "(ID: 345)" without either.
func person(p freescout.Person) string {
	var parts []string
	if name := fullName(p.FirstName, p.LastName); name != "" {
		parts = append(parts, name)
	}
	if p.Email != "" {
		parts = append(parts, "<"+p.Email+">")
	}
	return strings.Join(append(parts, fmt.Sprintf("(ID: %d)", p.ID)), " ")
}

// assigneeText shows a conversation's assignee, or nobody.
func assigneeText(p *freescout.Person) string {
	if p == nil {
		return "nobody"
	}
	return person(*p)
}

// conversationID writes a conversation's ID line, then a Number line when the number FreeScout shows differs, as it
// does on instances that set APP_CUSTOM_NUMBER.
func conversationID(b *strings.Builder, id int, number *int) {
	field(b, "ID", strconv.Itoa(id))
	if number != nil && *number != id {
		field(b, "Number", strconv.Itoa(*number))
	}
}

// searchResult returns one page of a search's results: "Found <noun>: <total>", with "(page <n> of <pages>)" when
// there are several pages, then each item as a record after a "---" line, written by record, then "---" and
// "More: page=<n+1> of <pages>" while pages follow. An empty result and a page past the end are sentences.
func searchResult[T any](noun string, items []T, p freescout.Page, page int, record func(*strings.Builder, T)) string {
	if p.TotalElements == 0 {
		// FreeScout counts one page for an empty result, so every page of it gets this sentence.
		return "No " + noun + " found."
	}
	if page > p.TotalPages {
		return pastEnd(page, p.TotalPages)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Found %s: %d", noun, p.TotalElements)
	if p.TotalPages > 1 {
		fmt.Fprintf(&b, " (page %d of %d)", page, p.TotalPages)
	}
	b.WriteString("\n")
	for _, item := range items {
		b.WriteString("---\n")
		record(&b, item)
	}
	if page < p.TotalPages {
		fmt.Fprintf(&b, "---\nMore: page=%d of %d\n", page+1, p.TotalPages)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// pastEnd is the sentence for a page past the last one.
func pastEnd(page, pages int) string {
	if pages == 1 {
		return fmt.Sprintf("Page %d is past the end: there is 1 page.", page)
	}
	return fmt.Sprintf("Page %d is past the end: there are %d pages.", page, pages)
}

// sizeText shows a size in bytes, 1024-based, as "37 B", "12 KB" or "3.4 MB": one decimal below 10 of a unit, whole
// numbers from 10. A size that would round to 1024 KB shows in MB, the largest unit.
func sizeText(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	v, unit := float64(n)/1024, "KB"
	if math.Round(v) >= 1024 {
		v, unit = v/1024, "MB"
	}
	if math.Round(v*10) < 100 {
		return fmt.Sprintf("%.1f %s", v, unit)
	}
	return fmt.Sprintf("%.0f %s", v, unit)
}

// cutText returns the first limit characters of s and how many characters it left out.
func cutText(s string, limit int) (string, int) {
	r := []rune(s)
	if len(r) <= limit {
		return s, 0
	}
	return string(r[:limit]), len(r) - limit
}

// moreCharacters says how many characters a cut left out: "1 more character", "5321 more characters".
func moreCharacters(n int) string {
	if n == 1 {
		return "1 more character"
	}
	return fmt.Sprintf("%d more characters", n)
}
