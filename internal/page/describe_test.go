package page

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"math/rand"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	markup "github.com/yuin/goldmark/renderer/html"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func noDrawing(string, int) *Drawing { return nil }

// outline shows the parts of a description: a line that is empty for a blank
// row, the sections in braces, what stands before the text, and the text.
func outline(d *Doc) string {
	var b strings.Builder
	for i := range d.Parts {
		p := &d.Parts[i]
		if p.Gap {
			b.WriteString("\n")
		}
		if len(p.Sects) > 0 {
			fmt.Fprintf(&b, "{%s} ", strings.Trim(fmt.Sprint(p.Sects), "[]"))
		}
		for _, x := range p.First {
			b.WriteString(x.S)
		}
		switch {
		case p.Title > 0:
			fmt.Fprintf(&b, "<%d> ", p.Title)
		case p.Kind == Heading:
			b.WriteString(strings.Repeat("#", int(p.Level)) + " ")
		case p.Kind == Block:
			b.WriteString("| ")
		case p.Kind == Rule:
			b.WriteString("---")
		case p.Kind == Row:
			b.WriteString("row ")
		case p.Kind != Text:
			fmt.Fprintf(&b, "kind %d ", p.Kind)
		}
		b.WriteString(strings.ReplaceAll(strings.TrimRight(p.Text, " \n"), "\n", "/") + "\n")
	}
	return b.String()
}

