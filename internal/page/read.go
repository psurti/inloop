// Package page turns Markdown into the rows of a finished page. Every row
// knows where in the source its text begins.
package page

import (
	"bytes"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Style says how a piece of text looks. The view chooses the colours.
type Style uint16

const (
	Bold Style = 1 << iota
	Italic
	Strike
	Code   // inside a line of text
	Dim    // addresses, HTML and other things around the text
	Accent // headings and references
	Warn
	Link // the text of a link
	Tip  // with Accent: a box with a tip
	Key  // with Accent: a box with something important
	Care // with Warn: a box that asks for caution
)

type Kind uint8

const (
	Text    Kind = iota // a paragraph, or the text of a list item
	Heading             // Level says which
	Row                 // of a table
	Block               // one line of a code block
	Diagram
	HTML
	Rule   // a divider line
	Source // shown as it was typed, because it has no other form
)

// Span gives the style and the source position of the text from Off to the
// next span.
type Span struct {
	Off, Src int32
	St       Style
	Fixed    bool // all of it stands for the byte at Src, such as an address
}

type Piece struct {
	S  string
	St Style
}

// Part is the smallest piece of a page that is marked and copied on its own.
type Part struct {
	Kind         Kind
	Level        uint8
	From, To     int32 // source lines, counted from 0; To is one past the end
	Text         string
	Spans        []Span
	First, Rest  []Piece // what stands before the first row, and before the others
	Before       []Piece // what stands before the blank row above
	Gap          bool    // a blank row comes first
	Lang         string
	Bare         bool     // code without fences
	Outer        [2]int32 // lines of the whole code block, with its fences
	Table        int32    // the same for all rows of one table, or 0
	Cells        []int32  // where each cell ends in Text
	Align        []uint8  // on the first row of a table
	Raw          string   // a table row as it was typed
	Sects        []int32  // the sections of a description around it
	Title        int32    // the section that this is the title of, or 0
	gap          gap
	top, blocked int32
}

const (
	Left = iota
	Right
	Centre
)

// Doc is one version of a Markdown file, or a description.
type Doc struct {
	Parts     []Part
	Starts    []int32 // where each source line starts
	Size      int32
	Described bool
}

// box is a list item, quote or footnote around other blocks.
type box struct {
	first, rest Piece
	used        bool
}

type reader struct {
	Doc
	src    []byte // the whole text
	body   []byte // without what stands before the Markdown
	base   int    // where body starts
	known  []bool // lines that a part covers, or that only hold symbols
	boxes  []box
	refs   map[int]string
	tables int32
	mono   bool
	web    *web // only in a description
}

var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM, extension.Footnote))

// Read finds the parts of a document. Its lines must end in "\n" only. It can
// take very long, and cannot be stopped: see Helper.
func Read(src []byte) *Doc { return newReader(src).read() }

func newReader(src []byte) *reader {
	r := &reader{src: src, refs: map[int]string{}, mono: os.Getenv("NO_COLOR") != ""}
	r.Size = int32(len(src))
	for i := 0; i < len(src); {
		r.Starts = append(r.Starts, int32(i))
		n := bytes.IndexByte(src[i:], '\n')
		if n < 0 {
			break
		}
		i += n + 1
	}
	r.known = make([]bool, len(r.Starts))
	r.base = len(src) - len(bytes.TrimPrefix(src, []byte("\ufeff")))
	return r
}

