package view

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

type search struct {
	searching bool
	query     string
	last      string // for repeating the search before this one
	forward   bool
	home      place // where the search began
	homeRow   int
	homeSide  int
	hits      int
	searched  int
	pending   int // files that have not loaded yet
	skipped   int
	searchN   int
}

func (a *App) startSearch(forward bool) {
	if a.none() {
		return
	}
	a.pick = nil
	a.searching, a.query, a.forward = true, "", forward
	a.home, a.homeRow = a.mark(), a.cur-a.top
	a.homeSide = a.textSide(a.home)
	a.unfold(true)
	a.count()
}

func (a *App) closeSearch() {
	if a.query != "" {
		a.last = a.query
	}
	a.searching, a.query = false, ""
	a.searchN++
	a.openAround()
	a.unfold(false)
	if a.late != nil {
		a.post(a.late)
		a.late = nil
	}
}

// unfold shows all sections of a description, or only the open ones.
func (a *App) unfold(on bool) {
	for i, f := range a.doc.files {
		switch {
		case !f.described || f.unfolded == on:
		case a.none(): // no rows to keep in place
			f.unfolded = on
		default:
			a.change([]int{i}, func() { f.unfolded = on })
		}
	}
}

// openAround opens the sections around the current line, which a search shows.
func (a *App) openAround() {
	if a.none() {
		return
	}
	f, r, fi := a.row(a.cur)
	if !f.unfolded || r.kind != kPage {
		return
	}
	p := a.lay[fi].page
	for _, s := range p.docs[1].Parts[p.lines[1].All[r.b].Part].Sects {
		f.open(s, true)
	}
}

func (f *file) open(sect int32, on bool) {
	m := map[int32]bool{} // a background task may still read the old one
	for k, v := range f.sects {
		m[k] = v
	}
	m[sect] = on
	f.sects = m
}

func (a *App) cancelSearch() {
	a.unfold(false)
	a.closeSearch()
	a.returnHome()
}

// returnHome goes back to where the search began, and collapses files that
// only the search had expanded.
func (a *App) returnHome() {
	for i, f := range a.doc.files {
		if f.opened {
			f.opened, f.collapsed = false, true
			a.lay[i] = nil
		}
	}
	a.side = a.homeSide
	a.relayout(a.home, a.homeRow)
	a.schedule()
}

func (a *App) searchKey(k string) {
	switch k {
	case "esc", "ctrl+g":
		a.cancelSearch()
		return
	case "enter":
		for _, f := range a.doc.files {
			f.opened = false
		}
		a.closeSearch()
		return
	case "ctrl+s", "ctrl+r", "down", "up":
		a.forward = k == "ctrl+s" || k == "down"
		if a.query == "" { // repeat the last search
			a.query = a.last
			a.count()
			a.nextMatch(true)
			return
		}
		a.nextMatch(false)
		return
	case "backspace":
		if a.query == "" {
			return
		}
		_, n := utf8.DecodeLastRuneInString(a.query)
		a.query = a.query[:len(a.query)-n]
	case "space":
		a.query += " "
	default:
		if utf8.RuneCountInString(k) != 1 {
			return
		}
		a.query += k
	}
	a.returnHome()
	a.count()
	a.nextMatch(true)
}

// matcher finds a text. Capital letters matter only if the user typed one.
type matcher struct {
	q      string
	any    bool // ignore case
	simple bool // ASCII only
}

func newMatcher(q string) matcher {
	m := matcher{q: q, any: strings.ToLower(q) == q, simple: true}
	for i := 0; i < len(q); i++ {
		if q[i] >= 0x80 {
			m.simple = false
		}
	}
	return m
}

// next finds the first match at or after byte i.
func (m matcher) next(s string, i int) (int, int) {
	if m.q == "" {
		return -1, 0
	}
	if !m.any {
		if j := strings.Index(s[i:], m.q); j >= 0 {
			return i + j, i + j + len(m.q)
		}
		return -1, 0
	}
	if !m.simple {
		for ; i < len(s); i++ {
			if !utf8.RuneStart(s[i]) {
				continue
			}
			k := i
			ok := true
			for _, r := range m.q {
				c, n := utf8.DecodeRuneInString(s[k:])
				if n == 0 || unicode.ToLower(c) != r {
					ok = false
					break
				}
				k += n
			}
			if ok {
				return i, k
			}
		}
		return -1, 0
	}
	lo, up := m.q[0], m.q[0]
	if lo >= 'a' && lo <= 'z' {
		up -= 32
	}
	for i+len(m.q) <= len(s) {
		j := strings.IndexByte(s[i:], lo)
		if up != lo {
			w := len(s) - i
			if j >= 0 {
				w = j
			}
			if u := strings.IndexByte(s[i:i+w], up); u >= 0 {
				j = u
			}
		}
		if j < 0 || i+j+len(m.q) > len(s) {
			break
		}
		i += j
		ok := true
		for k := 1; k < len(m.q); k++ {
			c := s[i+k]
			if c >= 'A' && c <= 'Z' {
				c += 32
			}
			if c != m.q[k] {
				ok = false
				break
			}
		}
		if ok {
			return i, i + len(m.q)
		}
		i++
	}
	return -1, 0
}

// each calls fn for every match that does not overlap the one before.
func (m matcher) each(s string, fn func(from, to int)) {
	for i := 0; i <= len(s); {
		b, e := m.next(s, i)
		if b < 0 {
			return
		}
		fn(b, e)
		i = e
	}
}

