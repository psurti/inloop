// Package view decides what is on the screen and what each key does. It
// returns finished frames and knows nothing about the terminal library.
package view

import (
	"context"
	"maps"
	"runtime"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/psurti/inloop/internal/colour"
	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/files"
	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/github"
	"github.com/psurti/inloop/internal/page"
	"github.com/psurti/inloop/internal/resolve"
)

// document is what the main area shows: one commit, a comparison, or all
// uncommitted files.
type document struct {
	title   string
	commit  *git.Commit     // nil for anything but a commit
	compare *git.Comparison // nil for anything but a comparison
	pull    *github.Pull    // the pull request that the comparison shows, or nil
	talk    *talk           // what reviewers say about it. Not nil if pull is not
	checks  *checks         // whether its tests pass. The same
	files   []*file
	empty   string // shown when there are no files
	head    string // the commit that uncommitted files are compared with, or ""

	// For code that was opened by following a name.
	still bool      // the text is complete, and cannot be loaded again
	list  bool      // these are places to choose from, and not one file
	site  *site     // where the files are. Also for a file in a project that was opened by its path
	home  *document // the diff from which the reader came
}

// place is a line that survives any change of layout.
type place struct {
	file  int
	kind  uint8
	unit  int32
	side  int  // 0 old, 1 new
	off   int  // bytes into the line, or into the source of a page
	col   int  // the column that the cursor aims for
	low   int  // the wrapped row, where only the other side has text. 0 for none
	more  int  // on a page: how many rows below stand for the same text
	blank bool // the empty row between two parts of a page
}

const (
	tabChanges = 1
	tabHistory = 2
	tabCompare = 3 // the comparison, or the pull requests. Only if inloop was started with either
)

// Edit asks for the user's editor. Line is 0 if it is not known.
type Edit struct {
	Command, Path string
	Line          int
	Before        string // the text before the cursor on that line, or "" if not known
	Wait          bool   // the command must not return before the user has finished
}

type prompt struct {
	text string
	yes  func()            // for Enter
	keys map[string]func() // for other keys
	no   func()            // for every key that means nothing here
}

// Hooks are the things that the view cannot do itself.
type Hooks struct {
	Wake       func()             // ask for another round of the loop
	Copy       func(string) error // put text on the clipboard
	SaveEngine func(colour.Engine)
	Theme      *Theme // the first theme, or nil for One Dark
	SaveTheme  func(*Theme)
	Mono       bool            // the terminal shows no colour
	Helper     *page.Helper    // reads Markdown and draws diagrams
	Support    string          // folder for backups and unsaved decisions
	Trees      string          // folder for temporary worktrees
	Compare    *git.Comparison // what to show first, or nil
	Review     *github.Client  // reads the pull requests to list, or nil
	Pull       int             // the number of the one to open first, or 0
	Read       *files.Target   // the file or folder to show instead of a repository, or nil
	Watch      bool            // refresh by itself when the repository changes
	Elsewhere  bool            // the user named the folder to watch, so a language server needs their consent
}

type App struct {
	Quit bool
	Edit *Edit // taken by the loop, which owns the terminal

	W, H  int
	repo  *git.Repo
	hooks Hooks

	mu    sync.Mutex
	jobs  []func()
	woken bool

	doc     *document
	changes *document // the newest list of uncommitted files
	state   *git.State
	gen     int // goes up when another document opens
	asked   int // goes up when another document is asked for
	started bool
	opening bool // a commit is being read
	cfg     config
	unified bool
	lay     []*fileLayout
	tops    []int // first screen row of each file, and one more for the end
	cur     int   // current line, as a screen row of the whole scroll
	top     int   // first visible screen row
	side    int
	col     int    // the cursor's column. On a shorter row it stands further left
	pick    *place // where a selection started

	loading, painting int
	pageReads         int // versions that are being read for pages
	paint             chan func(*colour.Colourer)
	engine            colour.Engine
	theme             *Theme
	cell              page.Cell // zero if diagrams are drawn as text
	helper            *page.Helper
	drawing           map[page.Want]bool // diagrams that are being drawn

	sidebar
	maximizing
	history
	comparing
	reviewing
	navigating
	blaming
	watching
	shelf shelf

	mg    *merging // the conflict screen, if it is open
	busy  string   // what the conflict screen waits for
	after func(note string, err error)

	esc        bool
	escN       int
	help       bool
	helpTop    int
	ask        *prompt
	msg        string
	refreshing bool
	again      bool // refresh once more when this one ends
	noted      bool // the message matters more than "Refreshed"

	search
	toLine   lineInput
	sift     filter
	barMarks []bool
	barFrom  int          // the row that its marks begin with
	stale    bool         // a background task changed what the layout depends on
	running  atomic.Int32 // background tasks
}

