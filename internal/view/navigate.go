package view

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/psurti/inloop/internal/colour"
	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/github"
	"github.com/psurti/inloop/internal/lsp"
)

// Navigation follows names through the code: to where they are defined, and to
// where they are used. Language servers know the answers. They read files, so
// a pull request or a commit gets a temporary worktree of its own. A file that
// was opened by its path is read where it is, with the project around it.

// site is a folder with one version of the files.
type site struct {
	commit string // "" for the user's own files
	dir    string // the project of a file that was opened by its path, or ""
	fork   bool   // the code comes from somebody without write access to the project, or from a project that the user has not cloned

	// A commit that was opened from another site can share its answer.
	consent *consent

	servers lsp.Pool
	mu      sync.Mutex // held while the worktree is being made
	tree    *git.Tree
}

// consent is whether the user lets a language server read the files all the
// same.
type consent struct{ given bool }

// stop is a place that the reader left by following a name.
type stop struct {
	doc  *document
	at   place
	row  int
	side int
	path string // of the file, and its line there, for a version that was read again
	grp  doc.Group
	line int  // counted from 1, or 0 if it is no line of text
	page bool // the line is the source of a row of a page

	paged, two bool // the file was a page, or two
}

// goal is a line to go to when its file has been read.
type goal struct {
	file, line, side int
	off, row         int
	about            *github.Thread // the line is where this is, or nil
	page             *stop          // the row of a page to return to, or nil
	load             bool           // only read the file. What follows chooses the line
	then             func()         // what to do on arrival, or nil
	named            *doc.Spot      // the user gave the line, and perhaps a column. Otherwise nil
}

type navigating struct {
	prefix  bool // Ctrl+C was pressed
	sites   map[string]*site
	trust   consent // for all of a repository that the user named
	seeking string  // what the reader waits for, or ""
	seekN   int
	unseek  func()
	goal    *goal
	tracing bool // a name or the trail opens the next document
	back    []stop
	ahead   []stop
}

const prefixHelp = "Ctrl+C-  d definition  r references  i implementations  < callers  > callees  , back  / forward"

// navKey handles the key after Ctrl+C.
func (a *App) navKey(k string) {
	kinds := map[string]lsp.Kind{"d": lsp.Definition, "r": lsp.References, "i": lsp.Implementation, "<": lsp.Callers, ">": lsp.Callees}
	switch kind, ok := kinds[k]; {
	case ok:
		a.look(kind)
	case k == ",":
		a.retrace(&a.back, &a.ahead, "There is nothing to go back to")
	case k == "/":
		a.retrace(&a.ahead, &a.back, "There is nothing to go forward to")
	case k != "esc" && k != "ctrl+g" && k != "ctrl+c":
		a.msg = "Ctrl+C " + k + " has no meaning"
	}
}

// follows holds the short forms of the keys after Ctrl+C.
var follows = map[string]string{"d": "d", "backspace": ",", "u": "r", "i": "i", ",": "<", ".": ">"}

// names gives the bytes where the names of a line begin that can be followed.
// It leaves out numbers and, once the file has its colours, keywords, strings
// and comments.
func (a *App) names(f *file, l int32) (at []int) {
	s := f.text.Line(l)
	var sp []uint32
	if c := f.colours[a.engine]; c != nil {
		sp = c[1].Line(l)
	}
	class := uint32(colour.Plain)
	for i := 0; i < len(s); i++ {
		for ; len(sp) > 0 && int(sp[0]>>4) <= i; sp = sp[1:] {
			class = sp[0] & 15
		}
		if !isWord(s[i]) || i > 0 && isWord(s[i-1]) || s[i] >= '0' && s[i] <= '9' {
			continue
		}
		switch class {
		case colour.Comment, colour.String, colour.Keyword, colour.Number:
		default:
			at = append(at, i)
		}
	}
	return at
}

