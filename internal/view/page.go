package view

import (
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/psurti/inloop/internal/colour"
	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/page"
)

// markdown is what the view knows about a file as a page. What the pointers
// lead to never changes, so background tasks may read a copy.
type markdown struct {
	paged  bool    // shown as a page
	diff   bool    // stays a diff: the user chose that, or no page could be made
	two    bool    // as two pages, or was when it was last a page
	next   *target // becomes this when everything for it is ready
	bad    error   // why a refresh could not read it
	parsed parsed
}

type target struct{ two bool }

// parsed belongs to one text of a file.
type parsed struct {
	docs      [2]*version
	reading   [2]bool
	colours   [2][2]*[][]uint32 // by engine and side: the colours of each part
	colouring [2][2]bool
}

type version struct {
	*page.Doc
	units []int32 // the unit of each source line
}

// pageRows is the layout of a page. A vrow points into its lines: a into the
// old side and b into the new side.
type pageRows struct {
	two   bool
	docs  [2]*version
	lines [2]*page.Lines
	rowOf [2][]int32  // the vrow of each line
	signs [2][]byte   // '+', '-' or ' ' for each line
	mark  [2][]bool   // for each part
	redo  []page.Want // pictures that are shown in another theme's colours
	bands [2]band     // for shading tables
	left  int         // columns before a page in the middle
	wide  int         // columns of that page, or 0
}

// drawings remembers finished diagrams, like wraps.
var drawings sync.Map // page.Want -> *page.Drawing

// drawing gives a finished diagram. Until it is drawn in the theme's colours, or
// if that failed, another theme's picture serves, which has the same size. redo
// tells whether to draw it. A diagram that became text looks the same in all.
// Reader Light has narrower pages than the full width of the others, so a picture
// for the other width serves too, if it fits.
func drawing(w page.Want, others ...int) (g *page.Drawing, redo bool) {
	load := func() *page.Drawing {
		v, _ := drawings.Load(w)
		g, _ := v.(*page.Drawing)
		return g
	}
	g = load()
	if w.Cell == (page.Cell{}) || g != nil && g.Pic != nil {
		return g, false
	}
	own, most := g != nil, w.W
	for _, n := range append([]int{most}, others...) {
		for look := range page.Looks {
			w.W, w.Look = n, look
			if other := load(); other != nil && other.Pic != nil && other.Pic.Cols <= most {
				return other, !own
			} else if g == nil && n == most {
				g = other
			}
		}
	}
	return g, false
}

// SetCell says how large a character is, so that diagrams can be pictures. With
// a size of zero they are text.
func (a *App) SetCell(c page.Cell) {
	if c.W <= 0 || c.H <= 0 {
		c = page.Cell{}
	}
	if c == a.cell {
		return
	}
	a.cell = c
	if a.lay != nil {
		a.change(nil, func() {})
	}
}

const gutterPage = 3

// column is how wide a page is in Reader Light, about as many letters as the
// browser extension has on a line. A table can be a quarter wider, as there.
const column = 100

func isMarkdown(p string) bool {
	e := strings.ToLower(path.Ext(p))
	return e == ".md" || e == ".markdown"
}

// noPage says why a file cannot be shown as a page.
func (f *file) noPage() string {
	special := func(v doc.Version) bool { return v.Mode == "120000" || v.Mode == "160000" }
	switch {
	case f.described:
		return ""
	case f.message || !isMarkdown(f.Path):
		return "Only Markdown files have pages"
	case f.Group == doc.Conflicted || f.clash:
		return "A file with conflicts cannot be shown as a page"
	case special(f.Old()) || special(f.New()):
		return "A symbolic link or submodule cannot be shown as a page"
	case f.Binary:
		return "A binary file cannot be shown as a page"
	case f.problem != "":
		return f.problem
	case f.tooLarge && !f.wanted:
		return "This is a large file. Enter loads it"
	}
	return ""
}

// only gives the side of a file that has one version, or -1.
func (f *file) only() int {
	if f.read {
		return 1
	}
	switch f.Status {
	case 'D':
		return 0
	case 'A', '?':
		return 1
	}
	return -1
}

// sides says which versions a page needs.
func (f *file) sides(two bool) []int {
	if s := f.only(); s >= 0 {
		return []int{s}
	}
	if two {
		return []int{0, 1}
	}
	return []int{1}
}

func (f *file) ready(two bool) bool {
	for _, s := range f.sides(two) {
		if f.md.parsed.docs[s] == nil {
			return false
		}
	}
	return f.hasText()
}

// advance shows the page that was asked for, once it is ready.
func (f *file) advance() bool {
	if f.md.next == nil || !f.ready(f.md.next.two) {
		return false
	}
	f.md.paged, f.md.diff, f.md.two, f.md.next = true, false, f.md.next.two, nil
	f.collapsed, f.opened = false, false
	return true
}

const (
	preparing    = "Preparing the page. Press v again to stop"
	otherVersion = "There is no other version of this file"
)

// leave shows the diff until the user wants the page again.
func (m *markdown) leave() { m.paged, m.diff, m.next = false, true, nil }

// isPage is true for a file that is a page, or will be when it is ready.
func (f *file) isPage() bool { return (f.md.paged || f.md.next != nil) && f.noPage() == "" }

