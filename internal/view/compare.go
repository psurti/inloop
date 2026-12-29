package view

import (
	"slices"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/git"
)

// comparing is the comparison that inloop was started with, if there is one. It
// keeps its text when another document opens, so that 3 can return to a line.
type comparing struct {
	cmp      *git.Comparison
	cmpDoc   *document // nil until it has been read
	cmpAsked int       // opens when it arrives, if nothing else was asked for
	outdated bool
	cmpPlace place
	cmpRow   int
	cmpSide  int
}

func compareDoc(c *git.Comparison) *document {
	d := &document{title: c.From + " \u2192 " + c.To, compare: c}
	if len(c.Paths) > 0 {
		d.title += "  only"
		for _, p := range c.Paths {
			d.title += " " + p
		}
	}
	d.title = doc.Clean(d.title)
	d.empty = "There are no differences"
	for _, f := range c.Files {
		d.files = append(d.files, newFile(f))
	}
	return d
}

const onlyPaths = "inloop diff compares two paths, without the changes and history of a repository"

// compareDoc also notes where the files are, if two paths are compared.
func (a *App) compareDoc(c *git.Comparison) *document {
	d := compareDoc(c)
	if a.repo.Paired() {
		for _, f := range d.files {
			f.pair, f.abs = true, a.repo.NewFile(f.File)
		}
	}
	return d
}

// refreshPair reads two paths again.
func (a *App) refreshPair() {
	d, c := a.cmpDoc, *a.cmp
	a.background(func() {
		err := a.repo.Compare(&c)
		a.post(func() {
			switch {
			case d == nil || a.doc != d:
				a.refreshed("Refreshed")
				return
			case err != nil:
				a.refreshed("The comparison is not refreshed: " + err.Error())
				return
			}
			next := a.compareDoc(&c)
			a.swap(&swap{old: d, next: next, install: func() { a.cmp, a.cmpDoc = &c, next }, left: func() {}}, 0)
		})
	})
}

// startCompare reads the comparison that inloop was started with.
func (a *App) startCompare() {
	a.newAsk()
	a.cmpAsked, a.opening = a.asked, true
	c := *a.cmp
	a.background(func() {
		err := a.repo.Compare(&c)
		a.arrive(func() {
			d := a.compareDoc(&c)
			if err != nil {
				d.empty = err.Error()
			}
			a.noteConflicts(d)
			a.cmpDoc = d
			if a.cmpAsked == a.asked {
				a.started, a.opening = true, false
				a.open(d)
			}
		})
	})
}

// showCompare is what 3 does. In a review it leads to the open pull request,
// and from there to the list.
func (a *App) showCompare() {
	if a.hub != nil {
		if a.getting != 0 { // it will open by itself
			a.tab = tabCompare
			a.leaveSide()
			return
		}
		if a.cmpDoc == nil || a.tab == tabCompare && a.doc == a.cmpDoc {
			a.setTab(tabCompare)
			return
		}
	}
	a.backToCompare()
}

// backToCompare returns to the comparison, at the line where the reader was.
func (a *App) backToCompare() {
	if a.cmp == nil {
		a.msg = "There is no comparison. inloop show REVISION starts with one"
		return
	}
	a.tab = tabCompare
	a.leaveSide()
	a.newAsk() // a commit that is still loading must not replace it
	if a.cmpDoc == nil {
		a.cmpAsked, a.opening = a.asked, true
		return
	}
	a.started, a.opening = true, false
	if a.doc != a.cmpDoc {
		p, row, side := a.cmpPlace, a.cmpRow, a.cmpSide
		a.open(a.cmpDoc)
		a.side = side
		a.relayout(p, row)
		a.schedule()
	}
	if a.outdated {
		a.msg = "Refreshing"
		a.refresh()
	}
	a.catchUp()
}

// keepCompare notes the reader's line before another document opens.
func (a *App) keepCompare() {
	a.cmpPlace, a.cmpRow = a.mark(), a.cur-a.top
	a.cmpSide = a.textSide(a.cmpPlace)
	for _, f := range a.cmpDoc.files { // answers that are on their way will be dropped
		f.queued = false
		f.md.parsed.reading = [2]bool{}
	}
}

// noteConflicts finds the files of a comparison whose working text has
// conflicts. They are no pages, because Markdown gives the markers a meaning.
func (a *App) noteConflicts(d *document) {
	if d == nil || d.compare == nil || d.compare.Commit != "" {
		return
	}
	in := map[string]bool{}
	for _, f := range a.changes.files {
		if f.Group == doc.Conflicted {
			in[f.Path] = true
		}
	}
	var ids []int
	for i, f := range d.files {
		if f.clash = in[f.Path]; f.clash && (f.md.paged || f.md.next != nil) {
			ids = append(ids, i)
		}
	}
	end := func() {
		for _, i := range ids {
			d.files[i].md.paged, d.files[i].md.next = false, nil
		}
	}
	if len(ids) > 0 && a.doc == d && !a.none() {
		a.change(ids, end)
		return
	}
	end()
}

// inChanges finds the conflicted file that a comparison shows with its
// working text.
func (a *App) inChanges(d *document, f *file) *file {
	if c := d.compare; f == nil || c == nil || c.Commit != "" {
		return f
	}
	fs := a.changes.files
	if i := slices.IndexFunc(fs, func(g *file) bool { return g.Group == doc.Conflicted && g.Path == f.Path }); i >= 0 {
		return fs[i]
	}
	return f
}