var described = []struct{ src, want string }{
	{"<h1>a</h1><h3>b</h3>", "# a\n\n### b\n"},
	{"<p>a</p><p>b\nc</p>", "a\n\nb c\n"},
	{"<p>a<p>b", "a\n\nb\n"},
	{"a<br>b<br/>\n\n<p>c<br>d</p>", "a/b\n\nc/d\n"},
	{"one\ntwo  \nthree", "one/two/three\n"}, // line breaks stay
	{"<hr>\na", "---\n\na\n"},
	{"<ul><li>a</li><li>b<ul><li>c</li></ul></li></ul>", "\u2022 a\n\u2022 b\n  \u25e6 c\n"},
	{"<ul><li>a<li>b<li>c</ul>d", "\u2022 a\n\u2022 b\n\u2022 c\n\nd\n"},
	{"<ul>\n<li><p>a</p></li>\n\n<li><p>b</p></li>\n</ul>", "\u2022 a\n\u2022 b\n"},
	{"<ol start=3><li>a</li><li>b</li></ol>", "3. a\n4. b\n"},
	{"<blockquote>a<p>b</p></blockquote>c", "\u258c a\n\n\u258c b\n\nc\n"},
	{"<b>a</b> <strong>b</strong> <del>c</del> <kbd>d</kbd>", "a b ~~c~~ d\n"},
	{"<b>Note:</b>this\n\na<b> x </b>b\n\n<b>\"x\"</b>y\n\n<b>a</b><b>b</b>", "Note:this\n\na x b\n\n\"x\"y\n\nab\n"},
	{"[a](http://x \"t\") <a href=http://y>b</a> [c][1] <http://z>\n\n[1]: http://w", "a b c http://z\n"},
	{"<img src=x alt='a  b'> <img src=x> ![](y) ![z](y)", "Image: a b Image: z\n"},
	{"`<div>` <span>x</span>\n\n```\n<b>\n```", "<div> x\n\n| <b>\n"},
	{"a <!-- b --> c\n\n<!-- d\n\ne -->\n\nf", "a c\n\nf\n"},
	{"<div>&lt;b&gt; &amp; *a* # b_c_</div>", "<b> & *a* # b_c_\n"},
	{"&lt;b&gt; \\<b>", "<b> <b>\n"},
	{"<foo-bar>a</foo-bar> <x>b\n\nc", "a b\n\nc\n"},

	// Markdown between tags, and tags in Markdown.
	{"<blockquote>\n\n- a\n- b\n\ntext\n\n</blockquote>\nafter", "\u258c \u2022 a\n\u258c \u2022 b\n\n\u258c text\n\nafter\n"},
	{"<ul><li>\n\n```go\nx := 1\n```\n\n</li><li>\n\n**b**\n\n</li></ul>", "\u2022 | x := 1\n\u2022 b\n"},
	{"- a <blockquote>q\n- b</blockquote>\n\n> c <i>d\n\ne", "\u2022 a\n\n  \u258c q\n\u2022 b\n\n\u258c c d\n\ne\n"},
	{"> <ul><li>a</li></ul>\n\nb", "\u258c \u2022 a\n\nb\n"},
	{"> [!NOTE]\n> a <b>b</b>\n> c", "\u258c Note\n\u258c a b/c\n"},
	{"## a <br> b <details>c</details>", "## a / b c\n"},

	// Code.
	{"<pre>\na\n  b &lt;c&gt; <b>d</b>\n</pre>e", "| a\n|   b <c> d\n\ne\n"},
	{"<div><pre><code>one\n\n# two\n    three\n</code></pre></div>\n\nend", "| one\n| \n| # two\n|     three\n\nend\n"},
	{"<div><pre>one\n\n```\ntwo\n```\n\n</pre>\n\n*end*", "| one\n| \n| ```\n| two\n| ```\n\nend\n"},

	// Tables.
	{"<table><thead><tr><th>A</th><th>B</th></tr></thead><tr><td>1</td><td></td></tr><tr><td></td><td>2</td><td>3</td></tr></table>x",
		"A \u2502 B\n1 \u2502\n\u2502 2 \u2502 3\n\nx\n"},
	{"<table><tr><td>a<td>b<tr><td>c</table>", "a \u2502 b\nc\n"},
	{"<table><tr><td>\n\n- x\n- y\n\n```\nz\n```\n\n</td><td><table><tr><td>1</td><td>2</td></tr></table></td><td><p>p</p><p>q</p></td></tr></table>",
		"x y z \u2502 1 2 \u2502 p q\n"},
	{"| a | <details><summary>s</summary>t</details> |\n|--|--|\n| x<br>y | <b>z</b> |", "row a/s t\nrow x/y/z\n"},

	// Sections.
	{"<details><summary>A <b>b</b></summary>c</details>d", "<1> A b\n\n{1} c\n\nd\n"},
	{"<details>\n<summary>\n\n## A\n\n</summary>\n\n- b\n\n</details>", "<1> A\n\n{1} \u2022 b\n"},
	{"<details><summary>A</summary>\n\n<details><summary>B</summary>\n\nb\n\n</details>\n\na\n\n</details>", "<1> A\n\n{1} <2> B\n\n{1 2} b\n\n{1} a\n"},
	{"<details><details><summary>B</summary>b</details></details>", "<1> Details\n\n{1} <2> B\n\n{1 2} b\n"},
	{"<details>a</details>\n\n<details></details>\n\n<details><summary> </summary>b</details>", "<1> Details\n\n{1} a\n\n<2> Details\n\n<3> Details\n\n{3} b\n"},
	{"<details>a<summary>S</summary>b</details>", "<1> Details\n\n{1} a\n{1} S\n{1} b\n"},
	{"<details><summary>A</summary>b\n\nc", "<1> A\n\n{1} b\n\n{1} c\n"},
	{"a</details>\n\nb", "a\n\nb\n"},
	{"a <details><summary>s</summary>b</details> c", "a\n\n<1> s\n\n{1} b\n\nc\n"},
	{"- a <details><summary>s</summary>b</details>\n- c", "\u2022 a\n\n  <1> s\n\n{1}   b\n\u2022 c\n"},
	{"<ul><li><details><summary>s</summary>b</details></li></ul>", "\u2022 <1> s\n\n{1}   b\n"},

	// End tags inside Markdown items and quotes, as authors indent them.
	{"<details><summary>s</summary>\n\n- a\n- b\n  </details>\n\n## c\n\nd", "<1> s\n\n{1} \u2022 a\n{1} \u2022 b\n\n## c\n\nd\n"},
	{"<details><summary>s</summary>\n\n- a\n\n  </details>\n\n  b\n- c\n\nd", "<1> s\n\n{1} \u2022 a\n\nb\n\u2022 c\n\nd\n"},
	{"<details><summary>s</summary>\n\n> - a\n>   </details> b\n>\n> c\n\nd", "<1> s\n\n{1} \u258c \u2022 a\n\nb\n\nc\n\nd\n"},
	{"> <details><summary>s</summary>\n>\n> - a\n>   </details>\n>\n> c\n\nd", "\u258c <1> s\n\n{1} \u258c \u2022 a\n\n\u258c c\n\nd\n"},
	{"<details><summary>s</summary>\n\n> [!NOTE]\n> a </details>\n\nd", "<1> s\n\n{1} \u258c Note\n{1} \u258c a\n\nd\n"},
	{"<details><summary>s</summary>\n\n- a </details> <blockquote>b\n- c\n\nd</blockquote>e", "<1> s\n\n{1} \u2022 a\n\n\u258c b\n\u258c \u2022 c\n\n\u258c d\n\ne\n"},
	{"<details><summary>s</summary>\n\n## a </details> b\n\nc", "<1> s\n\n{1} ## a  b\n\nc\n"},
	{"<details><summary>s</summary>\n\n| a </details> |\n|--|\n| b |\n\nc", "<1> s\n\n{1} row a\n{1} row b\n\n{1} c\n"},
	{"<details><summary>s</summary>\n\n- <table><tr><td>a</details>b</table>\n\nc", "<1> s\n\n{1} \u2022 ab\n\n{1} c\n"},
	{"<blockquote>\n\n- a\n  </blockquote>\n\nb", "\u258c \u2022 a\n\nb\n"},
	{"<blockquote>\n\n> a\n> </blockquote>\n\nb", "\u258c \u258c a\n\n\u258c b\n"},
	{"<table>\n  <tr>\n    <td>\n\n- a\n- b\n\n    </td>\n    <td>\n\n- c\n- d\n\n    </td>\n  </tr>\n  <tr><td>x</td><td>y</td></tr>\n</table>\n\ne", "a b \u2502 c d\nx \u2502 y\n\ne\n"},
	{"<table><tr><td>\n\n- a\n    <td>\n\n- b\n  <tr><td>c\n\n- d\n  </table>\n\ne", "a \u2502 b\nc d\n\ne\n"},
	{"<table><tr><td>\n\n- a\n  </td></tr></table>\n\n  b\n- c\n\nd", "a\n\nb\nc\n\nd\n"},
	{"<table><tr><td>\n\n- a </table> b <pre>c\n\n- d </pre>e\n\nf", "a\n\nb\n\n| c\n| \n| - d\n\ne\n\nf\n"},
	{"<table><tr><td>\n\n| a |\n|--|\n| b <td>c |\n| <b> |\n\n</td><td>d</table>", "a b c \u2502 d\n"},
	{"<table><tr><th>\n\n- a\n    <td>b</table>", "a \u2502 b\n"},
	{"<table><tr><td>\n\n- <table><tr></td><td>a</td></tr></table> b\n\n</td><td>c</table>", "a b \u2502 c\n"},
	{"<details><summary>s</summary>\n\n- a </details> <pre>b\n\n- c </pre>d\n\ne", "<1> s\n\n{1} \u2022 a\n\n| b\n| \n| - c\n\nd\n\ne\n"},
	{"<blockquote><details><summary>s</summary>\n\n> a\n> </details></blockquote>b\n\nc", "\u258c <1> s\n\n{1} \u258c \u258c a\n\nb\n\nc\n"},
	{"<blockquote>\n\n- <details><summary>s</summary>\n\n  > a\n  > </details></blockquote>b\n\nc", "\u258c \u2022 <1> s\n\n{1} \u258c   \u258c a\n\nb\n\nc\n"},
	{"> <blockquote>\n>\n> - a\n>   </blockquote>\n>\n> b", "\u258c \u258c \u2022 a\n\n\u258c b\n"},
	{"<details><summary>s</summary>\n\n> [!NOTE]\n> a </details> <blockquote>b\n\nc</blockquote>d", "<1> s\n\n{1} \u258c Note\n{1} \u258c a\n\n\u258c b\n\n\u258c c\n\nd\n"},
	{"<table><tr><td>\n\na</td>\n\n<td>b</td></table>", "a \u2502 b\n"},

	// Nothing may hide what follows.
	{"The <style> element.\n\nSecond\n\n## Third", "The element.\n\nSecond\n\n## Third\n"},
	{"a <style>x</style> b <script>\ny</SCRIPT >c", "a b c\n"},
	{"<div><style>\n\nhidden\n\n- too\n\n</style>shown</div>", "shown\n"},
	{"- <style>a\n- b</style>", "\u2022 a\n\u2022 b\n"}, // the end is in another item
	{"<!-- open\n\nmore <b>x</b> <!-- y", "open more x y\n"},
	{"<? open\n\nmore", "open more\n"},
	{"<div><textarea><b>x</b></textarea><title>a <i>c</i></title></div>", "x\na c\n"},
	{"<div><xmp><b>x</b></xmp><plaintext><b>y</b></div>", "xy\n"},
	{"a\n\n<div unfinished", "a\n\n<div unfinished\n"},

	// The page's own rules.
	{"---\nA: <b>x</b>\n---\nb", "---\n\n## A: x\n\nb\n"},
	{"a[^1]\n\n[^1]: b <i>c</i>\n[^2]: unused", "a[1]\n\n[1] b c\n\nkind 7 [^2]: unused\n"},
	// Footnotes of all kinds, and where they are written.
	{"a[^1]\n\n[^1]: see\n\n    - x\n    - y", "a[1]\n\n[1] see\n\n  \u2022 x\n  \u2022 y\n"},
	{"a[^1]\n\n[^1]: see\n\n    ```\n    x\n    ```\n\nb", "a[1]\n\n[1] see\n\n  | x\n\nb\n"},
	{"a[^1]\n\n[^1]: see\n\n    > x\n\nb", "a[1]\n\n[1] see\n\n  \u258c x\n\nb\n"},
	{"a[^1]\n\n[^1]: see\n\n    <p>x</p>\n\nb", "a[1]\n\n[1] see\n\n  x\n\nb\n"},
	{"a[^1]\n\n[^1]: b\n\nc <style>x</style>d", "a[1]\n\n[1] b\n\nc d\n"},
	{"a[^1]\n\n<div><style>\n\n[^1]: b\n\n</style>c</div>", "a[1]\n\nc\n"},
	{"<details><summary>s</summary>\n\nt[^1]\n\n[^1]: n\n\n[^2]: unused\n\nmore\n\n</details>\n\nend", "<1> s\n\n{1} t[1]\n\n{1} [1] n\n\n{1} kind 7 [^2]: unused\n\n{1} more\n\nend\n"},
	{"x[^1][^2]\n\n<details><summary>s</summary>t</details>\n\n[^1]: a\n\n    <details><summary>u</summary>b</details>\n\nmore\n\n[^2]: c", "x[1][2]\n\n<1> s\n\n{1} t\n\n[1] a\n\n  <2> u\n\n{2}   b\n\nmore\n\n[2] c\n"},
	{"<details><summary>s</summary>\n\nt[^1]\n\n[^1]: n", "<1> s\n\n{1} t[1]\n\n{1} [1] n\n"},
	{"- <details><summary>s</summary>t[^1]\n\n  [^1]: n\n\nend", "\u2022 <1> s\n\n{1}   t[^1]\n\nkind 7   [^1]: n\n\nend\n"},
	{"<details>\n\n[^1]: n\n\n<summary>s</summary>\n\nt[^1]\n\n</details>", "[1] n\n\n<1> s\n\n{1} t[1]\n"},
	{"<table><tr><td>a\n\n[^1]: unused\n\n- b\n\nc\n\n</td></tr></table>", "a b c\n\nkind 7 [^1]: unused\n"},
	{"<table><tr><td>\n\na\n===\n\n```\nb\n```\n\n| c |\n|--|\n\n-\n\n***\n\n</td></tr></table>", "a b c\n"},

	{"a[^1]\n\n[^1]: see <pre>x\n\n    y</pre>\n\n<div>z</div>", "a[1]\n\n[1] see\n\n  | x\n  | \n  | y\n\nz\n"},
	{"a[^1]\n\n[^1]: b\n\n<ul><li>c<li>", "a[1]\n\n[1] b\n\n\u2022 c\n"},
	{"a[^1]\n\n[^1]: see\n\n    <script>\n    x\n    </script>\n\nb", "a[1]\n\n[1] see\n\nb\n"},

	// <pre> in the middle of Markdown.
	{"- <div><pre>a\n\n\tb</pre></div>", "\u2022 | a\n  | \n  | b\n"},
	{"> <div><pre>a\n>\n> b\n   c</pre></div>", "\u258c | a\n\u258c | \n\u258c | b\n\u258c |    c\n"},
	{"- <div><pre>a\n\n  <i><style>\n\n  </style>    b</pre></div>", "\u2022 | a\n  | \n  |     b\n"},
	{"Intro.\n\n- item\n\nOut: <pre>one\n\ntwo</pre>\n\nEnd.", "Intro.\n\n\u2022 item\n\nOut:\n\n| one\n| \n| two\n\nEnd.\n"},
	{"- log <pre>one\n\n  two\n    three</pre>\n- b", "\u2022 log\n\n  | one\n  | \n  | two\n  |   three\n\u2022 b\n"},
	{"> <div><pre>a\n>\n> b\n>   c\n> </pre></div>\n\nd", "\u258c | a\n\u258c | \n\u258c | b\n\u258c |   c\n\nd\n"},
	{"> - <div><pre>a\n>\n>   > b\n>\n>       c\n>   </pre></div>", "\u258c \u2022 | a\n\u258c   | \n\u258c   | > b\n\u258c   | \n\u258c   |     c\n"},

	// All of an alert has its bar, and nothing after it.
	{"> [!NOTE]\n> <ul><li>a<li>b\n\nz", "\u258c Note\n\n\u258c \u2022 a\n\u258c \u2022 b\n\nz\n"},
	{"> [!TIP]\n>\n> <div>a</div> b\n\nz", "\u258c Tip\n\n\u258c a\n\u258c b\n\nz\n"},
	{"> [!NOTE]\n>\n> <p>a", "\u258c Note\n\n\u258c a\n"},
	{"> [!NOTE]\n> x <details><summary>s</summary>y</details>\n\nz", "\u258c Note\n\u258c x\n\n\u258c <1> s\n\n{1} \u258c y\n\nz\n"},

	// An end tag in code or in a comment is no end.
	{"a <script> b.\n\nc\n\n```html\n<script src=x></script>\n```\n\nd", "a b.\n\nc\n\n| <script src=x></script>\n\nd\n"},
	{"a <style> b, not `</style>` c", "a b, not </style> c\n"},
	{"a <style> b `</style>` c</style> d", "a d\n"},
	{"a <style> b\n\n<!-- </style> -->\n\nc <!-- </style> --> d", "a b\n\nc d\n"},
	{"<div><style>\n<!--\n</style>\n-->\n</div>\n\nc", "c\n"},
	{"<details><summary>s</summary>\n\na <style>\n\n</details>\n\n    </style>\n\nb", "<1> s\n\n{1} a\n\n| </style>\n\nb\n"},
	{"<script>for(i=0;i<n;i++){}</script>a\n\n*b <style>x</style>c*", "a\n\nb c\n"},

	{"a </style> b <style>c</style> d", "a b d\n"},
	{"a <style> b\n\n<!-- c\n</style> d", "a b\n\nc d\n"},
	{"a[^1]\n\n[^1]: b <style>x</style>c\n\nd <style>y</style>e", "a[1]\n\n[1] b c\n\nd e\n"},
	{"a <style>\n\n- b\n- c </style> d", "a\n\n\u2022 d\n"},

	// What stands apart in a browser does not run together.
	{"<table>\n<tr>\n<td>\n\na\n\n<img src=x alt=\"b\">\n\n</td>\n<td>\n\n## c\n\n<!-- d -->e\n\n</td>\n</tr>\n</table>", "a Image: b \u2502 c e\n"},
	{"<details><summary>\n\n**a**\n\n<img src=x alt=b>\n\n</summary>c</details>", "<1> a Image: b\n\n{1} c\n"},
	{"<img src=x alt=a><img src=x alt=b>![c](x)![d](x) (![e](x))", "Image: a Image: b Image: c Image: d (Image: e)\n"},

	// Line breaks stay after a space too.
	{"a <br>b", "a /b\n"},
	{"a<br> b", "a/b\n"},
	{"<p>a\n<br>\nb</p>", "a /b\n"},
	{"a <!-- c -->\nb <img src=x>\nc", "a /b /c\n"},
	{"- a <br>b", "\u2022 a /b\n"},

	// Markdown goes on after </pre>.
	{"a <pre>b\n\n**c**\n</pre> d **e** [f](http://g)\n\n*h*", "a\n\n| b\n| \n| **c**\n\nd e f\n\nh\n"},
	{"<div><pre>a\n\n- b\n- c</pre> *d*\n- *e*\n\n***\n\n</div>", "| a\n| \n| - b\n| - c\n\n\u2022 d\n\u2022 e\n\n---\n"},
	{"<div><pre>a\n\n> [!NOTE]\n> b</pre> *c*\n\n</div>", "| a\n| \n| > [!NOTE]\n| > b\n\n\u258c c\n"},
	{"<div><pre>a\n\n| b |\n|--|\n| c</pre> *d* |\n| e |", "| a\n| \n| | b |\n| |--|\n| | c\n\n*d* | | e |\n"},
	{"x[^1]\n\n<div><details><summary>s</summary><pre>a\n\n[^1]: b </details>c</pre> d\n\n    e\n\nf", "x[1]\n\n<1> s\n\n{1} | a\n{1} | \n{1} | [^1]: b\n\nc\n\n[1] d\n\n  e\n\nf\n"},
	{"<div><pre>a\n\n`</pre>` *b*", "| a\n| \n| `\n\n` *b*\n"},

	{"<style>x</style> \u0130", "\u0130\n"},
	{"<style>a</styles>b</STYLE >c \xff", "c \xff\n"},
	{"  - a\n  - b", "\u2022 a\n\u2022 b\n"},
	{"<!-- only a comment -->\n\n<br>\n\n<div></div>", ""},
	{"", ""},
}

