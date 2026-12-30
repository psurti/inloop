package view

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/git"
)

// The bottom line says who last changed the current line. git answers for a
// whole file, and only once the cursor has rested in it.

// rest is how long there is no key before git is asked. A held key repeats
// faster.
var rest = 150 * time.Millisecond

// oneSide is the old or the new text of a file on the screen.
type oneSide struct {
	f    *file
	side int
}

// blamed is what is known about a version. Without lines there is no answer.
type blamed struct {
	lines []git.Origin
	fresh bool // no line of it is in a commit
	err   error
}

// asking is a git blame that runs.
type asking struct {
	about oneSide
	stop  func()
	ended chan struct{}
}

type blaming struct {
	blames   map[oneSide]*blamed // for what is on the screen. A refresh can change them even if the text stays
	asking   *asking             // nil if nobody waits for one
	blameEnd chan struct{}       // closes when the git blame that was started last has ended
	panel    *panel              // the message of a commit or the comments on a line, if it is open
	digging  *digging            // the download of it for a hidden copy, or nil
	whole    bool                // a hidden copy has its history
	resting  *oneSide            // where the cursor rests, until the time is up
	restN    int
}

// digging is a download that B has started for a line.
type digging struct {
	about oneSide
	line  int
	stop  func()
}

// cut is true for a hidden copy as long as nobody has asked for its history.
// Blame would then name the wrong commits.
func (a *App) cut() bool { return a.repo != nil && a.repo.Hidden() && !a.whole }

const noHistory = "Downloading the history of the project for blame. Ctrl+G stops"

// getHistory downloads it, and then does what B does, if the cursor is still
// on the line.
func (a *App) getHistory(v oneSide, line int) {
	if h := a.digging; h != nil {
		h.about, h.line = v, line
		return
	}
	ctx, stop := context.WithCancel(a.net)
	h := &digging{v, line, stop}
	a.digging = h
	c := a.cmpDoc.compare
	a.overNet(func() {
		defer stop()
		err := a.repo.History(ctx, c.Base, c.Commit)
		a.post(func() {
			if a.digging != h {
				return
			}
			a.digging = nil
			if err != nil {
				a.warn("The history cannot be downloaded: " + err.Error())
				return
			}
			a.whole = true
			if v, line, ok := a.atLine(); ok && v == h.about && line == h.line && a.panel == nil && a.openList() == nil && !a.Typing() {
				a.showBlame()
				return
			}
			a.msg = "The history is here. B now shows who changed a line"
		})
	})
}

func (a *App) stopHistory() {
	if a.digging != nil {
		a.digging.stop()
		a.digging = nil
	}
}

// overText is true if the current line belongs to the text of a file. The
// other side may have no text there.
func (a *App) overText() bool {
	if a.none() || a.mg != nil || a.reading() || a.sideOn && !a.beside() {
		return false
	}
	f, r, _ := a.row(a.cur)
	return r.kind == kCode && !f.message && f.hasText()
}

// atLine gives the version below the cursor and the line's number in it. The
// header that stays at the top can hide the current line.
func (a *App) atLine() (v oneSide, line int, ok bool) {
	if !a.overText() || a.covered() {
		return v, 0, false
	}
	f, r, fi := a.row(a.cur)
	side := a.sideOf(fi, r)
	if r.line(side) < 0 {
		return v, 0, false
	}
	return oneSide{f, side}, f.text.Number(r.unit, side), true
}

// watchLine follows the cursor. Everything that can move it, or change what is
// below it, calls this afterwards.
func (a *App) watchLine() {
	v, line, ok := a.atLine()
	if p := a.panel; p != nil && p.talk != nil {
		if a.none() || a.doc != p.talk.doc || a.here() != p.talk.at {
			a.closePanel()
		}
	} else if p != nil && (!ok || p.about != v || p.line != line) { // it was about another line
		a.closePanel()
	}
	switch {
	case !ok || a.repo.Paired() || a.cut() || a.getting != 0 && a.repo.Hidden() || // the fetch would wait for it
		a.Typing() || a.refreshing || a.asking != nil && a.asking.about == v:
		a.unrest()
		return
	case a.resting != nil && *a.resting == v:
		return
	}
	a.unrest()
	if a.blames[v] == nil {
		if !a.settled(v) {
			return
		}
	}
	if a.blames[v] != nil && a.asking == nil {
		return
	}
	a.resting = &v
	n := a.restN
	time.AfterFunc(rest, func() {
		a.post(func() {
			if n == a.restN {
				a.unrest()
				a.askBlame(v)
			}
		})
	})
}

// settled keeps the answer for a version that needs no git. It is false until
// the repository has been read.
func (a *App) settled(v oneSide) bool {
	s, fresh, known := a.subject(v)
	if known && (fresh || s.Text == nil) {
		a.keepBlame(v, &blamed{fresh: fresh})
	}
	return known
}

func (a *App) unrest() {
	a.resting = nil
	a.restN++
}

func (a *App) keepBlame(v oneSide, b *blamed) {
	if a.blames == nil {
		a.blames = map[oneSide]*blamed{}
	}
	a.blames[v] = b
}

// stopBlame ends a git blame whose answer nobody needs any more.
func (a *App) stopBlame() {
	if a.asking != nil {
		a.asking.stop()
		a.asking = nil
	}
}

// dropBlames forgets all answers, because something else is shown or the
// repository has been read again.
func (a *App) dropBlames() {
	a.unrest()
	a.stopBlame()
	a.closePanel()
	clear(a.blames)
}

