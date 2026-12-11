// Package htmltext turns the HTML of a FreeScout thread body into plain text for a model to read.
package htmltext

import (
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// Text returns the plain text of body, the HTML of a thread, by the rules below. host is the host name of
// FreeScout's URL, without a port: a link to that host, in any letter case and on any port, is shown without its
// query, which can hold a token. Any input gives text, never an error; the text is not cut for length.
//
//   - Dropped with their content: head, script, style, template, title, comments, and the elements whose content
//     the parser keeps as raw text (iframe, noembed, noframes, noscript, plaintext, textarea, xmp).
//   - p, div, br, h1–h6, li, table and its rows, blockquote, pre and hr start new lines; a br on an empty line,
//     and an empty block other than li and blockquote, give a blank line. Whitespace collapses to one space,
//     except inside pre.
//   - List items start with "- " or "1. "; a nested list is indented by two spaces. A table row's cells are joined
//     with " | ", empty cells left out. A blockquote's lines start with "> ". A line shows the prefixes of at most
//     20 nested quotes and list items.
//   - A link shows as "text (url)", as the URL alone when its text is the URL, and as its text alone when the URL is
//     not http, https or mailto; a mailto link shows the address. A link with no text is left out.
//   - An image shows as "[image: alt]", or not at all without alt text; its src never shows.
//   - Entities are decoded and non-breaking spaces become spaces. Runs of blank lines become one, and blank lines
//     at either end are dropped.
func Text(body, host string) string {
	doc, err := html.Parse(strings.NewReader(body))
	if err != nil {
		// The parser refuses only HTML nested more than about 510 elements deep.
		return plain(body)
	}
	c := converter{host: host}
	c.walk(doc)
	return c.w.String()
}

// dropped holds the elements left out with their content. Besides those that hold no message text (head, script,
// style, template, title), it holds those whose content the parser keeps as raw text rather than elements, which
// can hold tags and an image's src.
var dropped = map[string]bool{
	"head": true, "script": true, "style": true, "template": true, "title": true,
	"iframe": true, "noembed": true, "noframes": true, "noscript": true, "plaintext": true, "textarea": true, "xmp": true,
}

type converter struct {
	host string
	w    writer
	pre  int // the number of open pre elements, whose text keeps its whitespace
}

func (c *converter) walk(n *html.Node) {
	switch n.Type {
	case html.DocumentNode:
		c.children(n)
		return
	case html.TextNode:
		c.text(n.Data)
		return
	case html.ElementNode:
	default: // comments and the doctype
		return
	}
	if dropped[n.Data] {
		return
	}
	switch n.Data {
	case "br":
		c.w.br()
	case "pre":
		c.pre++
		c.block(n)
		c.pre--
	case "p", "div", "h1", "h2", "h3", "h4", "h5", "h6", "table", "tr", "hr":
		c.block(n)
	case "blockquote":
		c.w.push("> ", "> ")
		c.children(n)
		c.w.pop()
	case "ul", "ol":
		c.list(n)
	case "li": // outside a list
		c.item(n, "- ")
	case "td", "th":
		c.w.cell()
		c.children(n)
	case "a":
		c.link(n)
	case "img":
		if alt := strings.TrimSpace(attr(n, "alt")); alt != "" {
			c.w.text("[image: " + alt + "]")
		}
	default: // inline formatting such as b, i, span and font, and any other element: its content only
		c.children(n)
	}
}

func (c *converter) children(n *html.Node) {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		c.walk(ch)
	}
}

func (c *converter) text(s string) {
	if c.pre == 0 {
		c.w.text(s)
		return
	}
	s = strings.ReplaceAll(s, "\u00a0", " ")
	for i, line := range strings.Split(s, "\n") {
		if i > 0 {
			c.w.br()
		}
		if line != "" {
			c.w.raw(line)
		}
	}
}

// block writes a block element on lines of its own. An empty block, such as Outlook's <p>&nbsp;</p>, gives a blank
// line.
func (c *converter) block(n *html.Node) {
	c.w.newline()
	lines := len(c.w.lines)
	c.children(n)
	if len(c.w.lines) == lines && c.w.line.Len() == 0 {
		c.w.br()
	}
	c.w.newline()
}

func (c *converter) list(n *html.Node) {
	// A list written directly inside another, as some editors do, is nested too.
	nested := n.Parent != nil && (n.Parent.Data == "ul" || n.Parent.Data == "ol")
	if nested {
		c.w.push("  ", "  ")
	}
	num := 0
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type != html.ElementNode || ch.Data != "li" {
			c.walk(ch)
			continue
		}
		num++
		marker := "- "
		if n.Data == "ol" {
			marker = strconv.Itoa(num) + ". "
		}
		c.item(ch, marker)
	}
	if nested {
		c.w.pop()
	}
}

// item writes a list item: its first line starts with marker, the lines after it, a nested list's included, with
// two spaces.
func (c *converter) item(n *html.Node, marker string) {
	c.w.push(marker, "  ")
	c.children(n)
	c.w.pop()
}

func (c *converter) link(n *html.Node) {
	href := strings.TrimSpace(attr(n, "href"))
	u := c.linkURL(href)
	if u == "" {
		c.children(n)
		return
	}
	text := textOf(n)
	if t := strings.TrimSpace(text); t == href || t == u {
		// The URL in place of the text, keeping the surrounding whitespace.
		c.w.text(strings.Replace(text, t, u, 1))
		return
	}
	written := c.w.written
	c.children(n)
	if c.w.written > written { // a link with no text, such as one around an image without alt text, is left out
		c.w.text(" (" + u + ")")
	}
}