func New(repo *git.Repo, engine colour.Engine, h Hooks) *App {
	a := &App{repo: repo, engine: engine, hooks: h, side: 1, doc: &document{empty: "Loading"}, tops: []int{0}, helper: h.Helper, drawing: map[page.Want]bool{}, theme: OneDark}
	if h.Theme != nil {
		a.theme = h.Theme
	}
	a.sidebar = sidebar{tab: tabChanges, want: 38}
	if a.cmp = h.Compare; a.cmp != nil {
		a.tab = tabCompare
	}
	a.hub = h.Review
	a.grace = 2 * time.Second
	a.net, a.hangUp = context.WithCancel(context.Background())
	a.changes = &document{empty: "Loading"}
	a.later = func(d time.Duration, fn func()) { time.AfterFunc(d, fn) }
	a.paint = make(chan func(*colour.Colourer), 256)
	for i := 0; i < max(1, runtime.GOMAXPROCS(0)-2); i++ {
		go func() {
			c := &colour.Colourer{}
			for f := range a.paint {
				f(c)
			}
		}()
	}
	return a
}

// alone is true if there are neither changes nor history to show, but only the
// Compare tab: in a hidden copy, and for two paths.
func (a *App) alone() bool { return a.repo.Hidden() || a.repo.Paired() }

// missingTabs says why the other tabs are not there.
func (a *App) missingTabs() string {
	if a.repo.Paired() {
		return onlyPaths
	}
	return noClone
}

// Start reads the repository and opens the first screen it calls for.
func (a *App) Start() {
	if a.reading() {
		a.startReading()
		return
	}
	if a.cmp != nil {
		a.startCompare()
	}
	if a.hub != nil {
		a.startReview()
	}
	if a.alone() {
		a.state, a.changes = &git.State{}, &document{empty: a.missingTabs()}
		return
	}
	a.background(func() { a.repo.SweepTrees(a.hooks.Trees) })
	if a.hooks.Watch {
		a.doc = a.changes // so that a later refresh fills it, even if this fails
	}
	a.background(func() {
		seen := ""
		if a.hooks.Watch { // before the changes, so that no edit is missed
			seen, _ = a.repo.Look()
		}
		s, err := a.repo.Changes()
		var ds []*resolve.Draft
		if st := a.store(); st != nil {
			ds = st.Drafts()
			defer st.Sweep(a.repo.Dir)
		}
		a.post(func() {
			defer a.watchSoon()
			if err != nil {
				a.changes.empty = "Could not be read"
				if a.cmp != nil || a.hub != nil {
					a.msg = err.Error()
					return
				}
				a.started = true
				a.doc.empty = err.Error()
				return
			}
			a.state, a.stale, a.seen = s, true, seen
			a.changes = a.changesDoc(s)
			a.noteConflicts(a.cmpDoc)
			a.loadHistory() // so that it is there when the user presses 2
			defer func() { a.hold(func() { a.offerDrafts(ds) }) }()
			if a.started || a.cmp != nil { // the user has already opened something
				return
			}
			a.started = true
			switch {
			case len(s.Files) > 0, a.hooks.Watch: // conflicted files come first
				a.open(a.changes)
			case s.Head == "":
				a.open(&document{empty: "There is nothing to show: no commits and no changes"})
			default:
				a.tab = tabHistory
				a.openCommit(s.Head)
			}
		})
	})
}

func changesDoc(s *git.State) *document {
	d := &document{title: "Uncommitted changes", empty: "No uncommitted changes", head: s.Head}
	if s.Branch != "" {
		d.title += " on " + s.Branch
	}
	for _, f := range s.Files {
		d.files = append(d.files, newFile(f))
	}
	return d
}

func newFile(f *doc.File) *file {
	n := &file{File: f, facts: f.Facts()}
	n.md.paged = n.noPage() == "" // also for a large file, once it is loaded
	n.tooLarge = f.TooLarge() && !f.Binary
	n.collapsed = n.tooLarge
	n.loaded = f.Binary
	return n
}

func commitDoc(c *git.Commit) *document {
	d := &document{title: c.Short, commit: c}
	head := "commit " + c.ID + "\nAuthor: " + c.Author + " <" + c.Email + ">\nDate:   " + c.Date + " (" + c.Age + ")\n"
	switch {
	case len(c.Parents) > 1:
		head += "Merge:  compared with its first parent, " + c.ParentShort + "\n"
	case c.ParentMissing:
		head += "Its parent is not available, because this is a shallow clone. Its changes cannot be shown.\n"
	case len(c.Files) == 0:
		head += "This commit changes no files.\n"
	}
	m := &file{File: &doc.File{}, message: true, loaded: true}
	for _, b := range head {
		if b == '\n' {
			m.meta++
		}
	}
	m.text = doc.Plain(head + "\n" + c.Message + "\n\n")
	d.files = []*file{m}
	for _, f := range c.Files {
		d.files = append(d.files, newFile(f))
	}
	return d
}

