package view

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/github"
)

// reviewing is the state of inloop review: the list of pull requests, and what is
// on its way. The open one is kept as the comparison, in comparing.
type reviewing struct {
	hub       *github.Client // nil unless inloop was started with review
	pulls     []github.Pull
	waits     map[int]bool  // those that wait for the user's review
	waitN     int           // goes up when they are asked for
	grace     time.Duration // how long the list waits for them
	more      bool          // there are more than the list holds
	answered  bool
	listErr   string
	pulling   bool      // the list, or a new version of the open one, is being read
	getting   int       // the number of the one that is being opened, or 0
	pullAgain bool      // r was pressed while pulling
	behind    bool      // the open one arrived in another version than the list has
	fresh     *document // a newer version of the open one, to show when it is opened again

	welcome *document // what the main area shows before anything is opened

	net     context.Context
	hangUp  func()
	late    func()       // shows what arrived during a search, once that closes
	hush    func()       // ends the reading of comments, or nil
	talkN   int          // goes up when comments are asked for
	uncheck func()       // ends the reading of checks, or nil
	checkN  int          // goes up when checks are asked for
	out     *outbox      // the list of comments to send, or nil
	sending bool         // the user has confirmed it
	writing bool         // the editor for a comment is open, or about to be
	strays  map[int]bool // pull requests outside the list whose drafts inloop has mentioned
	stop    func()       // ends the fetch for the one that is being opened
	online  atomic.Int32 // tasks that use the network
}

// inPulls is true if the sidebar lists pull requests.
func (a *App) inPulls() bool { return a.hub != nil && a.tab == tabCompare }

// overNet is background for tasks that Close must end.
func (a *App) overNet(fn func()) {
	a.online.Add(1)
	a.background(func() {
		defer a.online.Add(-1)
		fn()
	})
}

// Close ends the use of the network. It waits a little, so that git can remove
// what it has only half received, and removes the temporary worktrees. It
// gives notes for the user.
func (a *App) Close() []string {
	a.hangUp()
	for end := time.Now().Add(2 * time.Second); a.online.Load() > 0 && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	notes := a.dropTrees()
	if a.repo.Hidden() {
		notes = append(notes, a.dropCopy()...)
	}
	if a.sending {
		notes = append(notes, "your comments were being sent. S in the pull request finds out what became of them")
	}
	return notes
}

// dropCopy removes the hidden copy of the project.
func (a *App) dropCopy() []string {
	left, err := a.repo.RemoveCopy()
	switch {
	case err != nil:
		return []string{"the temporary copy of the project in " + left + " could not be removed: " + err.Error()}
	case left != "":
		return []string{"your work is in the temporary copy of the project, so it was kept. Delete " + left + " when you no longer need it"}
	}
	return nil
}

// newAsk starts to open something. It replaces whatever was still on its way.
func (a *App) newAsk() int {
	a.asked++
	a.getting = 0
	if a.stop != nil {
		a.stop()
		a.stop = nil
	}
	return a.asked
}

const noClone = "Without a clone of the project, inloop shows only its pull requests"

func (a *App) startReview() {
	a.started = true
	a.welcome = &document{empty: "Choose a pull request, and press Enter"}
	a.open(a.welcome)
	a.setTab(tabCompare)
	a.readPulls()
	if a.hooks.Pull != 0 {
		a.openNumber(a.hooks.Pull)
	}
}

// openNumber opens a pull request that need not be in the list.
func (a *App) openNumber(n int) {
	asked := a.newAsk()
	ctx, stop := context.WithCancel(a.net)
	a.opening, a.getting, a.stop = true, n, stop
	a.leaveSide()
	a.overNet(func() {
		defer stop()
		p, _, err := a.hub.One(ctx, "https://"+a.hub.Project+"/pull/"+strconv.Itoa(n))
		a.arrive(func() {
			if asked != a.asked {
				return
			}
			a.opening, a.getting = false, 0
			if err != nil {
				a.warn(err.Error())
				a.setTab(tabCompare)
				return
			}
			a.openPull(p) // and once the list is there, it says if this one is closed
		})
	})
}