// togglePage switches a file between its page and its diff. A collapsed file
// expands as a page.
func (a *App) togglePage(fi int) {
	f := a.doc.files[fi]
	why := f.noPage()
	switch {
	case f.md.paged && why == "" && f.collapsed:
		a.change([]int{fi}, func() { f.collapsed, f.opened = false, false })
		a.msg = "Page"
		return
	case f.md.paged && why == "":
		a.change([]int{fi}, f.md.leave)
		a.msg = "Diff"
		if f.described {
			a.msg = "The original text"
		} else if f.read {
			a.msg = "Text"
		}
		return
	case f.md.next != nil:
		f.md.next = nil
		a.msg = "The file stays a diff"
		if f.described {
			a.msg = "The original text stays"
		} else if f.read {
			a.msg = "The text stays"
		}
		return
	}
	if why != "" {
		a.msg = why
		return
	}
	a.askPage(fi, f.md.two, "Page")
}

// askPage asks for a page. If it is not ready, the current view stays.
func (a *App) askPage(fi int, two bool, done string) {
	f := a.doc.files[fi]
	f.md.next = &target{two}
	if f.ready(two) {
		a.change([]int{fi}, func() { f.advance() })
		a.msg = done
		return
	}
	a.msg = preparing
	a.schedule()
}

// togglePages switches a page between one page and two.
func (a *App) togglePages(fi int) {
	f := a.doc.files[fi]
	switch {
	case a.W < 100:
		a.msg = "Two pages need 100 columns"
	case f.only() >= 0:
		a.msg = otherVersion
	case !f.md.paged: // it is still being prepared
		a.askPage(fi, !f.md.next.two, map[bool]string{true: "Two pages", false: "Page"}[!f.md.next.two])
	case f.md.next != nil:
		f.md.next = nil
		a.msg = "The page stays as it is"
	case f.md.two:
		a.change([]int{fi}, func() { f.md.two = false })
		a.msg = "One page"
	default:
		a.askPage(fi, true, "Two pages")
	}
}

// source gives one side as goldmark needs it, and the unit of each line.
func source(t *doc.Text, side int) (string, []int32) {
	us := t.Side(side)
	var b strings.Builder
	b.Grow(len(t.Buf))
	for _, u := range us {
		l := t.Units[u].N
		if side == 0 {
			l = t.Units[u].O
		}
		b.WriteString(t.Line(l))
		b.WriteByte('\n')
	}
	return b.String(), us
}

func (a *App) readSide(f *file, t *doc.Text, side int) (*version, error) {
	s, us := source(t, side)
	read := a.helper.Read
	if f.described {
		read = a.helper.Describe
	}
	d, err := read(s)
	if err != nil {
		return nil, err
	}
	return &version{d, us}, nil
}

// missing gives the versions that a file's page still needs.
func (f *file) missing() (out []int) {
	if !f.hasText() || !f.md.paged && f.md.next == nil {
		return nil
	}
	two := f.md.paged && f.md.two || f.md.next != nil && f.md.next.two
	for _, s := range f.sides(two) {
		if f.md.parsed.docs[s] == nil {
			out = append(out, s)
		}
	}
	return
}

// refuse returns to the diff after a page could not be made. For a file that is
// not on the screen it says nothing, because the user did not ask. v tries again.
func (a *App) refuse(f *file, err error, seen bool) {
	seen = seen || f.md.next != nil
	if f.md.paged && f.ready(false) && f.md.next != nil { // only the second page failed
		f.md.two, f.md.next = false, nil
	} else {
		f.md.leave()
	}
	if !seen {
		return
	}
	name := f.label()
	if f.described {
		name = "the description"
	}
	a.msg, a.noted = "The page of "+name+" could not be made: "+err.Error(), a.refreshing
}

// mostReads is how many versions are read at once. More would only wait for a
// hidden copy, and keep the pages of the next document waiting too.
const mostReads = 4

// schedulePages starts reading, drawing and colouring for pages.
func (a *App) schedulePages(order func(func(int) bool)) {
	d, gen := a.doc, a.gen
	order(func(i int) bool {
		f := d.files[i]
		for _, side := range f.missing() {
			if f.md.parsed.reading[side] || a.pageReads >= mostReads {
				continue
			}
			f.md.parsed.reading[side] = true
			a.pageReads++
			t := f.text
			a.background(func() {
				v, err := a.readSide(f, t, side)
				a.post(func() {
					a.pageReads--
					if gen != a.gen || f.text != t {
						return
					}
					f.md.parsed.reading[side] = false
					switch {
					case err == nil:
						f.md.parsed.docs[side] = v
						if f.advance() && a.msg == preparing {
							a.msg = map[bool]string{true: "Two pages", false: "Page"}[f.md.two]
						}
					case f.md.paged || f.md.next != nil:
						f0, f1 := 0, -1
						if !a.none() {
							f0, f1 = a.visible()
						}
						a.refuse(f, err, f0 <= i && i <= f1)
					default:
						return
					}
					a.lay[i], a.stale = nil, true
					a.count()
				})
			})
		}
		if i >= len(a.lay) || a.lay[i] == nil || a.lay[i].page == nil {
			return true
		}
		for _, l := range a.lay[i].page.lines {
			if l == nil {
				continue
			}
			for _, w := range l.Wants {
				a.draw(w)
			}
		}
		for _, w := range a.lay[i].page.redo {
			a.draw(w)
		}
		a.paintPage(f)
		return true
	})
}