func (d *document) subject() string {
	if d.pull != nil {
		return d.pull.Title
	}
	if d.commit == nil {
		return ""
	}
	for i, r := range d.commit.Message {
		if r == '\n' {
			return d.commit.Message[:i]
		}
	}
	return d.commit.Message
}

// forget drops loaded text, so that only the open document uses memory.
func (d *document) forget() {
	for i, f := range d.files {
		n := newFile(f.File)
		n.collapsed = f.collapsed || n.collapsed
		d.files[i] = n
	}
}

// post runs fn on the one loop that owns all state.
func (a *App) post(fn func()) {
	a.mu.Lock()
	a.jobs = append(a.jobs, fn)
	w := a.woken
	a.woken = true
	a.mu.Unlock()
	if !w && a.hooks.Wake != nil {
		a.hooks.Wake()
	}
}

// Run does the work that background tasks have handed in.
func (a *App) Run() {
	a.mu.Lock()
	j := a.jobs
	a.jobs, a.woken = nil, false
	a.mu.Unlock()
	if len(j) == 0 {
		return
	}
	for _, f := range j {
		d, p, row := a.doc, a.mark(), a.cur-a.top
		a.stale = false
		f()
		if a.stale && a.doc == d { // opening another document sets its own place
			a.relayout(p, row)
		}
		a.reach()
	}
	a.schedule()
	a.watchLine()
}

// background runs fn in a goroutine and brings a crash back to the loop, so
// that the terminal can be restored first.
func (a *App) background(fn func()) {
	a.running.Add(1)
	go func() {
		defer a.running.Add(-1) // after everything is posted
		defer func() {
			if r := recover(); r != nil {
				a.post(func() { panic(r) })
			}
		}()
		fn()
	}()
}

// open shows a document from its start.
func (a *App) open(d *document) {
	if a.doc != nil && (a.doc.still || a.doc.site != nil) && a.doc != d && !a.tracing { // only the trail leads back to it
		a.visit()
	}
	switch {
	case a.doc == d || a.doc == nil:
	case a.doc == a.cmpDoc:
		a.keepCompare()
	case a.doc.still:
	case a.reading(): // Backspace can lead back to it. Answers on their way will be dropped
		for _, f := range a.doc.files {
			f.queued, f.md.parsed.reading = false, [2]bool{}
		}
	default:
		a.doc.forget()
	}
	if a.maxed && a.doc != d && !a.tracing { // following a name keeps it
		a.restore()
	}
	a.gen++
	a.doc = d
	a.goal = nil
	a.stopSeek()
	a.dropBlames()
	a.loading, a.painting = 0, 0
	a.side, a.pick = 1, nil
	a.lay = nil // it belongs to the document before
	a.closeSearch()
	a.closeLine()
	wraps.Clear()
	drawings.Clear()
	a.relayout(place{}, 0)
	a.cur, a.top = 0, 0
}

func (a *App) Resize(w, h int) {
	if w == a.W && h == a.H {
		return
	}
	a.closePanel()
	p, row := a.mark(), a.cur-a.top
	was := a.W
	a.W, a.H = w, h
	switch {
	case a.beside() && a.sift.open:
	case a.beside():
		a.sideOn = !a.sideHid && !a.maxed
	case was == 0 || was >= a.besideFrom():
		a.sideOn, a.sideFocus = false, false
		a.sift.was.on = false
		defer a.closeFilter()
	}
	a.relayout(p, min(row, a.body()-1))
	a.schedule()
	a.watchLine()
	a.showSift()
}

// y0 is the first screen row of the main area. A row above it says that a
// merge or similar is in progress.
func (a *App) y0() int {
	if a.state != nil && a.state.Op != nil {
		return 2
	}
	return 1
}
func (a *App) body() int  { return max(1, a.H-1-a.y0()) }
func (a *App) mainW() int { return a.W - a.mainX() }
func (a *App) mainX() int {
	if a.sideOn && a.beside() {
		return a.sideW()
	}
	return 0
}

// Columns before the code: in side by side, and in the other layouts.
const (
	gutter    = 8
	gutterUni = 14
)

