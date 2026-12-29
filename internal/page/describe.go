package page

import (
	"bytes"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"golang.org/x/net/html"
)

// deepest limits how many quotes, lists or sections stand within each other,
// because every part repeats what is around it.
const deepest = 20

// web is the state of the reader in a description, where HTML tags mean
// something. They act at their place in the text, on what follows.
type web struct {
	w      *writer // collects the text of the next part
	open   []elem  // innermost last
	floor  int     // elements before this one began outside the Markdown item or quote
	frames []frame
	later  []string          // end tags in a heading that end something around it
	limit  int               // where that item or quote ends
	fixed  int               // above 0 in a Markdown heading or cell, which cannot be divided
	skip   int               // everything before this position is left out
	at     int               // how far a <pre> has been read
	pos    int               // where the reader is
	ends   map[string][]span // the end tags of some elements
	top    int32
	sects  int32
	gap    gap
	gone   []span // what is left out, or shown as code
	marks  []mark
}

// mark says which sections are open from a position on.
type mark struct {
	pos   int
	sects []int32
}

type gap uint8 // before the next part

const (
	gapAsRead gap = iota
	gapYes
	gapNo
)

// elem is an open element. What applies to everything in it is passed on to the
// elements inside.
type elem struct {
	name  string
	st    Style
	level uint8   // of a heading
	pre   bool    // text is code
	flat  bool    // everything goes on one line
	sects []int32 // the sections around the text
	lists int     // how many <ul> are around it

	plain bool  // stands inside something flat, and does nothing itself
	own   int32 // the section that it is, or whose title it is
	named bool  // the section has its title
	boxes int   // how many boxes were there before it
	count int   // items, rows or cells so far
	pos   int
}

var inlineStyle = map[string]Style{"b": Bold, "strong": Bold, "i": Italic, "em": Italic, "del": Strike, "s": Strike, "strike": Strike, "code": Code, "kbd": Code}

// These elements begin and end a line. With true, a blank row is around them.
var blocks = map[string]bool{
	"p": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "pre": true, "ul": true, "ol": true, "dl": true,
	"blockquote": true, "table": true, "details": true, "hr": true, "figure": true,
	"li": false, "tr": false, "td": false, "th": false, "summary": false, "div": false, "dd": false, "dt": false, "caption": false,
	"address": false, "article": false, "aside": false, "center": false, "fieldset": false, "figcaption": false, "footer": false, "form": false,
	"header": false, "legend": false, "main": false, "nav": false, "section": false, "title": false, "textarea": false,
}

// Describe finds the parts of a pull request's description. Unlike in a file,
// HTML is not text, and links do not show their addresses.
func Describe(src []byte) *Doc {
	r := newReader(src)
	r.Described = true
	r.web = &web{ends: map[string][]span{}}
	r.web.w = &writer{r: r}
	return r.read()
}

func (h *web) cur() *elem {
	if n := len(h.open); n > 0 {
		return &h.open[n-1]
	}
	return &elem{}
}

// oneLine is true where tags cannot begin a new part.
func (h *web) oneLine() bool { return h.fixed > 0 || h.cur().flat }

// push opens an element that takes over what applies around it.
func (h *web) push(e elem) *elem {
	o := h.cur()
	e.st |= o.st
	e.level = max(e.level, o.level)
	e.pre = e.pre || o.pre
	e.flat = e.flat || o.flat
	if e.sects == nil {
		e.sects = o.sects
	}
	e.lists += o.lists
	h.open = append(h.open, e)
	return &h.open[len(h.open)-1]
}

// find gives the innermost open element with a name, or -1. It looks no
// further than the Markdown item or quote, or an element named in stop.
func (h *web) find(name string, stop ...string) int {
	for i := len(h.open) - 1; i >= h.floor; i-- {
		if h.open[i].name == name {
			return i
		}
		for _, s := range stop {
			if h.open[i].name == s {
				return -1
			}
		}
	}
	return -1
}

// startOf gives the start of a block's first line.
func (r *reader) startOf(n ast.Node) int {
	p := n.Pos()
	if l := n.Lines(); l != nil && l.Len() > 0 && (p < 0 || l.At(0).Start < p) {
		p = l.At(0).Start
	}
	if p < 0 {
		if c := n.FirstChild(); c != nil && c.Type() == ast.TypeBlock {
			return r.startOf(c)
		}
		return r.web.pos
	}
	return max(0, int(r.Starts[r.lineOf(p)])-r.base)
}

