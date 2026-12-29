package view

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/draft"
	"github.com/psurti/inloop/internal/github"
)

// drafting is what the user has written on a pull request and not sent. A
// draft is shown as a thread of its own, or as the last comment of the thread
// that it answers.
type drafting struct {
	drafts  []*draft.Draft
	mine    map[*github.Thread]*draft.Draft // threads that are only a draft
	replies map[*github.Thread]*draft.Draft
	lost    map[*github.Thread]bool // those whose lines are not there any more
}

const lostPlace = "its lines have changed or are far from a change now, so it has lost its place"

const farOff = "GitHub takes comments only up to 3 lines from a change. Press a on the file's header to comment on the whole file"

// readDrafts reads the drafts of a pull request from the disk.
func (a *App) readDrafts(d *document) {
	k := d.talk
	s, err := draft.New(a.hooks.Support, d.pull.URL)
	if err == nil {
		k.drafts, err = s.List()
	}
	if err != nil && a.hooks.Support != "" {
		a.warn("Some comments that are not sent cannot be read: " + err.Error())
	}
	k.place(d)
	if a.panel != nil && a.panel.talk != nil && a.panel.talk.doc == d { // it shows the earlier ones
		a.closePanel()
	}
	a.sayTotal(d)
}

// answered gives the threads that drafts reply to.
func (k *talk) answered() (ids []string) {
	for _, d := range k.drafts {
		if d.Thread != "" {
			ids = append(ids, d.Thread)
		}
	}
	return ids
}

func asComment(d *draft.Draft) github.Comment {
	return github.Comment{Author: "You", Time: d.Time, Body: d.Text, Unsent: true}
}

// withReplies gives the threads from GitHub, with the drafts that answer them.
func (k *talk) withReplies() (ts []*github.Thread) {
	k.replies = map[*github.Thread]*draft.Draft{}
	for i := range k.threads {
		t := &k.threads[i]
		for _, d := range k.drafts {
			if d.Thread == "" || d.Thread != t.ID {
				continue
			}
			if k.replies[t] == nil {
				c := *t
				c.Comments = slices.Clone(t.Comments)
				t = &c
				k.replies[t] = d
			}
			t.Comments = append(t.Comments, asComment(d))
			t.Total++
		}
		if t.Resolved && k.replies[t] == nil { // the draft that kept it is gone
			continue
		}
		ts = append(ts, t)
	}
	return ts
}

// ownThreads makes a thread of each draft that is not in one from GitHub.
func (k *talk) ownThreads() (ts []*github.Thread) {
	k.mine, k.lost = map[*github.Thread]*draft.Draft{}, map[*github.Thread]bool{}
	for _, d := range k.drafts {
		if d.Thread != "" && slices.ContainsFunc(k.threads, func(t github.Thread) bool { return t.ID == d.Thread }) {
			continue
		}
		t := &github.Thread{Path: d.Path, OnFile: d.OnFile, Comments: []github.Comment{asComment(d)}, Total: 1}
		t.WasFirst, t.FirstSide = d.First()
		t.WasLine, t.Side = d.Last()
		k.mine[t] = d
		ts = append(ts, t)
	}
	return ts
}

// settle finds the lines of the drafts, and of comments on an earlier version,
// in the files whose text is known.
func (k *talk) settle(d *document) {
	for f, ts := range k.of {
		for _, t := range ts {
			o := k.mine[t]
			switch {
			case o == nil && t.Earlier:
				t.First, t.Line = t.WasFirst, t.WasLine
				if f.loaded || f.message {
					t.First, t.Line = 0, 0
					if f.hasText() && !f.message {
						t.First, t.Line = findEarlier(f.text.SideLines(t.Side), t)
					}
				}
				k.lost[t] = t.Line == 0
			case o == nil:
			case o.Thread != "": // the comment was deleted, unless it is not read yet
				k.lost[t] = k.read && !k.more
			case f.message: // the pull request does not change the file any more
				k.lost[t] = true
			case o.OnFile:
			default:
				t.First, t.Line = t.WasFirst, t.WasLine
				if !d.wrote(o) && f.loaded {
					t.First, t.Line = 0, 0
					if f.hasText() {
						t.First, t.Line = find(f.text, o)
					}
				}
				if k.lost[t] = t.Line == 0; k.lost[t] {
					b := o.Blocks[len(o.Blocks)-1]
					t.Code = b.Lines[len(b.Lines)-1]
				}
			}
		}
	}
}