// searchable gives the rows to search in a file, expanded if need be.
func (a *App) searchable(i int) *fileLayout {
	f := a.doc.files[i]
	if f.message && !f.described || !f.hasText() {
		return nil
	}
	if !f.collapsed && i < len(a.lay) && a.lay[i] != nil {
		return a.lay[i]
	}
	g := *f
	g.collapsed = false
	return g.layout(a.cfg)
}

// count counts matches in the background. It starts again when files load.
func (a *App) count() {
	a.searchN++
	if !a.searching {
		return
	}
	a.pending, a.skipped = 0, 0
	type job struct {
		f file // a copy, because the loop may change the file meanwhile
		L *fileLayout
	}
	var js []job
	for i, f := range a.doc.files {
		switch {
		case f.message && !f.described:
		case f.hasText():
			g := job{f: *f}
			g.f.collapsed = false
			if !f.collapsed && i < len(a.lay) {
				g.L = a.lay[i]
			}
			js = append(js, g)
			if f.md.paged && !f.ready(false) { // its text is not on the page yet
				a.pending++
			}
		case f.waiting() || f.queued:
			a.pending++
		default:
			a.skipped++
		}
	}
	if a.query == "" {
		a.hits, a.searched = 0, len(js)
		return
	}
	n, m, c := a.searchN, newMatcher(a.query), a.cfg
	a.background(func() {
		hits := make([]int, len(js))
		parallel(len(js), func(i int) {
			L, t := js[i].L, js[i].f.text
			if L == nil {
				L = js[i].f.layout(c)
			}
			if L.page != nil {
				hits[i] = L.page.hits(m)
				return
			}
			for _, r := range L.rows {
				if r.kind != kCode {
					continue
				}
				if r.a >= 0 {
					m.each(t.Line(r.a), func(int, int) { hits[i]++ })
				}
				if r.b >= 0 && r.b != r.a {
					m.each(t.Line(r.b), func(int, int) { hits[i]++ })
				}
			}
		})
		a.post(func() {
			if n != a.searchN {
				return
			}
			a.hits, a.searched = 0, len(js)
			for _, h := range hits {
				a.hits += h
			}
		})
	})
}

// nextMatch moves to a match. With here, one on the current row counts.
func (a *App) nextMatch(here bool) {
	if a.query == "" || a.none() {
		return
	}
	m := newMatcher(a.query)
	dir := 1
	if !a.forward {
		dir = -1
	}
	fi, i, in := a.locate(a.cur)
	for n := 0; fi >= 0 && fi < len(a.lay); n, fi = n+1, fi+dir {
		L := a.searchable(fi)
		if L == nil {
			continue
		}
		f := a.doc.files[fi]
		from := 0
		if dir < 0 {
			from = len(L.rows) - 1
		}
		if n == 0 {
			if !f.collapsed {
				from = i
			} else if dir < 0 { // the header comes before all its lines
				continue
			}
		}
		var memo [2]partHits
		for k := from; k >= 0 && k < len(L.rows); k += dir {
			r := &L.rows[k]
			best, side, at := -1, a.side, -1
			if r.kind == kPage && (n > 0 || k != i || here || f.collapsed) {
				if s := L.page.starting(r, m, &memo); s >= 0 {
					best = 0
					if L.page.two {
						side = s
					}
				}
			}
			if r.kind != kCode && best < 0 {
				continue
			}
			for s, l := range []int32{r.a, r.b} {
				if r.kind != kCode || l < 0 || s == 1 && r.a == r.b {
					continue
				}
				m.each(f.text.Line(l), func(off, _ int) {
					y := subrow(f.text, l, off, a.cfg.width(r))
					if n == 0 && k == i && !f.collapsed && (dir > 0 && (y < in || y == in && !here) || dir < 0 && (y > in || y == in && !here)) {
						return
					}
					if best < 0 || dir > 0 && y < best || dir < 0 && y > best {
						best, at = y, off
						if r.a != r.b {
							side = s
						}
					}
				})
			}
			if best < 0 {
				continue
			}
			y := L.y(k) + best
			if f.collapsed {
				a.change([]int{fi}, func() { f.collapsed, f.opened = false, true })
			}
			y += a.tops[fi]
			if y < a.top || y >= a.top+a.body() {
				a.top = max(0, y-a.body()/2)
			}
			a.side = side
			a.leap(y)
			if u, ok := a.under(); ok && at >= 0 {
				a.col = u.column(at)
			}
			return
		}
	}
	if !here {
		a.msg = "No more matches"
	}
}

func (a *App) searchLine() string {
	w := map[bool]string{true: "Search", false: "Search back"}[a.forward]
	s := fmt.Sprintf(" %s: %s\u2588  ", w, a.query)
	switch {
	case a.query == "":
	case a.hits == 0 && a.pending == 0:
		s += "No matches"
	default:
		s += plural(a.hits, "match", "matches")
	}
	if a.msg != "" {
		s += ". " + a.msg
	}
	if a.pending > 0 {
		s += fmt.Sprintf(". Still loading %s", plural(a.pending, "file", "files"))
	}
	if a.skipped > 0 {
		s += fmt.Sprintf(". %s not searched", plural(a.skipped, "file", "files"))
	}
	if !a.cfg.full && !a.reading() {
		s += ". Full-file view searches more"
	}
	for _, f := range a.doc.files {
		if f.hasText() && f.md.paged && !f.md.two && f.only() < 0 {
			s += ". Pages leave out removed text"
			break
		}
	}
	return s
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