func (r *reader) endOf(n ast.Node) int {
	if _, ok := n.(*east.Footnote); ok { // the next one can stand anywhere
		return max(bottom(n), r.startOf(n))
	}
	// A footnote can end with a link back, which is no block.
	if s := n.NextSibling(); s != nil && s.Type() == ast.TypeBlock {
		if e := r.startOf(s); e > r.startOf(n) {
			return min(e, r.web.limit)
		}
	}
	return r.web.limit
}

// bottom gives the end of the last line in a block.
func bottom(n ast.Node) int {
	end := 0
	if l := n.Lines(); l != nil && l.Len() > 0 {
		end = l.At(l.Len() - 1).Stop
	}
	if b, ok := n.(*ast.HTMLBlock); ok && b.HasClosure() {
		end = max(end, b.ClosureLine.Stop)
	}
	for c := n.FirstChild(); c != nil && c.Type() == ast.TypeBlock; c = c.NextSibling() {
		end = max(end, bottom(c))
	}
	return end
}

// mark notes that other sections are open from a position on.
func (r *reader) mark(pos int, sects []int32) {
	r.web.marks = append(r.web.marks, mark{pos, sects})
}

// note goes to a footnote, which is read after everything else, and gives the
// way back. The footnote belongs to the sections around the place where it is
// written.
func (r *reader) note(from int) (leave func()) {
	h := r.web
	if h == nil {
		return func() {}
	}
	h.pos, h.at, h.skip = from, 0, 0
	for _, g := range h.gone {
		if g.from <= from && from < g.to {
			h.skip = g.to
		}
	}
	e := elem{boxes: len(r.boxes)}
	last := 0
	for _, m := range h.marks { // those in footnotes are not in order
		if last <= m.pos && m.pos <= max(from, h.skip) {
			last, e.sects = m.pos, m.sects
		}
	}
	h.push(e)
	h.gap = gapAsRead
	return func() { r.closeTo(len(h.open) - 1) }
}

// frame is a Markdown item, quote, heading or cell that is being read.
type frame struct {
	floor int  // how many elements were open before it
	quote bool // it is a quote
	table bool // it is a table or a cell of one
	ended bool // an end tag inside has ended it, with an element around it
}

// enter begins a Markdown item, quote, heading or cell. What tags open inside
// ends with it. Leaving gives false if an end tag has ended it before.
func (r *reader) enter(n ast.Node, limit int) (leave func() bool) {
	h := r.web
	if h == nil {
		return func() bool { return true }
	}
	floor, old, k := h.floor, h.limit, len(h.frames)
	_, quote := n.(*ast.Blockquote)
	table := false
	switch n.(type) {
	case *east.Table, *east.TableCell:
		table = true
	}
	h.frames = append(h.frames, frame{len(h.open), quote, table, false})
	h.floor, h.limit = len(h.open), limit
	return func() bool {
		h.limit = old
		ended := h.frames[k].ended
		h.frames = h.frames[:k]
		if ended {
			return false
		}
		r.closeTo(h.floor)
		if !h.oneLine() {
			r.flush()
		}
		h.floor = floor
		return true
	}
}

// outer finds the element around the present Markdown item or quote that an
// end tag ends, or -1.
func (h *web) outer(name string) int {
	stop := []string{"table"}
	switch name {
	case "table", "caption", "tr", "td", "th":
	case "details", "summary", "blockquote":
		stop = []string{"table", "caption", "td", "th"}
	default:
		return -1
	}
	i := len(h.open) - 1
	for ; i >= 0 && h.open[i].name != name; i-- {
		if slices.Contains(stop, h.open[i].name) {
			return -1
		}
	}
	for _, f := range h.frames {
		if f.floor > i && !f.ended && (f.table || f.quote && name == "blockquote") {
			return -1 // the tag does not reach out of a Markdown table, or belongs to the Markdown quote
		}
	}
	return i
}