// nextName moves to the next name in the new text, or to the one before.
func (a *App) nextName(dir int) {
	fi, i, _ := a.locate(a.cur)
	first := true
	for ; fi >= 0 && fi < len(a.lay); fi += dir {
		f, L := a.doc.files[fi], a.lay[fi]
		if !first {
			if i = 0; dir < 0 {
				i = len(L.rows) - 1
			}
		}
		for ; i >= 0 && i < len(L.rows); i += dir {
			r := &L.rows[i]
			here := first
			first = false
			if a.newLine(f, r, 1) == 0 {
				continue
			}
			at := a.names(f, r.b)
			if here {
				if u, ok := a.under(); ok && a.sideOf(fi, r) == 1 {
					off, _ := u.at(a.col)
					at = slices.DeleteFunc(at, func(o int) bool { return (o-off)*dir <= 0 })
				}
			}
			if len(at) == 0 {
				continue
			}
			to := at[0]
			if dir < 0 {
				to = at[len(at)-1]
			}
			a.side = 1
			a.leap(a.tops[fi] + L.y(i))
			if u, ok := a.under(); ok {
				a.cursorTo(u, to)
			}
			return
		}
		first = false
	}
	a.msg = map[int]string{1: "This is the last name", -1: "This is the first name"}[dir]
}

// siteOf gives the folder that holds the new text of a document.
func (a *App) siteOf(d *document) *site {
	if d.site != nil {
		return d.site
	}
	if a.reading() {
		return a.projectOf(d)
	}
	id := ""
	switch {
	case d.commit != nil:
		id = d.commit.ID
	case d.compare != nil:
		id = d.compare.Commit
	}
	s := a.sites[id]
	if s == nil {
		s = &site{commit: id, consent: &consent{}}
		if a.hooks.Elsewhere {
			s.consent = &a.trust
		}
		if a.sites == nil {
			a.sites = map[string]*site{}
		}
		a.sites[id] = s
	}
	s.fork = s.fork || d.pull != nil && d.pull.Fork || a.repo.Hidden()
	return s
}