func (r *reader) read() *Doc {
	if r.web == nil {
		r.settings()
	}
	r.body = r.src[r.base:]
	if r.web != nil {
		r.web.limit = len(r.body)
	}
	root := markdown.Parser().Parse(text.NewReader(r.body))
	ast.Walk(root, func(n ast.Node, in bool) (ast.WalkStatus, error) {
		if f, ok := n.(*east.Footnote); ok && in {
			r.refs[f.Index] = string(f.Ref)
		}
		if in && n.Type() == ast.TypeInline {
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
	if r.web != nil {
		r.findEnds(root)
	}
	top := int32(0)
	for n := root.FirstChild(); n != nil; n = n.NextSibling() {
		if l, ok := n.(*east.FootnoteList); ok {
			if r.web != nil {
				r.web.pos = len(r.body)
				r.closeTo(0)
				r.flush()
			}
			for c := l.FirstChild(); c != nil; c = c.NextSibling() {
				top++
				leave := r.note(max(0, c.Pos()))
				r.block(c, top)
				leave()
			}
			continue
		}
		top++
		r.block(n, top)
	}
	if r.web != nil {
		r.web.pos = len(r.body)
		r.closeTo(0)
		r.flush()
	}
	r.leftovers()
	sort.SliceStable(r.Parts, func(i, j int) bool { return r.Parts[i].From < r.Parts[j].From })
	for i := range r.Parts {
		p := &r.Parts[i]
		if i == 0 || p.blocked != 0 {
			p.Gap = false
			continue
		}
		last := &r.Parts[i-1]
		p.Gap = p.top != last.top || r.blank(int(p.Outer[0])-1) && (r.web == nil || last.Outer[1] < p.Outer[0])
		if p.gap != gapAsRead {
			p.Gap = p.gap == gapYes
		}
	}
	return &r.Doc
}

// settings takes out what tools such as site builders keep between two lines
// of "---" at the start.
func (r *reader) settings() {
	line := func(i int) string { return strings.TrimRight(r.line(i), " \t") }
	if len(r.Starts) < 2 || strings.TrimPrefix(line(0), "\ufeff") != "---" {
		return
	}
	for i := 1; i < len(r.Starts); i++ {
		if s := line(i); s != "---" && s != "..." {
			continue
		}
		if i == 1 || strings.TrimSpace(line(1)) == "" { // two divider lines
			return
		}
		out := [2]int32{0, int32(i + 1)}
		for k := 1; k < i; k++ {
			at := int(r.Starts[k])
			r.emit(Part{Kind: Block, From: int32(k), To: int32(k + 1), Text: r.line(k), Spans: []Span{{Src: int32(at)}}, Lang: "yaml", Outer: out}, 0, k > 1)
		}
		r.know(0, i+1)
		r.base = len(r.src)
		if i+1 < len(r.Starts) {
			r.base = int(r.Starts[i+1])
		}
		return
	}
}

// line gives a source line without its ending.
func (r *reader) line(i int) string {
	end := len(r.src)
	if i+1 < len(r.Starts) {
		end = int(r.Starts[i+1]) - 1
	}
	return strings.TrimSuffix(string(r.src[r.Starts[i]:end]), "\n")
}

// LineAt finds the source line of a byte.
func (d *Doc) LineAt(at int32) int32 {
	return int32(max(0, sort.Search(len(d.Starts), func(i int) bool { return d.Starts[i] > at })-1))
}

// lineOf finds the line of a position in the body.
func (r *reader) lineOf(pos int) int { return int(r.LineAt(int32(pos + r.base))) }

// blank is true for a line that holds nothing but the bars of a quote.
func (r *reader) blank(i int) bool {
	return i >= 0 && i < len(r.Starts) && strings.Trim(r.line(i), "> \t") == ""
}

func (r *reader) know(from, to int) {
	for i := max(0, from); i < min(to, len(r.known)); i++ {
		r.known[i] = true
	}
}

func (r *reader) emit(p Part, top int32, follows bool) {
	if r.web != nil {
		if p.Kind == Heading && strings.TrimSpace(p.Text) == "" {
			return
		}
		r.webPart(&p)
	}
	p.top = top
	if follows {
		p.blocked = 1
	}
	if p.Outer[1] == 0 {
		p.Outer = [2]int32{p.From, p.To}
	}
	fresh := false
	for i := range r.boxes {
		b := &r.boxes[i]
		if b.used {
			p.First = append(p.First, b.rest)
			if !fresh {
				p.Before = append(p.Before, b.rest)
			}
		} else {
			p.First = append(p.First, b.first)
			b.used, fresh = true, true
		}
		p.Rest = append(p.Rest, b.rest)
	}
	if r.web == nil || p.To == p.From+1 { // otherwise its blocks have done so, and a footnote can stand between them
		r.know(int(p.From), int(p.To))
	}
	r.Parts = append(r.Parts, p)
}

func (r *reader) inside(b box, n ast.Node, top int32) {
	if r.web != nil {
		if _, ok := n.(*ast.ListItem); ok && r.web.cur().pre { // opened in the item before
			r.block(n, top)
			return
		}
		limit := r.endOf(n)
		first := r.lineOf(max(0, n.Pos()))
		if r.web.skip >= limit && r.web.skip > r.startOf(n) {
			r.know(first, r.lineOf(limit-1)+1)
			return
		}
		leave := r.enter(n, limit)
		r.know(first, first+1) // its sign can stand alone
		if len(r.boxes) >= deepest {
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				r.block(c, top)
			}
			leave()
			return
		}
		r.boxes = append(r.boxes, b)
		own := len(r.boxes)
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			r.block(c, top)
		}
		if !leave() {
			return
		}
		r.web.gap = gapAsRead
		if !r.boxes[own-1].used && r.web.skip <= r.startOf(n) {
			r.emit(Part{From: int32(first), To: int32(first + 1), Spans: []Span{{Src: r.Starts[first]}}}, top, false)
		}
		r.boxes = r.boxes[:own-1]
		return
	}
	r.boxes = append(r.boxes, b)
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		r.block(c, top)
	}
	if last := &r.boxes[len(r.boxes)-1]; !last.used { // an empty item
		l := r.lineOf(max(0, n.Pos()))
		r.emit(Part{From: int32(l), To: int32(l + 1), Spans: []Span{{Src: r.Starts[l]}}}, top, false)
	}
	r.boxes = r.boxes[:len(r.boxes)-1]
}