// linkURL returns the URL a link shows: the address of a mailto link, an http or https URL as written, except that
// on FreeScout's host it loses its query, and "" for any other scheme or a URL that does not parse.
func (c *converter) linkURL(href string) string {
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	switch u.Scheme { // url.Parse lowercases the scheme
	case "mailto":
		return u.Opaque
	case "http", "https":
		if strings.EqualFold(u.Hostname(), c.host) {
			u.RawQuery, u.ForceQuery = "", false
			return u.String()
		}
		return href
	}
	return ""
}

// textOf returns the text inside the link n, to compare with its URL, or "" when n holds another link, which the
// parser allows inside elements such as object: that text is not the URL, and reading it would read each nested
// link's content again, hundreds of times over in a crafted message.
func textOf(n *html.Node) string {
	var b strings.Builder
	for d := range n.Descendants() {
		if d.Type == html.ElementNode && d.Data == "a" {
			return ""
		}
		if d.Type == html.TextNode {
			b.WriteString(d.Data)
		}
	}
	return b.String()
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

// plain returns the text between the tags of HTML that the parser refuses, on one line, leaving out the raw text
// of dropped elements.
func plain(s string) string {
	z := html.NewTokenizer(strings.NewReader(s))
	var w writer
	skip := false
	for {
		switch z.Next() {
		case html.ErrorToken:
			return w.String()
		case html.TextToken:
			if !skip {
				w.text(string(z.Text()))
			}
		case html.StartTagToken, html.SelfClosingTagToken: // <iframe/> starts raw text too
			name, _ := z.TagName()
			skip = dropped[string(name)]
		default:
			skip = false
		}
	}
}

// writer collects the text in lines.
type writer struct {
	lines   []line
	line    strings.Builder // the current line, without its prefix
	sep     string          // written before the next text on the line: " " after whitespace, " | " after a table cell
	written int             // the number of bytes of text written, to tell whether an element gave any
	stack   []prefix        // the open blockquotes and list items, outermost first
}

type line struct{ prefix, text string }

// maxDepth is the number of nested blockquotes and list items whose prefixes a line shows; deeper ones add none. A
// crafted message nested hundreds of levels deep would otherwise multiply the size of its text by hundreds.
const maxDepth = 20

// prefix starts the lines written while a blockquote or a list item is open.
type prefix struct {
	first, rest string // first starts its first line, rest the lines after it
	used        bool   // whether its first line has been written
	start       int    // the index of its first line in writer.lines
}

// text writes s with each run of whitespace, non-breaking spaces included, collapsed to one space. Whitespace never
// starts a line.
func (w *writer) text(s string) {
	for s != "" {
		i := strings.IndexFunc(s, unicode.IsSpace)
		if i < 0 {
			w.raw(s)
			return
		}
		if i > 0 {
			w.raw(s[:i])
		}
		w.space()
		s = strings.TrimLeftFunc(s[i:], unicode.IsSpace)
	}
}

func (w *writer) space() {
	if w.sep == "" {
		w.sep = " "
	}
}

// cell starts a table cell: its text is joined to the text before it on the line with " | ".
func (w *writer) cell() {
	w.sep = " | "
}

// raw writes s as it is, after the pending separator unless the line is empty.
func (w *writer) raw(s string) {
	if w.line.Len() > 0 {
		w.line.WriteString(w.sep)
	}
	w.sep = ""
	w.line.WriteString(s)
	w.written += len(s)
}

// newline ends the current line, if it holds any text.
func (w *writer) newline() {
	if w.line.Len() > 0 {
		w.emit(w.line.String())
		w.line.Reset()
	}
	w.sep = ""
}

// br ends the current line, or writes a blank line when it is empty.
func (w *writer) br() {
	if w.line.Len() > 0 {
		w.newline()
		return
	}
	w.emit("")
}

// emit adds a line. A blank line is left out first inside a blockquote or list item, and after another blank line.
func (w *writer) emit(text string) {
	text = strings.TrimRightFunc(text, unicode.IsSpace)
	if text == "" {
		start := 0
		if len(w.stack) > 0 {
			start = w.stack[len(w.stack)-1].start
		}
		if len(w.lines) == start || w.lines[len(w.lines)-1].text == "" {
			return
		}
	}
	var p strings.Builder
	for i := range w.stack[:min(len(w.stack), maxDepth)] {
		if w.stack[i].used {
			p.WriteString(w.stack[i].rest)
		} else {
			p.WriteString(w.stack[i].first)
			w.stack[i].used = true
		}
	}
	w.lines = append(w.lines, line{p.String(), text})
}

func (w *writer) push(first, rest string) {
	w.newline()
	w.stack = append(w.stack, prefix{first: first, rest: rest, start: len(w.lines)})
}

// pop closes the innermost blockquote or list item, dropping the blank lines at its end.
func (w *writer) pop() {
	w.newline()
	w.trim(w.stack[len(w.stack)-1].start)
	w.stack = w.stack[:len(w.stack)-1]
}

// trim drops the blank lines at the end, down to the line at index start.
func (w *writer) trim(start int) {
	for len(w.lines) > start && w.lines[len(w.lines)-1].text == "" {
		w.lines = w.lines[:len(w.lines)-1]
	}
}

func (w *writer) String() string {
	w.newline()
	w.trim(0)
	var b strings.Builder
	for i, l := range w.lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(strings.TrimRight(l.prefix+l.text, " "))
	}
	return b.String()
}