// find gives the first and last line of a text that a draft from another
// version is about, or 0 if they are not certain or too far from a change now.
func find(t *doc.Text, d *draft.Draft) (first, last int) {
	if t == nil || len(d.Blocks) == 0 {
		return 0, 0
	}
	for i := range d.Blocks {
		b := &d.Blocks[i]
		n := b.Find(t.SideLines(b.Side))
		if n == 0 {
			return 0, 0
		}
		if i == 0 {
			first = n
		}
		last = n + len(b.Lines) - 1
		us := t.Side(b.Side)
		if i == 0 && !near(t, us[first-1]) || i == len(d.Blocks)-1 && !near(t, us[last-1]) {
			return 0, 0
		}
	}
	return first, last
}

// findEarlier gives the first and last line of a text that a comment on an
// earlier version is about, or 0 if they are not certain. GitHub gives only the
// lines before them, so these must be the same too, and in one place.
func findEarlier(text []string, t *github.Thread) (first, last int) {
	more := t.WasLine - t.WasFirst // lines before the last one
	h := t.Hunk
	if t.FirstSide != t.Side || more < 0 || more >= len(h) {
		return 0, 0
	}
	best := min(more+1+draft.Around, len(h)) - 1
	for i := range text {
		n := 0
		for n < len(h) && n <= i && strings.TrimSuffix(text[i-n], "\r") == h[len(h)-1-n] {
			n++
		}
		switch {
		case n > best:
			best, last = n, i+1
		case n == best:
			last = 0
		}
	}
	if last == 0 {
		return 0, 0
	}
	return last - more, last
}

// wrote is true if a draft was written on the version that a document shows.
func (d *document) wrote(o *draft.Draft) bool {
	return o.Commit == d.pull.HeadID && o.Base == d.compare.Base
}

// near is true if GitHub's diff shows a line, and so takes comments on it.
func near(t *doc.Text, unit int32) bool {
	from, to := max(0, unit-around), min(int32(len(t.Units)), unit+around+1)
	return slices.ContainsFunc(t.Units[from:to], func(u doc.Unit) bool { return u.Change })
}

// state says what is special about a draft.
func (k *talk) state(t *github.Thread, d *draft.Draft) (s []string) {
	if d.Thread != "" {
		s = append(s, "reply to "+d.To)
	}
	switch {
	case !k.lost[t]:
	case d.Thread != "":
		s = append(s, "the comment is not on GitHub any more")
	case d.OnFile || t.Line == 0 && t.Code == "":
		s = append(s, "the file is not changed any more")
	default:
		s = append(s, lostPlace)
	}
	return s
}

// counts gives how many unresolved threads and how many drafts a file has.
func (k *talk) counts(f *file) (threads, drafts int) {
	for _, t := range k.of[f] {
		if k.mine[t] == nil && !t.Resolved {
			threads++
		}
		for i := range t.Comments {
			if c := &t.Comments[i]; c.Unsent && c.URL == "" {
				drafts++
			}
		}
	}
	return
}

// countsIn says how many comments a file has. It is "" if there are none.
func (a *App) countsIn(f *file) string {
	if a.notedIn(f) == 0 {
		return ""
	}
	var s []string
	n, own := a.doc.talk.counts(f)
	if n > 0 {
		s = append(s, plural(n, "comment", "comments"))
	}
	if own > 0 {
		s = append(s, strconv.Itoa(own)+" not sent")
	}
	return strings.Join(s, ", ")
}