// extent gives the source lines of a block's text.
func (r *reader) extent(n ast.Node) (from, to int) {
	if l := n.Lines(); l != nil && l.Len() > 0 {
		return r.lineOf(l.At(0).Start), r.lineOf(max(l.At(0).Start, l.At(l.Len()-1).Stop-1)) + 1
	}
	from = r.lineOf(max(0, n.Pos()))
	return from, from + 1
}

func (r *reader) block(n ast.Node, top int32) {
	if r.web != nil {
		if r.webBlock(n, top) {
			return
		}
		defer func(limit int) {
			r.web.limit = limit
			if later := r.web.later; len(later) > 0 {
				r.web.later = nil
				for _, name := range later {
					r.end(name, r.web.pos)
				}
			}
		}(r.web.limit)
		r.web.limit = r.endOf(n)
	}
	switch n := n.(type) {
	case *ast.Heading:
		from, to := r.extent(n)
		if n.Lines().Len() > 0 {
			at := n.Lines().At(0).Start + r.base
			if !bytes.ContainsRune(r.src[r.Starts[from]:at], '#') { // underlined
				to++
			}
		}
		p := r.inline(n, Part{Kind: Heading, Level: uint8(n.Level), From: int32(from), To: int32(min(to, len(r.Starts)))}, Bold|Accent)
		r.emit(p, top, false)
	case *ast.Paragraph, *ast.TextBlock:
		if n.ChildCount() == 0 {
			return
		}
		from, to := r.extent(n)
		r.emit(r.inline(n, Part{From: int32(from), To: int32(to)}, 0), top, false)
	case *ast.List:
		depth := 0
		for p := n.Parent(); p != nil; p = p.Parent() {
			if l, ok := p.(*ast.List); ok && !l.IsOrdered() {
				depth++
			}
		}
		i := n.Start
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			s := []string{"\u2022 ", "\u25e6 ", "\u25aa "}[min(depth, 2)]
			if n.IsOrdered() {
				s = strconv.Itoa(i) + string(rune(n.Marker)) + " "
				i++
			}
			r.inside(box{first: Piece{s, Accent}, rest: Piece{strings.Repeat(" ", len([]rune(s))), 0}}, c, top)
		}
	case *ast.Blockquote:
		r.quote(n, top)
	case *ast.FencedCodeBlock:
		r.code(n, string(n.Language(r.body)), true, top)
	case *ast.CodeBlock:
		r.code(n, "", false, top)
	case *ast.HTMLBlock:
		from, to := r.extent(n)
		if n.HasClosure() {
			to = max(to, r.lineOf(n.ClosureLine.Start)+1)
			if n.Lines().Len() == 0 {
				from = r.lineOf(n.ClosureLine.Start)
			}
		}
		for to > from+1 && r.blank(to-1) {
			to--
		}
		r.typed(HTML, from, to, top)
	case *ast.ThematicBreak:
		l := r.lineOf(max(0, n.Pos()))
		r.emit(Part{Kind: Rule, From: int32(l), To: int32(l + 1), Spans: []Span{{Src: r.Starts[l]}}}, top, false)
	case *ast.LinkReferenceDefinition:
		from, to := r.extent(n)
		r.know(from, to)
	case *east.Table:
		r.table(n, top)
	case *east.Footnote:
		s := "[" + string(n.Ref) + "] "
		r.inside(box{first: Piece{s, Accent}, rest: Piece{"  ", 0}}, n, top)
	default:
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			r.block(c, top)
		}
	}
}