// readPulls reads the list, and then a new version of the open pull request.
func (a *App) readPulls() {
	if a.pulling {
		a.pullAgain = true
		return
	}
	a.pulling = true
	a.waitN++
	n, known := a.waitN, make(chan struct{})
	a.overNet(func() {
		defer close(known)                              // after the answer is posted, so that the list finds it
		if m, err := a.hub.Waiting(a.net); err == nil { // the list is useful without it
			a.post(func() {
				if n == a.waitN { // not asked again
					a.waits = m
				}
			})
		}
	})
	grace := a.grace
	a.overNet(func() {
		ps, more, err := a.hub.List(a.net)
		if err == nil { // its order depends on them, and rows must not move later
			select {
			case <-known:
			case <-time.After(grace):
			}
		}
		a.post(func() {
			first := !a.answered
			a.answered = true
			if err != nil {
				if len(a.pulls) == 0 { // the sidebar can be too narrow for the reason
					a.listErr, a.welcome.empty = err.Error(), err.Error()
					a.notPulled(err.Error())
				} else {
					what := "The pull requests"
					if a.cmpDoc != nil {
						what += ", their comments and their checks"
					}
					a.notPulled(what + " are not refreshed: " + err.Error())
				}
				return
			}
			a.swapPulls(ps, more)
			a.strayDrafts()
			if a.cmpDoc == nil {
				if a.pulled() && !first {
					a.saidFresh()
				}
				return
			}
			a.renewPull()
		})
	})
}

// pulled ends a refresh of the pull requests. It is false if there is more to
// do: r was pressed again, a pull request was opened meanwhile in an older
// version, or a newer version waits although its pull request is on the screen.
func (a *App) pulled() bool {
	a.pulling = false
	switch {
	case a.pullAgain:
		a.pullAgain = false
		a.readPulls()
	case a.behind:
		a.renewPull()
	case a.fresh != nil && a.doc == a.cmpDoc:
		a.swapPull(a.fresh)
	}
	return !a.pulling
}

// notPulled ends a refresh with a message. If r was pressed again, what comes
// of that counts instead.
func (a *App) notPulled(s string) {
	if !a.pullAgain {
		a.warn(s)
	}
	a.pulled()
}

// warn shows a failure that the end of a refresh must not hide.
func (a *App) warn(s string) {
	a.msg, a.noted = s, a.refreshing
}

// saidFresh reports success, unless something else needs to be read.
func (a *App) saidFresh() {
	if a.msg == "" || strings.HasPrefix(a.msg, "Refresh") {
		a.msg = "Refreshed, with the pull requests"
	}
}

// pullGroup is the place of a pull request's group in the list: those that wait
// for the user's review, the others, and drafts.
func (a *App) pullGroup(p github.Pull) int {
	switch {
	case p.Draft:
		return 2
	case a.waits[p.Number]:
		return 0
	}
	return 1
}

// swapPulls puts in a new list and keeps the highlight on its pull request.
// Each group stays in GitHub's order, the newest first.
func (a *App) swapPulls(ps []github.Pull, more bool) {
	slices.SortStableFunc(ps, func(p, q github.Pull) int { return cmp.Compare(a.pullGroup(p), a.pullGroup(q)) })
	t := tabCompare
	n := 0
	if a.sel[t] < len(a.pulls) {
		n = a.pulls[a.sel[t]].Number
	}
	shift := a.sel[t] - a.from[t]
	rows := max(1, (a.body()-1)/2) // another tab may be on the screen
	a.pulls, a.more, a.listErr = ps, more, ""
	a.welcome.empty = "Choose a pull request, and press Enter"
	if len(ps) == 0 {
		a.welcome.empty = "There are no open pull requests"
	}
	if i := slices.IndexFunc(ps, func(p github.Pull) bool { return p.Number == n }); i >= 0 {
		a.sel[t] = i
		if a.from[t] > 0 || i >= rows { // from the top, new ones stay visible
			a.from[t] = max(0, i-shift)
		}
	}
	a.sel[t] = max(0, min(a.sel[t], len(ps)-1))
	n = len(ps)
	if more {
		n++
	}
	a.from[t] = max(0, min(a.from[t], n-rows))
}

// renewPull reads the open pull request again if it has changed.
func (a *App) renewPull() {
	a.pulling, a.behind = true, false
	old := *a.cmpDoc.pull
	i := slices.IndexFunc(a.pulls, func(p github.Pull) bool { return p.Number == old.Number })
	var p github.Pull
	if i >= 0 {
		p = a.pulls[i]
	}
	a.overNet(func() {
		state := "open"
		var err error
		if i < 0 { // closed, or no longer among the newest
			p, state, err = a.hub.One(a.net, old.URL)
		}
		var c *git.Comparison
		if err == nil && state == "open" && p != old {
			c, err = a.readPull(a.net, p)
		}
		a.post(func() {
			switch {
			case a.cmpDoc.pull.Number != old.Number: // another one was opened meanwhile
				if a.pulled() {
					a.saidFresh()
				}
			case err != nil:
				a.noNewTalk(err)
				a.notPulled("The pull request is not refreshed: " + err.Error())
			case state != "open":
				a.cmpDoc.talk.closed = state
				a.notPulled("This pull request has been " + state)
				if !a.cmpDoc.talk.read {
					a.readTalk(a.cmpDoc)
				}
				a.readChecks(a.cmpDoc)
			case c == nil:
				a.cmpDoc.talk.closed = ""
				a.fresh = nil // GitHub may be back at the version that is open
				if a.pulled() {
					a.saidFresh()
				}
				a.readTalk(a.cmpDoc)
				a.readChecks(a.cmpDoc)
			default:
				a.swapPull(pullDoc(p, c))
			}
		})
	})
}