// folder gives the files of a site, and checks them out the first time. It can
// take a while, so only background tasks call it.
func (a *App) folder(ctx context.Context, s *site, say func(string)) (string, error) {
	if s.dir != "" {
		return s.dir, nil
	}
	if s.commit == "" {
		return a.repo.Top, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tree != nil {
		return s.tree.Dir, nil
	}
	trees := a.hooks.Trees
	if a.repo.Hidden() {
		trees = a.repo.Trees()
	}
	if trees == "" {
		return "", errors.New("inloop found no folder for a temporary worktree")
	}
	say("Checking out the files in a temporary worktree")
	if !a.repo.Hidden() { // the next search needs it too, so it goes on
		ctx = a.net
	}
	t, err := a.repo.AddTree(ctx, trees, s.commit)
	if err != nil {
		return "", err
	}
	s.tree = t
	return t.Dir, nil
}

// seek starts to wait for something that the reader asked for. It replaces
// what they waited for before.
func (a *App) seek(what string) (ctx context.Context, n int, say func(string)) {
	a.stopSeek()
	ctx, a.unseek = context.WithCancel(a.net)
	a.seeking, n = what, a.seekN
	return ctx, n, func(s string) {
		a.post(func() {
			if n == a.seekN {
				a.seeking = s
			}
		})
	}
}

// coming is true while a pull request is being opened in a hidden copy, and says
// so. Only one download runs at a time, and another would hold it up.
func (a *App) coming() bool {
	if a.getting == 0 || !a.repo.Hidden() {
		return false
	}
	a.msg = "Pull request #" + strconv.Itoa(a.getting) + " is still being opened. Try again when it is here"
	return true
}

func (a *App) stopSeek() {
	a.seekN++
	a.seeking = ""
	if a.unseek != nil {
		a.unseek()
		a.unseek = nil
	}
}

// found hands in what a seek has brought, unless nobody waits for it any more.
func (a *App) found(n int, show func()) {
	a.arrive(func() {
		switch {
		case n != a.seekN:
		case a.mg != nil:
			a.stopSeek()
		default:
			a.stopSeek()
			show()
		}
	})
}

// name finds the name below the cursor, or the one that ends just before it.
func name(s string, off int) (from, to int) {
	from, to = off, off
	for from > 0 && isWord(s[from-1]) {
		from--
	}
	for to < len(s) && isWord(s[to]) {
		to++
	}
	return
}

// sameName finds a whole name in a line, as near as possible to a byte. It
// gives -1 if the line does not have it.
func sameName(s, name string, near int) int {
	best := -1
	for i := 0; i+len(name) <= len(s); i++ {
		if s[i:i+len(name)] != name || i > 0 && isWord(s[i-1]) || i+len(name) < len(s) && isWord(s[i+len(name)]) {
			continue
		}
		if best < 0 || max(i-near, near-i) < max(best-near, near-best) {
			best = i
		}
	}
	return best
}

// newLine is the line in the new text that a row shows, counted from 1, or 0.
func (a *App) newLine(f *file, r *vrow, side int) int {
	if f.message || !f.hasText() || r.kind != kCode || r.b < 0 || side == 0 && r.a != r.b {
		return 0
	}
	return f.text.Number(r.unit, 1)
}

// look asks a language server about the name at the cursor.
func (a *App) look(k lsp.Kind) {
	if a.repo.Paired() {
		a.msg = "inloop diff knows only the two paths, so it follows no names"
		return
	}
	if a.sideFocus {
		a.msg = "Press Tab for the code first"
		return
	}
	if a.none() {
		a.msg = "There is no code here"
		return
	}
	f, r, fi := a.row(a.cur)
	u, ok := a.under()
	line := a.newLine(f, r, a.sideOf(fi, r))
	if !ok || f.message {
		a.msg = "Move the cursor to a name in the code first"
		return
	}
	text := u.t.Line(u.l)
	off, _ := u.at(a.col)
	from, to := name(text, off)
	if from == to {
		a.msg = "Move the cursor to a name first"
		return
	}
	off = min(off, to-1)
	if line == 0 { // old text, where a search often ends: the new line can have the name too
		now := ""
		if r.b >= 0 {
			now = u.t.Line(r.b)
		}
		i := sameName(now, text[from:to], from)
		if i < 0 {
			a.msg = "The new text does not have " + text[from:to] + " on this line. inloop follows only names in the new text"
			return
		}
		line = f.text.Number(r.unit, 1)
		text, off, from, to = now, i, i, i+to-from
	}
	server, err := lsp.For(f.Path)
	if err != nil {
		a.msg = err.Error()
		return
	}
	s := a.siteOf(a.doc)
	if s == nil {
		a.msg = "This file is in no project, and " + server.Name + " would read your whole home folder"
		return
	}
	q := query{k: k, name: text[from:to], line: line - 1, off: off, text: text, server: server, site: s, path: f.Path, abs: f.abs, shown: f.text}
	if s.fork && !s.consent.given {
		whose := "This pull request comes from a fork. "
		if a.repo.Hidden() {
			whose = "You have no clone of this project. "
		}
		a.ask = &prompt{text: whose + server.Name + " may run code from it. Enter starts it, Esc cancels",
			yes: func() { s.consent.given = true; a.start(q) }}
		return
	}
	whose := s.dir
	if a.hooks.Elsewhere {
		whose = a.repo.Top
	}
	if whose != "" && !s.consent.given && !lsp.Here(whose) { // plain inloop does not ask there either
		a.ask = &prompt{text: "Start " + server.Name + "? Enter: yes, Esc: no. It may run code from " + homely(whose),
			yes: func() { s.consent.given = true; a.start(q) }}
		return
	}
	a.start(q)
}

// query is a question about a name.
type query struct {
	k         lsp.Kind
	name      string
	line, off int
	text      string // the line on the screen
	server    *lsp.Server
	site      *site
	path, abs string // of the file. abs is only for code opened by following a name
	shown     *doc.Text
}

func (a *App) start(q query) {
	if a.coming() {
		return
	}
	for _, s := range a.sites { // they can use much memory
		if s != q.site {
			s.servers.Close()
		}
	}
	wait := "Asking " + q.server.Name + " about " + q.name + ". Ctrl+G stops"
	ctx, n, say := a.seek(wait)
	a.overNet(func() {
		var got *lsp.Found
		path := q.abs
		dir, err := a.folder(ctx, q.site, say)
		if err == nil {
			say(wait)
			if path == "" {
				path = filepath.Join(dir, filepath.FromSlash(q.path))
			}
			got, err = ask(ctx, q, dir, path)
		}
		a.found(n, func() {
			if err != nil {
				a.warn(err.Error())
				return
			}
			a.showFound(q, dir, path, got)
		})
	})
}

func ask(ctx context.Context, q query, dir, path string) (*lsp.Found, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("the file cannot be read: " + reason(err))
	}
	// What is on the screen can be older than the file, or staged.
	now := doc.Plain(string(b)).SideLines(1)
	if q.line >= len(now) || now[q.line] != q.text {
		i, _ := doc.Follow(q.shown.SideLines(1), now, q.line)
		if i >= len(now) || now[i] != q.text {
			return nil, errors.New("this line is not in the file any more. Press r to refresh")
		}
		q.line = i
	}
	return q.server.Find(ctx, &q.site.servers, dir, q.k, path, string(b), q.line, q.off)
}

