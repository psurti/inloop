package view

import (
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/psurti/inloop/internal/github"
	"github.com/psurti/inloop/internal/page"
)

// talkPanel is a panel with the comments on the current line.
type talkPanel struct {
	doc  *document
	at   spot
	ts   []*github.Thread
	rows []talkRow
	w    int // the columns that the rows were made for
	top  int // the first visible row

	x, y, wide, high int // where it was drawn
	shown            int // how many rows were visible
}

// talkRow is a row of text, or one of a page.
type talkRow struct {
	s     string
	st    Style
	d     *page.Doc
	lines *page.Lines
	line  *page.Line
	of    *github.Comment
}

// showTalk is what C does.
func (a *App) showTalk() {
	said := a.msg
	if a.msg = a.noTalk(); a.msg != "" {
		return
	}
	if a.sideFocus {
		a.msg = "Press Tab for the code first"
		return
	}
	a.uncover()
	f, r, fi := a.row(a.cur)
	var ts []*github.Thread
	switch {
	case f.message:
		ts = a.doc.talk.of[a.doc.files[0]]
	case r.kind == kHead || r.kind == kInfo:
		for _, t := range a.doc.talk.of[f] {
			if f.lineOf(t) == 0 {
				ts = append(ts, t)
			}
		}
	case r.kind == kPage && a.notedIn(f) > 0:
		a.msg = "Comments are not beside the lines of a page. Press v for the diff, or N for the next one"
		return
	case r.kind == kCode:
		for _, t := range a.on(f, r.unit, r.a, r.b) {
			if !a.cfg.split || t.Side == a.sideOf(fi, r) {
				ts = append(ts, t)
			} else {
				a.msg = "The comment is on the " + sideName[t.Side] + " text. Press x for that side"
			}
		}
	}
	if len(ts) == 0 {
		if a.msg == "" {
			if a.msg = a.unread(); a.doc.talk.read {
				a.msg = "There is no comment here. N goes to the next one, and P to the one before"
			}
		}
		return
	}
	a.msg = said
	a.closePanel()
	p := &panel{talk: &talkPanel{doc: a.doc, at: a.here(), ts: ts}, stop: func() {}}
	a.panel = p
	a.readBodies(p)
}

// readBodies turns the texts of the comments into parts of pages. Until that is
// done, they are shown as they were written.
func (a *App) readBodies(p *panel) {
	docs := a.doc.talk.docs
	var need []string
	for _, t := range p.talk.ts {
		for i := range t.Comments {
			c := &t.Comments[i]
			if _, ok := docs[c.Body]; !ok && c.Hidden == "" && c.Body != "" && !slices.Contains(need, c.Body) {
				need = append(need, c.Body)
			}
		}
	}
	if p.ready = len(need) == 0; p.ready {
		return
	}
	a.background(func() {
		got := make([]*page.Doc, len(need))
		var wg sync.WaitGroup
		for i, s := range need {
			wg.Go(func() {
				if d, err := a.helper.Describe(s); err == nil && len(d.Parts) > 0 {
					got[i] = d
				}
			})
		}
		wg.Wait()
		a.post(func() {
			for i, s := range need {
				docs[s] = got[i]
			}
			p.ready, p.talk.rows = true, nil
		})
	})
}

// talkKey handles the keys of an open panel with comments. Enter does
// nothing. All others close it and do their usual work.
func (a *App) talkKey(k string) bool {
	p := a.panel.talk
	a.fitTalk() // a key can come before the panel is drawn
	switch k {
	case "esc", "ctrl+g", "q", "C":
		a.closePanel()
		return true
	case "enter": // it would fold the file behind the panel
		return true
	case "a":
		a.answer()
		return true
	case "N", "P":
		dir := 1
		if k == "P" {
			dir = -1
		}
		a.closePanel()
		a.nextTalk(dir, true)
		return true
	case "ctrl+v", "pgdown", "esc v", "pgup":
		if p.shown >= len(p.rows) { // there is nothing to scroll
			break
		}
		n := max(1, p.shown-1)
		if k == "esc v" || k == "pgup" {
			n = -n
		}
		p.scroll(n)
		return true
	case "Y":
		for i := p.top; i < len(p.rows); i++ {
			if c := p.rows[i].of; c != nil {
				if c.URL == "" { // a draft
					a.copy(c.Body, "Copied the text")
					break
				}
				a.copy(c.URL, "Copied the comment's address")
				break
			}
		}
		return true
	}
	a.closePanel()
	return false
}