// leaveTo ends the Markdown items and quotes inside an element.
func (h *web) leaveTo(i int) {
	h.floor = 0
	for k := range h.frames {
		if f := &h.frames[k]; f.floor > i {
			f.ended = true
		} else if !f.ended {
			h.floor = f.floor
		}
	}
}

// webBlock reads a block of a description. It is false if the block has no
// special meaning there.
func (r *reader) webBlock(n ast.Node, top int32) bool {
	h := r.web
	if _, ok := n.(*ast.LinkReferenceDefinition); ok {
		return false
	}
	if n.Type() == ast.TypeInline { // the link back from a footnote
		return true
	}
	h.top = top
	from, to := r.startOf(n), r.endOf(n)
	know := func(to int) { r.know(r.lineOf(from), r.lineOf(max(from, to-1))+1) }
	switch {
	case h.skip >= to && h.skip > from:
		know(to)
		return true
	case h.cur().pre: // Markdown after a blank line is still code
		start, end := max(h.at, h.skip), to
		if _, ok := n.(*east.Table); !ok {
			if e := h.endTag("pre", start, to); e > 0 {
				end = e
			}
		}
		if start < end {
			r.know(r.lineOf(start), r.lineOf(end-1)+1)
			h.gone = append(h.gone, span{start, end})
			r.spans(r.within(n, start, end))
		}
		h.at = max(h.at, end)
		if h.skip = max(h.skip, end); h.skip >= min(to, bottom(n)) { // the end tag can be in a footnote
			return true
		}
	}
	h.pos = max(h.pos, from)
	switch n := n.(type) {
	case *ast.HTMLBlock:
		var ls []span
		for i := 0; i < n.Lines().Len(); i++ {
			l := n.Lines().At(i)
			ls = append(ls, span{l.Start, l.Stop})
		}
		if n.HasClosure() {
			ls = append(ls, span{n.ClosureLine.Start, n.ClosureLine.Stop})
		}
		for _, l := range ls {
			r.know(r.lineOf(l.from), r.lineOf(max(l.from, l.to-1))+1)
		}
		if h.oneLine() {
			r.space()
		}
		r.spans(ls)
		if len(ls) > 0 {
			h.at = max(h.at, ls[len(ls)-1].to)
		}
		return true
	case *ast.Paragraph, *ast.TextBlock:
		r.know(r.extent(n))
		if !h.oneLine() {
			r.flush()
		} else {
			r.space()
		}
		h.w.children(n, 0)
		if h.cur().pre { // goes on after the paragraph
			h.at = max(h.at, bottom(n))
		} else if !h.oneLine() && h.cur().name != "tr" { // more cells can follow
			r.flush()
		}
		return true
	}
	first, end := r.lineOf(from), r.lineOf(from)+1 // the sign of a list or quote
	switch n.(type) {
	case *ast.Heading: // it may hold nothing but tags
		_, end = r.extent(n)
		if end < len(r.Starts) && strings.Trim(r.line(end), "-=> \t") == "" { // underlined
			end++
		}
	case *ast.CodeBlock:
		_, end = r.extent(n)
	case *ast.FencedCodeBlock:
		if n.Lines().Len() > 0 {
			_, end = r.extent(n)
		}
		if end < len(r.Starts) && fence(r.line(end)) {
			end++
		}
	case *east.Table:
		end++
	}
	if h.oneLine() {
		r.know(first, end)
		r.onLine(n)
		return true
	}
	r.flush()
	if _, ok := n.(*ast.Heading); ok {
		r.know(first, end)
	}
	return false
}

// within gives the lines of a stretch without the signs and the indentation of
// the Markdown quotes and items around a block.
func (r *reader) within(n ast.Node, from, to int) []span {
	var around []ast.Node
	for p := n.Parent(); p != nil; p = p.Parent() {
		switch p.(type) {
		case *ast.Blockquote, *ast.ListItem, *east.Footnote:
			around = append(around, p)
		}
	}
	if len(around) == 0 {
		return []span{{from, to}}
	}
	slices.Reverse(around)
	var ls []span
	for i := r.lineOf(from); from < to; i++ {
		end := to
		if i+1 < len(r.Starts) {
			end = min(to, int(r.Starts[i+1])-r.base)
		}
		if from == int(r.Starts[i])-r.base {
			from += indent(r.body[from:end], around)
		}
		ls = append(ls, span{from, end})
		from = end
	}
	return ls
}

