package page

import (
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/psurti/inloop/internal/doc"
)

// Seg is a piece of one row: part of the shown text from From to To, or S,
// which only decorates the page.
type Seg struct {
	X, W     int32
	From, To int32
	S        string
	St       Style
}

// Line is one row of a page.
type Line struct {
	Part  int32
	Src   int32 // where in the source its text begins
	Blank bool  // the row between two parts
	Code  bool  // has the background of a code block, from X on
	X     int32
	Segs  []Seg
	Pic   *Picture // the row shows row PicY of a picture
	PicY  int32
}

// Drawing is a diagram as text or as a picture, or the reason why there is none.
type Drawing struct {
	Lines  []string
	Reason string
	Turned bool
	Pic    *Picture // instead of Lines
}

// Want is a diagram that has not been drawn for this width yet.
type Want struct {
	Src  string
	W    int
	Cell Cell // draw a picture, if this is not zero
	// Look says which theme's colours a picture has. Text has no colours.
	Look Look
}

type Lines struct {
	All   []Line
	Wants []Want
	raw   map[int32]bool // tables that did not fit
}

// Shown gives the text that a part shows, for searching and drawing.
func (l *Lines) Shown(p *Part) string {
	if p.Table > 0 && p.Kind == Row && l.raw[p.Table] {
		return p.Raw
	}
	return p.Text
}

// Src gives the source position of a byte of a part's shown text.
func (l *Lines) Src(d *Doc, p *Part, off int32) int32 {
	if p.Table > 0 && p.Kind == Row && l.raw[p.Table] {
		at := d.Starts[p.From] + off
		if i := strings.IndexByte(p.Raw, '\n'); i >= 0 && int(off) > i && int(p.From)+1 < len(d.Starts) {
			at = d.Starts[p.From+1] + off - int32(i) - 1
		}
		return at
	}
	return p.src(off)
}

func (p *Part) src(off int32) int32 {
	k := sort.Search(len(p.Spans), func(i int) bool { return p.Spans[i].Off > off }) - 1
	if k < 0 {
		return 0
	}
	if s := p.Spans[k]; !s.Fixed {
		return s.Src + off - s.Off
	}
	return p.Spans[k].Src
}

type piece struct{ from, to, w int32 }

// wrap divides text into rows of at most w columns, between words if it can.
func wrap(s string, base int32, w int, words bool) (out []piece) {
	for from := 0; ; {
		c, cut, space, at := 0, len(s), -1, 0
		doc.Walk(s[from:], 0, 0, func(off int, p string, n int, _ bool) bool {
			if words && p == " " {
				space, at = from+off+1, c
			}
			if c+n > w && c > 0 {
				cut = from + off
				return false
			}
			c += n
			return true
		})
		if cut < len(s) && space > from {
			cut, c = space, at
		}
		for words && cut < len(s) && s[cut] == ' ' {
			cut++
		}
		out = append(out, piece{base + int32(from), base + int32(cut), int32(min(c, w))})
		from = cut
		if from >= len(s) {
			return
		}
	}
}

// split wraps each line of a text that has several.
func split(s string, base int32, w int, words bool) (out []piece) {
	for {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			return append(out, wrap(s, base, w, words)...)
		}
		out = append(out, wrap(s[:i], base, w, words)...)
		s, base = s[i+1:], base+int32(i)+1
	}
}

func width(s string) (n int) {
	doc.Walk(s, 0, 0, func(_ int, _ string, w int, _ bool) bool { n += w; return true })
	return
}

const narrowest = 6 // columns of a table's column that had to shrink

// Paper asks for the layout of the browser extension Markdown Reader: a rule as
// wide as the page below headings of the second level, signs for deeper levels
// in the margin, a grid around tables, and its spacing as near as whole rows and
// columns allow.
type Paper struct {
	On   bool
	Wide int // columns for a table that does not fit the page, which is in the middle of them
}