// strayDrafts names pull requests that have drafts and are not in the list,
// for example because they were merged. It names each once.
func (a *App) strayDrafts() {
	if !draft.Any(a.hooks.Support) {
		return
	}
	project := ""
	if len(a.pulls) > 0 {
		project = a.pulls[0].Project()
	}
	listed := map[int]bool{}
	if a.cmpDoc != nil { // its text at the top counts them
		listed[a.cmpDoc.pull.Number] = true
	}
	for _, p := range a.pulls {
		listed[p.Number] = true
	}
	a.overNet(func() {
		if project == "" {
			if project = a.hub.Name(a.net, ""); project == "" {
				return
			}
		}
		ns := draft.Numbers(a.hooks.Support, project)
		st, err := draft.New(a.hooks.Support, "https://"+project+"/pull")
		if err != nil {
			return
		}
		a.post(func() {
			var s []string
			for _, n := range ns {
				if !listed[n] && !a.strays[n] {
					s = append(s, "#"+strconv.Itoa(n))
					if a.strays == nil {
						a.strays = map[int]bool{}
					}
					a.strays[n] = true
				}
			}
			if len(s) == 0 {
				return
			}
			a.warn("You have comments that are not sent on " + strings.Join(s, ", ") + ", not in this list. They are in " + st.Dir)
		})
	})
}

// write is what a does: it writes a comment on the current place.
func (a *App) write() {
	switch {
	case a.doc.talk == nil && a.hub != nil && a.cmpDoc != nil:
		a.msg = notHere
		return
	case a.doc.talk == nil:
		a.msg = notPull
		return
	case a.sideFocus:
		a.msg = "Press Tab for the code first"
		return
	case a.none():
		return
	case a.sending:
		a.msg = isSending
		return
	}
	a.uncover()
	f, _, _ := a.row(a.cur)
	d := draft.Draft{Path: f.Path}
	if a.msg = a.aim(&d); a.msg != "" {
		return
	}
	selected := a.pick != nil
	a.pick = nil
	// A place has one draft, and this changes it. A selection also moves it.
	line, side := d.Last()
	moved := selected && !d.OnFile
	for _, t := range a.doc.talk.of[f] {
		o := a.doc.talk.mine[t]
		if o == nil || o.Thread != "" || o.OnFile != d.OnFile {
			continue
		}
		if o.OnFile || t.Line == line && t.Side == side {
			first, from := d.First()
			if moved = selected && !o.OnFile && (t.First != first || t.FirstSide != from); moved {
				d.ID, d.Text, d.Time, d.Pull = o.ID, o.Text, o.Time, o.Pull
				d.Commit, d.Base = a.doc.pull.HeadID, a.doc.compare.Base
			} else {
				d = *o
			}
			break
		}
	}
	doc, id := a.doc, d.ID
	renamed := !slices.ContainsFunc(doc.files, func(o *file) bool { return o.Path == f.OldPath }) // and not copied
	a.writeIn(d, func(o *draft.Draft) bool {
		switch {
		case o.ID != "" && o.ID == id:
			return true
		case o.Thread != "" || o.Path != f.Path && !(renamed && o.Path == f.OldPath) || o.OnFile != d.OnFile:
			return false
		case o.OnFile:
			return true
		}
		at, on := o.Last()
		if !doc.wrote(o) {
			_, at = find(f.text, o)
		}
		return at == line && on == side
	}, moved, false)
}