// indent gives the length of what quotes and items have before a line.
func indent(s []byte, around []ast.Node) int {
	i := 0
	spaces := func(most int) {
		for ; most > 0 && i < len(s); most-- {
			if s[i] == '\t' {
				most = min(most, 1) // it reaches at least as far
			} else if s[i] != ' ' {
				return
			}
			i++
		}
	}
	for _, n := range around {
		switch n := n.(type) {
		case *ast.ListItem:
			spaces(n.Offset)
		case *east.Footnote:
			spaces(4)
		default:
			old := i
			spaces(3)
			if i == len(s) || s[i] != '>' {
				return old
			}
			i++
			spaces(1)
		}
	}
	return i
}

// onLine adds what a block says to the line of a cell or title.
func (r *reader) onLine(n ast.Node) {
	r.space()
	switch n.(type) {
	case *ast.Heading:
		r.web.w.children(n, 0)
	case *ast.CodeBlock, *ast.FencedCodeBlock:
		for i := 0; i < n.Lines().Len(); i++ {
			l := n.Lines().At(i)
			r.web.w.add(strings.TrimRight(string(l.Value(r.body)), "\n"), l.Start, Code)
			r.space()
		}
	default:
		defer r.enter(n, r.endOf(n))()
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			if c.Type() == ast.TypeInline { // of a table's cell
				r.web.w.children(n, 0)
				return
			}
			r.block(c, r.web.top) // an end tag may have ended the line
		}
	}
}

func (r *reader) space() {
	h := r.web
	if s := h.w.b.String(); s != "" && !strings.HasSuffix(s, " ") && !strings.HasSuffix(s, "\n") {
		h.w.add(" ", -1, 0)
	}
}

type span struct{ from, to int }

// spans reads HTML that stands on some stretches of the text.
func (r *reader) spans(ls []span) {
	var b strings.Builder
	starts := make([]int, len(ls))
	for i, l := range ls {
		starts[i] = b.Len()
		b.Write(r.body[l.from:l.to])
	}
	k := 0
	r.tokens(b.String(), func(i int) int {
		for k > 0 && starts[k] > i {
			k--
		}
		for k+1 < len(ls) && starts[k+1] <= i {
			k++
		}
		return ls[k].from + i - starts[k]
	})
}

// tokens reads HTML. at gives the position of each of its bytes.
func (r *reader) tokens(s string, at func(int) int) {
	h := r.web
	i := 0
	for i < len(s) {
		for i < len(s) && at(i) < h.skip {
			i++
		}
		i = r.until(s, i, at)
	}
}

// until reads from byte i to the end, or to where something is left out.
func (r *reader) until(s string, i int, at func(int) int) int {
	h := r.web
	z := html.NewTokenizer(strings.NewReader(s[i:]))
	for i < len(s) {
		t := z.Next()
		n := len(z.Raw())
		if t == html.ErrorToken || n == 0 { // an unfinished tag
			r.say(s[i:], i, at)
			return len(s)
		}
		pos, raw := at(i), s[i:i+n]
		switch t {
		case html.TextToken:
			r.say(raw, i, at)
		case html.CommentToken, html.DoctypeToken:
			mark := raw[:2]
			done := strings.HasSuffix(raw, ">")
			if strings.HasPrefix(raw, "<!--") {
				mark = "<!--"
				done = strings.HasSuffix(raw, "-->") || strings.HasSuffix(raw, "--!>")
			}
			if done {
				break
			}
			// Without its end it must not hide what follows.
			k := i + len(mark)
			if mark != "<!--" {
				r.say(s[k:], k, at)
				return len(s)
			}
			for _, x := range strings.Split(s[k:], mark) {
				from := k
				r.tokens(x, func(i int) int { return at(from + i) })
				k += len(x) + len(mark)
			}
			return len(s)
		case html.EndTagToken:
			name, _ := z.TagName()
			r.end(string(name), pos)
		default:
			name, more := z.TagName()
			tag, value := string(name), ""
			for more {
				var k, v []byte
				k, v, more = z.TagAttr()
				if tag == "img" && string(k) == "alt" || tag == "ol" && string(k) == "start" {
					value = string(v)
				}
			}
			z.NextIsNotRawText()
			i += n
			r.start(tag, value, pos, pos+n)
			if h.skip > pos {
				return i
			}
			continue
		}
		i += n
	}
	return i
}

