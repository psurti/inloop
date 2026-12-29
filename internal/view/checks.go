package view

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/github"
)

// checks is what is known about the checks of a pull request. They belong to
// the commit that inloop shows.
type checks struct {
	read bool // there is an answer. It stays while inloop asks again
	err  string
	list []github.Check // those that need attention first
	more bool           // there are more than inloop reads
	at   time.Time      // of the answer
	// What the text at the top has now.
	rows  int
	shown []github.Check // those with a row of their own
}

const (
	checksRow = "Checks:   " // as wide as totalRow
	mostNamed = 10
)

// readChecks asks GitHub for the checks of a pull request.
func (a *App) readChecks(d *document) {
	if a.uncheck != nil {
		a.uncheck()
	}
	ctx, stop := context.WithCancel(a.net)
	a.uncheck = stop
	a.checkN++
	n := a.checkN
	k := d.checks
	k.err = ""
	a.sayChecks(d)
	a.overNet(func() {
		defer stop()
		cs, more, err := a.hub.Checks(ctx, *d.pull)
		a.post(func() {
			if n != a.checkN || a.cmpDoc != d { // asked again, or another one is open
				return
			}
			switch {
			case err == nil:
				k.read, k.list, k.more, k.at = true, cs, more, time.Now()
			case k.read:
				a.warn("The checks are not refreshed: " + err.Error())
			default:
				k.err = err.Error()
				a.warn("The checks could not be read: " + k.err)
			}
			a.sayChecks(d)
		})
	})
}

// takeChecks keeps the checks for a new document of the same version, until
// they have been read again.
func (a *App) takeChecks(old, next *document) {
	if o := old.checks; o.read && old.pull.HeadID == next.pull.HeadID {
		k := next.checks
		k.read, k.list, k.more, k.at = true, o.list, o.more, o.at
	}
}

// named gives the checks that have a row of their own, and how many do not
// although they need attention.
func (k *checks) named() (cs []github.Check, rest int) {
	n := 0
	for n < len(k.list) && k.list[n].Outcome <= github.Unapproved {
		n++
	}
	m := min(n, mostNamed)
	return k.list[:m], n - m
}

// text gives the rows for the text at the top.
func (k *checks) text() string {
	switch {
	case k.err != "":
		return checksRow + "could not be read\n"
	case !k.read:
		return checksRow + "being read\n"
	case len(k.list) == 0:
		return checksRow + "none\n"
	}
	var n [github.Outcomes]int
	for _, c := range k.list {
		n[c.Outcome]++
	}
	var s []string
	for o, name := range [github.Outcomes]string{"failed", "cancelled", "waiting for approval", "not finished", "passed", "skipped"} {
		if n[o] > 0 {
			s = append(s, strconv.Itoa(n[o])+" "+name)
		}
	}
	var b strings.Builder
	b.WriteString(checksRow + strings.Join(s, ", "))
	if n[github.Unapproved]+n[github.Unfinished] > 0 { // inloop does not ask again by itself
		b.WriteString(" at " + k.at.Format("15:04"))
	}
	if k.more {
		b.WriteString(", in the first " + strconv.Itoa(github.MostChecks))
	}
	b.WriteByte('\n')
	space := strings.Repeat(" ", len(checksRow))
	cs, rest := k.named()
	for _, c := range cs {
		name := strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) { // a line break would make another row
				return ' '
			}
			return r
		}, c.Name)
		fmt.Fprintf(&b, "%s%-14s  %s\n", space, c.Word, name)
	}
	if rest > 0 {
		fmt.Fprintf(&b, "%sand %d more\n", space, rest)
	}
	return b.String()
}

// checksAt gives the first of the rows with checks, and where its line begins.
func (d *document) checksAt() (row, from int) {
	s := d.files[0].text.Buf
	from = strings.Index(s, "\n"+checksRow) + 1
	return strings.Count(s[:from], "\n"), from
}

// sayChecks writes the result into the text at the top. The rows below can
// move, and every place that inloop remembers there moves with them.
func (a *App) sayChecks(d *document) {
	k, m := d.checks, d.files[0]
	row, from := d.checksAt()
	to := from
	for range k.rows {
		to += strings.IndexByte(m.text.Buf[to:], '\n') + 1
	}
	s := k.text()
	old := k.shown
	k.shown, _ = k.named()
	if m.text.Buf[from:to] == s {
		return
	}
	was, now := k.rows, strings.Count(s, "\n")
	move := func(p *place) {
		if p == nil || p.file != 0 || int(p.unit) <= row {
			return
		}
		switch i := int(p.unit) - row - 1; {
		case i >= was-1: // below the checks
			p.unit += int32(now - was)
		case i < len(old):
			if n := indexOf(k.shown, old[i]); n >= 0 {
				p.unit = int32(row + 1 + n)
				return
			}
			p.unit, p.off, p.low = int32(row), 0, 0 // it has no row any more
		case now-1 > len(k.shown): // how many more there are
			p.unit = int32(row + now - 1)
		default:
			p.unit, p.off, p.low = int32(row), 0, 0
		}
	}
	put := func() {
		m.text = doc.Plain(m.text.Buf[:from] + s + m.text.Buf[to:])
		m.meta += now - was
		k.rows = now
	}
	for _, way := range [][]stop{a.back, a.ahead} {
		for i := range way {
			if way[i].doc == d {
				move(&way[i].at)
			}
		}
	}
	if a.doc != d || a.none() {
		put()
		move(&a.cmpPlace)
		return
	}
	p, at := a.mark(), a.cur-a.top
	move(&p)
	move(a.pick)
	move(&a.home)
	move(&a.maxAt)
	put()
	a.lay[0] = nil
	a.relayout(p, at)
	a.count()
	a.schedule()
}

// indexOf finds a check in a new answer. A new run of it has another address.
func indexOf(cs []github.Check, c github.Check) int {
	i := slices.IndexFunc(cs, func(x github.Check) bool { return x.Name == c.Name && x.URL == c.URL })
	if i < 0 {
		i = slices.IndexFunc(cs, func(x github.Check) bool { return x.Name == c.Name })
	}
	return i
}

// checkHere gives the check that the current line names, or nil.
func (a *App) checkHere() *github.Check {
	p := a.mark()
	if a.doc.checks == nil || p.file != 0 {
		return nil
	}
	row, _ := a.doc.checksAt()
	cs := a.doc.checks.shown
	if i := int(p.unit) - row - 1; i >= 0 && i < len(cs) {
		return &cs[i]
	}
	return nil
}