func (a *App) config() config {
	w := a.mainW() - 1 // the scrollbar
	full := a.cfg.full
	if a.reading() { // whole files, but only the places in a list
		full = !a.doc.list
	}
	c := config{full: full, split: !a.unified && a.W >= 100, page: w, wide: a.W >= 100, cell: a.cell}
	if a.cell != (page.Cell{}) {
		c.look = a.theme.Look
	}
	c.paper = a.theme == ReaderLight && !a.hooks.Mono
	if c.split {
		c.cols = (w-1)/2 - gutter
	} else {
		c.cols = w - gutterUni
	}
	c.lone = c.split && a.maxed && !a.doc.list
	c.cols, c.one = max(c.cols, 8), max(w-gutter, 8)
	return c
}

func (a *App) total() int { return a.tops[len(a.tops)-1] }

// none is true while there is nothing to move through.
func (a *App) none() bool { return len(a.lay) == 0 }

// row gives the file and row at the current line.
func (a *App) row(y int) (*file, *vrow, int) {
	fi, i, _ := a.locate(y)
	return a.doc.files[fi], &a.lay[fi].rows[i], fi
}

// mark notes which line the current row shows.
func (a *App) mark() place {
	if a.none() {
		return place{}
	}
	return a.placeAt(a.cur)
}

// textSide is the side to restore together with a place. In unified, and in a
// file across the full width, a.side does not say which text the cursor is on.
func (a *App) textSide(p place) int {
	if p.kind == kCode && (!a.cfg.split || a.cfg.lone && p.file < len(a.doc.files) && a.doc.files[p.file].lone()) {
		return p.side
	}
	return a.side
}

func (a *App) placeAt(y int) place {
	fi, i, in := a.locate(y)
	r := &a.lay[fi].rows[i]
	p := place{file: fi, kind: r.kind, unit: r.unit, side: a.sideOf(fi, r), col: a.col}
	if r.kind == kCode {
		if r.a < 0 {
			p.side = 1
		} else if r.b < 0 {
			p.side = 0
		}
		u := under{a.doc.files[fi].text, r.line(p.side), in, a.cfg.width(r)}
		if h := int(height(u.t, u.l, u.cols)); in >= h {
			u.in, p.low = h-1, in
		}
		p.off, _ = u.at(a.col)
	}
	if r.kind == kPage {
		a.lay[fi].page.placeOf(r, &p)
	}
	return p
}

// locate turns a screen row into a file, a row index and a row within it.
func (a *App) locate(y int) (fi, i, in int) {
	y = max(0, min(y, a.total()-1))
	fi = sort.Search(len(a.lay), func(k int) bool { return a.tops[k+1] > y })
	i, s := a.lay[fi].at(y - a.tops[fi])
	return fi, i, y - a.tops[fi] - s
}

// find gives the screen row of a place, or of the nearest visible line.
func (a *App) find(p place) int {
	if p.file >= len(a.lay) {
		return max(0, a.total()-1)
	}
	L := a.lay[p.file]
	best, dist := 0, int32(1<<30)
	if p.kind == kPage || L.page != nil && (p.kind == kCode || p.kind == kGap) {
		if L.page != nil {
			// Several rows of a picture can stand for the same place.
			if p.kind == kPage && a.cur >= a.tops[p.file] && a.cur < a.tops[p.file+1] {
				if q := a.placeAt(a.cur); q.kind == kPage {
					if q.col = p.col; q == p {
						return a.cur
					}
				}
			}
			if i := L.page.find(p); i >= 0 {
				return a.tops[p.file] + L.y(i)
			}
		}
		p.kind = kCode
	}
	switch p.kind {
	case kCode, kGap:
		for i := range L.rows {
			r := &L.rows[i]
			if r.kind == kHead || r.kind == kInfo {
				continue
			}
			d := r.unit - p.unit
			if d < 0 {
				d = -d
			}
			d *= 4
			if r.kind != p.kind {
				d += 2
			}
			if r.kind == kCode && (p.side == 0 && r.a < 0 || p.side == 1 && r.b < 0) {
				d++
			}
			if d < dist {
				best, dist = i, d
			}
		}
	case kInfo:
		for i := range L.rows {
			if L.rows[i].kind == kInfo && L.rows[i].unit == p.unit {
				best = i
			}
		}
	}
	in := 0
	if dist < 2 {
		r := &L.rows[best]
		if in = p.low; in == 0 && r.kind == kCode {
			l := r.line(p.side)
			if l < 0 {
				l = r.line(1 - p.side)
			}
			in = subrow(a.doc.files[p.file].text, l, p.off, a.cfg.width(r))
		}
		in = min(in, int(r.h)-1)
	}
	return a.tops[p.file] + L.y(best) + in
}

