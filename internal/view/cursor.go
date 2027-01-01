package view

import (
	"slices"
	"strings"

	"github.com/psurti/inloop/internal/doc"
)

// The cursor is a column of the current screen row. The character below it is
// worked out when it is needed, so the two can never disagree.

// under is the text that the cursor can move along.
type under struct {
	t        *doc.Text
	l        int32 // the line
	in, cols int   // the wrapped row, and the columns of each row
}

// sideOf says which side counts on a row: the new one where there is one
// column of text, unless the row shows a removed line.
func (a *App) sideOf(fi int, r *vrow) int {
	switch {
	case r.kind == kPage && !a.lay[fi].page.two:
		return a.doc.files[fi].sides(false)[0]
	case r.kind == kPage:
		return a.side
	case r.kind == kCode && r.b < 0 && (r.one || !a.cfg.split):
		return 0
	case a.cfg.split && !r.one:
		return a.side
	}
	return 1
}

func (r *vrow) line(side int) int32 {
	if side == 0 {
		return r.a
	}
	return r.b
}

// under gives the text at the current line. It is false if there is none, as
// on a header, or beside a line that the other side does not have.
func (a *App) under() (under, bool) {
	if a.none() {
		return under{}, false
	}
	fi, i, in := a.locate(a.cur)
	r := &a.lay[fi].rows[i]
	if r.kind != kCode {
		return under{}, false
	}
	u := under{a.doc.files[fi].text, r.line(a.sideOf(fi, r)), in, a.cfg.width(r)}
	return u, u.l >= 0 && in < int(height(u.t, u.l, u.cols))
}

// walk visits the characters of the wrapped row, with their columns, as
// drawCode shows them.
func (u under) walk(fn func(off, col, w int) bool) {
	from, tabs := rowStart(u.t, u.l, u.in, u.cols)
	c := 0
	doc.Walk(u.t.Line(u.l), from, tabs, func(off int, _ string, w int, _ bool) bool {
		if c+w > u.cols && c > 0 || !fn(off, c, w) {
			return false
		}
		c += w
		return c < u.cols
	})
}

// at finds the character at a column, or the last one before it.
func (u under) at(col int) (off, start int) {
	off, _ = rowStart(u.t, u.l, u.in, u.cols)
	u.walk(func(o, c, _ int) bool {
		if c > col {
			return false
		}
		off, start = o, c
		return true
	})
	return
}

// column finds the column of the character that holds a byte of this row.
func (u under) column(off int) (col int) {
	u.walk(func(o, c, _ int) bool {
		if o > off {
			return false
		}
		col = c
		return true
	})
	return
}

const lineEnd = 1 << 30

// cursorTo moves the cursor to a byte of its line.
func (a *App) cursorTo(u under, off int) {
	in := min(subrow(u.t, u.l, off, u.cols), int(height(u.t, u.l, u.cols))-1)
	a.moveTo(a.cur - u.in + in)
	u.in = in
	a.col = u.column(off)
	a.uncover()
}

// covered is true if the header that stays at the top hides the current line.
func (a *App) covered() bool {
	f, r, _ := a.row(a.cur)
	return a.cur == a.top && r.kind != kHead && !f.message
}

func (a *App) uncover() {
	if a.covered() && a.top > 0 {
		a.top--
		a.schedule()
	}
}

// cursorKey handles the keys that move within a line. It is false for others.
func (a *App) cursorKey(k string) bool {
	switch k {
	case "left", "ctrl+b", "right", "ctrl+f", "esc left", "esc b", "esc right", "esc f", "ctrl+a", "ctrl+e", "x":
	default:
		return false
	}
	if a.sideFocus {
		return true
	}
	if k == "x" {
		a.otherSide()
		return true
	}
	u, ok := a.under()
	if !ok {
		if _, r, _ := a.row(a.cur); r.kind == kPage {
			switch k {
			case "left", "ctrl+b":
				a.side = 0
			case "right", "ctrl+f":
				a.side = 1
			}
		}
		return true
	}
	s := u.t.Line(u.l)
	off, _ := u.at(a.col)
	last := u
	last.in = int(height(u.t, u.l, u.cols)) - 1
	end, _ := last.at(lineEnd)
	switch k {
	case "left", "ctrl+b":
		if _, c := u.at(a.col); c > 0 {
			off, _ = u.at(c - 1)
		} else if u.in > 0 {
			up := u
			up.in--
			off, _ = up.at(lineEnd)
		}
	case "right", "ctrl+f":
		doc.Walk(s, off, 0, func(o int, _ string, _ int, _ bool) bool {
			if o > off {
				off = o
				return false
			}
			return true
		})
	case "esc right", "esc f":
		off = nextWord(s, off, end)
	case "esc left", "esc b":
		off = u.wordBefore(off)
	case "ctrl+a":
		off = 0
	case "ctrl+e":
		off = end
	}
	a.cursorTo(u, off)
	return true
}