func TestDescribe(t *testing.T) {
	t.Setenv("NO_COLOR", "") // deterministic description styling
	for _, x := range described {
		if got := outline(Describe([]byte(x.src))); got != x.want {
			t.Errorf("%q gives\n%s\nnot\n%s", x.src, got, x.want)
		}
	}
	d := Describe([]byte("x <b>a</b><i>b</i> <h2>c</h2><table><tr><th>d</table>"))
	var got []string
	for i := range d.Parts {
		p := &d.Parts[i]
		for k, s := range p.Spans {
			end := len(p.Text)
			if k+1 < len(p.Spans) {
				end = int(p.Spans[k+1].Off)
			}
			got = append(got, fmt.Sprint(strings.TrimSpace(p.Text[s.Off:end]), s.St))
		}
	}
	if s := strings.Join(got, " "); s != fmt.Sprint("x0 a", Bold, " b", Italic, " c", Bold|Accent, " d", Bold) {
		t.Error(s)
	}
}

// truth gives the words of a description as a browser would show them, with
// the signs that inloop adds.
func truth(t *testing.T, src string) []string {
	var b bytes.Buffer
	md := goldmark.New(goldmark.WithExtensions(extension.GFM), goldmark.WithRendererOptions(markup.WithUnsafe(), markup.WithHardWraps()))
	if err := md.Convert([]byte(src), &b); err != nil {
		t.Fatal(err)
	}
	ns, err := html.ParseFragment(&b, &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			out.WriteString(n.Data)
		}
		sign := ""
		_, block := blocks[n.Data]
		if n.Type == html.ElementNode {
			switch n.Data {
			case "br":
				block = true
			case "del", "s":
				sign = "~~"
			case "img":
				for _, a := range n.Attr {
					if a.Key == "alt" && a.Val != "" {
						out.WriteString("Image: " + a.Val)
					}
				}
			}
			if block {
				sign = " "
			}
		}
		out.WriteString(sign)
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		out.WriteString(sign)
	}
	for _, n := range ns {
		walk(n)
	}
	return words(out.String())
}