// limit is the last screen row that can be at the top.
func (a *App) limit() int {
	lo, hi := a.window()
	return max(lo, hi-a.body())
}

// relayout recalculates what has changed, and puts the current line back on
// its screen row.
func (a *App) relayout(p place, row int) {
	if a.W == 0 {
		return
	}
	fs := a.doc.files
	if c := a.config(); c != a.cfg || len(a.lay) != len(fs) {
		if c.cols != a.cfg.cols || c.one != a.cfg.one {
			wraps.Clear()
		}
		if c.split { // stay on the same text
			a.side = a.textSide(p)
		}
		a.cfg = c
		a.lay = make([]*fileLayout, len(fs))
	}
	parallel(len(fs), func(i int) {
		if a.lay[i] == nil {
			a.lay[i] = fs[i].layout(a.cfg)
		}
	})
	a.tops = make([]int, len(fs)+1)
	for i, l := range a.lay {
		a.tops[i+1] = a.tops[i] + l.h
	}
	a.barMarks = nil
	if len(fs) == 0 {
		a.cur, a.top = 0, 0
		return
	}
	a.cur = a.find(p)
	a.col = p.col
	if u, ok := a.under(); ok && p.low == 0 && (p.kind == kCode || p.kind == kPage) {
		_, r, fi := a.row(a.cur)
		if p.file == fi && r.unit == p.unit && (r.a == r.b || a.sideOf(fi, r) == p.side) {
			if off, _ := u.at(a.col); off != p.off {
				a.col = u.column(p.off)
			}
		}
	}
	lo, _ := a.window()
	a.top = min(max(lo, a.cur-row), a.limit())
	if a.cur >= a.top+a.body() {
		a.top = a.cur - a.body() + 1
	}
}

// change alters the view while the current line keeps its row. It
// recalculates the files it is given.
func (a *App) change(files []int, fn func()) {
	p, row := a.mark(), a.cur-a.top
	fn()
	for _, i := range files {
		a.lay[i] = nil
	}
	a.relayout(p, row)
	a.schedule()
}

func (a *App) moveTo(y int) {
	if a.none() {
		return
	}
	lo, hi := a.window()
	a.cur = max(lo, min(y, hi-1))
	a.top = min(max(lo, a.top), a.limit())
	if a.cur < a.top {
		a.top = a.cur
	}
	if a.cur >= a.top+a.body() {
		a.top = a.cur - a.body() + 1
	}
	a.schedule()
}

// leap moves to a line that may be in another file. If one file is maximized,
// the other one takes its place.
func (a *App) leap(y int) {
	a.cur = y
	a.moveTo(y)
}

func (a *App) scroll(n int) {
	if a.none() {
		return
	}
	lo, hi := a.window()
	a.top = min(max(lo, a.top+n), a.limit())
	a.cur = min(max(a.cur, a.top), a.top+a.body()-1, hi-1)
	a.schedule()
}

// rowTo makes a file's header the current line, at the top of the screen.
func (a *App) rowTo(fi int) {
	if fi < 0 || fi >= len(a.lay) {
		return
	}
	a.cur = a.tops[fi]
	a.top = min(a.cur, a.limit())
	a.schedule()
}

const batch = 16

// visible gives the first and last file on the screen.
func (a *App) visible() (int, int) {
	f0, _, _ := a.locate(a.top)
	_, hi := a.window()
	f1, _, _ := a.locate(min(a.top+a.body(), hi) - 1)
	return f0, f1
}

func (f *file) waiting() bool { return !f.loaded && !f.queued && (!f.tooLarge || f.wanted) }