// draw starts to draw a diagram, unless enough others are being drawn.
func (a *App) draw(w page.Want) {
	w.Cell, w.Look = a.cfg.cell, a.cfg.look
	if _, ok := drawings.Load(w); ok || a.drawing[w] || len(a.drawing) >= 3 {
		return
	}
	a.drawing[w] = true
	a.background(func() {
		g := a.helper.Draw(w)
		a.post(func() {
			delete(a.drawing, w)
			drawings.Store(w, g)
			for i, l := range a.lay {
				if q := (page.Want{Src: w.Src, W: w.W}); l != nil && l.page != nil && l.page.wants(q) {
					a.lay[i], a.stale = nil, true
				}
			}
		})
	})
}

func (p *pageRows) wants(w page.Want) bool {
	for _, l := range p.lines {
		if l != nil {
			for _, x := range l.Wants {
				if x == w {
					return true
				}
			}
		}
	}
	return slices.Contains(p.redo, w)
}

// paintPage colours the code blocks of a page.
func (a *App) paintPage(f *file) {
	e := a.engine
	for side, v := range f.md.parsed.docs {
		p := &f.md.parsed
		if v == nil || p.colours[e][side] != nil || p.colouring[e][side] || len(a.paint) == cap(a.paint) {
			continue
		}
		p.colouring[e][side] = true
		t := f.text
		a.paint <- func(c *colour.Colourer) {
			r := colourBlocks(c, e, v.Doc)
			a.post(func() {
				if f.text == t {
					f.md.parsed.colouring[e][side] = false
					f.md.parsed.colours[e][side] = &r
				}
			})
		}
	}
}

func colourBlocks(c *colour.Colourer, e colour.Engine, d *page.Doc) [][]uint32 {
	out := make([][]uint32, len(d.Parts))
	budget := colour.NewBudget()
	for i := 0; i < len(d.Parts); {
		p := &d.Parts[i]
		if p.Kind != page.Block {
			i++
			continue
		}
		var b strings.Builder
		k := i
		for ; k < len(d.Parts) && d.Parts[k].Kind == page.Block && d.Parts[k].Outer == p.Outer; k++ {
			b.WriteString(d.Parts[k].Text)
			b.WriteByte('\n')
		}
		if name := colour.FileFor(p.Lang); name != "" && !budget.Spent() {
			r := c.Colour(e, name, doc.Plain(b.String()))
			for j := i; j < k; j++ {
				out[j] = r[1].Line(int32(j - i))
			}
		}
		i = k
	}
	return out
}

// pagesReady is true when nothing more will change on a file's page.
func (a *App) pagesReady(i int) bool {
	f := a.doc.files[i]
	if f.loaded && !f.hasText() { // it could not be read. The page comes if a refresh can
		return true
	}
	if f.md.next != nil || len(f.missing()) > 0 {
		return false
	}
	if i >= len(a.lay) || a.lay[i] == nil || a.lay[i].page == nil {
		return true
	}
	if len(a.lay[i].page.redo) > 0 {
		return false
	}
	for s, l := range a.lay[i].page.lines {
		if l != nil && (len(l.Wants) > 0 || f.md.parsed.colours[a.engine][s] == nil) {
			return false
		}
	}
	return true
}

// readNext reads the pages that a refresh needs for the screen, and then
// returns to swap. It is false if there are none.
func (a *App) readNext(w *swap, to map[int]int, tries int) bool {
	next := w.next
	if a.none() {
		return false
	}
	type job struct {
		n    *file
		side int
		v    *version
		err  error
	}
	var js []job
	from, seen := a.heirs(next.files, to), map[int]bool{}
	f0, f1 := a.visible()
	for i := f0; i <= f1 && len(js) < 64; i++ {
		k := to[i]
		if k < 0 || seen[k] {
			continue
		}
		seen[k] = true
		f, n := a.doc.files[from[k]], next.files[k]
		if !n.pagedAfter(f) || !n.hasText() || n.same(f) && f.hasText() && f.text.Buf == n.text.Buf {
			continue
		}
		for _, side := range n.sides(f.md.two) {
			if n.md.parsed.docs[side] == nil && n.md.bad == nil {
				js = append(js, job{n: n, side: side})
			}
		}
	}
	if len(js) == 0 {
		return false
	}
	ts := make([]*doc.Text, len(js))
	for i := range js {
		ts[i] = js[i].n.text
	}
	a.background(func() {
		var wg sync.WaitGroup
		for i := range js {
			wg.Go(func() { js[i].v, js[i].err = a.readSide(js[i].n, ts[i], js[i].side) })
		}
		wg.Wait()
		a.post(func() {
			for _, j := range js {
				j.n.md.parsed.docs[j.side] = j.v
				if j.err != nil {
					j.n.md.bad = j.err
				}
			}
			a.swap(w, tries+1)
		})
	})
	return true
}

// pagedAfter tells whether a file is a page in its new state n. What a new file
// begins as already says whether it can be one.
func (n *file) pagedAfter(f *file) bool {
	return n.md.paged && !f.md.diff || f.md.paged && n.noPage() == ""
}

// heirs gives, for each new file, the old one whose page or diff it takes over.
// Two can become one, as when the rest of a partly staged file is staged. Then
// the one at the cursor counts, and otherwise the one in the same group.
func (a *App) heirs(next []*file, to map[int]int) map[int]int {
	from := map[int]int{}
	for i, f := range a.doc.files {
		if k := to[i]; k >= 0 {
			if _, ok := from[k]; !ok || next[k].same(f) {
				from[k] = i
			}
		}
	}
	if !a.none() {
		if i, _, _ := a.locate(a.cur); to[i] >= 0 {
			from[to[i]] = i
		}
	}
	return from
}

