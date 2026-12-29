package view

import (
	"context"
	"slices"
	"strings"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/git"
)

// panel shows the message of the commit that last changed the current line, or
// that inloop waits for it. Whatever else B can say is a message. With talk, it
// shows the comments on the line instead.
type panel struct {
	talk  *talkPanel
	about oneSide
	line  int
	at    git.Origin
	from  *git.Change // nil until git has answered
	text  string
	ready bool
	stop  func()
}

func (a *App) closePanel() {
	if a.panel != nil {
		a.panel.stop()
		a.panel = nil
	}
}

// showBlame is what B does.
func (a *App) showBlame() {
	switch {
	case a.reading():
		a.msg = "This file is shown without git, so there is no blame"
		return
	case a.repo.Paired():
		a.msg = "Two paths are compared without a repository, so there is no blame"
		return
	case a.sideFocus:
		a.msg = "Press Tab for the code first"
		return
	case a.none():
		a.msg = "There is no code here"
		return
	}
	f, r, fi := a.row(a.cur)
	v, line, ok := a.atLine()
	if why := a.unblamed(f); why != "" {
		a.msg = why
		return
	}
	if !ok {
		switch {
		case a.covered():
			a.msg = "Move to a line of text first"
		case r.kind == kPage && !f.message:
			a.msg = "Blame does not work on a page. Press v for the diff first"
		case r.kind == kCode && !f.message:
			a.msg = "There is no " + sideName[a.sideOf(fi, r)] + " text on this line"
		default:
			a.msg = "Move to a line of text first"
		}
		return
	}
	if b := a.blames[v]; (b == nil || b.err != nil) && a.coming() {
		return
	}
	if a.cut() {
		a.getHistory(v, line)
		return
	}
	if b := a.blames[v]; b != nil && b.err != nil && a.repo.Hidden() { // the network may be back
		delete(a.blames, v)
	}
	if a.blames[v] == nil && !a.settled(v) {
		a.msg = "The repository is still being read"
		return
	}
	a.panel = &panel{about: v, line: line, stop: func() {}}
	switch {
	case a.blames[v] != nil:
		a.fillPanel()
	case a.asking == nil || a.asking.about != v:
		a.unrest() // there is nothing more to wait for
		a.askBlame(v)
	}
}

// unblamed says why there is no blame in a whole file. It is "" if there can be.
func (a *App) unblamed(f *file) string {
	switch {
	case f.message:
	case f.Binary:
		return "Blame does not work in binary files"
	case f.Old().Mode == "160000" || f.New().Mode == "160000":
		return "Blame does not work in submodules"
	case f.Group == doc.Conflicted, a.inChanges(a.doc, f).Group == doc.Conflicted,
		a.doc.still && a.doc.site.commit == "" && a.lists(doc.Conflicted, inside(a.repo.Top, f.abs)):
		return "Blame does not work in conflicted files"
	case a.doc.still:
		dir := a.repo.Top
		if s := a.doc.site; s.commit != "" && s.tree != nil {
			dir = s.tree.Dir
		}
		if inside(dir, f.abs) == "" {
			return "This file is not in this repository, so there is no blame"
		}
	}
	return ""
}

// fillPanel puts the answer into the panel, or closes it and says why there is
// no commit to show.
func (a *App) fillPanel() {
	p := a.panel
	b := a.blames[p.about]
	say := func(s string) {
		a.closePanel()
		a.msg = s
	}
	var at git.Origin
	switch {
	case b.err != nil:
		say("git blame has no answer for this file: " + b.err.Error())
		return
	case !b.fresh && p.line <= len(b.lines):
		at = b.lines[p.line-1]
	case !b.fresh:
		say("git blame has no answer for this file")
		return
	}
	c := at.From
	switch {
	case c == nil:
		say(notCommitted + a.oldText())
		return
	case c.Cut:
		say("The history of this clone stops before the commit that wrote this line")
		return
	case a.doc.commit != nil && a.doc.commit.ID == c.ID:
		say("The commit that is open wrote this line. Its message is at the top")
		return
	}
	p.at, p.from = at, c
	ctx, stop := context.WithCancel(a.net)
	p.stop = stop
	a.overNet(func() {
		defer stop()
		text, err := a.repo.Message(ctx, c.ID)
		a.post(func() {
			switch {
			case a.panel != p:
			case err != nil:
				say("The message cannot be read: " + err.Error())
			default:
				if p.text, p.ready = text, true; text == "" {
					p.text = "This commit has no message."
				}
			}
		})
	})
}

// oldText tells where the text is that the current line replaced, if any.
func (a *App) oldText() string {
	f, r, fi := a.row(a.cur)
	u := f.text.Units[r.unit]
	switch {
	case !u.Change || u.O < 0 || u.N < 0 || u.O == u.N || a.sideOf(fi, r) == 0:
		return ""
	case a.cfg.split:
		return ". Press x for the old text"
	}
	return ". The old text is above"
}

