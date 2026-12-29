package view

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/github"
	"github.com/psurti/inloop/internal/page"
)

// talk is what is known about the unresolved comments of a pull request. Those
// that inloop reads belong to the version it shows, or it does not keep them.
type talk struct {
	read    bool // there is an answer. It stays while inloop asks again
	reading bool
	newer   bool   // GitHub has a newer version
	closed  string // "merged" or "closed", once inloop knows it. It then loads no newer version
	err     string
	more    bool // there are more threads than inloop reads
	total   int
	// Threads by the file they are on. Those on files that are no longer
	// changed are with the text at the top.
	of   map[*file][]*github.Thread
	docs map[string]*page.Doc // finished texts, or nil to show one as written

	threads []github.Thread // as GitHub gave them
	drafting
}

// spot is a place with comments, in the order of the screen: before all rows
// of a file is its header, with block -1.
type spot struct{ file, block, side, unit int }

func (s spot) compare(t spot) int {
	return cmp.Or(s.file-t.file, s.block-t.block, s.side-t.side, s.unit-t.unit)
}

const (
	totalRow = "Comments: "
	notPull  = "Comments are shown only in the pull requests of inloop review"
	notHere  = "Comments belong to the pull request. Press 3 for it"
)

// readTalk asks GitHub for the comments of a pull request.
func (a *App) readTalk(d *document) {
	if a.hush != nil {
		a.hush()
	}
	ctx, stop := context.WithCancel(a.net)
	a.hush = stop
	a.talkN++
	n := a.talkN
	k := d.talk
	k.reading, k.newer, k.err = true, false, ""
	a.readDrafts(d) // another inloop can have changed them
	also := k.answered()
	a.overNet(func() {
		defer stop()
		ts, more, err := a.hub.Threads(ctx, *d.pull, also...)
		a.post(func() {
			if n != a.talkN || a.cmpDoc != d { // asked again, or another one is open
				return
			}
			k.reading = false
			fail := func(s string) {
				for _, sent := range []string{"Sent ", "Sent, ", wasSent} { // that must not disappear
					if strings.HasPrefix(a.msg, sent) {
						s = a.msg + ". " + s
						break
					}
				}
				a.warn(s)
			}
			switch {
			case err == nil:
				k.read, k.more, k.threads = true, more, ts
				k.place(d)
				if a.panel != nil && a.panel.talk != nil { // it shows the earlier ones
					a.closePanel()
				}
			case errors.Is(err, github.ErrNewer):
				if k.newer = true; !a.pulling && k.closed == "" { // or the new version is on its way
					s := "This pull request has new commits. Press r for them and their comments"
					if strings.HasPrefix(a.msg, "Sent ") {
						s = "The pull request has new commits. Press r for them and all comments"
					}
					fail(s)
				}
			case k.read:
				fail("The comments are not refreshed: " + err.Error())
			default:
				k.err = err.Error()
				fail("The comments could not be read: " + k.err)
			}
			a.sayTotal(d)
		})
	})
}

// noNewTalk notes that the open pull request could not be read, and so neither
// could its comments.
func (a *App) noNewTalk(err error) {
	if k := a.cmpDoc.talk; !k.read && !k.reading {
		k.err = err.Error()
		a.sayTotal(a.cmpDoc)
	}
}

// takeTalk keeps the comments for a new document of the same version, such as
// after a new title, until they have been read again.
func (a *App) takeTalk(old, next *document) {
	if o := old.talk; o.read && old.pull.HeadID == next.pull.HeadID && old.compare.Base == next.compare.Base {
		next.talk.read, next.talk.more, next.talk.threads = true, o.more, o.threads
		next.talk.place(next)
	}
}

// place gives each thread and each draft its file.
func (k *talk) place(d *document) {
	k.of, k.total = map[*file][]*github.Thread{}, 0
	if k.docs == nil {
		k.docs = map[string]*page.Doc{}
	}
	now, was := map[string]*file{}, map[string]*file{}
	for _, f := range d.files {
		if !f.message {
			now[f.Path], was[f.OldPath] = f, f
		}
	}
	put := func(t *github.Thread) {
		f := now[t.Path]
		if f == nil {
			f = was[t.Path]
		}
		if f == nil {
			f = d.files[0]
		}
		k.of[f] = append(k.of[f], t)
	}
	for _, t := range k.withReplies() {
		if !t.Resolved {
			k.total++
		}
		put(t)
	}
	for _, t := range k.ownThreads() {
		put(t)
	}
	k.settle(d)
}