// keepPage carries over what the user chose for a file, and its page.
func (a *App) keepPage(f, n *file) {
	if n.read && !f.hasText() { // it is shown for the first time
		return
	}
	was := f.md.paged && f.hasText() || f.md.next != nil
	n.md.paged = n.pagedAfter(f)
	n.md.diff, n.md.two, n.md.next = f.md.diff, f.md.two, f.md.next
	if !n.md.paged && n.md.next == nil && !was {
		return
	}
	if n.md.bad != nil {
		a.refuse(n, n.md.bad, true)
	} else if why := n.noPage(); why != "" {
		n.md.next = nil
		if was {
			a.msg, a.noted = why, true
		}
	} else { // what it waited for can be there already
		n.advance()
	}
}

// layoutPage adds the rows of a page.
func (f *file) layoutPage(c config, L *fileLayout, add func(vrow)) {
	two := f.md.two && c.wide && f.only() < 0
	if !f.ready(two) {
		// n and p stop here, because the changes are known already.
		add(vrow{unit: int32(len(f.facts)), a: -1, b: -1, h: 1, kind: kInfo, change: len(f.text.Starts) > 0})
		return
	}
	p := &pageRows{two: two}
	L.page = p
	w := c.page - gutterPage - 1
	if two {
		w = (c.page-1)/2 - gutterPage - 1
	}
	full := w
	paper := page.Paper{On: c.paper, Wide: full}
	if c.paper && !two && w > column {
		p.left, p.wide, w = (w-column)/2, column, column
		paper.Wide = min(full, column*5/4)
	}
	inner := w
	var mu sync.Mutex // a long page is laid out by several goroutines
	for _, s := range f.sides(two) {
		v := f.md.parsed.docs[s]
		p.docs[s] = v
		open := func(s int32) bool { return f.unfolded || f.sects[s] }
		p.lines[s] = v.FoldOn(paper, inner, open, func(src string, w int) *page.Drawing {
			g, redo := drawing(page.Want{Src: src, W: w, Cell: c.cell, Look: c.look}, full-inner+w, min(full, column)-inner+w)
			if redo {
				mu.Lock()
				p.redo = append(p.redo, page.Want{Src: src, W: w})
				mu.Unlock()
			}
			return g
		})
		p.rowOf[s] = make([]int32, len(p.lines[s].All))
		p.setSigns(f.text, s)
	}
	row := func(a, b int) {
		r := vrow{a: int32(a), b: int32(b), h: 1, kind: kPage}
		for s, l := range [2]int{a, b} {
			if l >= 0 {
				p.rowOf[s][l] = int32(len(L.rows))
				r.unit, _ = p.key(s, l)
				r.change = r.change || p.signs[s][l] != ' '
			}
		}
		add(r)
	}
	if !two {
		s := f.sides(false)[0]
		n := len(p.lines[s].All)
		for i := range n {
			if s == 0 {
				row(i, -1)
			} else {
				row(-1, i)
			}
		}
		if n == 0 {
			add(vrow{unit: noText, a: -1, b: -1, h: 1, kind: kInfo, change: len(f.text.Starts) > 0})
		}
		return
	}
	i, j := 0, 0
	until := func(x, y int) { // both sides reach their next common row
		for i < x || j < y {
			l, r := -1, -1
			if i < x {
				l = i
				i++
			}
			if j < y {
				r = j
				j++
			}
			row(l, r)
		}
	}
	x := 0
	starts := [2][]int{p.starts(0), p.starts(1)}
	old, now := p.docs[0], p.docs[1]
	for y := range now.Parts {
		u := now.units[now.Parts[y].From]
		if f.text.Units[u].Change || starts[1][y] < j {
			continue
		}
		for x < len(old.Parts) && old.units[old.Parts[x].From] < u {
			x++
		}
		if x < len(old.Parts) && old.units[old.Parts[x].From] == u && starts[0][x] >= i {
			until(starts[0][x], starts[1][y])
		}
	}
	until(len(p.lines[0].All), len(p.lines[1].All))
	if len(L.rows) > 0 && i+j == 0 {
		add(vrow{unit: noText, a: -1, b: -1, h: 1, kind: kInfo, change: len(f.text.Starts) > 0})
	}
}

// noText stands for a page without any part.
const noText = -2

// endRow is the blank row after a description.
const endRow = -3

// starts gives the first row with text of each part.
func (p *pageRows) starts(side int) []int {
	out := make([]int, len(p.docs[side].Parts))
	for i := range out {
		out[i] = -1
	}
	for i, l := range p.lines[side].All {
		if !l.Blank && out[l.Part] < 0 {
			out[l.Part] = i
		}
	}
	return out
}

// key gives the place of a line: a unit, and bytes into its source line.
func (p *pageRows) key(side, l int) (unit int32, off int) {
	v := p.docs[side]
	at := p.lines[side].All[l].Src
	k := v.LineAt(at)
	return v.units[k], int(at - v.Starts[k])
}

