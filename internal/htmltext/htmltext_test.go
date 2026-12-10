package htmltext

import (
	"strings"
	"testing"
)

// The FreeScout host the tests pass to Text. Every image src in the inputs has /img/ in its path, so that the test
// can check that none reaches the text.
const host = "help.example.com"

func TestText(t *testing.T) {
	tests := []struct {
		name, html, want string
	}{
		// Input of every shape gives text.
		{"empty", "", ""},
		{"whitespace only", " \n\t \r\n ", ""},
		{"non-breaking spaces only", "&nbsp; \u00a0", ""},
		{"bare fragment", "Hello <b>world</b>", "Hello world"},
		{"whole document with a head",
			`<!DOCTYPE html><html><head><meta charset="utf-8"><title>Subject</title><style>p { color: red }</style>` +
				`<script>var x = 1;</script></head><body><p>Hi there</p></body></html>`,
			"Hi there"},

		// Dropped elements, each on its own. Each follows text: at the start of a fragment the parser puts style,
		// template, title, noscript and noframes into head, which is dropped anyway. Text never stays in head, so the
		// head case can show only that a whole head goes.
		{"head", `<html><head><meta name="description" content="Meta text"><base href="https://example.com/"><title>Head title</title></head><body>Body</body></html>`, "Body"},
		{"script", `Before <script>document.write("<b>x</b>")</script>after`, "Before after"},
		{"style", `<p>Text</p><style>p { color: red; }</style>`, "Text"},
		{"template", `<p>Shown</p><template><p>Hidden</p></template>`, "Shown"},
		{"title", `Body text<title>Title text</title>`, "Body text"},
		{"comment", `One <!-- hidden comment --> two`, "One two"},
		{"iframe", `<p>Before</p><iframe src="https://example.com/frame">Frame <img src="https://help.example.com/img/a.png?token=abc" alt="pic"> text</iframe><p>After</p>`, "Before\nAfter"},
		{"noscript", `Text<noscript><img src="https://help.example.com/img/pixel.gif?token=abc" alt="pixel"></noscript>`, "Text"},
		{"noembed", `<noembed>No embed <img src="https://example.com/img/a.png" alt="a"></noembed>Next`, "Next"},
		{"noframes", `Next<noframes>No frames <img src="https://example.com/img/a.png" alt="a"></noframes>`, "Next"},
		{"textarea", `<textarea>Typed <b>text</b> <img src="https://example.com/img/a.png" alt="a"></textarea>Next`, "Next"},
		{"xmp", `Before <xmp><img src="https://example.com/img/a.png" alt="a"></xmp> next`, "Before next"},
		{"plaintext", `Before<plaintext><img src="https://example.com/img/a.png" alt="a"> and the rest`, "Before"},

		// Blocks and whitespace.
		{"blocks start new lines", `<div>One</div><p>Two</p>A<h1>B</h1>C<h2>D</h2>E<h3>F</h3>G<h4>H</h4>I<h5>J</h5>K<h6>L</h6>M`,
			"One\nTwo\nA\nB\nC\nD\nE\nF\nG\nH\nI\nJ\nK\nL\nM"},
		{"br", `Line 1<br>Line 2<br/>Line 3`, "Line 1\nLine 2\nLine 3"},
		{"two br give a blank line", `A<br><br>B`, "A\n\nB"},
		{"runs of blank lines become one", `A<br><br><br><br>B`, "A\n\nB"},
		{"blank lines at either end are dropped", `<br><br><p>&nbsp;</p>Text<br><br><div></div>`, "Text"},
		{"empty paragraphs give blank lines (Outlook)",
			`<p class="MsoNormal">Hello,<o:p></o:p></p><p class="MsoNormal"><o:p>&nbsp;</o:p></p><p class="MsoNormal">Thanks</p>`,
			"Hello,\n\nThanks"},
		{"a div per line (Gmail)", `<div dir="ltr">Hello,<div><br></div><div>Line 2</div><div>Line 3</div></div>`, "Hello,\n\nLine 2\nLine 3"},
		{"hr", `Above<hr>Below`, "Above\n\nBelow"},
		{"reply with a quote",
			`<p>Hello Jane,</p><p><br></p><p>We have refunded the second payment.</p><blockquote>On 8 December Jane wrote:<br>I was charged twice for order 1234.</blockquote>`,
			"Hello Jane,\n\nWe have refunded the second payment.\n> On 8 December Jane wrote:\n> I was charged twice for order 1234."},
		{"elements outside the block list are inline", `<dl><dt>Name</dt><dd>Jane</dd></dl>`, "NameJane"},
		{"whitespace collapses", "  Several   spaces,\n\ttabs and\r\nnewlines  ", "Several spaces, tabs and newlines"},
		{"whitespace across inline elements", `<span>Hello </span> <b> world</b>`, "Hello world"},
		{"no space where there is none", `<b>Bold</b>text`, "Boldtext"},
		{"pre keeps its whitespace", "<p>Code:</p><pre>\n  indented\n\tx := 1\n\n\n\nend  </pre>After  it", "Code:\n  indented\n\tx := 1\n\nend\nAfter it"},
		{"pre with inline elements and nbsp", "<pre>x <b>bold</b>  y&nbsp;&nbsp;z</pre>", "x bold  y  z"},
		{"pre at the start keeps its indentation", "<pre>  x := 1\n  y := 2</pre>", "  x := 1\n  y := 2"},

		// Lists.
		{"ul", `<ul><li>One</li><li>Two</li></ul>`, "- One\n- Two"},
		{"ol", "<ol>\n<li>One</li>\n<li>Two</li>\n</ol>", "1. One\n2. Two"},
		{"nested lists", `<ul><li>One<ul><li>Inner</li><li>Inner 2</li></ul></li><li>Two<ol><li>First</li></ol></li></ul>`,
			"- One\n  - Inner\n  - Inner 2\n- Two\n  1. First"},
		{"list directly inside a list", `<ul><li>One</li><ul><li>Inner</li></ul><li>Two</li></ul>`, "- One\n  - Inner\n- Two"},
		{"item of several lines", `<ul><li>First line<br>second line</li><li>Next</li></ul>`, "- First line\n  second line\n- Next"},
		{"text around a list", `Intro:<ul><li>A</li></ul>After`, "Intro:\n- A\nAfter"},
		{"item outside a list", `<li>Alone</li>`, "- Alone"},
		{"empty item", `<ol><li></li><li>One</li></ol>`, "2. One"},

		// Tables.
		{"table", `<table><tr><th>Item</th><th>Qty</th></tr><tr><td>Widget</td><td>2</td></tr></table>`, "Item | Qty\nWidget | 2"},
		{"table written over several lines", "<table>\n  <tr>\n    <td>\n      Widget\n    </td>\n    <td> 2 </td>\n  </tr>\n</table>", "Widget | 2"},
		{"empty cells are left out", `<table><tr><td></td><td>A</td><td>&nbsp;</td><td><img src="https://example.com/img/spacer.gif"></td><td>B</td></tr></table>`, "A | B"},
		{"cell of several lines", `<table><tr><td>Name</td><td><p>Line 1</p><p>Line 2</p></td><td>End</td></tr><tr><td>A<br>B</td><td>C</td></tr></table>`,
			"Name\nLine 1\nLine 2\nEnd\nA\nB | C"},
		{"nested layout table",
			`<table width="100%"><tr><td align="center"><table><tr><td><img src="https://example.com/img/logo.png" alt="Example Shop"></td></tr>` +
				`<tr><td>Your order has shipped.</td><td width="20"></td></tr></table></td></tr></table>`,
			"[image: Example Shop]\nYour order has shipped."},
		{"text around a table", `Before<table><caption>Prices</caption><tr><td>A</td></tr></table>After`, "Before\nPrices\nA\nAfter"},

		// Blockquotes.
		{"blockquote", `<p>Reply</p><blockquote><p>Quoted 1</p><p>Quoted 2</p></blockquote>`, "Reply\n> Quoted 1\n> Quoted 2"},
		{"nested blockquote", `<blockquote>Outer<blockquote>Inner</blockquote>Outer again</blockquote>`, "> Outer\n> > Inner\n> Outer again"},
		{"blank lines in a blockquote", `Before<blockquote><br>A<br><br><br>B<br><br></blockquote>After`, "Before\n> A\n>\n> B\nAfter"},
		{"list in a blockquote", `<blockquote><ul><li>Item</li></ul></blockquote>`, "> - Item"},
		{"quotes nested deeper than 20 levels", strings.Repeat("<blockquote>", 25) + "Deep", strings.Repeat("> ", 20) + "Deep"},

		// Links.
		{"link", `See <a href="https://example.com/docs">the docs</a>.`, "See the docs (https://example.com/docs)."},
		{"link whose text is its URL", `<a href="https://example.com/">https://example.com/</a>`, "https://example.com/"},
		{"link whose text is its URL, with whitespace and formatting", "Visit<a href=\"https://example.com/\">\n  <span>https://example.com/</span>\n</a>now",
			"Visit https://example.com/ now"},
		{"nested links", `<a href="https://example.com/a">One <object><a href="https://example.com/b">Two</a></object></a>`,
			"One Two (https://example.com/b) (https://example.com/a)"},
		{"a link holding a link is not its URL", `<a href="https://example.com/a"><object><a href="https://example.com/b">https://example.com/a</a></object></a>`,
			"https://example.com/a (https://example.com/b) (https://example.com/a)"},
		{"mailto", `<a href="mailto:jane@example.com">Write to Jane</a>`, "Write to Jane (jane@example.com)"},
		{"mailto whose text is the address", `<a href="mailto:jane@example.com?subject=Hi">jane@example.com</a>`, "jane@example.com"},
		{"javascript link", `<a href="javascript:alert(1)">Click</a>`, "Click"},
		{"relative links", `<a href="/conversation/1">Open</a> <a href="#top">Top</a>`, "Open Top"},
		{"other schemes", `<a href="tel:+15550100">Call</a> <a href="ftp://example.com/f">File</a> <a href="cid:part1">Part</a>`, "Call File Part"},
		{"link without href", `<a name="top">Anchor</a>`, "Anchor"},
		{"href with spaces around", `<a href=" https://example.com/x ">x</a>`, "x (https://example.com/x)"},
		{"FreeScout host loses the query",
			`<a href="https://HELP.Example.com:8443/attachment/1?id=7&amp;token=abc#part">file</a>`,
			"file (https://HELP.Example.com:8443/attachment/1#part)"},
		{"FreeScout host, an empty query", `<a href="https://help.example.com/a?">a</a>`, "a (https://help.example.com/a)"},
		{"FreeScout host over http", `<a href="http://help.example.com/a?token=abc">a</a>`, "a (http://help.example.com/a)"},
		{"another host keeps the query", `<a href="https://example.com/attachment/1?id=7&amp;token=abc">file</a>`, "file (https://example.com/attachment/1?id=7&token=abc)"},
		{"a subdomain keeps the query", `<a href="https://files.help.example.com/a?token=abc">file</a>`, "file (https://files.help.example.com/a?token=abc)"},
		{"FreeScout URL as the link's text", `<a href="https://help.example.com/a?token=abc">https://help.example.com/a?token=abc</a>`, "https://help.example.com/a"},
		{"FreeScout URL as the link's text, with much whitespace",
			`<a href="https://help.example.com/a?token=abc">` + strings.Repeat(" ", 300) + `<span>https://help.example.com/a?token=abc</span>` + strings.Repeat("\n", 300) + `</a>`,
			"https://help.example.com/a"},
		{"FreeScout URL in plain text", `See https://help.example.com/a?token=abc`, "See https://help.example.com/a?token=abc"},
		{"link without text", `Logo: <a href="https://example.com/"><img src="https://example.com/img/logo.png"></a>`, "Logo:"},
		{"link around an image with alt text", `<a href="https://example.com/"><img src="https://example.com/img/logo.png" alt="Example"></a>`, "[image: Example] (https://example.com/)"},
		{"link around blocks", `<a href="https://example.com/"><div>Title</div><div>Text</div></a>`, "Title\nText\n(https://example.com/)"},

		// Images.
		{"image with alt text", `<img src="https://example.com/img/a.png" alt="Diagram">`, "[image: Diagram]"},
		{"image without alt text", `Text<img src="https://example.com/img/pixel.gif" width="1" height="1">`, "Text"},
		{"image with blank alt text", `<img src="https://example.com/img/a.png" alt=" ">`, ""},
		{"alt text is trimmed", `<img src="https://example.com/img/a.png" alt=" Two  words ">`, "[image: Two words]"},
		{"FreeScout inline image",
			`<p>See <img src="https://help.example.com/storage/img/scan.png?id=9&amp;token=abc" alt="scan.png"> attached</p>`,
			"See [image: scan.png] attached"},

		// Inline formatting and entities.
		{"inline formatting", `<b>bold</b> <i>italic</i> <span style="color:red">span</span> <font face="Arial">font</font> <u>u</u>`, "bold italic span font u"},
		{"entities", `&lt;tag&gt; &amp; &quot;q&quot; &copy; &#8364; &#x20AC; &euro;`, `<tag> & "q" © € € €`},
		{"non-breaking spaces", "a&nbsp;b&nbsp;&nbsp;&nbsp;c d", "a b c d"},

		// Bodies in the shapes FreeScout stores. A plain-text email: its text escaped, each line ending in <br /> and
		// CRLF.
		{"FreeScout plain-text message",
			"Hello,<br />\r\n<br />\r\nThis is a plain text message with &lt;angle brackets&gt; &amp; an ampersand.<br />\r\n" +
				"A link: https://www.example.com/page?x=1&amp;y=2<br />\r\nIndented    with    spaces.<br />\r\n\tTab-indented line.<br />\r\n" +
				"<br />\r\n<br />\r\nTwo blank lines above.<br />\r\n<br />\r\n&gt; Quoted line one<br />\r\n&gt; Quoted line two<br />\r\n<br />\r\n--<br />\r\nJane",
			"Hello,\n\nThis is a plain text message with <angle brackets> & an ampersand.\n" +
				"A link: https://www.example.com/page?x=1&y=2\nIndented with spaces.\nTab-indented line.\n\nTwo blank lines above.\n\n" +
				"> Quoted line one\n> Quoted line two\n\n--\nJane"},
		// An HTML email: FreeScout keeps the body's content without html, head and body, with CRLF line ends, decodes
		// &nbsp; to U+00A0, points inline images at its attachment URLs, with a token, and keeps scripts, iframes and
		// comments.
		{"HTML email with a layout table and a quote",
			"\r\n<div dir=\"ltr\"><table width=\"100%\" cellpadding=\"0\" cellspacing=\"0\"><tr><td align=\"center\"><table width=\"600\">" +
				"<tr><td><img src=\"https://www.example.com/img/logo.png\" alt=\"Example Shop\"></td></tr>" +
				"<tr><td><p>Hello\u00a0team,</p><p>The order is wrong, see <a href=\"https://www.example.com/orders/1234?ref=mail\">order 1234</a> and the photo:</p>" +
				"<img src=\"https://help.example.com/storage/attachment/img/photo.png?id=12&amp;token=0123abcd\" alt=\"photo.png\"><br>\r\n" +
				"<script>track()</script><iframe src=\"https://www.example.com/frame\">frame text</iframe><noscript>noscript text</noscript>\r\n" +
				"<table border=\"0\"><tr><td>Order</td><td>1234</td></tr><tr><td>Total</td><td>€10\u00a0</td></tr></table>\r\n<!-- a comment -->\r\n" +
				"</td></tr><tr><td><img src=\"https://www.example.com/img/pixel.gif\" width=\"1\" height=\"1\"></td></tr></table></td></tr></table>" +
				"<div class=\"gmail_quote\">On Wed, 9 Dec 2026, Support &lt;support@example.com&gt; wrote:<br>" +
				"<blockquote class=\"gmail_quote\" style=\"margin:0 0 0 .8ex\"><p>Your order has shipped.</p><blockquote><p>Where is my order?</p></blockquote></blockquote></div>\r\n</div>",
			"[image: Example Shop]\nHello team,\nThe order is wrong, see order 1234 (https://www.example.com/orders/1234?ref=mail) and the photo:\n" +
				"[image: photo.png]\nOrder | 1234\nTotal | €10\n\nOn Wed, 9 Dec 2026, Support <support@example.com> wrote:\n" +
				"> Your order has shipped.\n> > Where is my order?"},

		// Malformed HTML.
		{"unclosed tags", `<p>One<p>Two<div>Three`, "One\nTwo\nThree"},
		{"stray end tags", `Text</span></div></b> more`, "Text more"},
		{"misnested tags", `<b>bold <i>both</b> italic</i>`, "bold both italic"},
		{"unclosed link", `<a href="https://example.com/">unclosed`, "unclosed (https://example.com/)"},
		{"tag cut off at the end", `Hello <b`, "Hello"},
		{"lone angle brackets", `a < b > c`, "a < b > c"},
		{"unclosed comment", `Visible<!-- never closed`, "Visible"},
		{"unclosed script", `Visible<script>var a = "<p>hidden"`, "Visible"},
		{"nested deeper than the parser allows", strings.Repeat("<div>", 600) + `Deep <b>text</b><script>x()</script><img src="https://example.com/img/a.png" alt="a">`, "Deep text"},
		{"nested too deep, a raw-text tag closed at once", strings.Repeat("<div>", 600) + `Deep <noscript/><img src="https://help.example.com/img/a.png?token=abc"></noscript>text`, "Deep text"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Text(tt.html, host)
			if got != tt.want {
				t.Errorf("Text(%q)\n got: %q\nwant: %q", tt.html, got, tt.want)
			}
			if strings.Contains(got, "/img/") {
				t.Errorf("Text(%q) shows an image's src: %q", tt.html, got)
			}
		})
	}
}