// typed emits lines as they are in the source.
func (r *reader) typed(k Kind, from, to int, top int32) {
	p := Part{Kind: k, From: int32(from), To: int32(to)}
	var b strings.Builder
	for i := from; i < to; i++ {
		if i > from {
			b.WriteByte('\n')
		}
		p.Spans = append(p.Spans, Span{Off: int32(b.Len()), Src: r.Starts[i], St: Dim})
		b.WriteString(r.line(i))
	}
	p.Text = b.String()
	r.emit(p, top, false)
}

var alerts = map[string]Piece{
	"[!NOTE]": {"Note", Accent}, "[!TIP]": {"Tip", Accent | Tip}, "[!IMPORTANT]": {"Important", Accent | Key},
	"[!WARNING]": {"Warning", Warn}, "[!CAUTION]": {"Caution", Warn | Care},
}

func (r *reader) quote(n *ast.Blockquote, top int32) {
	bar := Piece{"\u258c ", Dim}
	if p, ok := n.FirstChild().(*ast.Paragraph); ok && p.Lines().Len() > 0 {
		s := p.Lines().At(0)
		if a, ok := alerts[strings.ToUpper(strings.TrimSpace(string(s.Value(r.body))))]; ok && (r.web == nil || r.web.skip <= s.Start) {
			bar.St = a.St
			leave := func() bool { return true }
			if r.web != nil {
				if len(r.boxes) >= deepest {
					r.inside(box{}, n, top)
					return
				}
				leave = r.enter(n, r.endOf(n))
			}
			own := len(r.boxes)
			r.boxes = append(r.boxes, box{first: bar, rest: bar})
			l := r.lineOf(s.Start)
			r.emit(Part{From: int32(l), To: int32(l + 1), Text: a.S, Spans: []Span{{Src: int32(s.Start + r.base), St: a.St | Bold}}}, top, false)
			if p.Lines().Len() > 1 && r.web != nil {
				r.web.skip = max(r.web.skip, p.Lines().At(1).Start) // the line that names the kind
				r.block(p, top)
			} else if p.Lines().Len() > 1 {
				rest := r.inline(p, Part{From: int32(l + 1), To: int32(r.lineOf(p.Lines().At(p.Lines().Len()-1).Start) + 1)}, 0)
				cut := sort.Search(len(rest.Spans), func(i int) bool { return rest.Spans[i].Src >= r.Starts[l+1] })
				if cut < len(rest.Spans) { // leave out the line that names the kind
					off := rest.Spans[cut].Off
					rest.Text, rest.Spans = rest.Text[off:], rest.Spans[cut:]
					for i := range rest.Spans {
						rest.Spans[i].Off -= off
					}
					r.emit(rest, top, true)
				}
			}
			for c := p.NextSibling(); c != nil; c = c.NextSibling() {
				r.block(c, top)
			}
			if leave() {
				r.boxes = r.boxes[:own]
			}
			return
		}
	}
	r.inside(box{first: bar, rest: bar}, n, top)
}