type maker struct {
	d     *Doc
	w     int
	paper Paper
	left  int32 // moves the rows of a wide table into the margin
	draw  func(string, int) *Drawing
	open  func(sect int32) bool
	Lines
}

// Layout makes the rows for one width. Draw gives a finished drawing, or nil
// if there is none yet.
func (d *Doc) Layout(w int, draw func(src string, w int) *Drawing) *Lines {
	return d.Fold(w, func(int32) bool { return true }, draw)
}

// Fold is Layout with only the content of open sections.
func (d *Doc) Fold(w int, open func(sect int32) bool, draw func(src string, w int) *Drawing) *Lines {
	return d.FoldOn(Paper{}, w, open, draw)
}

// FoldOn is Fold for a kind of paper.
func (d *Doc) FoldOn(paper Paper, w int, open func(sect int32) bool, draw func(src string, w int) *Drawing) *Lines {
	w = max(w, 12)
	n := min(runtime.GOMAXPROCS(0), len(d.Parts)/500+1)
	ms := make([]*maker, n)
	cuts := []int{0}
	for i := 1; i <= n; i++ {
		c := max(cuts[i-1], len(d.Parts)*i/n)
		for c > 0 && c < len(d.Parts) && d.Parts[c].Table > 0 && d.Parts[c].Table == d.Parts[c-1].Table {
			c++
		}
		cuts = append(cuts, c)
	}
	var wg sync.WaitGroup
	for i := range ms {
		ms[i] = &maker{d: d, w: w, paper: paper, draw: draw, open: open}
		wg.Go(func() { ms[i].parts(cuts[i], cuts[i+1]) })
	}
	wg.Wait()
	out := &ms[0].Lines
	for _, m := range ms[1:] {
		out.All = append(out.All, m.All...)
		out.Wants = append(out.Wants, m.Wants...)
		for k := range m.raw {
			if out.raw == nil {
				out.raw = map[int32]bool{}
			}
			out.raw[k] = true
		}
	}
	if d.Described {
		out.order()
	}
	return out
}

// order gives the rows that inloop adds, such as blank ones, a position of their
// own between the text around them. In a description, several parts can stand on
// one line, and a row is found again by its position.
func (l *Lines) order() {
	text := func(i int) bool {
		for _, s := range l.All[i].Segs {
			if s.To > s.From {
				return true
			}
		}
		return false
	}
	last := int32(-1)
	for i := 0; i < len(l.All); {
		k := i
		for k < len(l.All) && !text(k) {
			k++
		}
		for ; i < k; i++ {
			src := max(l.All[i].Src, last+1)
			if k < len(l.All) {
				src = min(src, l.All[k].Src-int32(k-i))
			}
			last = max(last, src, 0)
			l.All[i].Src = last
		}
		if k < len(l.All) {
			last = max(last, l.All[k].Src)
			l.All[k].Src = last
			i++
		}
	}
}

// lead gives the pieces before a row, cut so that the text keeps some room.
func (m *maker) lead(ps []Piece) (segs []Seg, x int32) {
	for _, p := range ps {
		w := int32(width(p.S))
		before, after := m.room(p)
		if int(x+before+w+after) > m.w-10 {
			break
		}
		if strings.TrimSpace(p.S) != "" {
			segs = append(segs, Seg{X: x + before, W: w, S: p.S, St: p.St})
		}
		x += before + w + after
	}
	return
}

// room gives the columns that Paper adds beside a piece: more of them after the
// bar of a quote, and one on each side of the sign of a list, or of the space
// below that sign.
func (m *maker) room(p Piece) (before, after int32) {
	switch bar := strings.HasPrefix(p.S, "\u258c"); {
	case !m.paper.On || p.S == "":
		return 0, 0
	case bar && p.St&(Accent|Warn) != 0:
		return 0, 1
	case bar:
		return 0, 2
	}
	return 1, 1
}

// boxed is true for code and for the text of a note.
func (p *Part) boxed() bool {
	return p.Kind == Block || slices.ContainsFunc(p.First, noted)
}