// catchUp shows a version that arrived while something else was on the screen.
func (a *App) catchUp() {
	if a.fresh != nil && !a.pulling && a.doc == a.cmpDoc {
		a.swapPull(a.fresh)
	}
}

// swapPull shows a new version of the open pull request, at the same line. If
// something else is on the screen, it waits until the reader returns.
func (a *App) swapPull(next *document) {
	old := a.cmpDoc
	a.pulling, a.fresh = true, nil
	a.swap(&swap{old: old, next: next,
		install: func() {
			a.cmp, a.cmpDoc = next.compare, next
			a.takeTalk(old, next)
			a.readDrafts(next)
			a.leftBehind(next)
			a.readTalk(next)
			a.takeChecks(old, next)
			a.readChecks(next)
			// The text at the top has other rows now. Stops in files use their line.
			for _, way := range [][]stop{a.back, a.ahead} {
				for i := range way {
					if s := &way[i]; s.doc == old && s.at.file == 0 {
						s.doc, s.at = next, follow(old, next, map[int]int{0: 0}, s.at)
					}
				}
			}
		},
		left: func() {
			if a.cmpDoc == old {
				a.fresh = next
			}
		},
		done: func() {
			if a.pulled() {
				a.saidFresh()
			}
		},
	}, 0)
}

// readPull fetches the commits of a pull request, and lists its files. The
// comparison is with the common ancestor, as on GitHub.
func (a *App) readPull(ctx context.Context, p github.Pull) (*git.Comparison, error) {
	if a.repo.Hidden() {
		return a.readLight(ctx, p)
	}
	if !a.repo.Has(p.BaseID, p.HeadID) {
		remote, err := a.repo.RemoteFor(p.Project(), func(s string) string { return a.hub.Name(ctx, s) })
		if err != nil {
			return nil, err
		}
		if err := a.repo.Fetch(ctx, remote, p.BaseID, p.HeadID); err != nil {
			return nil, err
		}
	}
	c, err := a.repo.Resolve(git.Question{Dir: a.repo.Top, Revisions: []string{p.BaseID + "..." + p.HeadID}})
	if err != nil {
		if strings.Contains(err.Error(), "no common ancestor") {
			err = errors.New("the pull request and its target have no common ancestor")
			if a.repo.Shallow() {
				err = errors.New("this shallow clone lacks the commits before the pull request. git fetch --unshallow gets them")
			}
		}
		return nil, err
	}
	return c, a.repo.Compare(c)
}

// readLight does the same in a hidden copy. It fetches only the two commits
// that are compared, and asks GitHub for the older one.
func (a *App) readLight(ctx context.Context, p github.Pull) (*git.Comparison, error) {
	base, err := a.hub.Common(ctx, p)
	if err != nil {
		return nil, err
	}
	if !a.repo.Has(base, p.HeadID) {
		if err := a.repo.Fetch(ctx, "origin", base, p.HeadID); err != nil {
			return nil, err
		}
	}
	if err := a.repo.Ready(ctx, base, p.HeadID); err != nil {
		return nil, err
	}
	c, err := a.repo.Resolve(git.Question{Dir: a.repo.Top, Revisions: []string{base, p.HeadID}})
	if err != nil {
		return nil, err
	}
	return c, a.repo.Compare(c)
}