// reason leaves out the path, which is long in a temporary worktree.
func reason(err error) string {
	var e syscall.Errno
	if errors.As(err, &e) {
		return e.Error()
	}
	return err.Error()
}

const most = 1000 // spots in a list

// showFound goes to the only answer, or lists them all.
func (a *App) showFound(q query, dir, path string, got *lsp.Found) {
	spots := got.Spots
	n := 0 // what the title counts: functions, and not each of their calls
	for _, s := range spots {
		if !s.Call {
			n++
		}
	}
	what := [...][2]string{
		lsp.Definition: {"definition of ", "definitions of "}, lsp.Implementation: {"implementation of ", "implementations of "},
		lsp.References: {"reference to ", "references to "}, lsp.Callers: {"caller of ", "callers of "}, lsp.Callees: {"callee of ", "callees of "},
	}[q.k]
	if n == 0 {
		a.msg = "There are no " + what[1] + q.name
		return
	}
	if q.k <= lsp.Implementation && n == 1 {
		s := spots[0]
		if s.Path == path && s.Line == q.line && s.From <= q.off && q.off < s.To {
			a.msg = "This is the " + what[0] + q.name
			return
		}
		a.visit()
		a.jump(q.site, dir, s, got.Texts[s.Path])
		return
	}
	title := plural(n, what[0], what[1]) + q.name
	if len(spots) > most {
		spots = spots[:most]
		title += ", cut after " + strconv.Itoa(most) + " places"
	}
	d := &document{title: title, still: true, list: true, site: q.site, home: a.origin()}
	for i := 0; i < len(spots); {
		p := spots[i].Path
		marks := map[int32][][2]int{}
		var lines []int
		for ; i < len(spots) && spots[i].Path == p; i++ {
			s := spots[i]
			lines = append(lines, s.Line)
			marks[int32(s.Line)] = append(marks[int32(s.Line)], [2]int{s.From, s.To})
		}
		f := codeFile(dir, p, doc.Marked(got.Texts[p], lines))
		f.found, f.first, f.read = marks, lines[0], a.reading()
		d.files = append(d.files, f)
	}
	// The file that the question came from is first, and code from elsewhere last.
	rank := func(f *file) int {
		switch {
		case f.abs == path:
			return 0
		case inside(dir, f.abs) != "":
			return 1
		}
		return 2
	}
	slices.SortStableFunc(d.files, func(x, y *file) int { return rank(x) - rank(y) })
	a.visit()
	a.enterDoc(d)
	f := d.files[0]
	a.goal = &goal{line: f.first + 1, side: 1, off: f.found[int32(f.first)][0][0], row: 1 + around}
	a.reach()
}