// setSigns takes the change marks from git's lines.
func (p *pageRows) setSigns(t *doc.Text, side int) {
	v, ls := p.docs[side], p.lines[side].All
	sign := byte('+')
	if side == 0 {
		sign = '-'
	}
	p.signs[side] = []byte(strings.Repeat(" ", len(ls)))
	p.mark[side] = make([]bool, len(v.Parts))
	if len(ls) == 0 {
		return
	}
	mark := p.mark[side]
	changed := make([]int32, len(v.units)+1) // how many of the lines before
	for i, u := range v.units {
		changed[i+1] = changed[i]
		if t.Units[u].Change {
			changed[i+1]++
		}
	}
	reach := int32(0) // the end of the last part that touches a line
	ends := make([]int32, len(v.Parts))
	for i := range v.Parts {
		q := &v.Parts[i]
		mark[i] = changed[q.To] > changed[q.From]
		reach = max(reach, q.To)
		ends[i] = reach
	}
	at := func(u int32) int32 { // the first source line at or after a unit
		return int32(sort.Search(len(v.units), func(i int) bool { return v.units[i] >= u }))
	}
	for h := range t.Starts {
		lo, hi := at(t.Starts[h]), at(t.Ends[h])
		if lo < hi { // lines on this side
			k := sort.Search(len(ends), func(i int) bool { return ends[i] > lo })
			if k == len(ends) {
				mark[k-1] = true
			} else if v.Parts[k].From >= hi {
				mark[k] = true
			}
			continue
		}
		if p.two || side == 0 {
			continue
		}
		k := sort.Search(len(ls), func(i int) bool { return v.LineAt(ls[i].Src) >= lo })
		p.signs[side][min(k, len(ls)-1)] = '-'
	}
	for i := range ls {
		k := int(ls[i].Part)
		is := mark[k]
		if ls[i].Blank && k == 0 { // above all text
			is = false
		} else if ls[i].Blank { // marked if everything around it is new
			from, to := max(0, v.Parts[k-1].To-1), v.Parts[k].From+1
			is = is && mark[k-1] && from < to && changed[to]-changed[from] == to-from
		}
		if is {
			p.signs[side][i] = sign
		}
	}
}

// band is the table that was drawn last on a side: its first part, and its width.
type band struct{ table, first, wide int32 }

// shaded gives the width of the shade behind a row of a page: the width of the
// table, for its heading and every second row below that, and otherwise 0. Only
// tables on the screen are looked at, because a page can be long.
func (p *pageRows) shaded(side int, l *page.Line) int32 {
	parts := p.docs[side].Parts
	q := &parts[l.Part]
	if q.Kind != page.Row || l.Blank || l.Code {
		return 0
	}
	b := &p.bands[side]
	if b.table != q.Table {
		*b = band{table: q.Table, first: l.Part}
		for b.first > 0 && parts[b.first-1].Table == q.Table {
			b.first--
		}
		ls := p.lines[side].All
		for i := sort.Search(len(ls), func(i int) bool { return ls[i].Part >= b.first }); i < len(ls) && ls[i].Part == b.first; i++ {
			for _, g := range ls[i].Segs {
				if edge(g.S) && strings.Contains(g.S, "\u2500") {
					b.wide = int32(utf8.RuneCountInString(g.S))
				}
			}
		}
	}
	if (l.Part-b.first)%2 != 0 {
		return 0
	}
	return b.wide
}

// lined is true for a row that is only a line of a grid.
func lined(l *page.Line) bool {
	return len(l.Segs) > 0 && strings.Contains(l.Segs[len(l.Segs)-1].S, "\u2500")
}

// edge is true for text that only draws lines.
func edge(s string) bool {
	return s != "" && strings.Trim(s, "\u2550\u2500\u2502\u253c\u258c\u250c\u252c\u2510\u251c\u2524\u2514\u2534\u2518 ") == ""
}

// box gives the background of the box that a row of a page belongs to, and where
// it begins: a note's, or that of a code block.
func box(l *page.Line) (bg Role, x int32, ok bool) {
	for _, g := range l.Segs {
		if g.St&(page.Accent|page.Warn) != 0 && strings.HasPrefix(g.S, "\u258c") {
			switch {
			case g.St&page.Tip != 0:
				return bgTip, g.X, true
			case g.St&page.Key != 0:
				return bgKey, g.X, true
			case g.St&page.Care != 0:
				return bgCare, g.X, true
			case g.St&page.Warn != 0:
				return bgWarn, g.X, true
			}
			return bgNote, g.X, true
		}
	}
	return bgBlock, l.X, l.Code
}

// pad gives a box half a row more above or below its text, in the blank row
// beside it. Two boxes with one blank row between them stay apart.
func (p *pageRows) pad(side, l int) (sign string, bg Role, x int32) {
	ls := p.lines[side].All
	if !ls[l].Blank {
		return
	}
	if _, _, in := box(&ls[l]); in {
		return
	}
	var above, below bool
	var bg2 Role
	var x2 int32
	if l > 0 {
		bg, x, above = box(&ls[l-1])
	}
	if l+1 < len(ls) {
		bg2, x2, below = box(&ls[l+1])
	}
	switch {
	case above && !below:
		return "\u2580", bg, x
	case below && !above:
		return "\u2584", bg2, x2
	}
	return
}

// label gives the language of a code block on the first of its rows.
func (p *pageRows) label(side, l int) string {
	ln := &p.lines[side].All[l]
	parts := p.docs[side].Parts
	q := &parts[ln.Part]
	if q.Kind != page.Block || q.Lang == "bash" || l > 0 && p.lines[side].All[l-1].Part == ln.Part && !p.lines[side].All[l-1].Blank ||
		ln.Part > 0 && parts[ln.Part-1].Kind == page.Block && parts[ln.Part-1].Outer == q.Outer {
		return ""
	}
	return q.Lang
}

// task is true for an item of a task list, whose box needs no other sign.
func task(q *page.Part) bool {
	return strings.HasPrefix(q.Text, "[ ] ") || strings.HasPrefix(q.Text, "[x] ")
}