// openPull fetches a pull request and shows it.
func (a *App) openPull(p github.Pull) {
	if a.cmpDoc != nil && a.cmpDoc.pull.Number == p.Number {
		a.backToCompare()
		return
	}
	if a.getting == p.Number {
		return
	}
	a.stopHistory()
	if a.repo.Hidden() {
		a.stopBlame() // the fetch would wait for these
		a.stopSeek()
	}
	asked := a.newAsk()
	ctx, stop := context.WithCancel(a.net)
	a.opening, a.getting, a.stop = true, p.Number, stop
	a.overNet(func() {
		defer stop()
		c, err := a.readPull(ctx, p)
		a.arrive(func() {
			if asked != a.asked {
				return
			}
			a.opening = false
			a.getting = 0
			if err != nil {
				a.warn(err.Error())
				return
			}
			d := pullDoc(p, c)
			a.cmp, a.cmpDoc, a.fresh = c, d, nil
			a.readDrafts(d)
			a.open(d)
			a.leftBehind(d)
			a.back, a.ahead = nil, nil // they lead through another pull request
			// The list may have been read again since the fetch began.
			a.behind = !slices.Contains(a.pulls, p)
			a.readChecks(d)
			switch {
			case !a.behind:
				a.readTalk(d)
			case !a.pulling: // the comments come with the newer version
				a.renewPull()
			}
		})
	})
}

// descriptionPath stands for a description among the files. No file can have it.
const descriptionPath = "\x00description"

func pullDoc(p github.Pull, c *git.Comparison) *document {
	d := &document{title: "#" + strconv.Itoa(p.Number), compare: c, pull: &p, talk: &talk{}, checks: &checks{rows: 1}}
	head := "pull request #" + strconv.Itoa(p.Number) + "\nAuthor: " + p.Author +
		"\nDate:   " + p.Created.Local().Format("Mon 2 Jan 2006, 15:04") + " (" + age(p.Created) + ")" +
		"\nInto:   " + p.Base + " from " + p.Head + "\n" + p.URL + "\n" + totalRow + "being read\n" + d.checks.text()
	if p.Draft {
		head += "This is a draft.\n"
	}
	if len(c.Files) == 0 {
		head += "This pull request changes no files.\n"
	}
	body := strings.TrimRightFunc(p.Body, unicode.IsSpace)
	for { // the indentation of the first line has a meaning
		first, rest, more := strings.Cut(body, "\n")
		if !more || strings.TrimSpace(first) != "" {
			break
		}
		body = rest
	}
	about := ""
	if body == "" {
		about = "It has no description.\n\n"
	}
	m := &file{File: &doc.File{}, message: true, loaded: true, meta: strings.Count(head, "\n")}
	m.text = doc.Plain(head + "\n" + p.Title + "\n\n" + about)
	d.files = []*file{m}
	if body != "" {
		t := &file{File: &doc.File{Path: descriptionPath, Status: 'A'}, message: true, described: true, loaded: true, meta: -2}
		t.text = doc.Plain(body + "\n")
		t.md.paged = true // until it is ready, a row says so
		d.files = append(d.files, t)
	}
	for _, f := range c.Files {
		d.files = append(d.files, newFile(f))
	}
	return d
}

// age is a rough span of time in git's words.
func age(t time.Time) string {
	d := time.Since(t)
	day := 24 * time.Hour
	for _, u := range []struct {
		from, unit time.Duration
		name       string
	}{
		{2 * 365 * day, 365 * day, "year"}, {60 * day, 30 * day, "month"}, {14 * day, 7 * day, "week"},
		{2 * day, day, "day"}, {2 * time.Hour, time.Hour, "hour"}, {2 * time.Minute, time.Minute, "minute"},
	} {
		if d >= u.from {
			return plural(int(d/u.unit), u.name, u.name+"s") + " ago"
		}
	}
	return plural(max(0, int(d/time.Second)), "second", "seconds") + " ago"
}

func (a *App) drawPulls(f *Frame, y, w int) {
	if len(a.pulls) == 0 {
		s := "No open pull requests"
		if a.listErr != "" {
			s = a.listErr
		} else if !a.answered {
			s = "Asking GitHub"
		}
		f.text(1, y, w, s, stMuted)
		return
	}
	t := tabCompare
	for i := 0; i < a.sideRows() && a.from[t]+i < a.sideLen(); i++ {
		k := a.from[t] + i
		if k == len(a.pulls) {
			f.text(1, y+2*i, w, "Only the newest "+strconv.Itoa(github.Most)+" are listed", stMuted)
			break
		}
		p := &a.pulls[k]
		e := entry{title: p.Title, author: p.Author, age: age(p.Created), id: "#" + strconv.Itoa(p.Number)}
		e.open = a.doc.pull != nil && a.doc.pull.Number == p.Number
		if p.Draft {
			e.tags = append(e.tags, "draft")
		}
		if a.waits[p.Number] {
			e.tags = append(e.tags, "review")
		}
		a.drawEntry(f, y+2*i, w, k == a.sel[t], e)
	}
}