// inside gives the path below a folder as git writes it, or "".
func inside(dir, path string) string {
	if p, ok := strings.CutPrefix(path, dir+string(filepath.Separator)); ok {
		return filepath.ToSlash(p)
	}
	return ""
}

func codeFile(dir, path string, t *doc.Text) *file {
	p := inside(dir, path)
	if p == "" {
		p = path
		if h, err := os.UserHomeDir(); err == nil && inside(h, path) != "" {
			p = "~/" + inside(h, path)
		}
	}
	return &file{File: &doc.File{Path: p, OldPath: p}, abs: path, text: t, loaded: true}
}

// origin is the diff from which the reader began to follow names.
func (a *App) origin() *document {
	if a.doc.still {
		return a.doc.home
	}
	return a.doc
}

// live gives the version of a document that is in use now.
func (a *App) live(d *document) *document {
	switch {
	case d == a.doc || d.still || a.reading():
		return d
	case d.commit != nil:
		return commitDoc(d.commit) // its text was dropped
	case d.compare != nil && a.cmpDoc != nil:
		return a.cmpDoc
	case d.compare != nil:
		return d
	}
	return a.changes
}

// jump shows a spot: in the diff if that holds the file, and otherwise the
// file alone.
func (a *App) jump(s *site, dir string, to lsp.Spot, text string) {
	defer a.catchUp()
	g := &goal{line: to.Line + 1, side: 1, off: to.From, row: a.body() / 3}
	if a.reading() {
		if a.doc.list || a.doc.files[0].abs != to.Path {
			a.enterDoc(&document{title: "File", site: s, files: []*file{foundFile(to.Path, text)}})
		}
		a.goal = g
		a.reach()
		return
	}
	if d := a.live(a.origin()); a.siteOf(d) == s {
		p := inside(dir, to.Path)
		for i := len(d.files) - 1; i >= 0 && p != ""; i-- { // an unstaged version comes after the staged one
			if f := d.files[i]; f.Path == p && !f.message && !f.Binary && f.New().Exists() {
				a.enterDoc(d)
				g.file = i
				a.goal = g
				a.reach()
				return
			}
		}
	}
	if !a.doc.still || a.doc.list || a.doc.site != s || a.doc.files[0].abs != to.Path {
		f := codeFile(dir, to.Path, doc.Plain(text))
		a.enterDoc(&document{title: "Unchanged file", still: true, site: s, home: a.origin(), files: []*file{f}})
	}
	a.goal = g
	a.reach()
}

func (a *App) enterDoc(d *document) {
	if a.doc != d {
		if a.reading() { // a file that is still being read must not replace it
			a.newAsk()
			a.opening = false
		}
		a.tracing = true
		a.open(d)
		a.tracing = false
	}
}

// toFound puts the cursor on what a list found in the current line, so that
// the next question can be about that.
func (a *App) toFound() {
	f, r, _ := a.row(a.cur)
	if u, ok := a.under(); ok && len(f.found[r.b]) > 0 {
		a.cursorTo(u, f.found[r.b][0][0])
	}
}

