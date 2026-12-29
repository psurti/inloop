package view

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/psurti/inloop/internal/draft"
	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/github"
)

// outbox is the list of all drafts of the open pull request. Only y sends
// them, and only from here.
type outbox struct {
	doc   *document
	items []outgoing
	at    github.Standing
	ready bool   // GitHub has said who sends, and what stands in the way
	why   string // why they cannot be sent, or ""

	rows []talkRow
	w    int
	top  int
}

// outgoing is a draft with the place that it has now.
type outgoing struct {
	d           draft.Draft
	path        string
	first, line int
	lost        string // why it is not sent, or ""
	load        int    // the file to load before its lines are known, or -1
}

// GitHub takes comments on an earlier version, but shows them beside the wrong
// lines until the next push.
const hasNewer = "This pull request has newer commits"

// stale says why the lines on the screen are not those that GitHub has now, or
// gives "".
func stale(p *github.Pull, at github.Standing) string {
	switch {
	case at.HeadID != p.HeadID:
		return hasNewer
	case at.Base != p.Base:
		return "This pull request goes into " + at.Base + " now, and not into " + p.Base
	case at.BaseID != p.BaseID:
		return "GitHub compares this pull request with a newer version of " + p.Base
	}
	return ""
}

const wasSent = "GitHub has the comments that were sent before, so they are not in the list any more"

const isSending = "inloop is sending your comments. Wait until that is done"

// openList gives the open list. A list for another document closes: its lines
// are not those on the screen.
func (a *App) openList() *outbox {
	if a.out != nil && a.out.doc != a.doc {
		a.out = nil
	}
	return a.out
}

// listDrafts is what S does. It sends nothing.
func (a *App) listDrafts() {
	k := a.doc.talk
	switch {
	case k == nil && a.hub != nil && a.cmpDoc != nil:
		a.msg = notHere
		return
	case k == nil:
		a.msg = notPull
		return
	case a.sending:
		a.msg = isSending
		return
	}
	a.closePanel()
	a.readDrafts(a.doc)
	if a.msg != "" { // some cannot be read
		return
	}
	if len(k.drafts) == 0 {
		a.msg = "You have no comments to send. a writes one"
		return
	}
	l := &outbox{doc: a.doc, items: a.outgoing()}
	a.out = l
	a.ready(l)
}

// outgoing lists the drafts in the order of the screen.
func (a *App) outgoing() (out []outgoing) {
	k := a.doc.talk
	for fi, f := range a.doc.files {
		ts := slices.Clone(k.of[f])
		slices.SortStableFunc(ts, func(x, y *github.Thread) int { return f.lineOf(x) - f.lineOf(y) })
		for _, t := range ts {
			for _, d := range k.drafts {
				own := k.mine[t] == d
				if !own && (k.mine[t] != nil || d.Thread == "" || d.Thread != t.ID) {
					continue
				}
				o := outgoing{d: *d, path: f.Path, first: t.First, line: t.Line, load: -1}
				if f.message {
					o.path = d.Path
				}
				if own && k.lost[t] {
					o.lost = strings.Join(k.state(t, d), ", ")
				} else if own && len(d.Blocks) > 0 && !a.doc.wrote(d) && !f.loaded {
					o.load = fi
				}
				out = append(out, o)
			}
		}
	}
	return out
}

// place gives a row that says where a comment goes.
func (o *outgoing) place() string {
	d := &o.d
	switch {
	case d.Thread != "":
		s := o.path + ", reply to " + d.To
		if o.line > 0 {
			s += " on line " + strconv.Itoa(o.line)
		}
		return s
	case d.OnFile:
		return o.path + ", whole file"
	}
	line, side := d.Last()
	first, from := d.First()
	if o.line > 0 {
		first, line = o.first, o.line
	}
	old := [2]string{" of the old text", ""}
	switch {
	case from != side:
		return o.path + ", line " + strconv.Itoa(first) + old[from] + " to line " + strconv.Itoa(line) + " of the new text"
	case first == line:
		return o.path + ", line " + strconv.Itoa(line) + old[side]
	}
	return o.path + ", lines " + strconv.Itoa(first) + " to " + strconv.Itoa(line) + old[side]
}