func fence(s string) bool {
	s = strings.TrimLeft(s, "> \t")
	return strings.HasPrefix(s, "```") || strings.HasPrefix(s, "~~~")
}

func (r *reader) code(n ast.Node, lang string, fenced bool, top int32) {
	l := n.Lines()
	from, to := r.lineOf(max(0, n.Pos())), 0
	if l.Len() > 0 {
		first, last := r.extent(n)
		from, to = first, last
		if fenced {
			from--
		}
	} else {
		to = from + 1
	}
	if fenced && to < len(r.Starts) && fence(r.line(to)) {
		to++
	}
	r.know(from, to)
	out := [2]int32{int32(from), int32(to)}
	if strings.EqualFold(lang, "mermaid") && l.Len() > 0 {
		p := Part{Kind: Diagram, From: out[0], To: out[1], Outer: out}
		var b strings.Builder
		for i := 0; i < l.Len(); i++ {
			s := l.At(i)
			p.Spans = append(p.Spans, Span{Off: int32(b.Len()), Src: int32(s.Start + r.base)})
			b.Write(s.Value(r.body))
		}
		p.Text = strings.TrimRight(b.String(), "\n")
		r.emit(p, top, false)
		return
	}
	if l.Len() == 0 {
		r.emit(Part{Kind: Block, From: out[0], To: out[1], Outer: out, Lang: lang, Spans: []Span{{Src: r.Starts[from]}}}, top, false)
		return
	}
	for i := 0; i < l.Len(); i++ {
		s := l.At(i)
		k := int32(r.lineOf(s.Start))
		r.emit(Part{Kind: Block, From: k, To: k + 1, Outer: out, Lang: lang, Bare: !fenced,
			Text: strings.TrimSuffix(string(s.Value(r.body)), "\n"), Spans: []Span{{Src: int32(s.Start + r.base)}}}, top, i > 0)
	}
}

func (r *reader) table(n *east.Table, top int32) {
	r.tables++
	id := r.tables
	cols := len(n.Alignments)
	for c, i := n.FirstChild(), 0; c != nil; c, i = c.NextSibling(), i+1 {
		at := max(0, c.Pos()) + r.base
		l := int(r.LineAt(int32(at)))
		p := Part{Kind: Row, From: int32(l), To: int32(l + 1), Table: id}
		own := min(at-int(r.Starts[l]), len(r.line(l))) // a list's sign may stand before it
		line := r.line(l)[own:]
		p.Raw = strings.TrimLeft(line, "> \t")
		if i == 0 {
			r.know(l, l+2)
			p.To++
			if l+1 < len(r.Starts) {
				p.Raw += "\n" + strings.TrimLeft(r.line(l+1), "> \t")
			}
			for _, a := range n.Alignments {
				p.Align = append(p.Align, map[east.Alignment]uint8{east.AlignRight: Right, east.AlignCenter: Centre}[a])
			}
		}
		p.Spans = []Span{{Src: int32(at)}}
		st := Style(0)
		if i == 0 {
			st = Bold
		}
		for d := c.FirstChild(); d != nil; d = d.NextSibling() {
			p = r.inline(d, p, st)
			p.Cells = append(p.Cells, int32(len(p.Text)))
			p.Text += "\n" // so that no search finds text across two cells
		}
		r.emit(p, top, i > 0)
		if more, off := extra(line, cols); more != "" {
			r.emit(Part{Kind: Source, From: int32(l), To: int32(l + 1), Table: id, Text: more,
				Spans: []Span{{Src: r.Starts[l] + int32(own+off), St: Dim}}}, top, true)
		}
	}
}

