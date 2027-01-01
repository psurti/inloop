package view

import (
	"sort"
	"strings"
	"time"

	"github.com/psurti/inloop/internal/colour"
)

const escWait = 2 * time.Second

// Key handles one key, named as in "ctrl+n", "down", "enter", "esc" or "a".
func (a *App) Key(k string) {
	a.unrest() // a held key must not count as resting
	defer a.watchLine()
	a.msg, a.goal = "", nil
	if strings.HasPrefix(k, "alt+") {
		k = "esc " + k[4:]
	}
	if a.ask != nil {
		p := a.ask
		a.ask = nil
		switch fn := p.keys[k]; {
		case fn != nil:
			fn()
		case p.yes != nil && (k == "enter" || k == "o"):
			p.yes()
		case p.no != nil:
			p.no()
		}
		return
	}
	if a.searching {
		if strings.HasPrefix(k, "esc ") {
			k = "esc"
		}
		a.searchKey(k)
		return
	}
	if a.toLine.open {
		if strings.HasPrefix(k, "esc ") {
			k = "esc"
		}
		a.lineKey(k)
		return
	}
	if a.sift.open {
		if strings.HasPrefix(k, "esc ") {
			k = "esc"
		}
		a.filterKey(k)
		return
	}
	if a.prefix {
		a.prefix = false
		a.navKey(k)
		return
	}
	if a.esc && k != "esc" {
		a.esc = false
		switch k {
		case "v", "<", ">", "enter", "w":
			k = "esc " + k
		case "f", "b", "left", "right":
			if a.mg == nil && !a.help && !a.sideFocus {
				k = "esc " + k
			}
		}
	}
	if a.openList() != nil {
		a.listKey(k)
		return
	}
	if a.help && a.helpKey(k) {
		return
	}
	if a.panel != nil && a.panelKey(k) {
		return
	}
	switch k {
	case "esc":
		switch {
		case a.esc: // twice
			a.esc, a.pick = false, nil
			if a.mg != nil {
				a.mg.pick = -1
			}
		case (a.pick != nil || a.mg != nil && a.mg.pick >= 0) && !a.help: // Esc w copies what is selected
			a.waitEsc()
		case !a.closeTop():
			a.waitEsc()
		}
		return
	case "ctrl+g":
		a.esc = false
		if !a.closeTop() && a.mg != nil {
			a.mergeKey("q")
		}
		return
	}
	if a.mg != nil {
		if a.help { // q closes only the help
			a.help = false
			return
		}
		a.mergeKey(k)
		return
	}
	if a.reading() && a.readingKey(k) {
		return
	}
	if k == "ctrl+c" {
		a.prefix = true
		return
	}
	if a.alone() && (k == "1" || k == "2" || k == "R") {
		a.msg = a.missingTabs()
		return
	}
	if a.sideFocus && a.sideKey(k) {
		return
	}
	if a.common(k) || a.none() {
		return
	}
	a.mainKey(k)
}

// closeTop closes the innermost thing that is open.
func (a *App) closeTop() bool {
	switch {
	case a.help:
		a.help = false
	case a.mg != nil:
		if a.mg.pick < 0 {
			return false
		}
		a.mg.pick = -1
	case a.seeking != "":
		a.stopSeek()
		a.msg = "Stopped"
	case a.pick != nil:
		a.pick = nil
	case a.sideOn && !a.beside():
		a.showSide(false, false)
	case a.digging != nil:
		a.stopHistory()
		a.msg = "Stopped"
	default:
		return false
	}
	return true
}

func (a *App) waitEsc() {
	a.esc = true
	a.escN++
	n := a.escN
	time.AfterFunc(escWait, func() {
		a.post(func() {
			if a.escN == n {
				a.esc = false
			}
		})
	})
}