// nextWord finds the start of the next word, or gives end. It moves by whole
// characters, because some begin with a sign and go on with other bytes.
func nextWord(s string, from, end int) int {
	to, gap := end, false
	doc.Walk(s, from, 0, func(o int, _ string, _ int, _ bool) bool {
		if !isWord(s[o]) {
			gap = true
		} else if gap {
			to = o
			return false
		}
		return true
	})
	return to
}

// wordBefore finds the start of the word that holds the character before a
// byte, or of the one before that. It gives 0 if there is none.
func (u under) wordBefore(off int) (to int) {
	s, found := u.t.Line(u.l), false
	for ; u.in >= 0; u.in-- { // only as far back as needed
		var row []int
		u.walk(func(o, _, _ int) bool { row = append(row, o); return o < off })
		for _, o := range slices.Backward(row) {
			switch {
			case o >= off:
			case isWord(s[o]):
				to, found = o, true
			case found:
				return to
			}
		}
	}
	return to
}

// otherSide switches between the old and the new text.
func (a *App) otherSide() {
	fi, i, in := a.locate(a.cur)
	f, r := a.doc.files[fi], &a.lay[fi].rows[i]
	switch {
	case r.kind == kPage && a.lay[fi].page.two:
		a.side = 1 - a.side
	case r.one || r.kind == kPage && f.described:
		a.msg = "There is no other version of this text"
	case r.kind == kPage && f.only() >= 0:
		a.msg = otherVersion
	case r.kind == kPage:
		a.msg = "There is no other version on this page. Press s for old and new"
	case r.kind != kCode:
		a.msg = "Move to a line of text first"
	case !a.cfg.split:
		a.msg = "Sides can be chosen only in side by side"
	case r.line(1-a.side) < 0:
		a.msg = "There is no " + sideName[1-a.side] + " text on this line"
	default:
		a.side = 1 - a.side
		if h := int(height(f.text, r.line(a.side), a.cfg.width(r))); in >= h {
			a.moveTo(a.cur - in + h - 1)
		}
		a.uncover()
	}
}

var sideName = [2]string{"old", "new"}

// textX is the screen column where the code of a row begins, on one side.
func (a *App) textX(f *file, r *vrow, side int) int {
	x := a.mainX()
	switch {
	case f.message:
		return x + 2
	case r.one:
		return x + gutter
	case !a.cfg.split:
		return x + gutterUni
	case side == 1:
		return x + (a.mainW()-2)/2 + 1 + gutter
	}
	return x + gutter
}

// showCursor tells the frame where the terminal's cursor belongs.
func (a *App) showCursor(f *Frame) {
	if a.none() || a.Typing() || a.ask != nil || a.help || a.openList() != nil || a.sideFocus || a.sideOn && !a.beside() || a.covered() {
		return
	}
	u, ok := a.under()
	if !ok {
		return
	}
	d, r, fi := a.row(a.cur)
	_, c := u.at(a.col)
	f.CurX, f.CurY = a.textX(d, r, a.sideOf(fi, r))+c, a.y0()+a.cur-a.top
}

// before gives the text before the cursor, for the editor. It is empty if the
// cursor is not in the new text.
func (a *App) before() string {
	u, ok := a.under()
	if _, r, fi := a.row(a.cur); !ok || a.sideOf(fi, r) != 1 {
		return ""
	}
	off, _ := u.at(a.col)
	return strings.TrimPrefix(u.t.Line(u.l)[:off], "\ufeff")
}