func (p *talkPanel) scroll(n int) {
	p.top = max(0, min(p.top+n, len(p.rows)-p.shown))
}

// scrollTalk handles the mouse wheel over a panel with comments. It is false
// if there is none, or nothing to scroll.
func (a *App) scrollTalk(x, y, n int) bool {
	if a.help || a.panel == nil || a.panel.talk == nil {
		return false
	}
	p := a.panel.talk
	a.fitTalk()
	if x < p.x || x >= p.x+p.wide || y < p.y || y >= p.y+p.high || p.shown >= len(p.rows) {
		return false
	}
	p.scroll(n)
	return true
}

// about says what a thread is on, where the current line does not.
func (a *App) about(t *github.Thread) string {
	var s []string
	f := a.doc.files[a.panel.talk.at.file]
	if n := len(a.panel.talk.ts); n > 1 { // for the question which one to answer
		s = append(s, strconv.Itoa(slices.Index(a.panel.talk.ts, t)+1)+" of "+strconv.Itoa(n))
	}
	if f.message || t.Path != f.Path {
		s = append(s, t.Path)
	}
	lines := func(from, to int) string {
		side := ""
		if t.Side == 0 {
			side = " of the old text"
		}
		switch {
		case t.FirstSide != t.Side:
			text := [2]string{"old", "new"}
			return "line " + strconv.Itoa(from) + " of the " + text[t.FirstSide] + " text to line " + strconv.Itoa(to) + " of the " + text[t.Side] + " text"
		case from == to:
			return "line " + strconv.Itoa(to) + side
		}
		return "lines " + strconv.Itoa(from) + " to " + strconv.Itoa(to) + side
	}
	switch {
	case t.OnFile:
		s = append(s, "about the whole file")
	case t.Line == 0 && t.WasLine > 0:
		s = append(s, "was on "+lines(t.WasFirst, t.WasLine))
		if t.Earlier {
			s = append(s, "written on an earlier version")
		}
	case t.Line > 0 && (t.First != t.Line || t.FirstSide != t.Side || f.lineOf(t) == 0):
		s = append(s, "on "+lines(t.First, t.Line))
	}
	if t.Outdated {
		s = append(s, "outdated")
	}
	if t.Resolved {
		s = append(s, "resolved")
	}
	if d := a.doc.talk.mine[t]; d != nil {
		s = append(s, a.doc.talk.state(t, d)...)
	}
	return strings.Join(s, " \u00b7 ")
}

