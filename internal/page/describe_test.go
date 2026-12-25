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
	{"<!-- only a comment -->\n\n<br>\n\n<div></div>", ""},
	{"", ""},
}

func TestDescribe(t *testing.T) {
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
// the signs that zm adds.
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
			continue // more cells than the table has columns: a browser leaves them out, and zm does not
		}
		if got, want := words(rowsText(Describe([]byte(src)), 1<<20)), truth(t, src); !slices.Equal(got, want) {
			t.Fatalf("seed %d: %q\n%s\nshows %q\nnot   %q", seed, src, outline(Describe([]byte(src))), got, want)
		}
	}
	for _, x := range described {
		sound(t, x.src)
	}
}

// A description of the greatest length that GitHub allows must stay small.
func TestDescribeLimits(t *testing.T) {
	const n = 1 << 16
	for _, u := range []string{"<blockquote>x", "<ul><li>x", "<ul><li>x\n\n", "<li>", "<details>x", "<details>", "<details><summary>", "<b>x", "x <b>", "</b>", "<table><tr><td>x", "<td>",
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
			if s := time.Since(start); s > limit && !race || b.Len() > 20<<20 {
				t.Errorf("%q after %d bytes: %v, %d bytes", u, len(before), s, b.Len())
			}
		}
	}
}
