package view

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// filter narrows a list of changed files while the reader types a part of a
// path. It has its own rows and highlight, so that those of the whole list stay
// as they are until a file is chosen.
type filter struct {
	open bool
	text string
	of   int       // the tab whose files it lists
	doc  *document // the one that the rows are from
	rows []item
	all  int // files without the filter
	sel  int // the highlighted row, or -1 if nothing matches
	from int // the first visible row
	was  view
}

// view is what the filter changes in the window, and gives back.
type view struct {
	tab              int
	on, focus, maxed bool
}

// startFilter opens the filter for the list with the keys, or for the files on
// the screen.
func (a *App) startFilter() {
	of := 0
	switch {
	case a.sideFocus && (a.tab == tabHistory || a.inPulls()):
	case a.sideFocus:
		of = a.tab
	case a.doc == a.changes:
		of = tabChanges
	case a.cmpDoc != nil && a.doc == a.cmpDoc:
		of = tabCompare
	}
	if of == 0 {
		a.msg = a.noList()
		return
	}
	s := filter{open: true, of: of, was: view{a.tab, a.sideOn, a.sideFocus, a.maxed}}
	d := a.filesOf(of)
	rows, all := rowsOf(d, "")
	if all == 0 {
		a.msg = "There are no files to filter"
		return
	}
	at := -1
	if a.sideFocus {
		if it := a.items(); a.sel[of] < len(it) {
			at = it[a.sel[of]].file
		}
	} else if !a.none() {
		at, _, _ = a.locate(a.cur)
	}
	s.doc, s.rows, s.all = d, rows, all
	s.sel = max(rowOf(rows, at), rowOf(rows, firstOf(rows)))
	a.pick = nil
	a.sift = s
	a.change(nil, func() { a.tab, a.sideOn, a.sideFocus, a.maxed = of, true, true, false })
	a.showSift()
}

// noList says where there is a list of files.
func (a *App) noList() string {
	third := "3 leads to the comparison"
	switch {
	case a.inPulls() && a.doc == a.cmpDoc: // its text is on the screen, beside the list with the keys
		third = "Tab leads to the open pull request"
	case a.hub != nil:
		third = "3 leads to the open pull request"
	}
	s := "There is no list of files here"
	if !a.alone() {
		s += ". 1 leads to your changes"
	}
	if a.cmpDoc != nil {
		s += ". " + third
	}
	return s
}

// filesOf is the present document of a tab, or nil.
func (a *App) filesOf(tab int) *document {
	if tab == tabCompare {
		return a.cmpDoc
	}
	return a.changes
}

// rowsOf lists the files whose path has all words of a text, and says how many
// files there are. Capital letters do not matter.
func rowsOf(d *document, text string) (out []item, all int) {
	if d == nil {
		return nil, 0
	}
	words := strings.Fields(strings.ToLower(text))
	fs := d.files
	for i := 0; i < len(fs); {
		head, n, group := len(out), 0, fs[i].Group
		if group.String() != "" {
			out = append(out, item{file: -1})
		}
		first := len(out)
		for ; i < len(fs) && fs[i].Group == group; i++ {
			if fs[i].message { // what a pull request says about itself
				continue
			}
			n++
			if hasAll(strings.ToLower(fs[i].Path), words) {
				out = append(out, item{file: i})
			}
		}
		all += n
		switch found := len(out) - first; {
		case found == 0:
			out = out[:head]
		case first == head:
		case found == n:
			out[head].head = group.String() + "  " + plural(n, "file", "files")
		default:
			out[head].head = group.String() + "  " + ofAll(found, n)
		}
	}
	return out, all
}

func ofAll(n, all int) string { return fmt.Sprintf("%d of %s", n, plural(all, "file", "files")) }

func hasAll(path string, words []string) bool {
	for _, w := range words {
		if !strings.Contains(path, w) {
			return false
		}
	}
	return true
}

// rowOf finds the row of a file, or -1.
func rowOf(rows []item, file int) int {
	for i, r := range rows {
		if file >= 0 && r.file == file {
			return i
		}
	}
	return -1
}

func firstOf(rows []item) int {
	for _, r := range rows {
		if r.file >= 0 {
			return r.file
		}
	}
	return -1
}

// renewFilter makes the rows again if a refresh has replaced the document. The
// highlight stays on its file, also in another group, or goes to the nearest
// one that is left.
func (a *App) renewFilter() {
	s := &a.sift
	d := a.filesOf(s.of)
	if d == s.doc {
		return
	}
	was, sel, to := s.rows, s.sel, map[int]int{}
	if d != nil && s.doc != nil {
		to = counterparts(s.doc.files, d.files)
	}
	s.doc = d
	s.rows, s.all = rowsOf(d, s.text)
	s.sel = -1
	try := func(i int) {
		if s.sel < 0 && was[i].file >= 0 {
			if k, ok := to[was[i].file]; ok {
				s.sel = rowOf(s.rows, k)
			}
		}
	}
	for i := max(0, sel); i < len(was); i++ {
		try(i)
	}
	for i := min(sel, len(was)) - 1; i >= 0; i-- {
		try(i)
	}
	if s.sel < 0 {
		s.sel = rowOf(s.rows, firstOf(s.rows))
	}
	a.showSift()
}

