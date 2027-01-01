package view

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/psurti/inloop/internal/colour"
	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/resolve"
)

var (
	stPanel = Style{FG: fgText, BG: bgPanel}
	stMuted = Style{FG: fgMuted, BG: bgPanel}
)

// Frame draws the whole screen as a grid of cells.
func (a *App) Frame() *Frame {
	if w := a.drag; w > 0 {
		a.drag = 0
		a.setSideW(w)
	}
	base := Style{FG: fgText, BG: bgMain}
	f := newFrame(max(a.W, 1), max(a.H, 1), base)
	f.Theme = a.theme
	if a.tooSmall() {
		f.text(0, 0, a.W, "Please enlarge the window", base)
		f.settle()
		return f
	}
	if a.mg != nil {
		a.drawMerge(f)
		a.drawBottom(f)
		if a.help {
			a.drawHelp(f)
		}
		f.settle()
		return f
	}
	a.drawTop(f)
	if a.none() {
		f.text(a.mainX()+1, a.y0()+1, a.W, a.doc.empty, base)
	} else {
		a.drawMain(f)
	}
	if a.sideOn {
		a.drawSide(f)
	}
	a.drawPanel(f)
	a.drawBottom(f)
	a.drawList(f)
	if a.help {
		a.drawHelp(f)
	}
	a.showCursor(f)
	f.settle()
	return f
}

func fullLabel(full bool) string {
	if full {
		return " Full files    "
	}
	return " Changed lines "
}

func (a *App) drawTop(f *Frame) {
	f.fill(0, 0, a.W, stPanel)
	lab := fullLabel(a.cfg.full)
	end := a.W - len(lab) - 2
	if a.maxed && !a.doc.list {
		end -= len(maxLabel)
		f.text(end+1, 0, a.W, maxLabel, Style{FG: fgAccent, BG: bgPanel, Bold: true})
	}
	if n := len(watchLabel); a.hooks.Watch && utf8.RuneCountInString(a.doc.title)+2 < end-n {
		end -= n
		f.text(end+1, 0, a.W, watchLabel, Style{FG: fgAccent, BG: bgPanel, Bold: true})
	}
	x := f.text(1, 0, end, a.doc.title, stMuted)
	f.text(x+2, 0, end, a.doc.subject(), stPanel)
	if a.reading() {
		return
	}
	f.text(a.W-len(lab)-1, 0, a.W, lab, Style{FG: bgMain, BG: fgAccent, Bold: true, Mark: Current})
	if a.y0() == 2 {
		a.drawOperation(f)
	}
}

func (a *App) drawOperation(f *Frame) {
	st := Style{FG: fgWarn, BG: bgPanel, Bold: true}
	f.fill(0, 1, a.W, st)
	op := a.state.Op
	x := f.text(1, 1, a.W, op.Name+" in progress.", st)
	f.text(x+1, 1, a.W, "To continue: "+op.Next, stPanel)
}