// say adds text from HTML, where all space is alike except in <pre>.
func (r *reader) say(s string, off int, at func(int) int) {
	h := r.web
	pre := h.cur().pre
	for i := 0; i < len(s); {
		k := i
		switch c := s[i]; {
		case c == '&':
			for k++; k < len(s) && k < i+40 && (s[k] == '#' || s[k] >= '0' && s[k] <= '9' || s[k]|32 >= 'a' && s[k]|32 <= 'z'); k++ {
			}
			if k < len(s) && s[k] == ';' {
				k++
			}
			t := html.UnescapeString(s[i:k])
			if t == s[i:k] {
				h.w.add(t, at(off+i), 0)
			} else {
				h.w.stand(strings.NewReplacer("\n", " ", "\r", " ", "\t", " ").Replace(t), at(off+i), 0)
			}
		case pre:
			for k++; k < len(s) && s[k] != '&' && s[k-1] != '\n'; k++ {
			}
			h.w.add(s[i:k], at(off+i), 0)
		case space(c):
			for k++; k < len(s) && space(s[k]); k++ {
			}
			if b := h.w.b.String(); b != "" && b[len(b)-1] != ' ' && b[len(b)-1] != '\n' {
				h.w.add(" ", at(off+i), 0)
			}
		default:
			for k++; k < len(s) && s[k] != '&' && !space(s[k]); k++ {
			}
			h.w.add(s[i:k], at(off+i), 0)
		}
		i = k
	}
}

func space(c byte) bool { return c == ' ' || c == '\n' || c == '\t' || c == '\r' || c == '\f' }

// blankRow asks for a blank row before the next part, but not between the sign
// of a list item and its text.
func (r *reader) blankRow() {
	if n := len(r.boxes); n > 0 && !r.boxes[n-1].used && r.web.find("li", "blockquote") >= 0 {
		return
	}
	r.web.gap = gapYes
}