func (a *App) siftRows() int { return max(1, a.body()-1) }

// showSift scrolls the matches until the highlight is visible.
func (a *App) showSift() {
	s := &a.sift
	s.from = min(s.from, max(0, s.sel))
	s.from = max(s.from, s.sel-a.siftRows()+1, 0)
	if s.sel == 1 {
		s.from = 0 // keep the first heading in view
	}
}

// moveSift moves the highlight and skips headings.
func (a *App) moveSift(n int) {
	s := &a.sift
	if s.sel < 0 {
		return
	}
	d := 1
	if n < 0 {
		d = -1
	}
	to := max(0, min(s.sel+n, len(s.rows)-1))
	for to >= 0 && to < len(s.rows) && s.rows[to].file < 0 {
		to += d
	}
	if to < 0 { // above the first file there is only its heading
		to = rowOf(s.rows, firstOf(s.rows))
	}
	s.sel = to
	a.showSift()
}

func (a *App) filterKey(k string) {
	a.renewFilter()
	s := &a.sift
	page := max(1, a.siftRows()-1)
	switch k {
	case "esc", "ctrl+g":
		a.closeFilter()
		return
	case "enter":
		if s.sel < 0 {
			a.msg = "Nothing to open"
			return
		}
		a.chooseMatch(s.sel)
		return
	case "ctrl+n", "down":
		a.moveSift(1)
		return
	case "ctrl+p", "up":
		a.moveSift(-1)
		return
	case "ctrl+v", "pgdown":
		a.moveSift(page)
		return
	case "pgup":
		a.moveSift(-page)
		return
	case "home":
		a.moveSift(-len(s.rows))
		return
	case "end":
		a.moveSift(len(s.rows))
		return
	case "backspace":
		if s.text == "" {
			return
		}
		_, n := utf8.DecodeLastRuneInString(s.text)
		s.text = s.text[:len(s.text)-n]
	case "space":
		s.text += " "
	default:
		if utf8.RuneCountInString(k) != 1 {
			return
		}
		s.text += k
	}
	s.rows, s.all = rowsOf(s.doc, s.text)
	s.sel, s.from = rowOf(s.rows, firstOf(s.rows)), 0
	a.showSift()
}

// chooseMatch opens the file of a row, and ends the filter.
func (a *App) chooseMatch(i int) {
	of, file := a.sift.of, a.sift.rows[i].file
	a.endFilter()
	a.tab = of
	if !a.inPulls() {
		a.sel[of] = rowOf(a.items(), file)
		a.reveal()
	}
	a.chooseFile(file)
	a.release()
}

// closeFilter ends it without choosing a file.
func (a *App) closeFilter() {
	if a.sift.open {
		a.endFilter()
		a.release()
	}
}

// endFilter gives back the window as it was. In a wide one, the sidebar is there
// unless the user hid it, also if the window was narrow when the filter began.
func (a *App) endFilter() {
	was := a.sift.was
	a.sift = filter{}
	a.change(nil, func() {
		a.tab = was.tab
		a.maxed = was.maxed && len(a.doc.files) > 0 // a refresh can have left no file that could be alone
		a.sideOn = was.on
		if a.beside() {
			a.sideOn = !a.sideHid && !a.maxed
		}
		a.sideFocus = was.focus && a.sideOn
	})
}

// filterMouse handles what the mouse does while the filter is open. It is false
// if the diff should act on it too.
func (a *App) filterMouse(x, y int, b string) bool {
	a.renewFilter()
	s := &a.sift
	w, y0 := a.sideW(), a.y0()
	inBody := y >= y0 && y < a.H-1
	switch b {
	case "up", "down":
		if !inBody || x >= w {
			return false
		}
		n := 3
		if b == "up" {
			n = -3
		}
		s.from = max(0, min(s.from+n, len(s.rows)-a.siftRows()))
		return true
	case "left":
	default:
		return false
	}
	a.msg = ""
	switch {
	case inBody && x < w-1 && y > y0:
		if i := s.from + y - y0 - 1; i < len(s.rows) && s.rows[i].file >= 0 {
			a.chooseMatch(i)
		}
		return true
	case inBody && x < w-1:
		a.closeFilter()
		a.clickTab(x)
		return true
	case inBody && (x <= w || !a.beside()): // its edge, or the diff that it covers
		a.closeFilter()
		return true
	}
	a.closeFilter()
	return y > 0 && !a.sideOn // the lines have moved, and the click would reach another one
}

func (a *App) filterLine() string {
	s := " Filter: " + a.sift.text + "\u2588  "
	switch n := a.matches(); {
	case n == 0:
		s += "No file matches"
	case n == a.sift.all:
		s += plural(n, "file", "files")
	default:
		s += ofAll(n, a.sift.all)
	}
	if a.msg != "" {
		s += ". " + a.msg
	}
	return s
}

func (a *App) matches() (n int) {
	for _, r := range a.sift.rows {
		if r.file >= 0 {
			n++
		}
	}
	return
}
