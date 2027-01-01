package view

import (
	"slices"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/git"
)

const (
	wide     = 150 // columns from which the sidebar fits beside the diff
	wideRead = 100 // the same for a file that is read, which has one column of text
	sideMin  = 24
	mainMin  = 60
)

type sidebar struct {
	tab       int
	sideOn    bool
	sideHid   bool // the user hid it in a wide window
	sideFocus bool
	sel, from [4]int // chosen entry and first visible one, for each tab
	want      int    // the width the user chose
	drag      int    // a width from dragging, applied once for each drawing
	dragging  bool
	selecting bool // the pointer is held down in the main area
}

type history struct {
	entries []git.Entry
	logHead string
	logging bool
	logged  bool // nothing older is left
	logErr  string
}

// item is one entry of the Changes tab: a heading, or a file.
type item struct {
	head string
	file int
}

// listed is the document whose files the sidebar lists.
func (a *App) listed() *document {
	switch {
	case a.tab != tabCompare:
		return a.changes
	case a.cmpDoc == nil:
		return &document{empty: "Loading"}
	}
	return a.cmpDoc
}

func (a *App) items() (out []item) {
	if a.reading() {
		return a.shelf.rows
	}
	return itemsOf(a.listed().files)
}

func itemsOf(fs []*file) (out []item) {
	last := doc.InCommit
	for i, f := range fs {
		if f.Group != last {
			last = f.Group
			n := 0
			for _, g := range fs[i:] {
				if g.Group != last {
					break
				}
				n++
			}
			out = append(out, item{head: last.String() + "  " + plural(n, "file", "files"), file: -1})
		}
		out = append(out, item{file: i})
	}
	return
}

// besideFrom is the width of the window from which the sidebar stands beside the
// main area. In a narrower one, it covers a part of it.
func (a *App) besideFrom() int {
	if a.reading() {
		return wideRead
	}
	return wide
}

func (a *App) beside() bool { return a.W >= a.besideFrom() }

// sideW is the chosen width, limited by the window but not forgotten.
func (a *App) sideW() int {
	limit := a.W - mainMin
	if !a.beside() { // it covers the diff
		limit = a.W - 4
	}
	return max(sideMin, min(a.want, limit))
}

func (a *App) setSideW(w int) {
	old, was := a.sideW(), a.want
	a.want = w
	w = a.sideW()
	a.want = was
	if w != old {
		a.change(nil, func() { a.want = w })
	}
}

// Entries of the history and pull requests take two rows.
func (a *App) sideH() int {
	if a.tab == tabHistory || a.inPulls() {
		return 2
	}
	return 1
}
func (a *App) sideRows() int { return max(1, (a.body()-1)/a.sideH()) }

func (a *App) sideLen() int {
	if a.tab == tabHistory {
		return len(a.entries)
	}
	if a.inPulls() {
		if a.more { // a last row says so
			return len(a.pulls) + 1
		}
		return len(a.pulls)
	}
	return len(a.items())
}

func (a *App) showSide(on, focus bool) {
	if on != a.sideOn {
		a.change(nil, func() {
			a.sideOn = on
			a.maxed = a.maxed && !on // there is no room for both
		})
	}
	a.sideFocus = on && focus
	if on {
		a.needList()
		a.sideHid = false
	}
}

// tabAt gives the first column of each tab, and the end.
func (a *App) tabAt() []int {
	w, n := a.sideW()-1, 2
	if a.cmp != nil || a.hub != nil {
		n = 3
	}
	if a.reading() || a.alone() {
		n = 1
	}
	var at []int
	for i := range n + 1 {
		at = append(at, i*w/n)
	}
	return at
}

func (a *App) setTab(t int) {
	if a.reading() {
		t = tabFiles
	}
	if a.alone() {
		t = tabCompare
	}
	a.tab = t
	a.showSide(true, true)
	if t == tabHistory && len(a.entries) == 0 {
		a.loadHistory()
	}
	a.moveSel(0)
}