// askBlame starts git for a version, unless there is an answer already.
func (a *App) askBlame(v oneSide) {
	a.stopBlame()
	if a.blames[v] != nil {
		return
	}
	s, _, known := a.subject(v)
	if !known || s.Text == nil {
		return
	}
	ctx, stop := context.WithCancel(a.net)
	before := a.blameEnd
	now := &asking{about: v, stop: stop, ended: make(chan struct{})}
	a.asking, a.blameEnd = now, now.ended
	a.overNet(func() {
		defer stop()
		defer close(now.ended)
		if before != nil { // it has been told to stop
			<-before
		}
		lines, err := a.repo.Blame(ctx, s)
		a.post(func() {
			if a.asking == now {
				a.asking = nil
				a.keepBlame(v, &blamed{lines: lines, err: err})
				if a.panel != nil && a.panel.about == v {
					a.fillPanel()
				}
			}
		})
	})
}

// subject says which text git must explain. Without a text it has no answer.
// fresh means that nothing in the version is in a commit. known is false until
// the repository has been read.
func (a *App) subject(v oneSide) (s git.Subject, fresh, known bool) {
	d, f := a.doc, v.f
	path, was := f.Path, f.Old()
	if v.side == 0 {
		path = f.OldPath
	} else {
		was = f.New()
	}
	if f.Binary || was.Mode == "160000" {
		return s, false, true
	}
	s = git.Subject{Path: path, Text: f.text, Side: v.side}
	in := func(commit string) (git.Subject, bool, bool) {
		s.Commit, s.Stored = commit, true
		return s, false, true
	}
	head := d.head
	switch {
	case d.commit != nil && v.side == 0:
		return in(d.commit.Base)
	case d.commit != nil:
		return in(d.commit.ID)
	case d.compare != nil && d.compare.Commit != "" && v.side == 1:
		return in(d.compare.Commit)
	case d.still && d.site.commit != "":
		if d.site.tree == nil {
			return git.Subject{}, false, true
		}
		if s.Path = inside(d.site.tree.Dir, f.abs); s.Path == "" {
			return git.Subject{}, false, true
		}
		// The user can edit the worktree, so git must compare the text.
		s.Commit, s.Attributes = d.site.commit, d.site.commit
		return s, false, true
	case d.compare != nil && d.compare.Commit != "":
		return in(d.compare.Base)
	case d.compare != nil || d.still: // the working files
		if a.state == nil {
			return s, false, false
		}
		head = a.state.Head
		if d.still {
			if s.Path = inside(a.repo.Top, f.abs); s.Path == "" {
				return git.Subject{}, false, true
			}
		}
		switch {
		case a.lists(doc.Conflicted, s.Path):
			return git.Subject{}, false, true
		case d.compare != nil && v.side == 0:
			return in(d.compare.Base)
		case a.lists(doc.Untracked, s.Path):
			return git.Subject{}, true, true
		}
	case f.Group == doc.Conflicted:
		return git.Subject{}, false, true
	case f.Group == doc.Untracked:
		return git.Subject{}, true, true
	case f.Group == doc.Staged && v.side == 0:
		return in(head)
	}
	if head == "" {
		return git.Subject{}, true, true
	}
	// An uncommitted rename: the commit has the file under its old name.
	s.Before = append(s.Before, f.OldPath)
	for _, c := range a.changes.files {
		if c.Path == s.Path && c.Group != doc.Untracked {
			s.Before = append(s.Before, c.OldPath)
		}
	}
	if s.Commit = head; !d.still { // git diff has converted the text
		s = s.Converted()
	}
	return s, false, true
}

// lists is true if a path is in one group of the uncommitted changes.
func (a *App) lists(g doc.Group, path string) bool {
	return slices.ContainsFunc(a.changes.files, func(f *file) bool { return f.Group == g && f.Path == path })
}

// blameLine describes the current line in at most w columns. It is "" if
// there is nothing to say.
func (a *App) blameLine(w int) string {
	v, line, ok := a.atLine()
	if !ok {
		return ""
	}
	b := a.blames[v]
	switch {
	case b == nil:
		return ""
	case b.fresh:
		return notCommitted
	case line < 1 || line > len(b.lines):
		return ""
	}
	c := b.lines[line-1].From
	switch {
	case c == nil:
		return notCommitted
	case c.Cut: // an older commit, which the clone lacks, may have written it
		return ""
	case a.doc.commit != nil && a.doc.commit.ID == c.ID: // its header is above
		return ""
	}
	return credit(c, w)
}

const notCommitted = "Not committed yet"

// credit names a commit in at most w columns. It shortens the title first, then the author, then the identifier. The
// date and time always stay.
func credit(c *git.Change, w int) string {
	const sep = " \u00b7 "
	when := c.Time.Local().Format("2 Jan 2006, 15:04")
	left := w - columns(when)
	id := ""
	if n := len(sep) - 1 + len(c.Short); n <= left {
		id = sep + c.Short
		left -= n
	}
	author := ""
	if id != "" && c.Author != "" {
		if s := shorten(c.Author, left-3); s != "" {
			author = s + sep
			left -= columns(author)
		}
	}
	title := ""
	if author != "" || c.Author == "" {
		if s := shorten(c.Title, left-3); s != "" {
			title = sep + s
		}
	}
	return author + when + title + id
}

func columns(s string) (n int) {
	doc.Walk(s, 0, 0, func(_ int, _ string, w int, _ bool) bool { n += w; return true })
	return n
}

// shorten cuts a text to some columns. It gives "" if hardly anything would
// be left of it.
func shorten(s string, w int) string {
	if columns(s) <= w {
		return s
	}
	if w < 4 {
		return ""
	}
	n, end := 0, 0
	doc.Walk(s, 0, 0, func(off int, p string, c int, _ bool) bool {
		if n+c > w-1 {
			return false
		}
		n, end = n+c, off+len(p)
		return true
	})
	return strings.TrimRight(s[:end], " ") + "\u2026"
}