// schedule keeps a few tasks busy with loading and colouring. Files on the
// screen come first, and then the ones that follow.
func (a *App) schedule() {
	if a.none() {
		return
	}
	fs := a.doc.files
	f0, f1 := a.visible()
	order := func(fn func(i int) bool) {
		for k := range fs {
			if !fn((f0 + k) % len(fs)) {
				return
			}
		}
	}
	gen := a.gen
	for a.loading < 3 {
		var ids []int
		order(func(i int) bool {
			if f := fs[i]; f.waiting() && (len(ids) == 0 || f.Group == fs[ids[0]].Group) {
				f.queued = true
				ids = append(ids, i)
			}
			return len(ids) < batch
		})
		if len(ids) == 0 {
			break
		}
		a.loading++
		d := a.doc
		load := a.loader(d, ids)
		a.background(func() {
			got := load()
			a.post(func() {
				if gen != a.gen {
					return
				}
				a.loading--
				a.stale = true
				for k, i := range ids {
					f := d.files[i]
					f.take(got[k])
					if why := f.noPage(); why != "" && f.md.next != nil && a.msg == preparing {
						a.msg = why
					}
					if i < len(a.lay) {
						a.lay[i] = nil
					}
				}
				if d.talk != nil {
					d.talk.settle(d)
				}
				a.count()
			})
		})
	}
	a.schedulePages(order)
	e := a.engine
	order(func(i int) bool {
		f := fs[i]
		if !f.hasText() || f.message || f.colours[e] != nil || f.colouring[e] {
			return true
		}
		if a.painting >= runtime.GOMAXPROCS(0) && (i < f0 || i > f1) || a.painting >= cap(a.paint) {
			return false
		}
		f.colouring[e] = true
		a.painting++
		t, path := f.text, f.Path
		a.paint <- func(c *colour.Colourer) {
			r := c.Colour(e, path, t)
			a.post(func() {
				f.colouring[e] = false
				if f.text == t {
					f.colours[e] = &r
				}
				if gen == a.gen {
					a.painting--
				}
			})
		}
		return true
	})
}

// loader prepares a task that loads some files. It notes what it needs now,
// because the loop may change the document while the task runs.
func (a *App) loader(d *document, ids []int) func() []git.Loaded {
	if a.reading() { // it shows one file
		path := d.files[ids[0]].abs
		return func() []git.Loaded { return []git.Loaded{loadPath(path)} }
	}
	fs := make([]*doc.File, len(ids))
	for k, i := range ids {
		fs[k] = d.files[i].File
	}
	base, id := d.head, ""
	if d.commit != nil {
		base, id = d.commit.Base, d.commit.ID
	}
	if d.compare != nil {
		base, id = d.compare.Base, d.compare.Commit
	}
	return func() []git.Loaded { return a.repo.Load(base, id, fs) }
}

// take stores what was loaded.
func (f *file) take(g git.Loaded) {
	f.loaded, f.queued = true, false
	f.colours, f.shade = [2]*[2]colour.Spans{}, nil
	f.md.parsed = parsed{}
	f.facts = f.Facts()
	if g.Err != nil {
		f.problem = "Could not load: " + g.Err.Error()
		f.facts = append(f.facts, f.problem)
		return
	}
	if g.Binary {
		n := *f.File // the list may still be in use elsewhere
		n.Binary = true
		f.File = &n
		f.facts = f.Facts()
		return
	}
	f.text = g.Text
	if old := f.before; old != nil {
		f.before = nil
		f.inherit(old)
	}
	f.facts = append(slices.Clone(f.facts), g.Text.Notes...)
	if f.Group == doc.Untracked && !f.Counted {
		n := *f.File
		n.Added, n.Counted = len(g.Text.Lines), true
		f.File = &n
	}
	if f.pair && !f.Counted {
		n := *f.File
		n.Counted = true
		for _, u := range g.Text.Units {
			if u.Change && u.O >= 0 {
				n.Removed++
			}
			if u.Change && u.N >= 0 {
				n.Added++
			}
		}
		f.File = &n
		f.facts = append(f.Facts(), g.Text.Notes...) // of a renamed file, they say whether its content changed
	}
	if len(g.Text.Units) == 0 && len(f.facts) == 0 {
		f.facts = []string{"The file is empty"}
	}
}

// Ready is true when nothing is left to load or colour.
func (a *App) Ready() bool {
	coming := (a.opening || a.seeking != "" || a.busy != "") && a.late == nil // what has come can wait until the reader has typed
	if !a.started || a.refreshing || coming || a.resting != nil || a.asking != nil || a.panel != nil && !a.panel.ready || a.mg != nil && a.mg.colouring(a.engine) {
		return false
	}
	for i, f := range a.doc.files {
		if !a.pagesReady(i) || f.waiting() || f.queued || f.hasText() && !f.message && f.colours[a.engine] == nil {
			return false
		}
	}
	return a.state != nil || a.reading() && !a.shelf.busy
}

// openCommit loads a commit and shows it.
func (a *App) openCommit(id string) {
	asked := a.newAsk()
	a.started, a.opening = true, true
	a.background(func() {
		c, err := a.repo.Commit(id)
		a.arrive(func() {
			if asked != a.asked {
				return
			}
			a.opening = false
			if err != nil {
				a.msg = err.Error()
				if a.none() {
					a.doc.empty = a.msg
				}
				return
			}
			a.open(commitDoc(c))
		})
	})
}

// showChanges puts the uncommitted files in the main area.
func (a *App) showChanges() {
	a.newAsk() // a commit that is still loading must not replace it
	a.started, a.opening = true, false
	if a.doc != a.changes {
		a.open(a.changes)
	}
}