func (a *App) drawBottom(f *Frame) {
	y := a.H - 1
	f.fill(0, y, a.W, stPanel)
	long := "q quit  ? help  b sidebar  f full files  n next change  / search  r refresh"
	short := "q quit ? help b side f full n next / find r refresh"
	tiny := "q ? b f n / r"
	if a.mg != nil {
		long = "q back  ? help  n next undecided  , left  . right  u undo  w save  W resolved"
		short = "q back ? help n next , left . right w save W done"
		tiny = "q ? n , . w W"
		switch {
		case a.mg.f.Kind == resolve.Whole:
			long, short, tiny = "q back  ? help  ,  .  choose  W resolved", "q back ? help , . choose W done", "q ? , . W"
		case a.mg.f.Kind == resolve.Shell:
			long, short, tiny = "q back  ? help  ] next conflicted file", "q back ? help ] next file", "q ? ]"
		}
	}
	if a.reading() {
		long = "q quit  ? help  b files  v page or text  / search  o editor  r read again"
		short = "q quit ? help b files v page / find r again"
		tiny = "q ? b v / r"
	}
	msg, st := "", stPanel
	switch {
	case a.searching:
		f.text(0, y, a.W, a.searchLine(), stPanel)
		return
	case a.toLine.open:
		f.text(0, y, a.W, a.lineText(), stPanel)
		return
	case a.sift.open:
		a.renewFilter()
		f.text(0, y, a.W, a.filterLine(), stPanel)
		return
	case a.ask != nil:
		msg, st.FG = a.ask.text, fgWarn
	case a.esc:
		msg = "Esc-  waiting for a second key"
	case a.prefix:
		f.text(1, y, a.W, prefixHelp, st)
		return
	case a.busy != "":
		msg = a.busy
	case a.msg != "":
		msg = a.msg
	case a.seeking != "":
		msg = a.seeking
	case a.opening:
		if msg = "Opening the commit"; a.reading() {
			msg = "Opening " + a.shelf.opening
		} else if a.getting != 0 {
			msg = fmt.Sprintf("Fetching pull request #%d", a.getting)
		} else if a.cmpAsked == a.asked && a.cmpDoc == nil && a.cmp != nil {
			msg = "Reading the comparison"
		}
	case a.digging != nil:
		msg = noHistory
	case a.pick != nil:
		from, to := a.picked()
		msg = "Selecting " + plural(to-from+1, "row", "rows") + ". y copies, Ctrl+G stops"
	}
	if msg == "" && a.overText() { // the hints stay the same from line to line
		k := tiny
		if a.W >= 120 {
			k = short
		}
		end := a.W - len(k) - 2
		f.text(end+1, y, a.W, k, stMuted)
		f.text(1, y, end, a.blameLine(end-2), stMuted)
		return
	}
	if msg == "" {
		for _, k := range []string{long, short, tiny} {
			if len(k)+2 <= a.W {
				f.text(1, y, a.W, k, stMuted)
				return
			}
		}
	}
	k := tiny
	if utf8.RuneCountInString(msg)+len(short)+4 <= a.W {
		k = short
	}
	f.text(a.W-len(k)-1, y, a.W, k, stMuted)
	f.text(1, y, a.W-len(k)-2, msg, st)
}

func (a *App) drawMain(f *Frame) {
	x0, w, y0 := a.mainX(), a.mainW(), a.y0()
	fi, i, in := a.locate(a.top)
	from, to := -1, -1
	if a.pick != nil {
		from, to = a.picked()
	}
	_, hi := a.window()
	for y := 0; y < a.body() && a.top+y < hi; y++ {
		L := a.lay[fi]
		r := &L.rows[i]
		at := a.top + y
		c := look{cur: at == a.cur, pick: at >= from && at <= to}
		if y == 0 && r.kind != kHead && !a.doc.files[fi].message {
			a.drawHead(f, x0, y0, w-1, fi, c)
		} else {
			a.drawRow(f, x0, y0+y, w-1, fi, r, in, c)
		}
		in++
		if in >= int(r.h) {
			in = 0
			i++
			if i >= len(L.rows) {
				fi, i = fi+1, 0
			}
		}
	}
	a.drawBar(f)
}

// look says how a row stands out.
type look struct{ cur, pick bool }

func (a *App) drawBar(f *Frame) {
	lo, hi := a.window()
	h, tot := a.body(), max(hi-lo, 1)
	if len(a.barMarks) != h || a.barFrom != lo {
		a.barMarks, a.barFrom = make([]bool, h), lo
		for i, L := range a.lay {
			if a.tops[i] >= lo && a.tops[i] < hi && (a.cfg.full || L.page != nil) {
				for _, m := range L.marks {
					a.barMarks[min(h-1, (a.tops[i]-lo+int(m))*h/max(tot, h))] = true
				}
			}
		}
	}
	t0, t1 := (a.top-lo)*h/tot, (a.top-lo+h)*h/tot
	for y := 0; y < h; y++ {
		st := Style{FG: fgAccent, BG: bgPanel}
		if y >= t0 && y <= t1 {
			st.BG = bgSel
			if tot > h {
				st.Mark = Current
			}
		}
		s := " "
		if a.barMarks[y] {
			s = "\u2590"
		}
		f.put(a.W-1, a.y0()+y, s, 1, false, st)
	}
}

const openText = "Open File"

func counts(d *file) (string, string) {
	switch {
	case d.Group == doc.Conflicted:
		return "", d.ConflictText()
	case d.Binary:
		return "", "binary"
	case !d.Counted:
		return "", ""
	}
	return "+" + strconv.Itoa(d.Added), "-" + strconv.Itoa(d.Removed)
}