func noted(p Piece) bool { return p.St&(Accent|Warn) != 0 && strings.HasPrefix(p.S, "\u258c") }

// blanks is how many blank rows come before a part.
func (m *maker) blanks(i int) int {
	p := &m.d.Parts[i]
	switch {
	case !m.paper.On:
		if p.Gap {
			return 1
		}
		return 0
	case i == 0:
		return 2
	case !p.Gap:
		return 0
	}
	q := &m.d.Parts[i-1]
	switch {
	case slices.ContainsFunc(p.Before, noted): // inside a note
		return 1
	case p.Kind == Row && !q.boxed() || q.Kind == Row && p.Kind != Heading && !p.boxed(): // the grid has room of its own
		return 0
	case q.Kind == Heading && q.Level == 1 && p.Kind != Heading && !p.boxed(): // so has the line
		return 0
	case q.boxed() && (p.boxed() || p.Kind == Heading), p.Kind == Heading && p.Level == 2 && q.Kind != Heading:
		return 2
	}
	return 1
}

func (m *maker) put(i int, src int32, first bool, l Line, segs ...Seg) {
	p := &m.d.Parts[i]
	ps := p.Rest
	if first {
		ps = p.First
	}
	lead, x := m.lead(ps)
	x -= m.left
	for _, s := range segs {
		s.X += x
		lead = append(lead, s)
	}
	l.Part, l.Src, l.X, l.Segs = int32(i), src, x, lead
	m.All = append(m.All, l)
}

func (m *maker) parts(from, to int) {
	for i := from; i < to; i++ {
		p := &m.d.Parts[i]
		if slices.ContainsFunc(p.Sects, func(s int32) bool { return !m.open(s) }) {
			continue
		}
		for range m.blanks(i) {
			src := m.d.Starts[p.From]
			if p.From > 0 && i > 0 && p.From-1 >= m.d.Parts[i-1].To {
				src = m.d.Starts[p.From-1]
			}
			lead, x := m.lead(p.Before)
			m.All = append(m.All, Line{Part: int32(i), Src: src, Blank: true, X: x, Segs: lead})
		}
		_, x := m.lead(p.First)
		w := m.w - int(x)
		switch p.Kind {
		case Row:
			k := i + 1
			for k < to && m.d.Parts[k].Table == p.Table {
				k++
			}
			m.table(i, k, w)
			i = k - 1
		case Rule:
			m.put(i, p.src(0), true, Line{}, Seg{W: int32(w), S: strings.Repeat("\u2500", w), St: Dim})
		case Heading:
			m.heading(i, w)
		case Diagram:
			m.diagram(i, w)
		case Block:
			m.text(i, p.Text, w, Line{Code: true}, false, true)
		case HTML, Source:
			m.text(i, p.Text, w, Line{}, false, true)
		default:
			if p.Title > 0 {
				m.title(i, w)
				continue
			}
			m.text(i, p.Text, w, Line{}, true, true)
		}
	}
}

func (m *maker) title(i, w int) {
	p := &m.d.Parts[i]
	s := "\u25b8"
	if m.open(p.Title) {
		s = "\u25be"
	}
	for k, c := range split(p.Text, 0, w-2, true) {
		segs := []Seg{{X: 2, W: int32(w - 2), From: c.from, To: c.to}}
		if k == 0 {
			segs = append(segs, Seg{W: 1, S: s, St: Accent})
		}
		m.put(i, p.src(c.from), k == 0, Line{}, segs...)
	}
}

// text puts a part's text on rows. Code keeps one column free on each side.
func (m *maker) text(i int, s string, w int, l Line, words, first bool) {
	p := &m.d.Parts[i]
	x := int32(0)
	if l.Code {
		x, w = 1, w-2
		if m.paper.On {
			x, w = 2, w-2
		}
	}
	for k, c := range split(s, 0, w, words) {
		m.put(i, m.Lines.Src(m.d, p, c.from), first && k == 0, l, Seg{X: x, W: int32(w), From: c.from, To: c.to})
	}
}