// start opens an element. Its tag ends before the position after.
func (r *reader) start(name, value string, pos, after int) {
	h := r.web
	if pos < h.skip {
		return
	}
	h.pos = pos
	switch name {
	case "script", "style":
		r.leaveOut(name, after)
		return
	case "br":
		r.lineBreak(pos)
		return
	}
	if h.cur().pre {
		return
	}
	if name == "img" {
		if v := strings.Join(strings.Fields(value), " "); v != "" {
			h.w.apart()
			h.w.stand("Image: ", pos, Dim)
			h.w.stand(v, pos, 0)
		}
		return
	}
	if st := inlineStyle[name]; st != 0 {
		r.sign(st)
		h.push(elem{name: name, st: st})
		return
	}
	gap, ok := blocks[name]
	if !ok {
		return
	}
	switch name {
	case "tr", "td", "th", "caption": // these mean nothing outside a table
		if h.find("table") < 0 { // a cell can hold the present Markdown item
			r.end("td", pos)
			r.end("th", pos)
		}
		if h.find("table") < 0 {
			return
		}
		if name[0] == 't' && name != "tr" && h.find("tr", "table") < 0 {
			r.start("tr", "", pos, after)
		}
	}
	r.endParagraph()
	switch name { // these end what HTML lets authors leave open
	case "li":
		r.closeOpen("li", "ul", "ol", "blockquote", "details", "td", "th")
	case "tr":
		r.closeOpen("tr", "table")
	case "td", "th":
		r.closeOpen("td", "tr", "table")
		r.closeOpen("th", "tr", "table")
	}
	if n := h.cur(); heading(n.name) && heading(name) && len(h.open) > h.floor {
		r.closeOpen(n.name)
	}
	e := elem{name: name, boxes: len(r.boxes), pos: pos, plain: h.oneLine()}
	if e.plain {
		r.space()
		if name != "hr" {
			h.push(e)
		}
		return
	}
	if name != "td" && name != "th" {
		r.flush()
	}
	if gap && !(name == "ul" || name == "ol") || gap && h.find("li", "blockquote", "details") < 0 {
		r.blankRow()
	}
	box1, box2 := Piece{}, Piece{}
	switch name {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		e.level, e.st = name[1]-'0', Bold|Accent
	case "pre":
		e.pre = true
	case "ul":
		e.lists = 1
	case "ol":
		e.count = 1
		if n, err := strconv.Atoi(value); err == nil && n >= 0 && n < 1e9 {
			e.count = n
		}
	case "li":
		s := []string{"\u2022 ", "\u25e6 ", "\u25aa "}[min(max(0, h.cur().lists-1), 2)]
		if i := h.find("ol", "ul"); i >= 0 {
			s = strconv.Itoa(h.open[i].count) + ". "
		}
		for _, l := range []string{"ul", "ol"} {
			if i := h.find(l, "ul", "ol"); i >= 0 {
				if h.open[i].named { // not the first
					h.gap = gapNo
				}
				h.open[i].named = true
				h.open[i].count++
			}
		}
		box1, box2 = Piece{s, Accent}, Piece{strings.Repeat(" ", len([]rune(s))), 0}
	case "blockquote":
		box1 = Piece{"\u258c ", Dim}
		box2 = box1
	case "tr":
		if i := h.find("table"); i >= 0 {
			if h.open[i].count > 0 {
				h.gap = gapNo
			}
			h.open[i].count++
		}
	case "td", "th":
		e.flat = true
		if name == "th" {
			e.st = Bold
		}
		if i := h.find("tr", "table"); i >= 0 {
			if h.open[i].count > 0 {
				h.w.add(" \u2502 ", -1, Dim)
			}
			h.open[i].count++
		}
	case "details":
		if len(h.cur().sects) < deepest {
			h.sects++
			e.own = h.sects
			e.sects = append(append([]int32{}, h.cur().sects...), e.own)
		}
	case "summary":
		if o := h.cur(); o.name == "details" && o.own > 0 && !o.named && len(h.open) > h.floor {
			e.own, e.flat = o.own, true
		}
	case "hr":
		at := int32(pos + r.base)
		l := r.LineAt(at)
		r.emit(Part{Kind: Rule, From: l, To: l + 1, Spans: []Span{{Src: at}}}, h.top, false)
		r.blankRow()
		return
	}
	h.push(e)
	if box1.S != "" && len(r.boxes) < deepest {
		r.boxes = append(r.boxes, box{first: box1, rest: box2})
	}
}

func heading(name string) bool {
	return len(name) == 2 && name[0] == 'h' && name[1] >= '1' && name[1] <= '6'
}

func (r *reader) end(name string, pos int) {
	h := r.web
	if pos < h.skip {
		return
	}
	h.pos = pos
	if name == "br" {
		r.lineBreak(pos)
		return
	}
	if heading(name) { // HTML lets any of them end a heading
		for k := len(h.open) - 1; k >= h.floor; k-- {
			if heading(h.open[k].name) {
				name = h.open[k].name
				break
			}
		}
	}
	if i := h.find(name); i >= 0 {
		r.closeTo(i)
	} else if i = h.outer(name); i >= 0 && h.fixed > 0 {
		h.later = append(h.later, name)
		return
	} else if i >= 0 {
		h.leaveTo(i)
		r.closeTo(i)
	} else if name != "p" { // which stands for an empty paragraph
		return
	}
	gap, ok := blocks[name]
	switch {
	case !ok || h.cur().pre || name == "td" || name == "th":
	case h.oneLine():
		r.space()
	default:
		r.flush()
		if gap && !((name == "ul" || name == "ol") && h.find("li") >= 0) {
			r.blankRow()
		}
	}
}

func (r *reader) closeOpen(name string, stop ...string) {
	if i := r.web.find(name, stop...); i >= 0 {
		r.closeTo(i)
	}
}

// endParagraph closes an open <p>. As each new block does so, none can stand
// further out than the innermost block.
func (r *reader) endParagraph() {
	h := r.web
	for i := len(h.open) - 1; i >= h.floor; i-- {
		if n := h.open[i].name; n == "p" {
			r.closeTo(i)
			return
		} else if _, ok := blocks[n]; ok {
			return
		}
	}
}