// moveSel moves the highlight and skips headings.
func (a *App) moveSel(n int) {
	t := a.tab
	last := a.sideLen() - 1
	a.sel[t] = max(0, min(a.sel[t]+n, last))
	if t == tabChanges || t == tabFiles {
		it := a.items()
		ok := func() bool { return a.sel[t] >= 0 && a.sel[t] < len(it) && it[a.sel[t]].file >= 0 }
		d := 1
		if n < 0 {
			d = -1
		}
		for !ok() && a.sel[t]+d >= 0 && a.sel[t]+d <= last {
			a.sel[t] += d
		}
		if !ok() && last > 0 {
			a.sel[t] = 1
		}
	}
	a.reveal()
	a.moreHistory()
}

// reveal scrolls the sidebar until the highlight is visible.
func (a *App) reveal() {
	t, rows := a.tab, a.sideRows()
	a.from[t] = min(a.from[t], a.sel[t])
	a.from[t] = max(a.from[t], a.sel[t]-rows+1, 0)
	if (t == tabChanges || t == tabFiles) && a.sel[t] == 1 {
		a.from[t] = 0 // keep the first heading in view
	}
}

func (a *App) sideScroll(n int) {
	t := a.tab
	a.from[t] = max(0, min(a.from[t]+n/a.sideH(), a.sideLen()-a.sideRows()))
	a.moreHistory()
}

func (a *App) sideKey(k string) bool {
	if a.reading() && a.shelfKey(k) {
		return true
	}
	page := max(1, a.sideRows()-1)
	switch k {
	case "ctrl+n", "down":
		a.moveSel(1)
	case "ctrl+p", "up":
		a.moveSel(-1)
	case "ctrl+v", "pgdown":
		a.moveSel(page)
	case "pgup", "esc v":
		a.moveSel(-page)
	case "home", "esc <":
		a.moveSel(-a.sideLen())
	case "end", "esc >":
		a.moveSel(a.sideLen())
	case "enter":
		a.choose(a.sel[a.tab])
	case "Y":
		if a.tab == tabHistory && a.sel[2] < len(a.entries) {
			a.copy(a.entries[a.sel[2]].ID, "Copied the commit identifier")
		} else if a.inPulls() && a.sel[3] < len(a.pulls) {
			a.copy(a.pulls[a.sel[3]].URL, "Copied the pull request's address")
		} else if f := a.chosen(); f != nil {
			a.copy(f.Path, "Copied the path")
		}
	case "o", "esc enter":
		f := a.chosen()
		if f == nil {
			a.msg = "Open the commit first"
			if a.inPulls() {
				a.msg = "Open the pull request first"
			}
			return true
		}
		a.choose(a.sel[a.tab])
		a.openFile()
	default:
		return false
	}
	return true
}

// chosen is the highlighted file, in a tab that lists files.
func (a *App) chosen() *file {
	if a.inPulls() {
		return nil
	}
	if it := a.items(); a.tab != tabHistory && a.sel[a.tab] < len(it) && it[a.sel[a.tab]].file >= 0 {
		return a.listed().files[it[a.sel[a.tab]].file]
	}
	return nil
}

func (a *App) choose(i int) {
	if i < 0 || i >= a.sideLen() {
		return
	}
	if a.reading() {
		a.choosePath(i)
		return
	}
	if a.inPulls() {
		if i < len(a.pulls) {
			a.sel[a.tab] = i
			a.leaveSide()
			a.closeSearch()
			a.pick = nil
			a.openPull(a.pulls[i])
		}
		return
	}
	if a.tab != tabHistory {
		fi := a.items()[i].file
		if fi < 0 {
			return
		}
		a.sel[a.tab] = i
		a.chooseFile(fi)
		return
	}
	a.sel[2] = i
	a.leaveSide()
	a.openCommit(a.entries[i].ID)
}