// panelKey handles the keys that belong to the open panel. All others close it
// and do their usual work.
func (a *App) panelKey(k string) bool {
	if a.panel.talk != nil {
		return a.talkKey(k)
	}
	switch k {
	case "enter":
		if a.panel.from != nil {
			a.openOrigin()
		}
		return true
	case "esc", "ctrl+g", "q", "B":
		a.closePanel()
		return true
	}
	a.closePanel()
	return false
}

// openOrigin opens the commit of the panel at the line that the panel is about.
func (a *App) openOrigin() {
	at, from, here := a.panel.at, a.standing(), a.siteOf(a.doc)
	a.closePanel()
	a.newAsk() // a commit that is still loading must not replace it
	a.opening = false
	ctx, n, _ := a.seek("Opening the commit " + at.From.Short + ". Ctrl+G stops")
	run := a.background
	if a.repo.Hidden() { // it may lack the files of the commit
		run = a.overNet
	}
	run(func() {
		var c *git.Commit
		err := a.repo.Ready(ctx, "", at.From.ID)
		if err == nil {
			c, err = a.repo.Commit(at.From.ID)
		}
		a.found(n, func() {
			if err != nil {
				a.warn(err.Error())
				return
			}
			if a.doc != from.doc { // a refresh has replaced it
				from = a.standing()
			}
			d := commitDoc(c)
			// A language server can run the code of a fork, also from here.
			if s := a.siteOf(d); here.fork && s != here {
				if s.fork = true; !s.consent.given {
					s.consent = here.consent
				}
			}
			a.depart(from)
			a.enterDoc(d)
			i := slices.IndexFunc(d.files, func(f *file) bool { return !f.message && f.Path == at.Path })
			if i < 0 {
				a.msg = "This commit does not list " + at.Path
				return
			}
			a.goal = &goal{file: i, line: at.Line, side: 1, row: a.body() / 3}
			a.reach()
		})
	})
}

// besides gives the screen rows of the current line, and how many rows there
// are above and below it for a panel.
func (a *App) besides() (first, last, above, below int) {
	// All rows of the line stay visible, unless it fills the window.
	_, r, _ := a.row(a.cur)
	_, _, in := a.locate(a.cur)
	y0, end := a.y0(), a.H-1
	first = y0 + a.cur - a.top - in
	last = first + int(r.h) - 1
	above, below = first-y0, end-last-1
	if max(above, below) < 3 {
		first = y0 + a.cur - a.top
		last = first
		above, below = first-y0, end-last-1
	}
	return
}

func (a *App) drawPanel(f *Frame) {
	p := a.panel
	if p == nil || a.none() {
		return
	}
	if p.talk != nil {
		a.drawTalk(f)
		return
	}
	w := min(84, a.mainW()-3)
	inner := w - 4
	first, last, above, below := a.besides()
	most := a.body() / 2

	head, rows, cut := "Asking git who last changed this line", []string(nil), false
	if p.ready {
		c := *p.from
		c.Title = "" // it is in the message
		head = credit(&c, inner)
		for l := range strings.SplitSeq(p.text, "\n") {
			rows = append(rows, wrapText(strings.TrimRight(l, " \t\r"), inner)...)
		}
	}
	h := 1
	if len(rows) > 0 {
		h = len(rows) + 3 // with an empty row before them, and what Enter does after them
	}
	up := below < min(h, most) && above > below
	room := min(below, most)
	if up {
		room = min(above, most)
	}
	gap := 1
	if h > room {
		if h--; h > room { // nothing after them
			if h, gap = len(rows)+1, 0; h > room {
				h, cut = room, true
				if room >= 6 {
					gap = 1
				}
				rows = rows[:room-2-gap]
			}
		}
	}
	y := last + 1
	if up {
		y = first - h
	}
	x := a.mainX() + 1
	st := Style{FG: fgText, BG: bgSel}
	for i := range h {
		f.fill(x, y+i, w, st)
	}
	f.text(x+2, y, x+w-2, head, Style{FG: fgAccent, BG: bgSel, Bold: true})
	for i, s := range rows {
		f.text(x+2, y+1+gap+i, x+w-2, s, st)
	}
	end := y + h - 1
	switch {
	case cut:
		f.text(x+2, end, x+w-2, "Cut here. Enter opens the commit, with all of it at the top", Style{FG: fgMuted, BG: bgSel})
	case h == len(rows)+3:
		f.text(x+2, end, x+w-2, "Enter opens the commit at this line", Style{FG: fgMuted, BG: bgSel})
	}
}