// common holds the keys that work in the sidebar and in the main area.
func (a *App) common(k string) bool {
	switch k {
	case "q":
		a.Quit = true
	case "?":
		a.help, a.helpTop = true, 0
	case "r":
		a.msg, a.noted = "Refreshing", false
		a.refresh()
		if a.hub != nil {
			a.readPulls()
		}
	case "1":
		a.setTab(tabChanges)
	case "2":
		a.setTab(tabHistory)
	case "3":
		a.showCompare()
	case "b":
		on := !a.sideOn
		a.showSide(on, !a.beside())
		if a.beside() {
			a.sideHid = !on
		}
	case "{", "}":
		if !a.sideOn {
			a.msg = "The sidebar is hidden. Press b to show it"
			break
		}
		n := 4
		if k == "{" {
			n = -4
		}
		a.setSideW(a.sideW() + n)
	case "tab":
		if !a.sideOn {
			a.showSide(true, true)
		} else if !a.beside() {
			a.showSide(false, false)
		} else {
			a.sideFocus = !a.sideFocus
		}
		if a.sideFocus {
			a.moveSel(0)
		}
	case "t":
		a.engine = 1 - a.engine
		a.msg = "Colours: " + a.engine.String()
		if a.hooks.SaveEngine != nil {
			a.hooks.SaveEngine(a.engine)
		}
		a.schedule()
	case "T":
		a.switchTheme()
	case "f":
		a.toggleFull()
	case "F":
		a.startFilter()
	case "R":
		a.resolveCurrent()
	case "B":
		a.showBlame()
	case "C":
		a.showTalk()
	case "a":
		a.write()
	case "S":
		a.listDrafts()
	case "N":
		a.nextTalk(1, false)
	case "P":
		a.nextTalk(-1, false)
	case "v":
		if !a.none() {
			fi, _, _ := a.locate(a.cur)
			a.togglePage(fi)
		}
	case "s":
		if !a.none() {
			f, _, fi := a.row(a.cur)
			if f.described {
				a.msg = otherVersion
				break
			}
			if f.isPage() {
				a.togglePages(fi)
				break
			}
		}
		a.unified = !a.unified
		if a.W < 100 {
			a.msg = "Unified below 100 columns. From 100 columns: " + a.layoutName()
			break
		}
		a.change(nil, func() {})
		a.msg = "Layout: " + a.layoutName()
	case "/", "ctrl+s", "ctrl+r":
		a.leaveSide()
		a.startSearch(k != "ctrl+r")
	case ":":
		a.leaveSide()
		a.startLine()
	default:
		return false
	}
	return true
}

func (a *App) layoutName() string {
	if a.unified {
		return "unified"
	}
	return "side by side"
}

func (a *App) toggleFull() {
	p, row := a.mark(), a.cur-a.top
	a.cfg.full = !a.cfg.full
	a.lay = nil
	a.relayout(p, row)
	a.schedule()
}

func (a *App) mainKey(k string) {
	if a.cursorKey(k) {
		return
	}
	if c := follows[k]; c != "" {
		a.navKey(c)
		return
	}
	switch k {
	case "w":
		a.nextName(1)
	case "W":
		a.nextName(-1)
	case "ctrl+n", "down":
		a.moveTo(a.cur + 1)
	case "ctrl+p", "up":
		a.moveTo(a.cur - 1)
	case "ctrl+v", "pgdown":
		a.page(1)
	case "esc v", "pgup":
		a.page(-1)
	case "esc <", "home":
		a.moveTo(0)
	case "esc >", "end":
		a.moveTo(a.total() - 1)
	case "n":
		a.nextChange(1)
	case "p":
		a.nextChange(-1)
	case "]":
		a.nextFile(1)
	case "[":
		a.nextFile(-1)
	case "enter":
		a.enter()
	case "c":
		a.collapseAll()
	case "e", "E":
		a.expand(k == "e")
	case "o", "esc enter":
		a.openFile()
	case "z":
		a.maximize()
	case "m":
		p := a.mark()
		a.pick = &p
		a.msg = "Selecting. Move to extend, y to copy, Ctrl+G to stop"
	case "y", "esc w":
		a.copyLines()
	case "Y":
		a.copyName()
	}
}

func (a *App) page(n int) {
	r, was := a.cur-a.top, a.cur
	lo, hi := a.window()
	a.top = min(max(lo, a.top+n*max(1, a.body()-2)), a.limit())
	a.cur = min(a.top+r, hi-1)
	if a.cur == was { // already at an edge
		a.cur = lo
		if n > 0 {
			a.cur = hi - 1
		}
	}
	a.moveTo(a.cur)
}