// build makes the rows of the panel for some columns.
func (a *App) build(p *talkPanel, w int) {
	p.rows, p.w = nil, w
	plain := Style{FG: fgText, BG: bgSel}
	muted, strong := Style{FG: fgMuted, BG: bgSel}, Style{FG: fgAccent, BG: bgSel, Bold: true}
	var of *github.Comment
	add := func(s string, st Style) {
		for _, l := range wrapText(s, w) {
			p.rows = append(p.rows, talkRow{s: l, st: st, of: of})
		}
	}
	for i, t := range p.ts {
		if of = nil; i > 0 {
			add("", plain)
			p.rows = append(p.rows, talkRow{s: strings.Repeat("\u2500", w), st: muted})
		}
		if s := a.about(t); s != "" {
			add(s, muted)
		}
		if (t.Outdated || a.doc.talk.lost[t]) && t.Code != "" {
			add("It was written about: "+strings.TrimSpace(t.Code), muted)
		}
		for j := range t.Comments {
			c := &t.Comments[j]
			if of = c; len(p.rows) > 0 && (i == 0 || j > 0) {
				add("", plain)
				p.rows[len(p.rows)-1].of = nil
			}
			head := c.Author + " \u00b7 " + c.Time.Local().Format("2 Jan 2006, 15:04")
			if c.Unsent {
				head += " \u00b7 not sent"
			}
			add(head, strong)
			d := p.doc.talk.docs[c.Body]
			switch {
			case c.Hidden != "":
				add("Hidden on GitHub: "+c.Hidden, muted)
			case c.Body == "":
				add("This comment has no text", muted)
			case d == nil:
				for l := range strings.SplitSeq(c.Body, "\n") {
					add(strings.TrimRight(l, " \t\r"), plain)
				}
			default:
				p.addPage(d, w, c, muted)
			}
		}
		if n := t.Total - len(t.Comments); n > 0 {
			of = nil
			add("", plain)
			add(strconv.Itoa(n)+" more on GitHub", muted)
		}
	}
}

// addPage adds the rows of a formatted text. Diagrams stay as they were typed.
func (p *talkPanel) addPage(d *page.Doc, w int, c *github.Comment, muted Style) {
	ls := d.Layout(w, func(string, int) *page.Drawing { return nil })
	last := int32(-1)
	for i := range ls.All {
		ln := &ls.All[i]
		part := &d.Parts[ln.Part]
		if part.Kind == page.Block && part.Lang == "suggestion" && !ln.Blank && part.Outer[0] != last {
			last = part.Outer[0]
			p.rows = append(p.rows, talkRow{s: "Suggested change", st: muted, of: c})
		}
		p.rows = append(p.rows, talkRow{d: d, lines: ls, line: ln, of: c})
	}
}

// fitTalk makes the rows of the panel, if they are missing, and places it.
func (a *App) fitTalk() {
	p := a.panel.talk
	w := min(84, a.mainW()-3)
	if p.rows == nil || p.w != w-4 {
		a.build(p, w-4)
	}
	first, last, above, below := a.besides()
	most := a.body() / 2
	n := len(p.rows)
	h := n + 2 // with an empty row and what the keys do
	up := below < min(h, most) && above > below
	room := min(below, most)
	if up {
		room = min(above, most)
	}
	if h > room {
		h = min(n+1, room)
	}
	x, y := a.mainX()+1, last+1
	if up {
		y = first - h
	}
	p.x, p.y, p.wide, p.high, p.shown = x, y, w, h, max(0, min(n, h-1))
	p.scroll(0)
}

func (a *App) drawTalk(f *Frame) {
	a.fitTalk()
	p := a.panel.talk
	x, y, w, h, n := p.x, p.y, p.wide, p.high, len(p.rows)
	st := Style{FG: fgText, BG: bgSel}
	for i := range h {
		f.fill(x, y+i, w, st)
	}
	end := x + w - 2
	for i, r := range p.rows[p.top : p.top+p.shown] {
		if r.line == nil {
			f.text(x+2, y+i, end, r.s, r.st)
			continue
		}
		base := st
		if r.line.Code {
			base.BG = bgBlock
			f.fill(x+2+int(r.line.X), y+i, end-x-2-int(r.line.X), base)
		}
		part := &r.d.Parts[r.line.Part]
		a.drawSegs(f, x+2, y+i, end, r.line, part, r.lines.Shown(part), base, nil, matcher{}, false)
	}
	hint := "a answers. N and P go to the next and previous comment"
	if p.shown < n {
		hint = "Rows " + strconv.Itoa(p.top+1) + " to " + strconv.Itoa(p.top+p.shown) + " of " + strconv.Itoa(n) + ". Ctrl+V shows more, Page Up goes back"
	}
	f.text(x+2, y+h-1, end, hint, Style{FG: fgMuted, BG: bgSel})
}