// openLabel gives the position of a header's Open File button.
func (a *App) openLabel(d *file) (x, w int) {
	if a.mainW() < 80 {
		return 0, 0
	}
	add, del := counts(d)
	return a.W - 1 - len(add) - len(del) - 4 - len(openText), len(openText)
}

const resolveText = "Resolve"

// resolveLabel gives the position of a conflicted file's Resolve button.
func (a *App) resolveLabel(d *file) (x, w int) {
	l, w := a.openLabel(d)
	if w == 0 || d.Group != doc.Conflicted {
		return 0, 0
	}
	return l - len(resolveText) - 2, len(resolveText)
}

func (a *App) drawHead(f *Frame, x, y, w, fi int, c look) {
	d := a.doc.files[fi]
	st := Style{FG: fgText, BG: bgPanel, Bold: true}
	if c.cur {
		st.BG, st.Mark = bgSel, Current
	}
	f.fill(x, y, w, st)
	mut := st
	mut.FG, mut.Bold = fgMuted, false
	arrow := "\u25be "
	if d.collapsed {
		arrow = "\u25b8 "
	}
	add, del := counts(d)
	end := x + w
	n := end - len(add) - len(del) - 2
	g, r := mut, mut
	g.FG, r.FG = fgAdd, fgDel
	k := f.text(n, y, end, add, g)
	f.text(k+1, y, end, del, r)
	if l, lw := a.openLabel(d); lw > 0 {
		b := mut
		b.FG = fgAccent
		f.text(l, y, end, openText, b)
		n = l
		if pl, s := a.pageLabel(d); s != "" {
			f.text(pl, y, end, s, b)
			n = pl
		}
		if rl, rw := a.resolveLabel(d); rw > 0 {
			f.text(rl, y, end, resolveText, b)
			n = rl
		}
	}
	n--
	k = f.text(x+1, y, n, arrow, mut)
	dir, name := "", d.Path
	if i := strings.LastIndexByte(d.Path, '/'); i >= 0 {
		dir, name = d.Path[:i+1], d.Path[i+1:]
	}
	k = f.text(k, y, n, name, st)
	if s := a.countsIn(d); s != "" {
		b := mut
		b.FG = fgAccent
		k = f.text(k+1, y, n, s, b)
	}
	extra := dir
	if d.OldPath != d.Path {
		extra = strings.TrimSpace(extra + "  from " + d.OldPath)
	}
	if d.tooLarge && !d.loaded {
		if !d.wanted {
			extra = "  Large file: " + d.Sizes() + ". Enter loads it"
		} else {
			extra = "  Large file: loading"
		}
	}
	if s := map[byte]string{'A': "added", 'D': "deleted"}[d.Status]; s != "" {
		extra += "  " + s
	}
	if d.Group != doc.InCommit {
		extra = strings.ToLower(d.Group.String()) + "  " + strings.TrimSpace(extra)
	}
	f.text(k+1, y, n, extra, mut)
}

func (a *App) drawRow(f *Frame, x, y, w, fi int, r *vrow, in int, c look) {
	d := a.doc.files[fi]
	switch r.kind {
	case kHead:
		a.drawHead(f, x, y, w, fi, c)
	case kGap, kInfo:
		st := Style{FG: fgMuted, BG: bgPanel}
		s := fmt.Sprintf("   \u22ef  %d unchanged lines", r.b-r.a)
		if r.kind == kInfo {
			st.BG, s = bgMain, ""
			if r.unit == endRow {
			} else if r.unit == noText && d.described {
				s = "   It has no visible description. v shows the original text"
			} else if r.unit == noText {
				s = "   This version has no text"
				if r.change {
					s = "-" + s[1:]
				}
			} else if int(r.unit) < len(d.facts) {
				s = "   " + d.facts[r.unit]
				if d.Group == doc.Conflicted || d.problem != "" {
					st.FG = fgWarn
				}
			} else if in == 0 {
				s = "   Loading"
				if d.hasText() && d.md.paged {
					s = "   Preparing the page"
				}
			}
		}
		if c.cur || c.pick {
			st.BG, st.Mark = bgSel, Current
		}
		f.fill(x, y, w, st)
		f.text(x, y, x+w, s, st)
	case kPage:
		a.drawPage(f, x, y, w, d, a.lay[fi], r, c)
	case kCode:
		switch {
		case d.message:
			a.drawMessage(f, x, y, w, d, r, in, c)
		case r.one:
			side := a.sideOf(fi, r)
			a.drawSideCode(f, x, y, w, d, r, r.line(side), side, in, c)
		case a.cfg.split:
			half := (w - 1) / 2
			a.drawSideCode(f, x, y, half, d, r, r.a, 0, in, c)
			f.put(x+half, y, "\u2502", 1, false, Style{FG: bgSel, BG: bgMain})
			a.drawSideCode(f, x+half+1, y, w-half-1, d, r, r.b, 1, in, c)
		default:
			a.drawUnified(f, x, y, w, d, r, in, c)
		}
	}
}