func (m *maker) heading(i, w int) {
	p := &m.d.Parts[i]
	x, sign := 0, int32(0)
	if p.Level > 2 {
		if m.paper.On && len(p.First) == 0 {
			sign = -2
		} else {
			x = 2
		}
	}
	ps := split(p.Text, 0, w-x, true)
	most := int32(1)
	for k, c := range ps {
		var segs []Seg
		if p.Level > 2 && k == 0 {
			segs = append(segs, Seg{X: sign, W: 1, S: string([]rune("\u00b3\u2074\u2075\u2076")[min(int(p.Level), 6)-3]), St: Dim})
		}
		m.put(i, p.src(c.from), k == 0, Line{}, append(segs, Seg{X: int32(x), W: int32(w - x), From: c.from, To: c.to})...)
		most = max(most, c.w)
	}
	if p.Level <= 2 {
		s := map[uint8]string{1: "\u2550", 2: "\u2500"}[p.Level]
		if m.paper.On && p.Level == 2 {
			most = int32(w)
		}
		end := m.d.Size
		if int(p.To) < len(m.d.Starts) {
			end = m.d.Starts[p.To]
		}
		m.put(i, max(p.src(0), end-1), false, Line{}, Seg{W: most, S: strings.Repeat(s, int(most)), St: Accent})
	}
}

func (m *maker) diagram(i, w int) {
	p := &m.d.Parts[i]
	from, end := p.src(0), p.src(int32(len(p.Text)))
	g := m.draw(p.Text, w)
	if g == nil {
		m.Wants = append(m.Wants, Want{Src: p.Text, W: w})
	}
	if g == nil || g.Reason != "" {
		if g != nil {
			for k, c := range wrap(g.Reason, 0, w, true) {
				m.put(i, m.d.Starts[p.From], k == 0, Line{}, Seg{W: int32(w), S: g.Reason[c.from:c.to], St: Warn})
			}
		}
		m.text(i, p.Text, w, Line{Code: true}, false, g == nil)
		return
	}
	if g.Turned {
		m.put(i, m.d.Starts[p.From], true, Line{}, Seg{W: int32(w), S: "Turned to run from top to bottom, so that it fits", St: Dim})
	}
	if g.Pic != nil {
		for k := range g.Pic.Rows {
			at := from + int32(int64(end-from)*int64(k)/int64(g.Pic.Rows))
			m.put(i, at, k == 0 && !g.Turned, Line{Pic: g.Pic, PicY: int32(k)})
		}
		return
	}
	n := len(g.Lines)
	for k, s := range g.Lines { // a row stands for the same share of the source
		at := from + int32(int64(end-from)*int64(k)/int64(max(n, 1)))
		m.put(i, at, k == 0 && !g.Turned, Line{}, Seg{W: int32(w), S: s})
	}
}