// refresh reads the repository again. The old content stays until the new
// content of the files on the screen is ready.
func (a *App) refresh() {
	if a.repo.Hidden() { // readPulls reads what can change
		maps.DeleteFunc(a.blames, func(_ oneSide, b *blamed) bool { return b.err != nil })
		return
	}
	if a.refreshing {
		a.again = true
		return
	}
	a.refreshing = true
	if a.reading() {
		a.refreshPath()
		return
	}
	if a.repo.Paired() {
		a.refreshPair()
		return
	}
	if s := a.sites[""]; s != nil { // its servers know the files as they were
		s.servers.Close()
	}
	n := max(len(a.entries), logPage)
	if a.logging { // more of them can arrive before this ends
		n += logPage
	}
	d, cmp := a.doc, a.cmp
	moves := cmp != nil && a.hub == nil // readPulls takes care of a pull request
	comparing := d == a.cmpDoc && moves
	a.outdated = moves
	a.background(func() {
		s, err := a.repo.Changes()
		var es []git.Entry
		if err == nil && s.Head != "" {
			es, err = a.repo.Log(s.Head, 0, n)
		}
		var c *git.Comparison
		var cerr error
		if comparing {
			if c, cerr = a.repo.Resolve(cmp.Question); cerr == nil {
				cerr = a.repo.Compare(c)
			}
		}
		a.post(func() {
			if a.quiet && a.engaged() {
				a.putOff()
				return
			}
			if err != nil {
				a.refreshed(err.Error())
				return
			}
			a.swapHistory(s.Head, es, n)
			old, next := a.changes, a.changesDoc(s)
			install := func() {
				a.swapChanges(next)
				a.state, a.stale = s, true
				a.noteConflicts(a.cmpDoc)
			}
			if a.doc == old {
				a.swap(&swap{old: old, next: next, install: install, left: install}, 0)
				return
			}
			install()
			switch {
			case a.reread():
			case !comparing || a.doc != d:
				a.refreshed("Refreshed")
			case cerr != nil:
				a.refreshed("The comparison is not refreshed: " + cerr.Error())
			default:
				next := compareDoc(c)
				a.noteConflicts(next)
				a.swap(&swap{old: d, next: next, install: func() { a.cmp, a.cmpDoc, a.outdated = c, next, false }, left: func() {}}, 0)
			}
		})
	})
}

func (a *App) refreshed(m string) {
	quiet := a.quiet
	a.refreshing, a.quiet = false, false
	a.dropBlames()
	if quiet {
		a.watched(m)
	} else if !a.noted || m != "Refreshed" {
		a.msg = m
	}
	if a.again { // what needs to be read stays until that one ends
		a.again = false
		a.refresh()
		return
	}
	a.noted = false
	a.moreHistory() // it waited
}

// swap is a new version of the document on the screen.
type swap struct {
	old, next *document
	install   func()      // makes the new version the current one
	left      func()      // instead, if the user has opened something else meanwhile
	done      func()      // instead of the end of a refresh, or nil
	to        map[int]int // old file to new file
}