func (a *App) drawMessage(f *Frame, x, y, w int, d *file, r *vrow, in int, c look) {
	st := Style{FG: fgText, BG: bgMain}
	switch {
	case int(r.unit) < d.meta:
		st.FG = fgMuted
		if r.unit == 0 {
			st.FG = fgWarn
		}
	case int(r.unit) == d.meta+1:
		st.Bold = true
	}
	light(&st, c)
	f.fill(x, y, w, st)
	a.drawCode(f, x+2, y, a.cfg.width(r), d, r, r.b, 1, in, st)
}

func light(st *Style, c look) {
	if c.cur {
		st.BG, st.Mark = bgCur, Current
	}
	if c.pick {
		st.BG, st.Mark = bgPick, Current
	}
}

func (a *App) drawUnified(f *Frame, x, y, w int, d *file, r *vrow, in int, c look) {
	side, l := 1, r.b
	if l < 0 {
		side, l = 0, r.a
	}
	st, sign := back(d, r, side, c)
	f.fill(x, y, w, st)
	if in == 0 {
		num := st
		num.FG = fgMuted
		o, n := 0, 0
		if r.a >= 0 {
			o = d.text.Number(r.unit, 0)
		}
		if r.b >= 0 {
			n = d.text.Number(r.unit, 1)
		}
		ts := a.on(d, r.unit, r.a, r.b)
		at, mark := x, x
		if len(ts) > 0 {
			at, mark = markAt(x, gutterUni, o, n)
		}
		if o > 0 {
			f.text(at, y, at+6, fmt.Sprintf("%5d", o), num)
		}
		if n > 0 {
			f.text(at+6, y, x+12, fmt.Sprintf("%5d", n), num)
		}
		f.text(x+12, y, x+13, sign, num)
		if len(ts) > 0 {
			a.drawMark(f, mark, y, st, ts)
		}
	}
	a.drawCode(f, x+gutterUni, y, a.cfg.width(r), d, r, l, side, in, st)
}

// back gives the background of a line and its sign.
func back(d *file, r *vrow, side int, c look) (Style, string) {
	st, sign := Style{FG: fgText, BG: bgMain}, " "
	cur := bgCur
	if r.change && d.found == nil {
		switch {
		case d.text.Sections != nil:
			switch d.text.Sections[r.unit] {
			case doc.Ours:
				st.BG, cur, sign = bgOurs, bgOursCur, "<"
			case doc.Theirs:
				st.BG, cur, sign = bgTheirs, bgTheirsCur, ">"
			case doc.Base:
				sign = "|"
			default:
				st.BG, cur, sign, st.Bold = bgMarker, bgSel, "!", true
			}
		case side == 0:
			st.BG, cur, sign = bgDel, bgDelCur, "-"
		default:
			st.BG, cur, sign = bgAdd, bgAddCur, "+"
		}
	}
	if c.cur {
		st.BG, st.Mark = cur, Current
	}
	if c.pick {
		st.BG, st.Mark = bgPick, Current
	}
	return st, sign
}

func (a *App) drawSideCode(f *Frame, x, y, w int, d *file, r *vrow, l int32, side, in int, c look) {
	mine := side == a.side || r.one
	c.pick = c.pick && mine
	if l < 0 {
		st := Style{FG: fgMuted, BG: bgBlank}
		light(&st, c)
		if !mine {
			st.Mark = NoMark
		}
		f.fill(x, y, w, st)
		return
	}
	st, sign := back(d, r, side, c)
	if !mine {
		st.Mark = NoMark
	}
	f.fill(x, y, w, st)
	if in == 0 {
		n := st
		n.FG, n.Bold = fgMuted, false
		if c.cur && mine {
			n.FG = fgAccent
		}
		l := [2]int32{-1, -1}
		l[side] = r.line(side)
		no := d.text.Number(r.unit, side)
		ts := a.on(d, r.unit, l[0], l[1])
		at, mark := x, x
		if len(ts) > 0 {
			at, mark = markAt(x, gutter, no, 0)
		}
		f.text(at, y, x+6, fmt.Sprintf("%5d", no), n)
		f.text(x+6, y, x+7, sign, n)
		if len(ts) > 0 {
			a.drawMark(f, mark, y, st, ts)
		}
	}
	a.drawCode(f, x+gutter, y, a.cfg.width(r), d, r, l, side, in, st)
}