var word = regexp.MustCompile(`w\d+|link|pic|Image:|\S`)

// words sorts the words of a text, without signs that only one side has.
// Whether two of them touch is for the other tests.
func words(s string) []string {
	ws := word.FindAllString(strings.NewReplacer("\u2502", " ", "~~", "", "Details", " ").Replace(s), -1)
	slices.Sort(ws)
	return ws
}

func rowsText(d *Doc, w int) string {
	var b strings.Builder
	l := d.Layout(w, noDrawing)
	for _, x := range l.All {
		p := &d.Parts[x.Part]
		for _, g := range x.Segs {
			if g.S == "" {
				b.WriteString(l.Shown(p)[g.From:g.To] + " ")
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

// sound checks what must hold for every description.
func sound(t *testing.T, src string) {
	t.Helper()
	d := Describe([]byte(src))
	for i := range d.Parts {
		p := &d.Parts[i]
		if p.From < 0 || p.To <= p.From || int(p.To) > len(d.Starts) || i > 0 && p.From < d.Parts[i-1].From {
			t.Fatalf("%q: part %d is on lines %d to %d", src, i, p.From, p.To)
		}
		if len(p.Spans) == 0 || p.Spans[0].Off != 0 {
			t.Fatalf("%q: part %d has spans %v", src, i, p.Spans)
		}
		if p.Kind == Block && strings.Contains(p.Text, "\n") {
			t.Fatalf("%q: two lines in a row of code", src)
		}
		if len(p.First) > deepest+1 || len(p.Sects) > deepest {
			t.Fatalf("%q: part %d is %d deep", src, i, len(p.First))
		}
		if i > 0 { // sections contain each other completely or not at all
			a, b := d.Parts[i-1].Sects, p.Sects
			n := 0
			for n < min(len(a), len(b)) && a[n] == b[n] {
				n++
			}
			for _, s := range b[n:] {
				if d.Parts[i-1].Title != s {
					t.Fatalf("%q: section %d goes on in part %d", src, s, i)
				}
			}
		}
	}
	for _, w := range []int{12, 40, 100} {
		last := int32(-1)
		for i, l := range d.Layout(w, noDrawing).All {
			if l.Src < last {
				t.Fatalf("%q: row %d goes back from %d to %d", src, i, last, l.Src)
			}
			last = l.Src
		}
	}
	d.Fold(40, func(int32) bool { return false }, noDrawing)
}

func TestDescribeKeepsWords(t *testing.T) {
	t.Setenv("NO_COLOR", "") // compare visible words, without terminal code markers
	tags := strings.Fields("b strong i em del s code kbd a span sub h1 h2 h3 p div ul ol li blockquote table tr td th details summary foo center")
	marks := []string{"\n", "\n\n", "\n\n", "\n- ", "\n  ", "\n> ", "\n# ", "\n1. ", " **", "** ", "`", " | ", "\n\n| a | b |\n|--|--|\n| ", "<br>", "<hr>", "<!-- c -->", "&amp;", "&lt;b&gt;", "\\*",
		"<img alt=pic>", "![pic](x)", "[link](y)", "\n```\n", "\n\n    ", "\\", " ", " "}
	for seed := range int64(5000) {
		r := rand.New(rand.NewSource(seed))
		var b strings.Builder
		for i := range 3 + r.Intn(25) {
			switch r.Intn(5) {
			case 0, 1:
				fmt.Fprintf(&b, "w%d", i)
			case 2:
				b.WriteString(marks[r.Intn(len(marks))])
			case 3:
				b.WriteString("<" + tags[r.Intn(len(tags))] + ">")
			case 4:
				b.WriteString("</" + tags[r.Intn(len(tags))] + ">")
			}
		}
		src := b.String()
		sound(t, src)
		if slices.ContainsFunc(Describe([]byte(src)).Parts, func(p Part) bool { return p.Kind == Source && p.Table > 0 }) {
			continue // more cells than the table has columns: a browser leaves them out, and inloop does not
		}
		if got, want := words(rowsText(Describe([]byte(src)), 1<<20)), truth(t, src); !slices.Equal(got, want) {
			t.Fatalf("seed %d: %q\n%s\nshows %q\nnot   %q", seed, src, outline(Describe([]byte(src))), got, want)
		}
	}
	for _, x := range described {
		sound(t, x.src)
	}
}

// Footnotes and <pre> mean something else to a browser than to inloop, so here each
// word must only be there as often as it was typed.
func TestDescribeKeepsNotesAndCode(t *testing.T) {
	marks := []string{"\n", "\n\n", "\n\n", "\n\n- ", "\n\n> ", "\n\n    ", "\n> ", "\n  ", "[^1]", "[^2]", "\n\n[^1]: ", "\n\n[^2]: ", "\n\n[^3]: ", "\n\n    - ", "\n\n    > ", "\n\n    ```\n    ", "\n```\n", "\n> [!NOTE]\n> ",
		"\n\n<div>", "<pre>", "<pre>", "</pre>", "</pre>", "<details>", "<details><summary>", "</summary>", "</details>", "<ul><li>", "</ul>", "<table><tr><td>", "</table>", "<p>", "<blockquote>", "</blockquote>"}
	for seed := range int64(5000) {
		r := rand.New(rand.NewSource(seed))
		var b strings.Builder
		var want []string
		for i := range 3 + r.Intn(25) {
			w := fmt.Sprintf("w%d", i)
			b.WriteString(marks[r.Intn(len(marks))] + w + " ")
			want = append(want, w)
		}
		src := b.String()
		sound(t, src)
		got := typedWord.FindAllString(rowsText(Describe([]byte(src)), 1<<20), -1)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("seed %d: %q\n%s\nshows %q\nnot   %q", seed, src, outline(Describe([]byte(src))), got, want)
		}
	}
}

var typedWord = regexp.MustCompile(`w\d+`)

// Each word is in as many sections as in a browser.
func TestDescribeKeepsSections(t *testing.T) {
	marks := []string{" ", "\n\n", "\n\n- ", "\n- ", "\n\n> ", "\n> ", "\n\n  ", "\n  ", "\n>\n> ", "\n>\n>   ", "\n\n    ", "\n\n1. ", "\n\n## ", "</details>", " </details>\n", "\n</details>\n\n", "\n  </details>\n\n", "\n\n  </details>\n\n",
		"\n\n<details>", "\n\n<details>\n\n", "\n  <details>\n\n", "\n> <details>"}
	for seed := range int64(5000) {
		r := rand.New(rand.NewSource(seed))
		var b strings.Builder
		for i := range 3 + r.Intn(20) {
			fmt.Fprintf(&b, "w%d%s", i, marks[r.Intn(len(marks))])
		}
		src := b.String()
		sound(t, src)
		var out bytes.Buffer
		goldmark.New(goldmark.WithRendererOptions(markup.WithUnsafe())).Convert([]byte(src), &out)
		ns, err := html.ParseFragment(&out, &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
		if err != nil {
			t.Fatal(err)
		}
		got, want := map[string]int{}, map[string]int{}
		var walk func(n *html.Node, deep int)
		walk = func(n *html.Node, deep int) {
			for _, w := range typedWord.FindAllString(n.Data, -1) {
				want[w] = deep
			}
			if n.Data == "details" {
				deep++
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, deep)
			}
		}
		for _, n := range ns {
			walk(n, 0)
		}
		heads := map[string]bool{} // a section cannot end within a heading
		for _, p := range Describe([]byte(src)).Parts {
			for _, w := range typedWord.FindAllString(p.Text, -1) {
				got[w], heads[w] = len(p.Sects), p.Kind == Heading
			}
		}
		for w, n := range want {
			if g, ok := got[w]; !ok || g != n && !(heads[w] && g > n) {
				t.Fatalf("seed %d: %q\n%s\n%s is in %d sections, not %d", seed, src, outline(Describe([]byte(src))), w, g, n)
			}
		}
	}
}

// The lines of a paragraph are those that a browser shows.
func TestDescribeKeepsLines(t *testing.T) {
	marks := []string{" ", " ", "\n", " \n", "<br>", " <br>", "<br> ", " <br> ", "<br>\n", " <br>\n", "\n<br>", "<!-- c -->", " <!-- c -->\n", "<img src=x>", " <img src=x>\n", "<b>", " </b>", " <b> ", "</b>\n", "&amp;", "\\\n", "  \n"}
	around := [][2]string{{"", ""}, {"- ", ""}, {"<div>\n", "\n</div>"}, {"<p>", "</p>"}, {"<ul>\n<li>", "</li>\n</ul>"}, {"> ", ""}}
	for seed := range int64(5000) {
		r := rand.New(rand.NewSource(seed))
		a := around[r.Intn(len(around))]
		var b strings.Builder
		b.WriteString(a[0])
		for i := range 2 + r.Intn(10) {
			fmt.Fprintf(&b, "w%d", i)
			b.WriteString(marks[r.Intn(len(marks))])
		}
		b.WriteString("w" + a[1])
		src := b.String()
		var out bytes.Buffer
		goldmark.New(goldmark.WithRendererOptions(markup.WithUnsafe(), markup.WithHardWraps())).Convert([]byte(src), &out)
		ns, err := html.ParseFragment(strings.NewReader(out.String()), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
		if err != nil {
			t.Fatal(err)
		}
		var want strings.Builder
		var walk func(n *html.Node)
		walk = func(n *html.Node) {
			if n.Type == html.TextNode {
				want.WriteString(strings.ReplaceAll(n.Data, "\n", " "))
			} else if n.Data == "br" {
				want.WriteString("\n")
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
		}
		for _, n := range ns {
			walk(n)
		}
		got := ""
		for _, p := range Describe([]byte(src)).Parts {
			got += p.Text + "\n"
		}
		if g, w := lines(got), lines(want.String()); g != w {
			t.Fatalf("seed %d: %q shows\n%s\nnot\n%s", seed, src, g, w)
		}
	}
}

// lines leaves out space that nobody sees.
func lines(s string) string {
	var ls []string
	for _, l := range strings.Split(s, "\n") {
		ls = append(ls, strings.Join(strings.Fields(l), " "))
	}
	return strings.Trim(strings.Join(ls, "\n"), "\n")
}

// A description of the greatest length that GitHub allows must stay small.
func TestDescribeLimits(t *testing.T) {
	const n = 1 << 16
	for _, u := range []string{"<blockquote>x", "<ul><li>x", "<ul><li>x\n\n", "<li>", "<details>x", "<details>", "<details><summary>", "<b>x", "x <b>", "</b>", "<table><tr><td>x", "<td>",
		"<ol>", "<dl>", "<ul>", "<ol><p>", "<ol><td>", "<pre>\n\n> ", "[^1]", "\n\n[^1]: <details>x", "<style></styles>",
		"<!--", "<!x", "<?", "<style>", "<title>", "<pre>\n\n", "<p>a", "&", "> <p>a\n"} {
		for _, before := range []string{"", strings.Repeat(">", 2000), strings.Repeat("- ", 500), strings.Repeat("<b>", 9000)} {
			if race && before != "" {
				continue // slow with the detector. "make test" does them all
			}
			src := before + strings.Repeat(u, (n-len(before))/len(u))
			start := time.Now()
			d := Describe([]byte(src))
			var b bytes.Buffer
			gob.NewEncoder(&b).Encode(d)
			d.Layout(80, noDrawing)
			if s := time.Since(start); s > Limit && !race || b.Len() > 20<<20 {
				t.Errorf("%q after %d bytes: %v, %d bytes", u, len(before), s, b.Len())
			}
		}
	}
}