// openSpot opens the file of a list at the cursor.
func (a *App) openSpot() {
	f, r, _ := a.row(a.cur)
	u, ok := a.under()
	if !ok {
		return
	}
	off, _ := u.at(a.col)
	s := lsp.Spot{Path: f.abs, Line: int(r.b), From: off}
	site, text := a.doc.site, f.text.Buf
	dir := site.dir
	switch {
	case dir != "": // of a file that was opened by its path
	case site.tree != nil: // it is complete, or there would be no list
		dir = site.tree.Dir
	default:
		dir = a.repo.Top
	}
	a.visit()
	a.jump(site, dir, s, text)
}

// reach moves to the goal, or waits until its file has been read.
func (a *App) reach() {
	g := a.goal
	if g == nil || a.none() || g.file >= len(a.lay) {
		a.goal = nil
		return
	}
	f := a.doc.files[g.file]
	f.collapsed = false
	if !f.hasText() {
		if a.lay[g.file] = nil; f.tooLarge {
			f.wanted = true
		}
		if f.loaded { // there is a reason why it has no text
			a.goal = nil
			if g.named != nil {
				a.msg = noNumbers
			}
		}
		a.relayout(place{file: g.file, kind: kHead}, 0)
		a.schedule()
		if a.goal == nil {
			g.arrive()
		}
		return
	}
	paged := g.page != nil && f.md.paged && f.noPage() == ""
	if paged && !f.ready(f.md.two) {
		a.schedule()
		return
	}
	a.goal = nil
	defer g.arrive()
	if g.load {
		return
	}
	us := f.text.Side(g.side)
	if g.named != nil && len(us) == 0 {
		g.side = 1 - g.side
		us = f.text.Side(g.side)
	}
	if len(us) == 0 || g.about != nil && f.lineOf(g.about) == 0 {
		a.lay[g.file] = nil // it may have been folded
		a.relayout(place{file: g.file, kind: kHead}, 0)
		a.rowTo(g.file)
		if g.named != nil {
			a.msg = noNumbers
		}
		return
	}
	u := us[max(0, min(g.line, len(us))-1)]
	if paged {
		p := g.page.at
		p.file, p.unit = g.file, u
		a.lay[g.file] = nil
		a.side = g.page.side // the page of a deleted file has only the other one
		a.relayout(p, g.row)
		a.schedule()
		return
	}
	if g.named != nil {
		l := f.text.Units[u].N
		if g.side == 0 {
			l = f.text.Units[u].O
		}
		g.off = g.named.Byte(f.text.Line(l))
		if g.line > len(us) {
			a.msg = "This text has only " + plural(len(us), "line", "lines")
		}
	}
	if !f.text.Units[u].Change && !slices.Contains(f.visits, u) {
		f.visits = append(slices.Clone(f.visits), u) // a search may be reading the old ones
		slices.Sort(f.visits)
	}
	if f.md.paged || g.named != nil && f.md.next != nil { // a page has no lines of code, also one that is still being made
		f.md.leave()
	}
	a.lay[g.file] = nil
	a.side = g.side
	a.relayout(place{file: g.file, kind: kCode, unit: u, side: g.side, off: g.off, col: -1}, g.row)
	a.uncover()
	a.schedule()
}

func (g *goal) arrive() {
	if g.then != nil {
		g.then()
	}
}

// standing notes where the reader is.
func (a *App) standing() (s stop) {
	s = stop{doc: a.doc, at: a.mark(), row: a.cur - a.top}
	s.side = a.textSide(s.at)
	if a.none() {
		return s
	}
	f, r, _ := a.row(a.cur)
	s.path, s.grp = f.Path, f.Group
	s.paged, s.two = f.md.paged, f.md.two
	if f.message {
		return s
	}
	if r.kind == kPage {
		s.line, s.page = f.text.Number(s.at.unit, s.at.side), true
		return s
	}
	if r.kind != kCode {
		return s
	}
	if s.at.side == 1 && r.b >= 0 || s.at.side == 0 && r.a >= 0 {
		s.line = f.text.Number(r.unit, s.at.side)
	}
	return s
}

const trail = 100 // stops that are kept

// visit notes the present place before a name leads away from it.
func (a *App) visit() { a.depart(a.standing()) }