func (a *App) nextFile(n int) {
	fi, _, _ := a.locate(a.cur)
	to := fi + n
	if n < 0 && a.cur > a.tops[fi] {
		to = fi
	}
	if to >= 0 && to < len(a.lay) && a.doc.files[to].described { // it is no file
		to += n
	}
	if to < 0 || to >= len(a.lay) {
		a.msg = map[int]string{1: "This is the last file", -1: "This is the first file"}[n]
		return
	}
	a.rowTo(to)
}

func (a *App) nextChange(dir int) {
	fi, _, _ := a.locate(a.cur)
	for ; fi >= 0 && fi < len(a.lay); fi += dir {
		L := a.lay[fi]
		y := a.cur - a.tops[fi]
		first := func(i int) bool { // marks next to each other are one change
			if i == 0 || a.doc.list {
				return true
			}
			r, _ := L.at(int(L.marks[i]))
			return !L.rows[r-1].change
		}
		i := sort.Search(len(L.marks), func(i int) bool { return int(L.marks[i]) > y })
		if dir < 0 {
			i = sort.Search(len(L.marks), func(i int) bool { return int(L.marks[i]) >= y }) - 1
		}
		for ; i >= 0 && i < len(L.marks); i += dir {
			if first(i) {
				to := a.tops[fi] + int(L.marks[i])
				if to < a.top || to >= a.top+a.body() { // leave some context above
					a.top = max(0, to-a.body()/4)
				}
				a.leap(to)
				a.toFound()
				return
			}
		}
	}
	a.msg = map[int]string{1: "This is the last change", -1: "This is the first change"}[dir]
}

// enter collapses or expands a file, shows more lines in a gap, or opens a
// place from a list.
func (a *App) enter() {
	f, r, fi := a.row(a.cur)
	if f.described && !a.searching {
		a.toggleSection(fi, r)
	}
	if f.message {
		return
	}
	if r.kind == kGap {
		a.expand(true)
		return
	}
	if a.doc.list && r.kind == kCode && !a.covered() {
		a.openSpot()
		return
	}
	a.toggle(fi)
}

// toggleSection folds or unfolds the section whose title is on a row.
func (a *App) toggleSection(fi int, r *vrow) {
	f := a.doc.files[fi]
	if r.kind != kPage {
		return
	}
	p := a.lay[fi].page
	l := p.lines[1].All[r.b]
	if s := p.docs[1].Parts[l.Part].Title; s != 0 && !l.Blank {
		a.change([]int{fi}, func() { f.open(s, !f.sects[s]) })
	}
}

func (a *App) toggle(fi int) {
	f := a.doc.files[fi]
	a.change([]int{fi}, func() {
		f.collapsed = !f.collapsed
		if f.tooLarge && !f.collapsed {
			f.wanted = true
		}
	})
}

func (a *App) collapseAll() {
	all := true
	for _, f := range a.doc.files {
		all = all && (f.collapsed || f.message || f.tooLarge && !f.wanted)
	}
	var ids []int
	for i, f := range a.doc.files {
		if !f.message && (!f.tooLarge || f.wanted) && f.collapsed == all {
			ids = append(ids, i)
		}
	}
	a.change(ids, func() {
		for _, i := range ids {
			a.doc.files[i].collapsed = !all
		}
	})
}

// expand shows more of the nearest gap, below or above the current line.
func (a *App) expand(below bool) {
	fi, i, _ := a.locate(a.cur)
	L, f := a.lay[fi], a.doc.files[fi]
	for k := i; k >= 0 && k < len(L.rows); {
		if r := L.rows[k]; r.kind == kGap {
			a.change([]int{fi}, func() {
				m := map[int32][2]int32{} // a copy: a search may be reading it
				for u, v := range f.expand {
					m[u] = v
				}
				x := m[r.unit]
				if below {
					x[0] += 20
				} else {
					x[1] += 20
				}
				m[r.unit] = x
				f.expand = m
			})
			return
		}
		if below {
			k++
		} else {
			k--
		}
	}
	a.msg = "No hidden lines there"
}

// dismiss closes the help or a question, as a click does.
func (a *App) dismiss() bool {
	p := a.ask
	if !a.help && p == nil && a.panel == nil {
		return false
	}
	a.closePanel()
	a.help, a.ask = false, nil
	if p != nil && p.no != nil {
		p.no()
	}
	return true
}