// swap replaces a document. It first loads the files that will be on the
// screen, and comes back if the user has moved on to others.
func (a *App) swap(w *swap, tries int) {
	next := w.next
	if a.doc != w.old {
		w.left()
		a.swapped(w)
		return
	}
	var need []int
	shown := map[int]bool{} // new files whose text is on the screen now
	if w.to == nil {
		w.to = counterparts(w.old.files, next.files)
	}
	to := w.to
	if !a.none() {
		f0, f1 := a.visible()
		cur, _, _ := a.locate(a.cur)
		for i := f0; i <= f1; i++ {
			k := to[i]
			if k < 0 {
				continue
			}
			f, n := a.doc.files[i], next.files[k]
			if f.wanted {
				n.wanted = true
			}
			if (f.loaded || i == cur) && n.waiting() && len(need) < 64 && !slices.Contains(need, k) {
				need = append(need, k)
			}
			shown[k] = shown[k] || f.hasText()
		}
	}
	if len(need) > 0 && tries < 5 {
		sort.Ints(need)
		var loads []func() []git.Loaded
		for i := 0; i < len(need); { // each call takes one group
			j := i
			for j < len(need) && next.files[need[j]].Group == next.files[need[i]].Group {
				j++
			}
			loads = append(loads, a.loader(next, need[i:j]))
			i = j
		}
		a.background(func() {
			var got []git.Loaded
			for _, load := range loads {
				got = append(got, load()...)
			}
			a.post(func() {
				for k, i := range need {
					if a.quiet && got[k].Err != nil && shown[i] && a.miss() {
						return
					}
					next.files[i].take(got[k])
				}
				a.swap(w, tries+1)
			})
		})
		return
	}
	if tries < 5 && a.readNext(w, to, tries) {
		return
	}
	if a.quiet && a.engaged() {
		a.putOff()
		return
	}
	p, row := a.mark(), a.cur-a.top
	if a.cfg.split {
		a.side = a.textSide(p) // the file can get a second side
	}
	old := a.doc
	hadPlace := !a.none()
	from := a.heirs(next.files, to)
	for i, f := range old.files {
		k := to[i]
		if k < 0 || !next.files[k].same(f) {
			continue
		}
		n := next.files[k]
		if n.hasText() && f.hasText() && n.text.Buf == f.text.Buf {
			n.text, n.expand, n.colours, n.shade = f.text, f.expand, f.colours, f.shade
			n.visits = f.visits
			n.sects = f.sects
			read := n.md.parsed.docs // for the page of another entry
			n.md.parsed = f.md.parsed
			for s, v := range read {
				if v != nil {
					n.md.parsed.docs[s] = v
				}
			}
			n.md.parsed.reading, n.md.parsed.colouring = [2]bool{}, [2][2]bool{}
		}
	}
	for k, i := range from { // also after staging, when the entry is another one
		f, n := old.files[i], next.files[k]
		n.collapsed, n.wanted = f.collapsed, f.wanted
		n.inherit(f)
		a.keepPage(old.files[i], next.files[k])
	}
	a.gen++
	a.loading, a.painting = 0, 0
	a.pick = nil
	w.install()
	if a.maxed && len(next.files) == 0 { // nothing is left that could be alone
		a.restore()
	}
	a.doc = next
	a.dropBlames()
	a.lay = nil
	a.unfold(a.searching)
	if hadPlace {
		p = follow(old, next, to, p)
		if a.searching {
			a.home = follow(old, next, to, a.home)
		}
	}
	a.relayout(p, row)
	a.uncoverLine(p, row)
	a.count()
	if g := a.goal; g != nil { // its file may have moved in the list
		if k := to[g.file]; k >= 0 {
			g.file = k
			a.reach()
		} else {
			a.goal = nil
			a.warn(old.files[g.file].Path + " is not listed any more")
		}
	}
	a.swapped(w)
}

func (a *App) swapped(w *swap) {
	if w.done != nil {
		w.done()
		return
	}
	a.refreshed("Refreshed")
}

func (f *file) same(g *file) bool { return f.Path == g.Path && f.Group == g.Group }

// counterparts finds each file in the new list: the same entry, or the same
// path in another group, as after staging it in the shell. It is -1 for none.
func counterparts(old, next []*file) map[int]int {
	type entry struct {
		path  string
		group doc.Group
	}
	same, path := map[entry]int{}, map[string]int{}
	for i := len(next) - 1; i >= 0; i-- { // the first one wins
		f := next[i]
		same[entry{f.Path, f.Group}], path[f.Path] = i, i
	}
	to := make(map[int]int, len(old))
	for i, f := range old {
		k, ok := same[entry{f.Path, f.Group}]
		if !ok {
			if k, ok = path[f.Path]; !ok {
				k = -1
			}
		}
		to[i] = k
	}
	return to
}

// follow finds the reader's line after a refresh.
func follow(old, next *document, to map[int]int, p place) place {
	k := to[p.file]
	if k < 0 { // the file is gone: its neighbour takes its place
		for i := p.file; i >= 0; i-- {
			if to[i] >= 0 {
				return place{file: min(to[i]+1, max(0, len(next.files)-1)), side: p.side}
			}
		}
		return place{side: p.side}
	}
	f, n := old.files[p.file], next.files[k]
	q := place{file: k, kind: p.kind, unit: p.unit, side: p.side, off: p.off, col: p.col, low: p.low}
	q.blank = p.blank
	if p.kind != kCode && p.kind != kGap && p.kind != kPage || !f.hasText() || !n.hasText() || f.text == n.text {
		return q
	}
	side := p.side
	if f.text.One || n.text.One {
		side = 1
	}
	u := p.unit
	x := f.text.Units[u]
	if side == 1 && x.N < 0 || side == 0 && x.O < 0 {
		side = 1 - side
	}
	i, exact := doc.Follow(f.text.SideLines(side), n.text.SideLines(side), f.text.Number(u, side)-1)
	us := n.text.Side(side)
	if len(us) == 0 {
		return place{file: k, side: p.side}
	}
	q.unit, q.side = us[i], side
	if !exact {
		q.off, q.col, q.low = 0, 0, 0
	}
	return q
}