// chooseFile goes to a file of the document that belongs to the tab.
func (a *App) chooseFile(fi int) {
	a.leaveSide()
	a.closeSearch()
	a.pick = nil
	if a.tab == tabCompare {
		a.backToCompare()
	} else {
		a.showChanges()
	}
	a.rowTo(fi)
}

// leaveSide gives the keys to the diff, and uncovers it.
func (a *App) leaveSide() {
	a.sideFocus = false
	if !a.beside() {
		a.showSide(false, false)
	}
}

const logPage = 200

func (a *App) loadHistory() {
	if a.logging || a.logged || a.refreshing || // a refresh replaces the list
		a.state == nil && a.logHead == "" {
		return
	}
	if a.logHead == "" {
		if a.logHead = a.state.Head; a.logHead == "" {
			a.logged = true
			return
		}
	}
	a.logging = true
	head, n := a.logHead, len(a.entries)
	a.background(func() {
		es, err := a.repo.Log(head, n, logPage)
		a.post(func() {
			a.logging = false
			if head != a.logHead || n != len(a.entries) { // refreshed meanwhile
				return
			}
			if err != nil {
				a.logErr, a.logged = err.Error(), true
				return
			}
			a.entries = append(a.entries, es...)
			a.logged = len(es) < logPage
		})
	})
}

func (a *App) moreHistory() {
	if a.tab == tabHistory && a.from[2]+2*a.sideRows() > len(a.entries) {
		a.loadHistory()
	}
}

// swapChanges puts in a new list and keeps the highlight on its file, or on the
// nearest one that is still there.
func (a *App) swapChanges(next *document) {
	was, now := itemsOf(a.changes.files), itemsOf(next.files)
	to := counterparts(a.changes.files, next.files)
	if a.doc != a.changes { // otherwise swap has done this
		for _, same := range []bool{false, true} { // the same entry counts more than one of the same path
			for i, f := range a.changes.files {
				if k := to[i]; k >= 0 && next.files[k].same(f) == same {
					next.files[k].collapsed = f.collapsed || next.files[k].tooLarge
				}
			}
		}
	}
	a.changes = next
	sel, shift := a.sel[tabChanges], a.sel[tabChanges]-a.from[tabChanges]
	stays := func(i int) bool { return was[i].file >= 0 && to[was[i].file] >= 0 }
	at := -1
	for i := sel; i < len(was) && at < 0; i++ {
		if stays(i) {
			at = i
		}
	}
	for i := min(sel, len(was)) - 1; i >= 0 && at < 0; i-- {
		if stays(i) {
			at = i
		}
	}
	if at >= 0 {
		file := to[was[at].file]
		sel = slices.IndexFunc(now, func(it item) bool { return it.file == file })
	}
	sel = max(0, min(sel, len(now)-1))
	if len(now) > 0 && now[sel].file < 0 {
		sel++ // every heading has a file below it
	}
	a.sel[tabChanges] = sel
	rows := max(1, a.body()-1)
	if a.from[tabChanges] > 0 || sel >= rows { // from the top, newly edited files stay visible
		a.from[tabChanges] = max(0, min(sel-shift, len(now)-rows))
	}
	if sel == 1 {
		a.from[tabChanges] = 0 // keep the first heading in view
	}
}

// swapHistory puts in a new list, for which n commits were asked, and keeps the
// highlight on its commit.
func (a *App) swapHistory(head string, es []git.Entry, n int) {
	id := ""
	if a.sel[2] < len(a.entries) {
		id = a.entries[a.sel[2]].ID
	}
	shift := a.sel[2] - a.from[2]
	a.entries, a.logHead, a.logErr = es, head, ""
	a.logged = len(es) < n
	if i := slices.IndexFunc(es, func(e git.Entry) bool { return e.ID == id }); i >= 0 {
		a.sel[2] = i
		a.from[2] = max(0, i-shift)
	}
	a.sel[2] = max(0, min(a.sel[2], len(es)-1))
	a.from[2] = max(0, min(a.from[2], len(es)-a.sideRows()))
}