// Mouse handles "left", "drag", "release", "up" and "down" at a cell.
func (a *App) Mouse(x, y int, b string) {
	a.unrest()
	defer a.watchLine()
	if a.mg != nil {
		a.mergeMouse(x, y, b)
		return
	}
	n := 3
	if b == "up" {
		n = -3
	}
	if l := a.openList(); l != nil { // a click must not reach what is behind it
		if b == "up" || b == "down" {
			l.top += n
		}
		return
	}
	if a.sift.open && a.filterMouse(x, y, b) {
		return
	}
	sideW, y0 := a.sideW(), a.y0()
	inBody := y >= y0 && y < a.H-1
	inSide := a.sideOn && x < sideW && inBody
	switch b {
	case "up", "down":
		if a.scrollTalk(x, y, n) {
			return
		}
		a.closePanel()
		switch {
		case a.help:
			a.helpTop += n / 3
		case inSide:
			a.sideScroll(n)
		default:
			a.scroll(n)
		}
		return
	case "drag":
		switch {
		case a.dragging:
			a.drag = max(1, x+1)
		case a.selecting && !a.none():
			if a.pick == nil {
				p := a.mark()
				a.pick = &p
			}
			a.moveTo(a.top + max(-1, min(y-y0, a.body())))
		}
		return
	case "release":
		a.dragging, a.selecting = false, false
		return
	}
	a.msg, a.goal, a.prefix = "", nil, false
	a.closeLine()
	if a.dismiss() {
		return
	}
	a.pick = nil
	switch {
	case y == 0:
		if x >= a.W-len(fullLabel(true))-1 && !a.reading() {
			a.toggleFull()
		}
	case !inBody:
	case a.sideOn && (x == sideW-1 || x == sideW):
		a.dragging = true
	case inSide && y == y0:
		a.clickTab(x)
	case inSide:
		if a.searching {
			a.closeSearch()
		}
		a.sideFocus = true
		a.choose(a.from[a.tab] + (y-y0-1)/a.sideH())
	case a.sideOn && !a.beside():
		a.showSide(false, false)
	default:
		a.sideFocus = false
		a.click(x, a.top+y-y0)
	}
}

func (a *App) clickTab(x int) {
	switch at := a.tabAt(); {
	case x < at[1]:
		a.setTab(tabChanges)
	case x < at[2]:
		a.setTab(tabHistory)
	case !a.beside() || a.hub != nil: // the list covers the diff, or leads to others
		a.setTab(tabCompare)
	default:
		a.showCompare()
	}
}

func (a *App) click(x, y int) {
	if _, hi := a.window(); a.none() || y >= hi {
		return
	}
	f, r, fi := a.row(y)
	head := r.kind == kHead
	if y == a.top && !f.message && !head { // the header that stays at the top
		head = true
		y = a.tops[fi]
	}
	a.cur = y
	if y < a.top {
		a.top = y
	}
	if r.kind == kPage && a.lay[fi].page.two || r.kind == kCode && a.cfg.split && !r.one {
		a.side = 0
		if x-a.mainX() > (a.mainW()-2)/2 {
			a.side = 1
		}
	}
	if u, ok := a.under(); ok && !head {
		_, a.col = u.at(max(0, x-a.textX(f, r, a.sideOf(fi, r))))
	}
	switch {
	case head:
		if l, w := a.openLabel(f); w > 0 && x >= l && x < l+w {
			a.openFile()
			return
		}
		if l, s := a.pageLabel(f); s != "" && x >= l && x < l+len(s) {
			a.togglePage(fi)
			return
		}
		if l, w := a.resolveLabel(f); w > 0 && x >= l && x < l+w {
			a.resolveFile(f.Path, "")
			return
		}
		a.toggle(fi)
	case r.kind == kGap:
		a.expand(true)
	case r.kind == kCode || r.kind == kPage:
		if f.described && !a.searching {
			a.toggleSection(fi, r)
		}
		a.selecting = true
		a.schedule()
	}
}

// Engine is the colouring engine in use.
func (a *App) Engine() colour.Engine { return a.engine }