// extra gives the cells of a row that the table has no columns for.
func extra(line string, cols int) (string, int) {
	i := len(line) - len(strings.TrimLeft(line, "> \t"))
	if i < len(line) && line[i] == '|' {
		i++
	}
	for n := 0; i < len(line); i++ {
		if line[i] == '\\' {
			i++
		} else if line[i] == '|' {
			if n++; n == cols {
				s := strings.TrimSpace(line[i+1:])
				if s == "" {
					return "", 0
				}
				return s, i + 1
			}
		}
	}
	return "", 0
}

// leftovers shows every line that nothing else covers, such as a footnote
// that no text refers to.
func (r *reader) leftovers() {
	empty := len(r.Parts) == 0 && r.web == nil
	top := int32(-1)
	for i := 0; i < len(r.known); i++ {
		if r.known[i] && !empty || r.blank(i) {
			continue
		}
		k := i + 1
		for k < len(r.known) && (!r.known[k] || empty) && !r.blank(k) {
			k++
		}
		leave := r.note(int(r.Starts[i]) - r.base)
		r.typed(Source, i, k, top)
		leave()
		top--
		i = k - 1
	}
}

// inline adds the text of a block to a part.
func (r *reader) inline(n ast.Node, p Part, st Style) Part {
	w := &writer{r: r, p: p}
	w.b.WriteString(p.Text)
	if h := r.web; h != nil {
		old := h.w
		h.w = w
		h.fixed++
		leave := r.enter(n, h.limit)
		w.children(n, st)
		leave()
		h.w = old
		h.fixed--
	} else {
		w.children(n, st)
	}
	w.p.Text = w.b.String()
	if len(w.p.Spans) == 0 {
		w.p.Spans = []Span{{Src: r.Starts[w.p.From], St: st}}
	}
	return w.p
}

type writer struct {
	r    *reader
	p    Part
	b    strings.Builder
	next int32 // the source position that would continue the last span
}

// stand writes text of inloop's own that stands for the source at a position.
func (w *writer) stand(s string, pos int, st Style) {
	w.next = -1
	n := w.b.Len()
	w.add(s, pos, st)
	if w.b.Len() == n { // left out
		return
	}
	k := len(w.p.Spans) - 1
	w.p.Spans[k].Fixed = true
	w.next = w.p.Spans[k].Src + 1
}

// add writes text that starts at a position in the body. A position below 0
// means that the source has no such text.
func (w *writer) add(s string, pos int, st Style) {
	if h := w.r.web; h != nil {
		s, pos = w.arrives(s, pos)
		st |= h.cur().st
	}
	if s == "" {
		return
	}
	at := int32(pos + w.r.base)
	if pos < 0 {
		at = w.last()
	}
	if k := len(w.p.Spans); k == 0 || w.p.Spans[k-1].St != st || at != w.next || pos < 0 {
		if k > 0 && at < w.p.Spans[k-1].Src { // rows must follow the source
			at = w.p.Spans[k-1].Src
		}
		w.p.Spans = append(w.p.Spans, Span{int32(w.b.Len()), at, st, pos < 0})
	}
	w.b.WriteString(s)
	w.next = at + 1
	if pos >= 0 {
		w.next = at + int32(len(s))
	}
}

func (w *writer) last() int32 {
	if k := len(w.p.Spans); k > 0 {
		return max(w.p.Spans[k-1].Src, w.next-1)
	}
	if w.r.web != nil {
		return int32(w.r.web.pos + w.r.base)
	}
	return w.r.Starts[w.p.From]
}