// closeTo closes elements until n are left.
func (r *reader) closeTo(n int) {
	h := r.web
	for len(h.open) > n {
		e := *h.cur()
		switch {
		case e.plain, e.name == "td", e.name == "th":
		case inlineStyle[e.name] != 0:
			if h.w.b.Len() > 0 {
				r.sign(inlineStyle[e.name])
			}
		default:
			r.flush()
			if e.name == "details" && e.own > 0 {
				r.titles(0) // it may be empty
			}
		}
		h.open = h.open[:len(h.open)-1]
		if e.own > 0 && e.name == "details" {
			r.mark(h.pos, h.cur().sects)
		}
		if !e.plain && inlineStyle[e.name] == 0 && len(r.boxes) > e.boxes {
			r.boxes = r.boxes[:e.boxes]
		}
	}
}

// sign adds the signs that Markdown pages have around some text, for terminals
// that cannot show its style.
func (r *reader) sign(st Style) {
	switch {
	case st == Strike:
		r.web.w.add("~~", -1, 0)
	case st == Code && r.mono:
		r.web.w.add("`", -1, 0)
	}
}

// apart keeps the word that inloop puts before an image from touching other text.
func (w *writer) apart() {
	if s := w.b.String(); s != "" && !strings.ContainsAny(s[len(s)-1:], " \n([") {
		w.add(" ", -1, 0)
	}
}

func (r *reader) lineBreak(pos int) {
	h := r.web
	switch {
	case h.cur().flat:
		r.space()
	case h.w.b.Len() > 0 || h.cur().pre:
		h.w.add("\n", pos, 0)
	}
}

// leaveOut skips to the end tag, if there is one.
func (r *reader) leaveOut(name string, from int) {
	h := r.web
	if to := h.endTag(name, from, h.limit); to > 0 {
		h.skip = to
		h.gone = append(h.gone, span{from, to})
	}
}

// endTag gives the end of the next end tag between two positions, or 0.
func (h *web) endTag(name string, from, limit int) int {
	ls := h.ends[name]
	i := sort.Search(len(ls), func(i int) bool { return ls[i].from >= from })
	if i < len(ls) && ls[i].to <= limit {
		return ls[i].to
	}
	return 0
}

// findEnds notes the end tags of elements that Markdown does not divide. Those
// in Markdown code and in comments are text, and must not hide anything.
func (r *reader) findEnds(root ast.Node) {
	h := r.web
	add := func(from, to int) {
		s := r.body[from:to]
		for _, name := range []string{"script", "style", "pre"} {
			k := 2 + len(name)
			if len(s) <= k || s[1] != '/' || !strings.EqualFold(string(s[2:k]), name) || s[k] != '>' && s[k] != '/' && !space(s[k]) {
				continue
			}
			if n := bytes.IndexByte(s, '>'); n > 0 {
				h.ends[name] = append(h.ends[name], span{from, from + n + 1})
			}
		}
	}
	ast.Walk(root, func(n ast.Node, in bool) (ast.WalkStatus, error) {
		if !in {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.RawHTML: // one tag or comment
			if l := n.Segments.Len(); l > 0 {
				add(n.Segments.At(0).Start, n.Segments.At(l-1).Stop)
			}
		case *ast.HTMLBlock:
			for i, end := r.startOf(n), bottom(n); i < end; i++ {
				if bytes.HasPrefix(r.body[i:end], []byte("<!--")) {
					k := bytes.Index(r.body[i:end], []byte("-->"))
					if k < 0 {
						break
					}
					i += k
				} else if r.body[i] == '<' {
					add(i, end)
				}
			}
		}
		return ast.WalkContinue, nil
	})
	for _, ls := range h.ends { // footnotes stand at the end of the tree
		slices.SortFunc(ls, func(a, b span) int { return a.from - b.from })
	}
}