// aim notes in a draft what the current line or the selection is. If GitHub
// takes no comment there, it says what works instead.
func (a *App) aim(d *draft.Draft) string {
	from, to := a.picked()
	fi, i, _ := a.locate(from)
	fe, e, _ := a.locate(to)
	f, L := a.doc.files[fi], a.lay[fi]
	switch {
	case f.message && fe == fi, a.doc.files[fe].message:
		return "Comments belong to a line or a file. ] goes to the next file"
	case fi != fe:
		return "A comment can be on lines of one file only"
	case L.page != nil && L.rows[e].kind == kPage:
		return "Press v for the diff, and then a on a line"
	}
	r := &L.rows[e]
	if from == to || i == e {
		switch r.kind {
		case kHead, kInfo:
			d.OnFile = true
			return ""
		case kGap:
			return farOff
		}
	}
	// The ends of a selection can be on a header or on hidden lines.
	type end struct {
		unit int32
		side int
	}
	var ends []end
	for ; i <= e; i++ {
		r := &L.rows[i]
		side := a.sideOf(fi, r)
		if r.kind == kCode && r.line(side) >= 0 {
			ends = append(ends, end{r.unit, side})
		}
	}
	if len(ends) == 0 {
		if a.cfg.split && r.kind == kCode {
			return "There is no " + sideName[a.side] + " text here. Press x for the other side"
		}
		return "There are no lines to comment on"
	}
	x, y := ends[0], ends[len(ends)-1]
	if x.side == 1 && y.side == 0 { // GitHub counts from the old text to the new
		if f.text.Units[x.unit].O < 0 {
			return "A comment cannot go from a new line to an old one. Select one of the two changes"
		}
		x.side = 0
	}
	if !near(f.text, x.unit) || !near(f.text, y.unit) {
		return farOff
	}
	first, last := f.text.Number(x.unit, x.side), f.text.Number(y.unit, y.side)
	if x.side == y.side {
		d.Blocks = []draft.Block{draft.Cut(x.side, f.text.SideLines(x.side), first, last)}
		return ""
	}
	d.Blocks = []draft.Block{draft.Cut(x.side, f.text.SideLines(x.side), first, first), draft.Cut(y.side, f.text.SideLines(y.side), last, last)}
	return ""
}

// answer is what a does in the panel: it writes a reply, or changes a draft.
func (a *App) answer() {
	p := a.panel.talk
	if a.sending {
		a.msg = isSending
		return
	}
	if len(p.ts) == 1 {
		a.answerTo(p.ts[0])
		return
	}
	n := min(len(p.ts), 9)
	keys := map[string]func(){}
	for i := range n {
		keys[strconv.Itoa(i+1)] = func() {
			if a.panel != nil && a.panel.talk == p {
				a.answerTo(p.ts[i])
			}
		}
	}
	text := "Which one do you answer? Press 1 to " + strconv.Itoa(n) + ", or Esc"
	if len(p.ts) > n {
		text += ". The others can only be answered on GitHub"
	}
	a.ask = &prompt{text: text, keys: keys}
}

func (a *App) answerTo(t *github.Thread) {
	d := a.doc.talk.mine[t]
	if d == nil {
		d = a.doc.talk.replies[t]
	}
	if d == nil {
		if t.ID == "" || len(t.Comments) == 0 {
			a.msg = "GitHub does not say how to answer this comment"
			return
		}
		d = &draft.Draft{Path: t.Path, Thread: t.ID, To: t.Comments[0].Author}
	}
	a.writeIn(*d, func(o *draft.Draft) bool {
		return o.ID != "" && o.ID == d.ID || o.Thread != "" && o.Thread == d.Thread
	}, false, true)
}