// typed writes source text, and resolves escapes such as \* and &amp;.
func (w *writer) typed(s []byte, pos int, st Style) {
	from := 0
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s) && util.IsPunct(s[i+1]):
			w.add(string(s[from:i]), pos+from, st)
			from = i + 1
			i++
		case s[i] == '&':
			n := bytes.IndexByte(s[i:min(len(s), i+40)], ';')
			if n < 0 {
				continue
			}
			e := s[i : i+n+1]
			t := util.ResolveEntityNames(util.ResolveNumericReferences(e))
			if bytes.Equal(t, e) {
				continue
			}
			w.add(string(s[from:i]), pos+from, st)
			w.stand(string(t), pos+i, st)
			i += n
			from = i + 1
		}
	}
	w.add(string(s[from:]), pos+from, st)
}

func (w *writer) children(n ast.Node, st Style) {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		w.node(c, st)
	}
}

func (w *writer) node(n ast.Node, st Style) {
	src := w.r.body
	switch n := n.(type) {
	case *ast.Text:
		w.typed(n.Segment.Value(src), n.Segment.Start, st)
		if n.HardLineBreak() {
			w.add("\n", n.Segment.Stop, st)
		} else if n.SoftLineBreak() {
			s := " "
			if w.r.web != nil { // as GitHub does in descriptions
				s = "\n"
			}
			w.add(s, n.Segment.Stop, st)
		}
	case *ast.String:
		w.add(string(n.Value), -1, st)
	case *ast.CodeSpan:
		if w.r.mono {
			w.add("`", -1, st)
		}
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			if t, ok := c.(*ast.Text); ok {
				w.add(strings.ReplaceAll(string(t.Segment.Value(src)), "\n", " "), t.Segment.Start, st|Code)
			}
		}
		if w.r.mono {
			w.add("`", -1, st)
		}
	case *ast.Emphasis:
		if n.Level >= 2 {
			st |= Bold
		} else {
			st |= Italic
		}
		w.children(n, st)
	case *east.Strikethrough:
		// Not every terminal draws the line, so the tildes stay.
		w.add("~~", -1, st)
		w.children(n, st|Strike)
		w.add("~~", -1, st)
	case *ast.Link:
		from := w.b.Len()
		w.children(n, st|Link)
		w.address(w.b.String()[from:], n.Destination, n.Title, st)
	case *ast.Image:
		if w.r.web != nil && n.FirstChild() == nil {
			return
		}
		if w.r.web != nil {
			w.apart()
		}
		w.stand("Image: ", n.Pos(), st|Dim)
		from := w.b.Len()
		w.children(n, st)
		w.address(w.b.String()[from:], n.Destination, n.Title, st)
	case *ast.AutoLink:
		w.add(string(n.Label(src)), n.Pos(), st|Accent|Link)
	case *ast.RawHTML:
		if w.r.web != nil {
			var ls []span
			for i := 0; i < n.Segments.Len(); i++ {
				ls = append(ls, span{n.Segments.At(i).Start, n.Segments.At(i).Stop})
			}
			w.r.spans(ls)
			return
		}
		for i := 0; i < n.Segments.Len(); i++ {
			s := n.Segments.At(i)
			w.add(strings.ReplaceAll(string(s.Value(src)), "\n", " "), s.Start, st|Dim)
		}
	case *east.TaskCheckBox:
		s := "[ ] "
		if n.IsChecked {
			s = "[x] "
		}
		w.stand(s, n.Pos(), st|Accent)
	case *east.FootnoteLink:
		w.stand("["+w.r.refs[n.Index]+"]", n.Pos(), st|Accent)
	case *east.FootnoteBacklink:
	default:
		w.children(n, st)
	}
}

func (w *writer) address(shown string, dest, title []byte, st Style) {
	if w.r.web != nil {
		return
	}
	d := string(util.ResolveEntityNames(util.UnescapePunctuations(slices.Clone(dest))))
	s := ""
	if d != shown && d != "mailto:"+shown {
		s = d
	}
	if len(title) > 0 {
		s = strings.TrimSpace(s + ` "` + string(title) + `"`)
	}
	if s != "" {
		w.add(" ("+s+")", -1, st&^Accent|Dim)
	}
}