// differs gives the part of a paired line that is not in its partner.
func (f *file) differs(u int32, side int) (uint32, uint32) {
	x := f.text.Units[u]
	if !x.Change || x.O < 0 || x.N < 0 || x.O == x.N {
		return 0, 0
	}
	v, ok := f.shade[u]
	if !ok {
		o, n := f.text.Line(x.O), f.text.Line(x.N)
		p, e := 0, 0
		for p < len(o) && p < len(n) && o[p] == n[p] {
			p++
		}
		for p > 0 && (p < len(o) && !utf8.RuneStart(o[p]) || p < len(n) && !utf8.RuneStart(n[p])) {
			p--
		}
		for e < len(o)-p && e < len(n)-p && o[len(o)-1-e] == n[len(n)-1-e] {
			e++
		}
		for e > 0 && (!utf8.RuneStart(o[len(o)-e]) || !utf8.RuneStart(n[len(n)-e])) {
			e--
		}
		p, e = words(o, n, p, e)
		v = [4]uint32{uint32(p), uint32(len(o) - e), uint32(p), uint32(len(n) - e)}
		if f.shade == nil || len(f.shade) > 5000 {
			f.shade = map[int32][4]uint32{}
		}
		f.shade[u] = v
	}
	return v[side*2], v[side*2+1]
}

