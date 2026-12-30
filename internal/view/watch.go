package view

import (
	"slices"
	"time"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/git"
)

const (
	watchLabel = " Watching "
	watchRest  = time.Second // between two looks at the repository
)

// watching refreshes when the repository changes. Each look plans the next one,
// at its end or at the end of the refresh it leads to, so there is only one.
type watching struct {
	seen    string    // what the repository looked like when it was last read, or ""
	due     string    // what it looks like for the refresh under way
	quiet   bool      // the refresh under way was not asked for
	began   time.Time // when the last look began
	took    time.Duration
	missed  string                           // what it looked like when a file could not be read
	misses  int                              // how often that happened in a row
	ailment string                           // the trouble that was shown, until it is over
	later   func(d time.Duration, fn func()) // tests replace it
}

func (a *App) changesDoc(s *git.State) *document {
	d := changesDoc(s)
	if a.hooks.Watch {
		d.empty = "No uncommitted changes. They will appear here"
	}
	return d
}

// watchSoon plans the next look. In a slow repository, it leaves most of the
// time to others.
func (a *App) watchSoon() {
	if a.hooks.Watch {
		a.later(max(watchRest, 5*a.took), func() { a.post(a.watch) })
	}
}

// watch refreshes if the repository is not as it was read.
func (a *App) watch() {
	// What is being read or coloured would start again with each refresh, and
	// perhaps never end.
	if a.engaged() || a.refreshing || a.opening || a.logging || a.loading > 0 || a.painting > 0 || a.pageReads > 0 {
		a.watchSoon()
		return
	}
	a.began = time.Now()
	a.background(func() {
		s, err := a.repo.Look()
		a.post(func() {
			a.took = time.Since(a.began)
			switch {
			case err != nil:
				a.trouble(err.Error())
			case s == a.seen:
				a.recovered()
			case a.engaged() || a.refreshing || a.opening: // the next look finds it again
			default:
				a.due, a.quiet = s, true
				a.refresh()
				return
			}
			a.watchSoon()
		})
	})
}

// engaged is true while a refresh would take something away from the user.
func (a *App) engaged() bool {
	return a.Typing() || a.ask != nil || a.pick != nil || a.panel != nil || a.mg != nil || a.busy != "" ||
		a.esc || a.prefix || a.dragging || a.selecting || a.seeking != "" || a.goal != nil
}

// watched ends a refresh that the user did not ask for.
func (a *App) watched(m string) {
	if m == "Refreshed" {
		a.seen, a.missed, a.misses = a.due, "", 0
		a.recovered()
	} else {
		a.trouble(m)
	}
	a.took = time.Since(a.began)
	a.watchSoon()
}

// putOff drops a refresh that the user did not ask for. The next look finds the
// same change.
func (a *App) putOff() {
	a.refreshing, a.quiet = false, false
	a.watchSoon()
	if a.again {
		a.again = false
		a.refresh()
		return
	}
	a.moreHistory() // it waited
}

// miss drops a refresh that cannot read a file that is on the screen. Often the
// file was staged a moment ago, and the next look finds it. It is false if
// trying again has not helped.
func (a *App) miss() bool {
	if a.due == a.missed || a.misses == 3 {
		return false
	}
	a.missed = a.due
	a.misses++
	a.putOff()
	return true
}

// trouble shows a failure once, and not again with every look.
func (a *App) trouble(m string) {
	if m != a.ailment {
		a.msg, a.ailment = m, m
	}
}

func (a *App) recovered() {
	if a.ailment != "" && a.msg == a.ailment {
		a.msg = ""
	}
	a.ailment = ""
}

// unhidden lists the unchanged units that the reader opened, or that a name led
// to. It leaves out those that are shown next to every change.
func (f *file) unhidden() []int32 {
	out := slices.Clone(f.visits)
	t := f.text
	end := int32(len(t.Units))
	for from, x := range f.expand {
		to := end // the gap ends at the next change, or at the next visit
		if i, _ := slices.BinarySearch(t.Starts, from); i < len(t.Starts) {
			to = t.Starts[i]
		}
		if i, _ := slices.BinarySearch(f.visits, from); i < len(f.visits) {
			to = min(to, f.visits[i])
		}
		lo, hi := from+around, to-around
		if from == 0 {
			lo = 0
		}
		if to == end {
			hi = end
		}
		for u := lo; u < min(lo+x[0], hi); u++ {
			out = append(out, u)
		}
		for u := max(lo, hi-x[1]); u < hi; u++ {
			out = append(out, u)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// inherit keeps open what the user opened in an earlier version of the file. If
// the text is not there yet, take does it.
func (f *file) inherit(old *file) {
	if !old.hasText() {
		old = old.before
	}
	if old == nil || len(old.expand)+len(old.visits) == 0 {
		return
	}
	switch {
	case !f.hasText():
		f.before = old
	case f.text.Buf == old.text.Buf:
		f.expand, f.visits = old.expand, old.visits
	default:
		f.visits = f.reopen(old)
	}
}

// reopen finds the lines that were open in the file before, in its new text.
func (f *file) reopen(old *file) []int32 {
	us := old.unhidden()
	if len(us) == 0 {
		return nil
	}
	const side = 1 // unchanged lines are on both, except in a file of one text, which is on this one
	to, at := f.text.Side(side), doc.Follower(old.text.SideLines(side), f.text.SideLines(side))
	var out []int32
	was := old.text.Side(side)
	for _, u := range us {
		k, ok := slices.BinarySearch(was, u)
		if !ok {
			continue
		}
		if i, exact := at(k); exact && !f.text.Units[to[i]].Change {
			out = append(out, to[i])
		}
	}
	return slices.Compact(out) // followed lines keep their order
}

// uncoverLine opens the reader's line if a refresh would hide it.
func (a *App) uncoverLine(p place, row int) {
	if p.kind != kCode || a.none() || p.file >= len(a.lay) {
		return
	}
	f := a.doc.files[p.file]
	if !f.hasText() || f.collapsed || int(p.unit) >= len(f.text.Units) || f.text.Units[p.unit].Change || a.lay[p.file].page != nil {
		return
	}
	if _, r, fi := a.row(a.cur); fi == p.file && r.kind == kCode && r.unit == p.unit {
		return
	}
	f.visits = append(slices.Clone(f.visits), p.unit)
	slices.Sort(f.visits)
	a.lay[p.file] = nil
	a.relayout(p, row)
}