// sayTotal writes the total into the text at the top.
func (a *App) sayTotal(d *document) {
	k, m := d.talk, d.files[0]
	s := "being read"
	switch {
	case k.read:
		s = strconv.Itoa(k.total) + " unresolved"
		if k.total == 0 {
			s = "none unresolved"
		}
		if n, _ := k.counts(m); n > 0 {
			s += ", " + strconv.Itoa(n) + " of them here"
		}
		if k.more {
			s += ", in the first " + strconv.Itoa(github.MostThreads)
		}
	case k.newer:
		s = "for a newer version"
	case k.err != "":
		s = "could not be read"
	}
	if n := len(k.drafts); n > 0 {
		s += ", " + strconv.Itoa(n) + " not sent"
	}
	from := strings.Index(m.text.Buf, "\n"+totalRow) + 1 + len(totalRow)
	to := from + strings.IndexByte(m.text.Buf[from:], '\n')
	if m.text.Buf[from:to] == s {
		return
	}
	put := func() { m.text = doc.Plain(m.text.Buf[:from] + s + m.text.Buf[to:]) }
	if a.doc != d || a.none() {
		put()
		return
	}
	a.change([]int{0}, put)
}

// lineOf gives the line that a thread is on, or 0 if it belongs to the header.
func (f *file) lineOf(t *github.Thread) int {
	switch {
	case t.OnFile || t.Line == 0 || f.message:
		return 0
	case f.hasText():
		if t.Line > len(f.text.Side(t.Side)) {
			return 0
		}
	case f.loaded: // there will be no text
		return 0
	}
	return t.Line
}

// notedIn is how many threads a file has.
func (a *App) notedIn(f *file) int {
	if a.doc.talk == nil {
		return 0
	}
	return len(a.doc.talk.of[f])
}

// on gives the threads on an old and a new line of a unit. Either may be -1.
func (a *App) on(f *file, unit, old, new int32) (ts []*github.Thread) {
	if a.notedIn(f) == 0 {
		return nil
	}
	n := [2]int{-1, -1}
	for side, l := range [2]int32{old, new} {
		if l >= 0 {
			n[side] = f.text.Number(unit, side)
		}
	}
	for _, t := range a.doc.talk.of[f] {
		if !t.OnFile && t.Line > 0 && t.Line == n[t.Side] {
			ts = append(ts, t)
		}
	}
	return ts
}

// markAt gives the columns of the line numbers and of the mark, for a line that
// has comments. The mark goes before the first number. A number with five digits
// moves to the right for it. With six there is no room, so the mark goes before the text.
func markAt(x, gutter, first, second int) (numbers, mark int) {
	switch {
	case first <= 9999:
		return x, x
	case max(first, second) <= 99999:
		return x + 1, x
	}
	return x, x + gutter - 1
}

// drawMark marks a line that has comments, or only drafts. Draw it after the
// numbers, because they start with spaces.
func (a *App) drawMark(f *Frame, x, y int, st Style, ts []*github.Thread) {
	st.FG, st.Bold = fgAccent, true
	s := "\u25cb"
	for _, t := range ts {
		if a.doc.talk.mine[t] == nil {
			s = "\u25cf"
		}
	}
	f.put(x, y, s, 1, false, st)
}

// spotOf gives the place of a line, for the present layout.
func (a *App) spotOf(fi int, unit int32, side int) spot {
	s := spot{fi, int(unit), side, int(unit)}
	t := a.doc.files[fi].text
	if a.cfg.split {
		return s
	}
	if !t.Units[unit].Change { // one row for both sides
		s.side = 1
		return s
	}
	k, _ := slices.BinarySearch(t.Starts, unit+1)
	s.block = int(t.Starts[k-1]) // the old lines come before the new ones
	return s
}

// here gives the place of the current line.
func (a *App) here() spot {
	f, r, fi := a.row(a.cur)
	switch {
	case f.message:
		return spot{0, -1, 0, 0}
	case r.kind == kCode:
		return a.spotOf(fi, r.unit, a.sideOf(fi, r))
	case r.kind == kGap:
		return spot{fi, int(r.a), -1, 0}
	case r.kind == kPage:
		p := a.mark()
		return a.spotOf(fi, p.unit, p.side)
	}
	return spot{fi, -1, 0, 0}
}