// depart adds a place to the way back.
func (a *App) depart(s stop) {
	if n := len(a.back); n >= trail {
		a.back = slices.Clone(a.back[n-trail+1:])
	}
	a.back, a.ahead = append(a.back, s), nil
}

// retrace goes to the last of one list of stops, and notes the present place
// in the other.
func (a *App) retrace(from, to *[]stop, none string) {
	n := len(*from)
	if n == 0 {
		a.msg = none
		return
	}
	defer a.catchUp()
	s := (*from)[n-1]
	*from = (*from)[:n-1]
	a.stopSeek()
	*to = append(*to, a.standing())
	if a.sideFocus {
		a.leaveSide()
	}
	d := a.live(s.doc)
	a.enterDoc(d)
	if a.none() {
		return
	}
	i := s.at.file
	if d != s.doc {
		i = slices.IndexFunc(d.files, func(f *file) bool { return f.Path == s.path && f.Group == s.grp })
		if i < 0 {
			i = slices.IndexFunc(d.files, func(f *file) bool { return f.Path == s.path })
		}
		if i < 0 {
			a.msg = s.path + " is not listed any more"
			return
		}
	}
	f := d.files[i]
	switch { // going to a line leaves a page
	case s.paged && !f.md.paged && f.noPage() == "":
		a.change([]int{i}, func() { f.md = markdown{paged: true, two: s.two, parsed: f.md.parsed} })
	case !s.paged && f.md.paged && d == s.doc:
		a.change([]int{i}, f.md.leave)
	}
	if s.line > 0 && (d != s.doc || !f.hasText() || s.page && !f.ready(s.two)) {
		a.goal = &goal{file: i, line: s.line, side: s.at.side, off: s.at.off, row: s.row}
		if s.page {
			a.goal.page = &s
		}
		a.reach()
		return
	}
	s.at.file = i
	a.side = s.side
	a.relayout(s.at, s.row)
	a.schedule()
}

// reread shows a file that was opened alone again, after a refresh. It is
// false if there is none, or it is the same.
func (a *App) reread() bool {
	d := a.doc
	if !d.still || d.list || d.site.commit != "" {
		return false
	}
	f := d.files[0]
	b, err := os.ReadFile(f.abs)
	if err != nil || string(b) == f.text.Buf {
		return false
	}
	n := *d
	n.files = []*file{{File: f.File, abs: f.abs, text: doc.Plain(string(b)), loaded: true}}
	a.swap(&swap{old: d, next: &n, left: func() {}, install: func() { a.replaceStops(d, &n) }}, 0)
	return true
}

// replaceStops makes the way back lead to the new version of a document.
func (a *App) replaceStops(old, next *document) {
	for _, l := range [][]stop{a.back, a.ahead} {
		for i := range l {
			if l[i].doc == old {
				l[i].doc = next
			}
		}
	}
}

// dropTrees removes the worktrees, and says which ones hold the user's work.
func (a *App) dropTrees() (notes []string) {
	for _, s := range a.sites {
		s.servers.Close()
	}
	for _, s := range a.sites {
		if !s.mu.TryLock() { // git hangs, and will be ended with inloop
			continue
		}
		if t := s.tree; t != nil {
			if kept, err := t.Drop(); err != nil {
				notes = append(notes, "the temporary worktree "+t.Dir+" could not be removed: "+err.Error())
			} else if kept {
				s := "you changed files in the temporary worktree " + t.Dir + ", so it was kept"
				if _, err := os.Stat(t.Dir); err != nil {
					s = "the temporary worktree " + t.Dir + " is not there any more"
				}
				if !a.repo.Hidden() { // dropCopy says how to remove both
					s += ". git worktree remove --force removes it"
				}
				notes = append(notes, s)
			}
			s.tree = nil
		}
		s.mu.Unlock()
	}
	return notes
}