// find gives the row of a place on a page.
func (p *pageRows) find(q place) int {
	side := q.side
	if p.lines[side] == nil {
		side = 1 - side
	}
	ls := p.lines[side].All
	if len(ls) == 0 {
		if side = 1 - side; p.lines[side] == nil || len(p.lines[side].All) == 0 {
			return -1
		}
		ls = p.lines[side].All
	}
	k := sort.Search(len(ls), func(i int) bool {
		u, off := p.key(side, i)
		return u > q.unit || u == q.unit && off > q.off
	}) - 1
	if p.docs[side].Described && q.kind == kCode {
		// The line of text may begin with a tag or a sign that has no row.
		n := k + 1
		for n < len(ls) && ls[n].Blank {
			n++
		}
		if n < len(ls) {
			on := int32(-1)
			if k >= 0 {
				on, _ = p.key(side, k)
			}
			if u, _ := p.key(side, n); u == q.unit && (on != u || ls[k].Blank) {
				k = n
			}
		}
	}
	if k < 0 {
		return int(p.rowOf[side][0])
	}
	for k > 0 && ls[k-1].Src == ls[k].Src && ls[k].Blank != q.blank {
		k--
	}
	if u, off := p.key(side, k); u == q.unit && off == q.off {
		for n := q.more; n > 0 && k > 0 && ls[k-1].Src == ls[k].Src && ls[k-1].Blank == ls[k].Blank; n-- {
			k--
		}
	}
	return int(p.rowOf[side][k])
}

// placeOf completes a place for a row of a page.
func (p *pageRows) placeOf(r *vrow, q *place) {
	if r.a < 0 {
		q.side = 1
	} else if r.b < 0 {
		q.side = 0
	}
	l := r.b
	if q.side == 0 {
		l = r.a
	}
	q.unit, q.off = p.key(q.side, int(l))
	ls := p.lines[q.side].All
	q.blank = ls[l].Blank
	for k := int(l) + 1; k < len(ls) && ls[k].Src == ls[l].Src && ls[k].Blank == q.blank; k++ {
		q.more++
	}
}

// hits counts the matches on a page. The old side of an unchanged part is the
// same as its new side, and does not count again.
func (p *pageRows) hits(m matcher) (n int) {
	for s, v := range p.docs {
		if v == nil {
			continue
		}
		for i := range v.Parts {
			if !p.two || s == 1 || p.mark[0][i] {
				m.each(p.lines[s].Shown(&v.Parts[i]), func(int, int) { n++ })
			}
		}
	}
	return
}

// starting tells whether a match begins on a row, and on which side.
func (p *pageRows) starting(r *vrow, m matcher, memo *[2]partHits) int {
	for _, s := range [2]int{1, 0} {
		l := r.b
		if s == 0 {
			l = r.a
		}
		if l < 0 {
			continue
		}
		ln := &p.lines[s].All[l]
		if ln.Blank || p.two && s == 0 && !p.mark[0][ln.Part] {
			continue
		}
		h := &memo[s]
		if !h.ok || h.part != ln.Part {
			*h = partHits{ok: true, part: ln.Part}
			m.each(p.lines[s].Shown(&p.docs[s].Parts[ln.Part]), func(from, _ int) { h.at = append(h.at, int32(from)) })
		}
		if len(h.at) == 0 {
			continue
		}
		if p.docs[s].Parts[ln.Part].Kind == page.Diagram && !ln.Code { // found in its source
			if l == 0 || p.lines[s].All[l-1].Part != ln.Part || p.lines[s].All[l-1].Blank {
				if g := drawn(p.lines[s], int(l)); g {
					return s
				}
			}
			continue
		}
		for _, g := range ln.Segs {
			if g.S != "" {
				continue
			}
			k := sort.Search(len(h.at), func(i int) bool { return h.at[i] >= g.From })
			if k < len(h.at) && h.at[k] < g.To {
				return s
			}
		}
	}
	return -1
}

type partHits struct {
	ok   bool
	part int32
	at   []int32
}

// drawn is true if the diagram at a row is a drawing, and not its source.
func drawn(ls *page.Lines, l int) bool {
	for i := l; i < len(ls.All) && ls.All[i].Part == ls.All[l].Part; i++ {
		if ls.All[i].Code {
			return false
		}
	}
	return true
}

// copySource gives the original source of the parts on some rows, as one
// unbroken range of lines.
func (f *file) copySource(p *pageRows, rows []vrow, side int) (string, int) {
	if !p.two {
		side = f.sides(false)[0]
	}
	v := p.docs[side]
	line := func(r *vrow) int32 {
		if side == 0 {
			return r.a
		}
		return r.b
	}
	first, last := int32(-1), int32(-1) // parts
	top, end := int32(-1), int32(-1)    // lines of the page
	for i := range rows {
		l := line(&rows[i])
		if rows[i].kind != kPage || l < 0 {
			continue
		}
		ln := &p.lines[side].All[l]
		if ln.Blank && len(rows) > 1 {
			continue
		}
		if first < 0 {
			first, top = ln.Part, l
		}
		last, end = ln.Part, l
	}
	if first < 0 {
		return "", 0
	}
	above := int32(0) // blank rows before all text
	for p.lines[side].All[above].Blank {
		above++
	}
	if top <= above && int(end) == len(p.lines[side].All)-1 {
		return f.lines(side, v, 0, int32(len(v.units)))
	}
	from, to := v.Parts[first].From, v.Parts[last].To
	same := func(i, k int32) bool {
		return k >= 0 && int(k) < len(v.Parts) && v.Parts[k].Kind == page.Block && v.Parts[k].Outer == v.Parts[i].Outer
	}
	// A whole code block takes its fences with it.
	stop := first
	for v.Parts[first].Kind == page.Block && same(first, stop+1) {
		stop++
	}
	if v.Parts[first].Kind == page.Block && !same(first, first-1) && last >= stop {
		from = v.Parts[first].Outer[0]
	}
	begin := last
	for v.Parts[last].Kind == page.Block && same(last, begin-1) {
		begin--
	}
	if v.Parts[last].Kind == page.Block && !same(last, last+1) && first <= begin {
		to = v.Parts[last].Outer[1]
	}
	return f.lines(side, v, from, to)
}