// going is how many will be sent.
func (l *outbox) going() (n int) {
	for i := range l.items {
		if l.items[i].lost == "" {
			n++
		}
	}
	return n
}

// ready finds out what must be known before sending. First comes a review
// that an earlier inloop has started and not finished.
func (a *App) ready(l *outbox) {
	p, support := *l.doc.pull, a.hooks.Support
	var ids []int
	for i := range l.items {
		if n := l.items[i].load; n >= 0 && !slices.Contains(ids, n) {
			ids = append(ids, n)
		}
	}
	slices.Sort(ids)
	load := func() []git.Loaded { return nil }
	if len(ids) > 0 {
		load = a.loader(l.doc, ids)
	}
	a.overNet(func() {
		earlier := outcome{}
		at, err := a.hub.Standing(a.net, p)
		if err == nil {
			earlier, err = a.endEarlier(p, support, at.Account)
		}
		if err == nil && earlier.known { // what was pending may have been this one
			at, err = a.hub.Standing(a.net, p)
		}
		got := load()
		a.post(func() {
			if earlier.known && a.cmpDoc != nil && a.cmpDoc.pull.URL == p.URL {
				a.readDrafts(a.cmpDoc)
				if earlier.sent {
					a.readTalk(a.cmpDoc)
				}
			}
			if a.openList() != l {
				return
			}
			if earlier.sent {
				a.out, a.msg = nil, ""
				if len(a.doc.talk.drafts) > 0 {
					a.listDrafts()
				}
				a.warn(wasSent)
				return
			}
			for i := range l.items {
				if o := &l.items[i]; o.load >= 0 {
					g := got[slices.Index(ids, o.load)]
					o.load, o.first, o.line = -1, 0, 0
					if g.Err != nil {
						o.lost = "its file cannot be read, so its lines are not known: " + g.Err.Error()
					} else if o.first, o.line = find(g.Text, &o.d); o.line == 0 {
						o.lost = lostPlace
					}
				}
			}
			l.ready, l.rows, l.at = true, nil, at
			switch {
			case err != nil:
				l.why = "They cannot be sent now: " + err.Error()
			case at.Pending:
				l.why = "You have an unfinished review of this pull request on GitHub. Finish or discard it there first. inloop leaves it alone"
			case stale(&p, at) != "" && l.doc.talk.closed != "": // r does not load it
				l.why = stale(&p, at) + ", and it has been " + l.doc.talk.closed + ", so inloop cannot send them. C shows each at its place, and Y copies it"
			case stale(&p, at) != "":
				l.why = stale(&p, at) + ". Go back and press r. Your comments move with their lines, and then you can send them"
			case l.going() == 0:
				l.why = "None of them can be sent. C shows each at its place, and a changes or drops it"
			}
		})
	})
}

// listKey handles all keys while the list is open.
func (a *App) listKey(k string) {
	l := a.out
	switch k {
	case "esc", "ctrl+g", "q", "S":
		a.out = nil
	case "y":
		if a.tooSmall() { // the list is not visible
			return
		}
		if l.ready && l.why == "" {
			a.confirm(l)
		} else if !l.ready {
			a.msg = "GitHub has not answered yet, so nothing is sent"
		}
	case "ctrl+n", "down":
		l.top++
	case "ctrl+p", "up":
		l.top--
	case "ctrl+v", "pgdown":
		l.top += max(1, a.body()/2)
	case "esc v", "pgup":
		l.top -= max(1, a.body()/2)
	}
}