// writeIn opens the text of a draft in the user's editor, and keeps what comes
// back. same finds text for the same place that inloop did not take in. With moved,
// the draft is on other lines than before. With show, the comments on the line
// are shown again afterwards.
func (a *App) writeIn(d draft.Draft, same func(*draft.Draft) bool, moved, show bool) {
	if a.writing { // the key was pressed twice
		return
	}
	a.writing = true
	of := a.doc
	if d.ID == "" {
		d.Pull, d.Commit, d.Base = of.pull.URL, of.pull.HeadID, of.compare.Base
	}
	a.background(func() {
		editor := a.editor()
		a.arrive(func() {
			s, err := draft.New(a.hooks.Support, of.pull.URL)
			var w *draft.Writing
			if err == nil {
				w, err = s.Open(d, same)
			}
			if err != nil {
				a.writing = false
				a.msg = "inloop cannot keep comments here: " + err.Error()
				return
			}
			if moved {
				w.Draft.Blocks, w.Draft.Commit, w.Draft.Base = d.Blocks, d.Commit, d.Base
			}
			began := time.Now()
			a.Edit = &Edit{Command: editor, Path: w.Path, Wait: true}
			a.after = func(_ string, err error) {
				a.writing = false
				say := a.written(s, w, err, moved, time.Since(began) < quick)
				w.Close()
				show := show && a.panel != nil && a.panel.talk != nil
				if a.cmpDoc != nil && a.cmpDoc.pull.URL == of.pull.URL {
					a.readDrafts(a.cmpDoc)
				}
				if show && a.doc == a.cmpDoc {
					a.closePanel()
					if a.msg = ""; a.noTalk() == "" {
						a.showTalk()
					}
				}
				a.msg = say
			}
		})
	})
}

// written takes in what the user wrote, and says what became of it. If the
// editor returned at once, or nothing was written, its window can still be
// open. So the file stays, and Open removes it after a day.
func (a *App) written(s *draft.Store, w *draft.Writing, failed error, moved, fast bool) string {
	d := w.Draft
	text, err := draft.Written(w.Path)
	same := text == d.Text
	switch {
	case err != nil:
		return "The text cannot be read: " + err.Error()
	case failed != nil && same:
		s.Forget(w)
		return "The editor failed, so nothing has changed: " + failed.Error()
	case failed != nil:
		return "The editor failed, so nothing was kept: " + failed.Error() + ". Press a here again for the text"
	case same && !(moved && d.ID != "") && fast:
		return "The editor returned at once. If it is still open, save there, and then press a here again"
	case text == "" && d.ID == "":
		return "Nothing was written, so there is no comment"
	case same && !(moved && d.ID != ""):
		return "Nothing has changed"
	}
	say := "Kept on this computer. It is not sent"
	if d.ID != "" { // another inloop can have changed, dropped or sent it meanwhile
		unchanged, err := s.Unchanged(&d)
		if err != nil {
			return "The comment could not be stored: " + err.Error() + ". Its text is in " + w.Path
		}
		if !unchanged {
			if text == "" {
				s.Forget(w)
				return "This comment was changed or sent elsewhere meanwhile, so it is not dropped"
			}
			d.ID = ""
			say = "The comment was changed or sent elsewhere meanwhile, so this is another one. It is not sent"
		}
	}
	if text == "" {
		if err := s.Drop(d.ID); err != nil {
			return "The comment could not be dropped: " + err.Error()
		}
		d.ID, say = "", "Dropped the comment"
	} else {
		d.Text, d.Time = text, time.Now()
		if err := s.Put(&d); err != nil {
			return "The comment could not be stored: " + err.Error() + ". Its text is in " + w.Path
		}
	}
	d.Text = text
	if w.Draft = d; !fast || s.Keep(w) != nil {
		s.Forget(w)
	}
	return say
}

// leftBehind mentions text that inloop did not take in, such as after a crash. a
// at its place opens it, but the place can be gone.
func (a *App) leftBehind(d *document) {
	s, err := draft.New(a.hooks.Support, d.pull.URL)
	if err != nil {
		return
	}
	switch ws := s.Left(); len(ws) {
	case 0:
	case 1:
		o := outgoing{d: ws[0].Draft, path: ws[0].Draft.Path}
		a.warn("What you wrote on " + o.place() + " was not kept as a comment. a there opens it again. It is in " + ws[0].Path)
	default:
		a.warn(strconv.Itoa(len(ws)) + " texts that you wrote were not kept as comments. a at their places opens them again. They are in " + s.Dir)
	}
}