func (f *file) lines(side int, v *version, from, to int32) (string, int) {
	var b strings.Builder
	for _, u := range v.units[from:to] {
		l := f.text.Units[u].N
		if side == 0 {
			l = f.text.Units[u].O
		}
		b.WriteString(f.text.Original(l))
	}
	return b.String(), int(to - from)
}

func (a *App) drawPage(f *Frame, x, y, w int, d *file, L *fileLayout, r *vrow, c look) {
	if !L.page.two {
		s, l := 1, r.b
		if l < 0 {
			s, l = 0, r.a
		}
		a.drawPageSide(f, x, y, w, d, L.page, s, l, true, c)
		return
	}
	half := (w - 1) / 2
	a.drawPageSide(f, x, y, half, d, L.page, 0, r.a, a.side == 0, c)
	f.put(x+half, y, "\u2502", 1, false, Style{FG: bgSel, BG: bgMain})
	a.drawPageSide(f, x+half+1, y, w-half-1, d, L.page, 1, r.b, a.side == 1, c)
}

func (a *App) drawPageSide(f *Frame, x, y, w int, d *file, p *pageRows, side int, l int32, mine bool, c look) {
	base := Style{FG: fgText, BG: bgMain}
	if l < 0 {
		base.BG = bgBlank
	}
	c.pick = c.pick && mine
	light(&base, c)
	if !mine {
		base.Mark = NoMark
	}
	f.fill(x, y, w, base)
	if l < 0 {
		return
	}
	ln := &p.lines[side].All[l]
	part := &p.docs[side].Parts[ln.Part]
	if s := p.signs[side][l]; s != ' ' {
		st := base
		st.FG, st.BG = fgAdd, bgAddHi
		if s == '-' {
			st.FG, st.BG = fgDel, bgDelHi
		}
		f.put(x+p.left, y, string(rune(s)), 1, false, st)
	}
	x0, end := x+p.left+gutterPage, x+w
	if p.wide > 0 && (part.Kind != page.Row || ln.Blank) { // a table can be wider
		end = min(end, x0+p.wide+1)
	}
	plain := !c.cur && !c.pick
	if a.cfg.paper && plain {
		if sign, bg, from := p.pad(side, int(l)); sign != "" {
			st := base
			st.FG = bg
			for k := x0 + int(from); k < end-1; k++ {
				f.put(k, y, sign, 1, false, st)
			}
		}
		if bg, from, ok := box(ln); ok && bg != bgBlock {
			base.BG = bg
			f.fill(x0+int(from), y, end-x0-int(from)-1, base)
		}
	}
	if ln.Code && plain {
		st := base
		st.BG = bgBlock
		f.fill(x0+int(ln.X), y, end-x0-int(ln.X)-1, st)
		base.BG = bgBlock
	}
	if n := p.shaded(side, ln); n > 0 && plain && !(a.cfg.paper && lined(ln)) {
		out := base
		base.BG = bgStripe
		from, to := x0+int(ln.X), min(x0+int(ln.X)+int(n), end)
		f.fill(from, y, to-from, base)
		if a.cfg.paper { // the shade stays inside the grid
			defer func() { f.C[y*f.W+from].St.BG, f.C[y*f.W+to-1].St.BG = out.BG, out.BG }()
		}
	}
	if ln.Blank && len(ln.Segs) == 0 {
		return
	}
	if ln.Pic != nil {
		st := Style{FG: fgText, BG: bgMain}
		for k := range min(ln.Pic.Cols, end-x0-int(ln.X)) {
			f.C[y*f.W+x0+int(ln.X)+k] = Cell{S: " ", St: st, Pic: ln.Pic, PX: int16(k), PY: int16(ln.PicY)}
		}
		if c.cur { // a picture cannot be highlighted
			f.put(x0-2, y, "\u25b8", 1, false, dress(base, page.Accent))
		}
	}
	text := p.lines[side].Shown(part)
	var m matcher
	if a.query != "" {
		m = newMatcher(a.query)
		if part.Kind == page.Diagram && !ln.Code && !ln.Blank && drawnPart(p.lines[side], int(l)) {
			if b, _ := m.next(text, 0); b >= 0 { // found in the source of a drawing
				st := base
				st.BG, st.Mark = bgMatch, Match
				if c.cur {
					st.BG = bgMatchCur
				}
				f.fill(x0-2, y, gutterPage-1, st)
			}
		}
	}
	var cs []uint32
	if part.Kind == page.Block {
		if all := d.md.parsed.colours[a.engine][side]; all != nil {
			cs = (*all)[ln.Part]
		}
	}
	a.drawSegs(f, x0, y, end, ln, part, text, base, cs, m, c.cur)
	if s := p.label(side, int(l)); s != "" && a.cfg.paper {
		n, st := 0, base
		st.FG = fgMuted
		doc.Walk(s, 0, 0, func(_ int, _ string, w int, _ bool) bool { n += w; return true })
		from := end - 3 - n
		for k := from - 1; k < end; k++ {
			if k <= x0+int(ln.X) || f.C[y*f.W+k].S != " " { // there is code
				return
			}
		}
		f.text(from, y, end, s, st)
	}
}