// confirm sends exactly what the list shows.
func (a *App) confirm(l *outbox) {
	s, err := draft.New(a.hooks.Support, l.doc.pull.URL)
	var now []*draft.Draft
	if err == nil {
		now, err = s.List()
	}
	if err != nil {
		a.msg = "Nothing is sent: " + err.Error()
		return
	}
	same := len(now) == len(l.items)
	for _, d := range now {
		same = same && slices.ContainsFunc(l.items, func(o outgoing) bool { return d.Same(&o.d) })
	}
	if !same {
		a.out = nil
		if a.listDrafts(); a.msg == "" {
			a.msg = "Your comments have changed, so nothing is sent. This is the new list"
		}
		return
	}
	p, at, support := *l.doc.pull, l.at, a.hooks.Support
	var out []outgoing
	for _, o := range l.items {
		if o.lost == "" {
			out = append(out, o)
		}
	}
	a.out, a.sending = nil, true
	what := plural(len(out), "comment", "comments")
	a.msg = "Sending " + what
	a.overNet(func() {
		sent, err := a.send(p, s, support, at, out)
		a.post(func() {
			a.sending = false
			switch {
			case sent && err != nil:
				a.warn("Sent, but the drafts could not be removed: " + err.Error())
			case sent:
				a.warn("Sent " + what + " on #" + strconv.Itoa(p.Number) + " as " + at.Account)
			default:
				a.warn(err.Error())
			}
			if a.cmpDoc == nil || a.cmpDoc.pull.URL != p.URL {
				return
			}
			if sent {
				a.readTalk(a.cmpDoc)
			} else {
				a.readDrafts(a.cmpDoc)
			}
		})
	})
}

// send builds the review on GitHub, where only the user can see it, and then
// publishes it. If anything fails before that, it removes the review.
func (a *App) send(p github.Pull, s *draft.Store, support string, at github.Standing, out []outgoing) (sent bool, err error) {
	unlock, err := draft.Lock(support)
	if err != nil {
		return false, errors.New("Nothing is sent: " + err.Error())
	}
	defer unlock()
	if r, err := s.Begun(); r != nil || err != nil {
		return false, errors.New("Nothing is sent, because an earlier attempt has not ended. Press S again")
	}
	for i := range out { // another inloop can have sent or changed them since the user confirmed
		if same, err := s.Unchanged(&out[i].d); err != nil || !same {
			return false, errors.New("Nothing is sent, because your comments have changed meanwhile. Press S for the new list")
		}
	}
	ctx := a.net
	r := &draft.Sending{Account: at.Account, Texts: map[string]string{}}
	var lines []github.Remark
	for _, o := range out {
		r.Texts[o.d.ID] = o.d.Text
		if len(o.d.Blocks) == 0 {
			continue
		}
		_, from := o.d.First()
		_, side := o.d.Last()
		m := github.Remark{Path: o.path, Line: o.line, Side: side, Body: o.d.Text}
		if o.first != o.line || from != side {
			m.First, m.FirstSide = o.first, from
		}
		lines = append(lines, m)
	}
	switch now, err := a.hub.Standing(ctx, p); { // the list can have been open for long
	case err != nil:
		return false, errors.New("Nothing is sent, and your comments are kept: " + err.Error())
	case stale(&p, now) != "":
		return false, errors.New("Nothing is sent. " + stale(&p, now) + ". Press r, and then S again")
	}
	id, who, err := a.hub.Start(ctx, p, at.ID, p.HeadID, lines)
	if err != nil {
		return false, errors.New("Nothing is sent, and your comments are kept: " + err.Error())
	}
	r.Review = id
	undo := func(why string) (bool, error) {
		switch o, err := settleReview(ctx, a.hub, p, r); {
		case err != nil:
			return false, errors.New("They may have been sent: " + why + ". Press S to find out")
		case o.sent:
			return true, s.End(r, true)
		}
		s.End(r, false)
		return false, errors.New("Nothing is sent, and your comments are kept: " + why)
	}
	if err := s.Begin(r); err != nil {
		return undo(err.Error())
	}
	if who != at.Account { // gh was switched to another login since the list
		r.Account = who
		s.Begin(r)
		return undo("gh uses the account " + who + " now, and not " + at.Account)
	}
	for _, o := range out {
		switch {
		case o.d.Thread != "":
			err = a.hub.AddReply(ctx, p, id, o.d.Thread, o.d.Text)
		case o.d.OnFile:
			err = a.hub.AddFile(ctx, p, id, o.path, o.d.Text)
		}
		if err != nil {
			return undo(o.place() + ": " + err.Error())
		}
	}
	if err := a.hub.Publish(ctx, p, id); err != nil {
		return undo(err.Error())
	}
	return true, s.End(r, true)
}

// outcome is what became of a review. It is not known if there was none.
type outcome struct{ known, sent bool }