// table lays out the rows from i to k. All of them share their columns.
func (m *maker) table(i, k, w int) {
	ps := m.d.Parts[i:k]
	n := len(ps[0].Cells)
	cell := func(p *Part, c int) (string, int32) {
		from := int32(0)
		if c > 0 {
			from = p.Cells[c-1] + 1
		}
		return p.Text[from:p.Cells[c]], from
	}
	ws := make([]int, n)
	for r := range ps {
		for c := range ps[r].Cells {
			if c < n {
				s, _ := cell(&ps[r], c)
				for _, l := range strings.Split(s, "\n") {
					ws[c] = max(ws[c], 1, width(l))
				}
			}
		}
	}
	grid, pad := int32(0), int32(1) // columns for the grid on the left, and beside the text of a cell
	if m.paper.On {
		grid, pad = 1, 2
		if need := sum(ws) + 5*n + 1; need > w && w == m.w && m.paper.Wide > w {
			wide := min(need, m.paper.Wide)
			m.left, w = int32((wide-w)/2), wide
			defer func() { m.left = 0 }()
		}
	}
	if !shrink(ws, w-(2*int(pad)+1)*n+1-2*int(grid)) {
		m.left, w = 0, min(w, m.w)
		if m.raw == nil {
			m.raw = map[int32]bool{}
		}
		m.raw[ps[0].Table] = true
		for r := range ps {
			if ps[r].Kind == Row {
				m.text(i+r, ps[r].Raw, w, Line{Code: true}, false, true)
			} // the row already shows its extra cells
		}
		return
	}
	line := func(r int, first bool, src int32, from, mid, to string) {
		var b strings.Builder
		b.WriteString(from)
		for c := range ws {
			if c > 0 {
				b.WriteString(mid)
			}
			b.WriteString(strings.Repeat("\u2500", ws[c]+2*int(pad)))
		}
		b.WriteString(to)
		m.put(i+r, src, first, Line{}, Seg{W: int32(w), S: b.String(), St: Dim})
	}
	last := len(ps) - 1 // the last row with cells
	for last > 0 && ps[last].Kind != Row {
		last--
	}
	if grid > 0 {
		line(0, true, m.d.Starts[ps[0].From], "\u250c", "\u252c", "\u2510")
	}
	for r := range ps {
		p := &ps[r]
		if p.Kind != Row {
			m.text(i+r, p.Text, w, Line{}, false, true)
			continue
		}
		var cols [][]piece
		h := 1
		for c := range min(n, len(p.Cells)) {
			s, from := cell(p, c)
			cols = append(cols, split(s, from, ws[c], true))
			h = max(h, len(cols[c]))
		}
		for y := range h {
			var segs []Seg
			x, src := pad+grid, int32(-1)
			if grid > 0 {
				segs = append(segs, Seg{W: 1, S: "\u2502", St: Dim})
			}
			for c := range cols {
				if c > 0 {
					segs = append(segs, Seg{X: x - pad - 1, W: 1, S: "\u2502", St: Dim})
				}
				if y < len(cols[c]) && cols[c][y].to > cols[c][y].from {
					q := cols[c][y]
					pad := int32(0)
					trim := q.w
					if a := ps[0].Align; c < len(a) {
						switch a[c] {
						case Right:
							pad = int32(ws[c]) - trim
						case Centre:
							pad = (int32(ws[c]) - trim) / 2
						}
					}
					segs = append(segs, Seg{X: x + pad, W: int32(ws[c]) - pad, From: q.from, To: q.to})
					if src < 0 {
						src = p.src(q.from)
					}
				}
				x += int32(ws[c]) + 2*pad + 1
			}
			if grid > 0 {
				segs = append(segs, Seg{X: x - pad - 1, W: 1, S: "\u2502", St: Dim})
			}
			if src < 0 {
				src = m.d.Starts[p.From]
			}
			m.put(i+r, src, y == 0 && r == 0 && grid == 0, Line{}, segs...)
		}
		switch src := m.d.Starts[p.To-1]; {
		case grid > 0 && r == last:
			line(r, false, max(src, m.All[len(m.All)-1].Src), "\u2514", "\u2534", "\u2518")
		case grid > 0:
			line(r, false, max(src, m.All[len(m.All)-1].Src), "\u251c", "\u253c", "\u2524")
		case r == 0:
			line(0, false, src, "", "\u253c", "")
		}
	}
}

func sum(ws []int) (n int) {
	for _, w := range ws {
		n += w
	}
	return
}

// shrink takes columns from the widest until everything fits.
func shrink(ws []int, room int) bool {
	sum, least := 0, 0
	for _, w := range ws {
		sum += w
		least += min(w, narrowest)
	}
	if sum <= room {
		return true
	}
	if least > room {
		return false
	}
	lo, hi := narrowest, room // the largest limit for one column that fits
	for lo < hi {
		mid := (lo + hi + 1) / 2
		s := 0
		for _, w := range ws {
			s += min(w, mid)
		}
		if s <= room {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	for i := range ws {
		ws[i] = min(ws[i], lo)
	}
	return true
}
