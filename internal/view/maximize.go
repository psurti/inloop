package view

import "sort"

// maximizing shows one file alone, without the sidebar. It is always the file
// of the current line, so a move to another file shows that one instead. In side
// by side, a file with text on one side only takes the full width.
type maximizing struct {
	maxed  bool
	maxAt  place // where it began
	maxRow int   // and the screen row of that line
}

const maxLabel = " Maximized "

// maximize shows only the file at the cursor, or everything again.
func (a *App) maximize() {
	if a.doc.list { // a file that is opened from it, or behind it, stays maximized
		a.msg = "Open a place first. A list cannot be maximized"
		return
	}
	if a.maxed {
		p, row := a.mark(), a.cur-a.top
		if q := a.maxAt; p.file == q.file && p.kind == q.kind && p.unit == q.unit && p.side == q.side {
			row = a.maxRow // the reader has not moved: show the same screen as before
		}
		a.restore()
		a.relayout(p, row)
		a.schedule()
		return
	}
	a.maxAt, a.maxRow = a.mark(), a.cur-a.top
	a.sideFocus = false
	a.change(nil, func() { a.maxed, a.sideOn = true, false })
	a.msg = "Maximized. z restores the view"
}

// restore ends it. The caller recalculates the layout.
func (a *App) restore() {
	a.maxed = false
	a.sideOn = a.beside() && !a.sideHid
}

// window gives the screen rows that can be reached by scrolling: the first,
// and the one after the last.
func (a *App) window() (lo, hi int) {
	if !a.maxed || a.none() || a.doc.list {
		return 0, a.total()
	}
	y := min(a.cur, a.total()-1)
	fi := sort.Search(len(a.tops)-1, func(k int) bool { return a.tops[k+1] > y })
	return a.tops[fi], a.tops[fi+1]
}