// endEarlier ends a review that was started earlier, if there is one.
func (a *App) endEarlier(p github.Pull, support, account string) (o outcome, err error) {
	s, err := draft.New(support, p.URL)
	if err != nil {
		return o, err
	}
	if r, err := s.Begun(); r == nil && err == nil {
		return o, nil
	}
	unlock, err := draft.Lock(support)
	if err != nil {
		return o, err
	}
	defer unlock()
	r, err := s.Begun() // it can have ended meanwhile
	if r == nil {
		return o, err
	}
	if r.Account != account {
		return o, errors.New("they may have been sent as " + r.Account + ", but gh uses the account " + account + " now")
	}
	if o, err = settleReview(a.net, a.hub, p, r); err != nil {
		return o, errors.New("they may have been sent already. " + err.Error())
	}
	return o, s.End(r, o.sent)
}

// settleReview removes a review, unless it is published. Removing comes first,
// because that also settles a request to publish it that is still on its way:
// GitHub carries out only one of the two. An error means that nobody knows.
func settleReview(ctx context.Context, hub *github.Client, p github.Pull, r *draft.Sending) (outcome, error) {
	gone := hub.Discard(ctx, p, r.Review)
	if gone == nil {
		return outcome{known: true}, nil
	}
	sent, err := hub.Published(ctx, p, r.Review)
	switch {
	case err == nil && sent:
		return outcome{true, true}, nil
	case github.Missing(gone) && github.Missing(err): // removed before
		return outcome{known: true}, nil
	}
	return outcome{}, gone
}

// lay makes the rows of the list for some columns.
func (l *outbox) lay(w int) {
	l.rows, l.w = nil, w
	st := Style{FG: fgText, BG: bgSel}
	head, muted := Style{FG: fgAccent, BG: bgSel, Bold: true}, Style{FG: fgMuted, BG: bgSel}
	for i := range l.items {
		o := &l.items[i]
		if i > 0 {
			l.rows = append(l.rows, talkRow{})
		}
		for _, s := range wrapText(o.place(), w) {
			l.rows = append(l.rows, talkRow{s: s, st: head})
		}
		if o.lost != "" {
			for _, s := range wrapText("This one is not sent: "+o.lost, w) {
				l.rows = append(l.rows, talkRow{s: s, st: muted})
			}
		}
		for t := range strings.SplitSeq(o.d.Text, "\n") {
			for _, s := range wrapText(t, w-2) {
				l.rows = append(l.rows, talkRow{s: "  " + s, st: st})
			}
		}
	}
}

func (a *App) drawList(f *Frame) {
	l := a.openList()
	if l == nil {
		return
	}
	w := min(100, a.W-2)
	if l.rows == nil || l.w != w-4 {
		l.lay(w - 4)
	}
	p := l.doc.pull
	project := strings.TrimPrefix(p.Project(), "github.com/")
	title := "Not sent: " + plural(len(l.items), "comment", "comments") + " on " + project + " #" + strconv.Itoa(p.Number)
	ask := "Asking GitHub"
	switch n := l.going(); {
	case l.ready && l.why != "":
		ask = l.why
	case l.ready:
		ask = "Send " + plural(n, "comment", "comments") + " as " + l.at.Account + "? y sends"
	}
	ask += ". Esc goes back"
	foot := wrapText(ask, w-4)
	n := max(1, min(len(l.rows), a.H-5-len(foot)))
	l.top = max(0, min(l.top, len(l.rows)-n))
	if n < len(l.rows) {
		title += ". Rows " + strconv.Itoa(l.top+1) + " to " + strconv.Itoa(l.top+n) + " of " + strconv.Itoa(len(l.rows))
	}
	h := n + len(foot) + 4
	x, y := (a.W-w)/2, max(0, (a.H-1-h)/2)
	st := Style{FG: fgText, BG: bgSel}
	strong := st
	strong.Bold = true
	for i := range h {
		f.fill(x, y+i, w, st)
	}
	f.text(x+2, y, x+w-1, title, strong)
	for i, r := range l.rows[l.top : l.top+n] {
		f.text(x+2, y+2+i, x+w-1, r.s, r.st)
	}
	for i, s := range foot {
		f.text(x+2, y+3+n+i, x+w-1, s, strong)
	}
}