// flush ends the present part.
func (r *reader) flush() {
	h := r.web
	if h.fixed > 0 {
		return
	}
	w, e := h.w, h.cur()
	s, p := w.b.String(), w.p
	w.b.Reset()
	w.p, w.next = Part{}, 0
	if !e.pre {
		s = strings.TrimRight(s, " \n")
	}
	p.Text = strings.TrimRight(s, "\n")
	if strings.Trim(s, " \n\u2502\u00a0") == "" {
		return
	}
	for len(p.Spans) > 1 && int(p.Spans[len(p.Spans)-1].Off) >= len(p.Text) {
		p.Spans = p.Spans[:len(p.Spans)-1]
	}
	p.From = r.LineAt(p.src(0))
	p.To = r.LineAt(p.src(int32(len(p.Text)-1))) + 1
	switch {
	case e.pre:
		r.codeLines(p)
		return
	case e.flat && e.own > 0:
		p.Title = e.own
	case e.level > 0:
		p.Kind, p.Level = Heading, e.level
	}
	r.emit(p, h.top, false)
}

// codeLines emits the lines of a <pre>.
func (r *reader) codeLines(p Part) {
	out := [2]int32{p.From, p.To}
	k, off := 0, int32(0)
	for i, s := range strings.Split(p.Text, "\n") {
		q := Part{Kind: Block, Text: s, Outer: out}
		for k+1 < len(p.Spans) && p.Spans[k+1].Off <= off {
			k++
		}
		for j := k; j < len(p.Spans) && (j == k || int(p.Spans[j].Off) < int(off)+len(s)); j++ {
			x := p.Spans[j]
			if x.Off < off {
				if !x.Fixed {
					x.Src += off - x.Off
				}
				x.Off = off
			}
			x.Off -= off
			x.St = 0
			q.Spans = append(q.Spans, x)
		}
		q.From = r.LineAt(q.Spans[0].Src)
		q.To = r.LineAt(q.src(int32(max(0, len(s)-1)))) + 1
		r.emit(q, r.web.top, i > 0)
		off += int32(len(s)) + 1
	}
}

// titles names the open sections that have no title when something in them, or
// their end, is reached. The section but gets it from its <summary>.
func (r *reader) titles(but int32) {
	h := r.web
	for i := range h.open {
		e := &h.open[i]
		if e.name != "details" || e.own == 0 {
			continue
		}
		if e.own == but {
			e.named = true
			return
		}
		if e.named {
			continue
		}
		e.named = true
		boxes := r.boxes
		r.boxes = r.boxes[:min(e.boxes, len(r.boxes))]
		at := int32(e.pos + r.base)
		l := r.LineAt(at)
		p := Part{From: l, To: l + 1, Text: "Details", Spans: []Span{{Src: at, Fixed: true}}, Title: e.own}
		r.emit(p, h.top, false)
		r.boxes = boxes
	}
}

// webPart completes a part before it is emitted.
func (r *reader) webPart(p *Part) {
	h := r.web
	if p.Title == 0 {
		r.titles(0)
		p.Sects = h.cur().sects
	} else {
		r.titles(p.Title)
		for i := range h.open {
			if e := &h.open[i]; e.name == "details" && e.own == p.Title {
				p.Sects = e.sects[:len(e.sects)-1]
				r.mark(int(p.Spans[0].Src)-r.base, e.sects)
			}
		}
	}
	p.gap, h.gap = h.gap, gapAsRead
	if p.Title != 0 {
		h.gap = gapYes
	}
}

// arrives looks at text of a description before it is added. The rest of a
// line that is left out does not count.
func (w *writer) arrives(s string, pos int) (string, int) {
	h := w.r.web
	if pos >= 0 {
		h.pos = pos
	}
	if h.pos < h.skip {
		return "", 0
	}
	e := h.cur()
	if e.flat {
		s = strings.ReplaceAll(s, "\n", " ")
	}
	switch b := w.b.String(); {
	case w != h.w || h.fixed > 0:
		return s, pos
	case b == "" && e.pre:
		if strings.HasPrefix(s, "\n") { // HTML drops the first one
			s = s[1:]
			if pos >= 0 {
				pos++
			}
		}
	case b == "" || !e.pre && (b[len(b)-1] == ' ' || b[len(b)-1] == '\n'):
		t := strings.TrimLeft(s, " \t")
		if b == "" {
			t = strings.TrimLeft(s, " \n\t")
		}
		if pos >= 0 {
			pos += len(s) - len(t)
		}
		s = t
	}
	return s, pos
}