func isWord(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// words widens a difference until it covers whole words.
func words(o, n string, p, e int) (int, int) {
	word := func(s string, i int) bool { return i >= 0 && i < len(s) && isWord(s[i]) }
	if word(o, p) && p < len(o)-e || word(n, p) && p < len(n)-e {
		for p > 0 && isWord(o[p-1]) {
			p--
		}
	}
	if word(o, len(o)-e-1) && p < len(o)-e || word(n, len(n)-e-1) && p < len(n)-e {
		for e > 0 && isWord(o[len(o)-e]) {
			e--
		}
	}
	return p, e
}

func (a *App) drawCode(f *Frame, x, y, cols int, d *file, r *vrow, l int32, side, in int, st Style) {
	t := d.text
	ln := t.Lines[l]
	h := int(height(t, l, cols))
	if in >= h {
		return // the other side is taller
	}
	s := t.Line(l)
	from, col := rowStart(t, l, in, cols)
	var sp []uint32
	if cs := d.colours[a.engine]; cs != nil {
		if side == 0 {
			sp = cs[0].Line(l)
		}
		if len(sp) == 0 {
			sp = cs[1].Line(l)
		}
	}
	k := sort.Search(len(sp), func(i int) bool { return int(sp[i]>>4) > from }) - 1
	s0, s1 := d.differs(r.unit, side)
	var ms [][2]int // only the part on this row is searched
	if a.query != "" && (!d.message || d.described) {
		b := max(0, from-4*len(a.query))
		for b < from && !utf8.RuneStart(s[b]) {
			b++
		}
		e := min(len(s), from+cols*4+4*len(a.query))
		newMatcher(a.query).each(s[b:e], func(i, j int) { ms = append(ms, [2]int{b + i, b + j}) })
	}
	hi := bgAddHi
	if side == 0 {
		hi = bgDelHi
	}
	c, m := 0, 0
	doc.Walk(s, from, col, func(off int, p string, w int, odd bool) bool {
		if c+w > cols && c > 0 {
			return false
		}
		for k+1 < len(sp) && int(sp[k+1]>>4) <= off {
			k++
		}
		st := st
		if !d.message {
			st.FG = classFG[colour.Plain]
			if k >= 0 {
				st.FG = classFG[sp[k]&15]
			}
		}
		if uint32(off) >= s0 && uint32(off) < s1 && st.BG != bgPick {
			st.BG, st.Mark = hi, Differs
		}
		for _, p := range d.found[l] {
			if off >= p[0] && off < p[1] && st.BG != bgPick {
				st.BG, st.Mark = bgMatch, Match
			}
		}
		for m < len(ms) && off >= ms[m][1] {
			m++
		}
		if m < len(ms) && off >= ms[m][0] {
			st.BG, st.Mark = bgMatch, Match
			if a.top+y-a.y0() == a.cur {
				st.BG, st.FG = bgMatchCur, fgText
			}
		}
		f.put(x+c, y, p, w, odd, st)
		c += w
		return c < cols
	})
	if in == h-1 && t.EndingOnly(r.unit) { // these two lines look the same
		tag := " LF"
		if ln.CR {
			tag = " CRLF"
		}
		if ln.NoEOL {
			tag = " no newline"
		}
		st.FG, st.Bold = fgWarn, false
		f.text(x+min(c, max(0, cols-len(tag))), y, x+cols, tag, st)
	}
}

func (a *App) drawSide(f *Frame) {
	w, y0 := a.sideW(), a.y0()
	line := Style{FG: bgSel, BG: bgPanel}
	if a.dragging {
		line.FG = fgAccent
	}
	for y := y0; y < a.H-1; y++ {
		f.fill(0, y, w, stPanel)
		f.put(w-1, y, "\u2502", 1, false, line)
	}
	at := a.tabAt()
	third := "3 Compare"
	if a.hub != nil {
		if third = "3 Pull Requests"; len(third)+1 > w-1-at[len(at)-2] {
			third = "3 PRs"
		}
	}
	names := []string{"1 Changes", "2 History", third}
	if a.reading() {
		names = []string{"1 Files"}
	}
	if a.alone() {
		names = names[2:]
	}
	for i, name := range names[:len(at)-1] {
		st := stMuted
		if a.tab == i+1 || len(names) == 1 {
			st = Style{FG: fgText, BG: bgSel, Bold: true, Mark: Current}
		}
		n := at[i+1] - at[i]
		f.fill(at[i], y0, n, st)
		f.text(at[i]+max(0, min(2, n-len(name)-1)), y0, at[i+1], name, st)
	}
	if a.reading() {
		a.drawShelf(f, y0+1, w-1)
	} else if a.sift.open {
		a.renewFilter()
		if s := &a.sift; s.sel >= 0 {
			a.drawRows(f, y0+1, w-1, s.rows, s.doc, s.sel, s.from, a.siftRows())
		} else {
			f.text(1, y0+1, w-1, "No file matches", stMuted)
		}
	} else if a.tab == tabHistory {
		a.drawHistory(f, y0+1, w-1)
	} else if a.inPulls() {
		a.drawPulls(f, y0+1, w-1)
	} else {
		a.drawFiles(f, y0+1, w-1)
	}
}

// entryLook gives the two styles of a sidebar entry.
func (a *App) entryLook(chosen bool) (Style, Style) {
	s, m := stPanel, stMuted
	if chosen {
		s.BG = bgCurPanel
		if a.sideFocus {
			s.BG, s.Mark = bgSel, Current
		}
		m.BG, m.Mark = s.BG, s.Mark
	}
	return s, m
}

// drawFiles lists the files of the Changes or the Compare tab.
func (a *App) drawFiles(f *Frame, y, w int) {
	it, t, l := a.items(), a.tab, a.listed()
	if len(it) == 0 {
		f.text(1, y, w, l.empty, stMuted)
		return
	}
	if !a.sideFocus && a.doc == l && !a.none() { // follow the reader
		fi, _, _ := a.locate(a.cur)
		for i := range it {
			if it[i].file == fi && a.sel[t] != i {
				a.sel[t] = i
				a.reveal()
			}
		}
	}
	a.from[t] = max(0, min(a.from[t], len(it)-1))
	a.drawRows(f, y, w, it, l, a.sel[t], a.from[t], a.sideRows())
}

// drawRows draws some entries of a list of files.
func (a *App) drawRows(f *Frame, y, w int, it []item, l *document, sel, from, rows int) {
	for i := 0; i < rows && from+i < len(it); i++ {
		k := from + i
		if it[k].file < 0 {
			f.text(1, y+i, w, it[k].head, Style{FG: fgMuted, BG: bgPanel, Bold: true})
			continue
		}
		d := l.files[it[k].file]
		s, m := a.entryLook(k == sel)
		f.fill(0, y+i, w, s)
		add, del := counts(d)
		c := strings.TrimSpace(add + " " + del)
		f.text(w-len(c)-1, y+i, w, c, m)
		end := w - len(c) - 2
		b := m
		b.FG = map[byte]Role{'A': fgAdd, '?': fgAdd, 'D': fgDel, 'U': fgDel}[d.Status]
		if b.FG == 0 {
			b.FG = fgWarn
		}
		f.text(2, y+i, end, string(rune(d.Status)), b)
		dir, name := "", d.Path
		if j := strings.LastIndexByte(d.Path, '/'); j >= 0 {
			dir, name = d.Path[:j], d.Path[j+1:]
		}
		x := f.text(4, y+i, end, name, s)
		if x+2 < end {
			f.text(x+1, y+i, end, dir, m)
		}
	}
}

// shortAge is for a narrow sidebar: "3 weeks ago" becomes "3w ago".
var shortAge = strings.NewReplacer(" seconds", "s", " second", "s", " minutes", "m", " minute", "m", " hours", "h", " hour", "h",
	" days", "d", " day", "d", " weeks", "w", " week", "w", " months", "mo", " month", "mo", " years", "y", " year", "y")

func (a *App) drawHistory(f *Frame, y, w int) {
	if len(a.entries) == 0 {
		s := "No commits"
		if a.logErr != "" {
			s = a.logErr
		} else if a.logging || a.state == nil {
			s = "Loading"
		}
		f.text(1, y, w, s, stMuted)
		return
	}
	open := ""
	if a.doc.commit != nil {
		open = a.doc.commit.ID
	}
	for i := 0; i < a.sideRows() && a.from[2]+i < len(a.entries); i++ {
		k, at := a.from[2]+i, y+2*i
		e := a.entries[k]
		a.drawEntry(f, at, w, k == a.sel[2], entry{title: e.Title, author: e.Author, age: e.Age, id: e.Short, open: e.ID == open})
	}
}

// entry is a commit or a pull request in the sidebar.
type entry struct {
	title, author, age, id string
	open                   bool
	tags                   []string
}

func (a *App) drawEntry(f *Frame, at, w int, chosen bool, e entry) {
	s, m := a.entryLook(chosen)
	f.fill(0, at, w, s)
	f.fill(0, at+1, w, s)
	end := w
	if len(e.tags) > 0 {
		t, st := strings.Join(e.tags, " "), m
		st.FG = fgWarn
		end = w - len(t) - 2
		f.text(end+1, at, w, t, st)
	}
	if e.open {
		s.FG, s.Bold = fgAccent, true
	}
	f.text(1, at, end, e.title, s)
	// A long author name is cut before the age or identifier.
	rest := e.age + " \u00b7 " + e.id
	if utf8.RuneCountInString(rest) > w-8 {
		rest = shortAge.Replace(e.age) + " \u00b7 " + e.id
	}
	x := 1
	if room := w - utf8.RuneCountInString(rest) - 3; room > 3 {
		x = f.text(1, at+1, room, e.author, m)
		x = f.text(x, at+1, w, " \u00b7 ", m)
	}
	f.text(x, at+1, w, rest, m)
}

type help struct{ keys, what string }

func (a *App) helpLines() []help {
	if a.mg != nil {
		return a.mergeHelp()
	}
	move := []help{
		{"Ctrl+N Ctrl+P, arrows", "down, up"}, {"Ctrl+V  Esc v, Page keys", "page down, up"},
		{"Esc <  Esc >, Home End", "start, end"},
	}
	if a.reading() {
		return a.readingHelp(move)
	}
	third := "the comparison of inloop show"
	if a.repo.Paired() {
		third = "to the comparison"
	}
	if a.hub != nil {
		third = "the open pull request, or the list"
	}
	refresh := "refresh; inloop -w does so by itself"
	if a.hooks.Watch {
		refresh = "refresh now"
	}
	both := []help{
		{"1  2", "Changes, History"}, {"3", third}, {"b", "show or hide the sidebar"},
		{"{  }, or drag its edge", "narrower, wider sidebar"}, {"Tab", "between sidebar and diff"},
		{"/  Ctrl+S  Ctrl+R", "search; again for next, previous"},
		{":", "go to a line, such as 120 or 120:8"}, {"F", "find a file of the list by name"},
		{"f", "changed lines or full files"}, {"s", "side by side or unified; on a page, one or two"},
		{"v", "a page of a Markdown file or description, or its text"},
		{"R", "resolve the conflicts of a file"},
		{"t", "colours: tree-sitter or TextMate"}, {"T", "theme: dark, light or reader"}, {"r", refresh},
		{"Esc  Ctrl+G", "close what is open"}, {"?", "this help"}, {"q", "quit"},
	}
	if a.alone() {
		both = slices.DeleteFunc(both, func(h help) bool { return h.keys == "1  2" || h.keys == "R" })
	}
	if a.sideFocus {
		own := []help{{"Enter", "open the entry"}, {"o  Esc Enter", "open the file in your editor"}, {"Y", "copy the path or commit identifier"}}
		if a.tab == tabHistory {
			own = []help{{"Enter", "open the commit"}, {"Y", "copy the commit identifier"}}
		}
		if a.inPulls() {
			own = []help{{"Enter", "open the pull request"}, {"Y", "copy its address"}, {"\"review\"", "marks one that waits for your review"}}
		}
		return append(append(move, own...), both...)
	}
	if a.hub != nil {
		both = append([]help{{"C", "the comments on the line"}, {"a", "write a comment or a reply"}, {"S", "list your comments, to send them"}, {"N  P", "next, previous unresolved comment"}}, both...)
	}
	own := []help{
		{"n  p", "next, previous change"}, {"]  [", "next, previous file"},
		{"Enter  c", "collapse or expand a file or section, all files"}, {"e  E", "more context below, above"},
		{"Left  Right, Ctrl+B Ctrl+F", "along the line, or side of two pages"}, {"Esc b  Esc f, Option+arrows", "previous, next word"},
		{"Ctrl+A  Ctrl+E", "start, end of the line"}, {"x", "old or new side"},
		{"o  Esc Enter", "open in your editor, at the cursor"},
		{"B", "who last changed the line, and why; Enter opens it"},
		{"w  W", "next, previous name in the code"}, {"d  Backspace", "definition of the name; back"},
		{",  .", "callers, callees of the name"}, {"u  i", "its usages, implementations; Enter opens one"},
		{"Ctrl+C", "the same with d r i < > , and / forward"},
		{"z", "only this file; again for all"},
		{"m, or drag", "start selecting lines"}, {"y  Esc w", "copy the selected lines"},
		{"Y", "copy the path, identifier or address"},
	}
	if a.repo.Paired() { // these need the files around the two
		own = slices.DeleteFunc(own, func(h help) bool {
			return slices.Contains([]string{"B", "d  Backspace", ",  .", "u  i", "Ctrl+C"}, h.keys)
		})
	}
	return append(append(move, own...), both...)
}

func (a *App) helpRows() int { return max(1, min(len(a.helpLines()), a.H-5)) }

func (a *App) helpKey(k string) bool {
	switch k {
	case "ctrl+n", "down":
		a.helpTop++
	case "ctrl+p", "up":
		a.helpTop--
	case "ctrl+v", "pgdown":
		a.helpTop += a.helpRows()
	case "esc v", "pgup":
		a.helpTop -= a.helpRows()
	case "esc", "ctrl+g", "q":
		return false
	default:
		a.help = false
	}
	return true
}

func (a *App) drawHelp(f *Frame) {
	l, n := a.helpLines(), a.helpRows()
	a.helpTop = max(0, min(a.helpTop, len(l)-n))
	w := min(68, a.W-2)
	x, y := (a.W-w)/2, max(1, (a.H-n-3)/2)
	st := Style{FG: fgText, BG: bgSel}
	key := Style{FG: fgAccent, BG: bgSel}
	for i := 0; i < n+3; i++ {
		f.fill(x, y+i, w, st)
	}
	t := "Keys. Any key closes this"
	if n < len(l) {
		t = "Keys. Down shows more, any other key closes this"
	}
	f.text(x+2, y, x+w, t, Style{FG: fgText, BG: bgSel, Bold: true})
	for i := 0; i < n; i++ {
		h := l[a.helpTop+i]
		if h.keys == "" {
			f.text(x+2, y+2+i, x+w-1, h.what, st)
			continue
		}
		f.text(x+2, y+2+i, x+29, h.keys, key)
		f.text(x+30, y+2+i, x+w-1, h.what, st)
	}
}

// tooSmall is true if the window shows only a request to enlarge it.
func (a *App) tooSmall() bool { return a.W < 40 || a.H < 10 }