// drawSegs draws the text of one row of a page.
func (a *App) drawSegs(f *Frame, x0, y, end int, ln *page.Line, part *page.Part, text string, base Style, cs []uint32, m matcher, cur bool) {
	for _, g := range ln.Segs {
		at := x0 + int(g.X)
		stop := min(end, at+int(g.W))
		if g.S != "" {
			st, s := dress(base, g.St), g.S
			bar := strings.HasPrefix(s, "\u258c")
			if a.cfg.paper {
				switch {
				case bar && g.St&page.Dim != 0:
					s = strings.Replace(s, "\u258c", "\u258e", 1) // thinner
				case bar && base.BG >= bgNote && base.BG <= bgWarn, g.St&page.Accent != 0 && task(part) && strings.Trim(s, "\u2022\u25e6\u25aa ") == "":
					continue
				}
			}
			switch {
			case g.St&page.Accent != 0 && strings.Trim(g.S, "\u2550\u2500") == "":
				st.FG = fgUnder
			case g.St&page.Dim != 0 && edge(g.S):
				st.FG = fgRule
			case g.St == page.Accent && !bar:
				st.FG = fgBullet
			}
			doc.Walk(s, 0, 0, func(_ int, s string, n int, odd bool) bool {
				if at+n > stop {
					return false
				}
				at = f.put(at, y, s, n, odd, st)
				return true
			})
			continue
		}
		a.drawText(f, at, y, stop, text, part, g, base, cs, m, cur)
	}
}

func drawnPart(ls *page.Lines, l int) bool {
	for l > 0 && ls.All[l-1].Part == ls.All[l].Part && !ls.All[l-1].Blank {
		l--
	}
	return drawn(ls, l)
}

func (a *App) drawText(f *Frame, x, y, stop int, text string, part *page.Part, g page.Seg, base Style, cs []uint32, m matcher, cur bool) {
	from, to := int(g.From), int(g.To)
	var ms [][2]int // only the text near this row is searched
	if m.q != "" {
		b, e := max(0, from-4*len(m.q)), min(len(text), to+4*len(m.q))
		for b < from && !utf8.RuneStart(text[b]) {
			b++
		}
		m.each(text[b:e], func(i, j int) { ms = append(ms, [2]int{b + i, b + j}) })
	}
	raw := part.Kind == page.Row && text == part.Raw
	k := sort.Search(len(part.Spans), func(i int) bool { return int(part.Spans[i].Off) > from }) - 1
	n := sort.Search(len(cs), func(i int) bool { return int(cs[i]>>4) > from }) - 1
	doc.Walk(text[:to], from, 0, func(off int, s string, w int, odd bool) bool {
		if x+w > stop {
			return false
		}
		for k+1 < len(part.Spans) && int(part.Spans[k+1].Off) <= off {
			k++
		}
		for n+1 < len(cs) && int(cs[n+1]>>4) <= off {
			n++
		}
		st := base
		if part.Kind == page.Block || part.Kind == page.Diagram || raw {
			st.FG = classFG[colour.Plain]
			if n >= 0 {
				st.FG = classFG[cs[n]&15]
			}
			if part.Bare && st.FG == fgPlain {
				st.FG = fgBare
			}
			st.Italic = a.cfg.paper && st.FG == fgComment
		} else if k >= 0 {
			st = dress(base, part.Spans[k].St)
			if part.Kind == page.Heading && st.FG == fgAccent {
				st.FG = fgHead
			}
			if a.cfg.paper {
				st.Under = part.Spans[k].St&page.Link != 0
				if off < 3 && task(part) {
					st.FG = fgMuted
				}
			}
		}
		for len(ms) > 0 && off >= ms[0][1] {
			ms = ms[1:]
		}
		if len(ms) > 0 && off >= ms[0][0] {
			st.BG, st.Mark = bgMatch, Match
			if cur {
				st.BG, st.FG = bgMatchCur, fgText
			}
		}
		x = f.put(x, y, s, w, odd, st)
		return true
	})
}

// dress gives a page's styles their colours.
func dress(st Style, p page.Style) Style {
	st.Bold = st.Bold || p&page.Bold != 0
	st.Italic, st.Strike = p&page.Italic != 0, p&page.Strike != 0
	switch {
	case p&page.Care != 0:
		st.FG = fgCare
	case p&page.Warn != 0:
		st.FG = fgWarn
	case p&page.Tip != 0:
		st.FG = fgTip
	case p&page.Key != 0:
		st.FG = fgKey
	case p&page.Accent != 0:
		st.FG = fgAccent
	case p&page.Dim != 0:
		st.FG = fgMuted
	case p&page.Code != 0:
		st.FG = fgCode
	case p&page.Link != 0:
		st.FG = fgLink
	}
	if p&page.Code != 0 && st.BG != bgPick {
		st.BG = bgCode
	}
	return st
}

// pageLabel is the button that switches between the diff and the page.
func (a *App) pageLabel(d *file) (x int, s string) {
	l, w := a.openLabel(d)
	if w == 0 || !isMarkdown(d.Path) || d.noPage() != "" {
		return 0, ""
	}
	s = "[Diff] Page "
	if d.md.paged {
		s = " Diff [Page]"
	}
	if d.read {
		s = strings.Replace(s, "Diff", "Text", 1)
	}
	return l - len(s) - 2, s
}