// spots lists the places with comments, each with one of its threads.
func (a *App) spots() (at []spot, ts []*github.Thread) {
	type both struct {
		at spot
		t  *github.Thread
	}
	var all []both
	for fi, f := range a.doc.files {
		var us [2][]int32
		for _, t := range a.doc.talk.of[f] {
			s := spot{fi, -1, 0, 0}
			if t.OnFile || t.Line == 0 || f.message || f.loaded && !f.hasText() {
			} else if !f.hasText() { // roughly, until it is loaded
				s = spot{fi, t.Line, t.Side, t.Line}
			} else {
				if us[t.Side] == nil {
					us[t.Side] = f.text.Side(t.Side)
				}
				if t.Line <= len(us[t.Side]) {
					s = a.spotOf(fi, us[t.Side][t.Line-1], t.Side)
				}
			}
			all = append(all, both{s, t})
		}
	}
	slices.SortStableFunc(all, func(x, y both) int { return x.at.compare(y.at) })
	for i, x := range all {
		if i == 0 || x.at != all[i-1].at {
			at, ts = append(at, x.at), append(ts, x.t)
		}
	}
	return at, ts
}

// noTalk says why there are no comments to show. It is "" if there are some,
// or drafts.
func (a *App) noTalk() string {
	if k := a.doc.talk; k != nil && len(k.drafts) > 0 {
		return ""
	}
	return a.unread()
}

// unread says why there are no comments from GitHub.
func (a *App) unread() string {
	k := a.doc.talk
	switch {
	case k == nil && a.hub != nil && a.cmpDoc != nil:
		return notHere
	case k == nil:
		return notPull
	case k.read && k.total == 0 && k.more:
		return "There are no unresolved comments in the first " + strconv.Itoa(github.MostThreads)
	case k.read && k.total == 0:
		return "There are no unresolved comments"
	case k.read:
		return ""
	case k.newer && k.closed != "":
		return "The comments are for a newer version, which inloop cannot show. The pull request has been " + k.closed
	case k.newer:
		return "The comments are for a newer version. Press r to see it"
	case k.err != "":
		return "The comments could not be read: " + k.err
	}
	return "The comments are still being read"
}

// nextTalk goes to the next or previous place with comments. With open, it
// shows them there.
func (a *App) nextTalk(dir int, open bool) {
	if a.msg = a.noTalk(); a.msg != "" {
		return
	}
	a.talkFrom(a.here(), dir, open)
}

// talkFrom goes to the place with comments that is next to h.
func (a *App) talkFrom(h spot, dir int, open bool) {
	at, ts := a.spots()
	i := 0
	if dir > 0 {
		for i < len(at) && at[i].compare(h) <= 0 {
			i++
		}
	} else {
		for i = len(at) - 1; i >= 0 && at[i].compare(h) >= 0; i-- {
		}
	}
	if i < 0 || i == len(at) {
		a.msg = map[int]string{1: "This is the last comment", -1: "This is the first comment"}[dir]
		if !a.doc.talk.read { // there are only drafts
			a.msg = a.unread()
		}
		if open {
			a.showTalk()
		}
		return
	}
	a.leaveSide()
	s, t := at[i], ts[i]
	if f := a.doc.files[s.file]; s.block >= 0 && !f.loaded && !f.hasText() { // the order in it is not known yet
		g := &goal{file: s.file, load: true}
		g.then = func() { // the comments and the document can be others by now
			if a.msg = a.noTalk(); a.msg != "" {
				return
			}
			edge := spot{g.file, -1, 0, 0}
			if dir < 0 {
				edge.block = math.MaxInt32
			}
			a.talkFrom(edge, dir, open)
		}
		a.goal = g
		a.reach()
		return
	}
	a.msg = "Comment " + strconv.Itoa(i+1) + " of " + strconv.Itoa(len(at))
	then := func() {
		if open {
			a.showTalk()
		}
	}
	if s.block < 0 {
		if s.file == 0 {
			a.leap(0)
		} else {
			a.rowTo(s.file)
		}
		then()
		return
	}
	a.goal = &goal{file: s.file, line: t.Line, side: t.Side, row: a.body() / 3, about: t, then: then}
	a.reach()
}
