package view

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/psurti/inloop/internal/doc"
)

// lineInput asks for a line to go to.
type lineInput struct {
	open bool
	text string
}

const noNumbers = "There are no numbered lines here"

// Typing is true while keys are text and not commands.
func (a *App) Typing() bool { return a.searching || a.toLine.open || a.sift.open }

// hold runs fn, which something in the background has brought. While the
// reader types, it waits: the rest of the text must not become commands.
func (a *App) hold(fn func()) {
	if !a.Typing() {
		fn()
		return
	}
	before := a.late
	a.late = func() {
		if before != nil {
			before()
		}
		a.hold(fn)
	}
}

// arrive is post for what opens something else or asks a question.
func (a *App) arrive(fn func()) { a.post(func() { a.hold(fn) }) }

// release hands in what has waited until the reader finished typing.
func (a *App) release() {
	if a.late != nil {
		a.post(a.late)
		a.late = nil
	}
}

// startLine opens the input, unless the file at the cursor has no lines.
func (a *App) startLine() {
	if a.none() {
		a.msg = noNumbers
		return
	}
	if f, _, _ := a.row(a.cur); f.lineless() {
		a.msg = noNumbers
		return
	}
	a.toLine = lineInput{open: true}
}

func (a *App) closeLine() {
	if a.toLine.open {
		a.toLine = lineInput{}
		a.release()
	}
}

// lineless is true if a file is known to have no numbered lines.
func (f *file) lineless() bool {
	return f.message || f.Binary || f.loaded && !(f.hasText() && len(f.text.Units) > 0)
}

func (a *App) lineKey(k string) {
	s := &a.toLine.text
	switch k {
	case "esc", "ctrl+g":
		a.closeLine()
	case "enter":
		at, err := doc.ParseSpot(strings.TrimSpace(*s))
		switch {
		case errors.Is(err, doc.ErrZero):
			a.msg = "Lines and columns are counted from 1"
		case err != nil:
			a.msg = "Type a line such as 120, or a line and a column such as 120:8"
		default:
			a.closeLine()
			a.goLine(at)
		}
	case "backspace":
		_, n := utf8.DecodeLastRuneInString(*s)
		*s = (*s)[:len(*s)-n]
	case "space":
		*s += " "
	default:
		if utf8.RuneCountInString(k) == 1 {
			*s += k
		}
	}
}

// goLine goes to a line of the file at the cursor: of the old text if the
// cursor is on that side, and otherwise of the new.
func (a *App) goLine(at doc.Spot) {
	if a.none() {
		return
	}
	f, r, fi := a.row(a.cur)
	if f.lineless() { // the wheel can lead there while the input is open
		a.msg = noNumbers
		return
	}
	side := 1
	if a.cfg.split || r.kind == kPage {
		side = a.sideOf(fi, r)
	}
	a.visit()
	a.toSpot(fi, side, at)
}

// toSpot goes to a place that the user has named.
func (a *App) toSpot(fi, side int, at doc.Spot) {
	a.goal = &goal{file: fi, line: at.Line, side: side, row: a.body() / 3, named: &at}
	a.reach()
}

func (a *App) lineText() string {
	s := " Go to line: " + a.toLine.text + "\u2588"
	if a.msg != "" {
		s += "  " + a.msg
	}
	return s
}
