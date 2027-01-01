package view

import (
	"os"
	"path/filepath"
	"slices"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/files"
	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/lsp"
)

// Reading shows files by their path, without a repository: a.repo is nil. The
// sidebar then has one tab, which lists the files of a folder.

const tabFiles = 0

const (
	notCompared = "This file is not compared with anything"
	noRepo      = "Changes and commits are shown by inloop without a path"
	chooseFile  = "Choose a file, and press Enter"
)

// shelf is the folder in the sidebar.
type shelf struct {
	dir     string // "" until it is needed: macOS can ask before it lets inloop read a folder
	keep    string // the hidden folder that the reader came from
	entries []entryOf
	rows    []item // file is an index into entries
	asked   int    // goes up when another folder is asked for
	busy    bool
	opening string // the file that is being read
	typed   string // the path of a file whose name the folder writes differently,
	real    string // and the name there
}

// entryOf is one name in the sidebar.
type entryOf struct {
	name string
	dir  bool
}

func (a *App) reading() bool { return a.hooks.Read != nil }

func (a *App) startReading() {
	t := a.hooks.Read
	a.started, a.tab = true, tabFiles
	a.cfg.full = true // there is nothing to leave out
	if !t.Dir {
		a.showSide(false, false)
		a.sideHid = true
		a.openAt(t.Path, t.At)
		return
	}
	a.doc.title = "Folder"
	asked := a.asked
	a.list(t.Path, "", func(names []string) {
		a.doc.empty = chooseFile
		if n := files.Readme(names); n != "" && asked == a.asked {
			a.openPath(filepath.Join(t.Path, n))
		}
	})
	a.showSide(true, true)
}

// openPath reads a file, and then shows it. What is on the screen stays until
// then, and also if the file cannot be read.
func (a *App) openPath(path string) { a.openAt(path, doc.Spot{}) }

// openAt opens a file at a place. Without one, it starts at the top.
func (a *App) openAt(path string, at doc.Spot) {
	named := at.Line > 0
	asked := a.newAsk()
	a.opening, a.shelf.opening = true, filepath.Base(path)
	a.background(func() {
		f, err := a.readPath(path, named)
		var v *version
		var bad error
		if err == nil && !named && f.hasText() && isMarkdown(f.Path) { // a page has no line numbers
			v, bad = a.readSide(f, f.text, 1)
		}
		a.arrive(func() {
			if asked != a.asked {
				return
			}
			a.opening = false
			if err != nil {
				a.msg = "Cannot open " + filepath.Base(path) + ": " + err.Error()
				if a.none() {
					a.doc.empty = a.msg
				}
				return
			}
			if v != nil {
				f.md.parsed.docs[1], f.md.paged, f.md.next = v, true, nil
			}
			if bad != nil {
				f.md.paged = false
			}
			a.open(&document{title: "File", files: []*file{f}})
			if bad != nil {
				a.refuse(f, bad, true)
			}
			if named {
				a.toSpot(0, 1, at)
			}
		})
	})
}

// foundFile is a file that a language server has led to, with its text.
func foundFile(path, text string) *file {
	p := homely(path)
	n := int64(len(text))
	f := newFile(&doc.File{Path: p, OldPath: p, Versions: []doc.Version{{Name: "new", Mode: "100644", Size: n}}})
	f.abs, f.read, f.wanted, f.collapsed = path, true, true, false
	f.text, f.loaded = doc.Plain(text), true
	return f
}

// projectOf gives the project around an open file, or nil if there is none.
func (a *App) projectOf(d *document) *site {
	f := d.files[0]
	server, err := lsp.For(f.Path)
	if err != nil {
		return nil
	}
	dir := server.Project(f.abs)
	if dir == "" {
		return nil
	}
	s := a.sites[dir]
	if s == nil {
		s = &site{dir: dir, consent: &consent{}}
		if a.sites == nil {
			a.sites = map[string]*site{}
		}
		a.sites[dir] = s
	}
	return s
}

// readPath reads a file. A large one is only described, unless it is wanted.
func (a *App) readPath(path string, wanted bool) (*file, error) {
	d, err := files.Describe(path)
	if err != nil {
		return nil, err
	}
	d.Path = homely(path)
	d.OldPath = d.Path
	f := newFile(d)
	f.abs, f.read, f.wanted = path, true, wanted
	if f.tooLarge && !wanted {
		return f, nil
	}
	f.collapsed = false
	g := loadPath(path)
	if g.Err != nil {
		return nil, g.Err
	}
	f.take(g)
	return f, nil
}

func loadPath(path string) git.Loaded {
	t, err := files.Read(path)
	return git.Loaded{Text: t, Binary: t == nil && err == nil, Err: err}
}

// homely shortens the path of the home folder, which is a real path here.
func homely(path string) string {
	h, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	if r, err := filepath.EvalSymlinks(h); err == nil {
		h = r
	}
	if p := inside(h, path); p != "" {
		return "~/" + p
	}
	return path
}

// list puts a folder in the sidebar, with the highlight on a name.
func (a *App) list(dir, on string, then func(names []string)) {
	s := &a.shelf
	s.asked++
	n := s.asked
	s.busy = true
	if s.dir == "" {
		s.dir = dir
	}
	open := a.openIn(dir)
	a.background(func() {
		on, shown := files.Spelling(dir, on), files.Spelling(dir, open)
		l, err := files.List(dir, shown, on)
		a.post(func() {
			if n != s.asked {
				return
			}
			s.busy, s.dir, s.keep = false, dir, on
			if shown != open {
				s.typed, s.real = filepath.Join(dir, open), shown
			}
			if on == "" {
				on = shown
			}
			a.fill(l, err, on)
			if err != nil { // the sidebar can be too narrow for it
				a.msg = "Cannot list " + filepath.Base(dir) + ": " + err.Error()
			}
			if then != nil {
				then(l.Names)
			}
		})
	})
}

// openIn is the name of the open file, if it is in a folder. The first file
// counts before it has been read.
func (a *App) openIn(dir string) string {
	p := ""
	if a.doc.list {
		return ""
	}
	if !a.none() {
		p = a.doc.files[0].abs
	} else if t := a.hooks.Read; !t.Dir {
		p = t.Path
	}
	switch {
	case p == "" || filepath.Dir(p) != dir:
		return ""
	case p == a.shelf.typed:
		return a.shelf.real
	}
	return filepath.Base(p)
}

// fill makes the rows of the list.
func (a *App) fill(l files.Listing, err error, on string) {
	s := &a.shelf
	s.entries, s.rows = nil, []item{{head: filepath.Base(s.dir), file: -1}}
	add := func(e entryOf) {
		s.rows = append(s.rows, item{file: len(s.entries)})
		s.entries = append(s.entries, e)
	}
	if s.dir != "/" {
		add(entryOf{"..", true})
	}
	group := func(head string, ns []string, dir bool) {
		if len(ns) > 0 {
			s.rows = append(s.rows, item{head: head, file: -1})
		}
		for _, n := range ns {
			add(entryOf{n, dir})
		}
	}
	var md, other []string
	for _, n := range l.Names {
		if isMarkdown(n) && !l.Broken[n] {
			md = append(md, n)
		} else {
			other = append(other, n)
		}
	}
	group("Markdown", md, false)
	group("Other files", other, false)
	group("Folders", l.Dirs, true)
	switch {
	case err != nil:
		s.rows = append(s.rows, item{head: "Cannot be read: " + err.Error(), file: -1})
	case len(l.Names)+len(l.Dirs) == 0:
		s.rows = append(s.rows, item{head: "Nothing to list here", file: -1})
	}
	to := slices.IndexFunc(s.rows, func(r item) bool { return r.file >= 0 && s.entries[r.file].name == on })
	if to < 0 { // the first after ".."
		to = slices.IndexFunc(s.rows, func(r item) bool { return r.file >= 0 && s.entries[r.file].name != ".." })
	}
	a.sel[tabFiles], a.from[tabFiles] = max(to, 0), 0
	a.moveSel(0)
}

// needList reads the folder of the open file when the sidebar is first shown.
func (a *App) needList() {
	if a.reading() && a.shelf.dir == "" {
		a.list(filepath.Dir(a.hooks.Read.Path), "", nil)
	}
}

// marked is the highlighted name in the list, or nil.
func (a *App) marked() *entryOf {
	s := &a.shelf
	if i := a.sel[tabFiles]; i < len(s.rows) && s.rows[i].file >= 0 {
		return &s.entries[s.rows[i].file]
	}
	return nil
}

func (a *App) pathOf(e *entryOf) string { return filepath.Join(a.shelf.dir, e.name) }

func (a *App) choosePath(i int) {
	if a.shelf.rows[i].file < 0 {
		return
	}
	a.sel[tabFiles] = i
	e := a.marked()
	switch p := a.pathOf(e); {
	case e.name == "..":
		a.list(p, filepath.Base(a.shelf.dir), nil)
	case e.dir:
		a.list(realDir(p), "", nil)
	default:
		a.leaveSide()
		a.closeSearch()
		a.pick = nil
		if a.none() || a.openIn(a.shelf.dir) != e.name {
			a.openPath(p)
		} else { // instead of another that is still being read
			a.newAsk()
			a.opening = false
		}
	}
}

// realDir makes ".." lead to the parent of the folder that a link names.
func realDir(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// shelfKey handles the keys that act on the highlighted name.
func (a *App) shelfKey(k string) bool {
	e := a.marked()
	switch {
	case k != "Y" && k != "o" && k != "esc enter":
		return false
	case e == nil:
		a.msg = "Choose a file first"
	case k == "Y":
		a.copy(a.pathOf(e), "Copied the path")
	case e.dir:
		a.msg = "This is a folder. Enter lists its files"
	default:
		a.editPath(a.pathOf(e))
	}
	return true
}

// editPath opens a file of the list in the editor. What inloop shows stays.
func (a *App) editPath(path string) {
	a.background(func() {
		_, err := files.Describe(path)
		editor := a.editor()
		a.arrive(func() {
			if err != nil {
				a.msg = "Cannot open " + filepath.Base(path) + ": " + err.Error()
				return
			}
			a.Edit = &Edit{Command: editor, Path: path}
		})
	})
}

func (a *App) editor() string {
	if a.reading() {
		return git.Editor(a.net)
	}
	return a.repo.Editor()
}

// refreshPath reads the open file and the list again. What cannot be read
// stays as it was.
func (a *App) refreshPath() {
	d, s := a.doc, a.shelf
	for _, s := range a.sites { // their servers know the files as they were
		s.servers.Close()
	}
	if a.none() && !a.hooks.Read.Dir && !a.opening { // it could not be read before
		a.refreshing, a.msg = false, ""
		a.openAt(a.hooks.Read.Path, a.hooks.Read.At)
		return
	}
	var old *file
	path, wanted, open := "", false, a.openIn(s.dir)
	if !a.none() && !d.list {
		old = d.files[0]
		path, wanted = old.abs, old.wanted || old.hasText()
		old.wanted = wanted // it may have grown
	}
	a.background(func() {
		var l files.Listing
		var f *file
		var err, lerr error
		if s.dir != "" {
			l, lerr = files.List(s.dir, open, s.keep)
		}
		if old != nil {
			f, err = a.readPath(path, wanted)
		}
		a.post(func() {
			why := func(p string, err error) { a.msg, a.noted = p+" was not read again: "+err.Error(), true }
			if s.dir != "" && a.shelf.asked == s.asked && !a.shelf.busy {
				if lerr != nil {
					why("The folder", lerr)
				} else {
					on, from := "", a.from[tabFiles]
					if e := a.marked(); e != nil {
						on = e.name
					}
					a.fill(l, nil, on)
					a.from[tabFiles] = from
					a.reveal()
				}
			}
			if err != nil && a.doc == d {
				why(filepath.Base(path), err)
			}
			if old == nil || err != nil {
				a.refreshed("Refreshed")
				return
			}
			next := &document{title: d.title, site: d.site, files: []*file{f}}
			a.swap(&swap{old: d, next: next, install: func() { a.replaceStops(d, next) }, left: func() {}}, 0)
		})
	})
}

// drawShelf lists the folder.
func (a *App) drawShelf(f *Frame, y, w int) {
	s := &a.shelf
	if len(s.rows) == 0 {
		f.text(1, y, w, "Loading", stMuted)
		return
	}
	open := a.openIn(s.dir)
	a.from[tabFiles] = max(0, min(a.from[tabFiles], len(s.rows)-1))
	for i := 0; i < a.sideRows() && a.from[tabFiles]+i < len(s.rows); i++ {
		k := a.from[tabFiles] + i
		r := s.rows[k]
		if r.file < 0 {
			f.text(1, y+i, w, r.head, Style{FG: fgMuted, BG: bgPanel, Bold: true})
			continue
		}
		e := s.entries[r.file]
		st, _ := a.entryLook(k == a.sel[tabFiles])
		f.fill(0, y+i, w, st)
		name := e.name
		if e.dir {
			name += "/"
		} else if name == open {
			st.FG, st.Bold = fgAccent, true
		}
		f.text(2, y+i, w, name, st)
	}
}

// readingHelp lists the keys that work without a repository.
func (a *App) readingHelp(move []help) []help {
	both := []help{
		{"b", "show or hide the files of the folder"}, {"1", "to the list of files"},
		{"{  }, or drag its edge", "narrower, wider sidebar"}, {"Tab", "between sidebar and file"},
		{"/  Ctrl+S  Ctrl+R", "search; again for next, previous"},
		{":", "go to a line, such as 120 or 120:8"},
		{"v", "a page of a Markdown file, or its text"},
		{"t", "colours: tree-sitter or TextMate"}, {"T", "theme: dark, light or reader"}, {"r", "read the file again"},
		{"Esc  Ctrl+G", "close what is open"}, {"?", "this help"}, {"q", "quit"},
	}
	own := []help{
		{"Enter", "collapse or expand the file"},
		{"Left  Right, Ctrl+B Ctrl+F", "along the line"}, {"Esc b  Esc f, Option+arrows", "previous, next word"},
		{"Ctrl+A  Ctrl+E", "start, end of the line"}, {"w  W", "next, previous name in the code"},
		{"d  Backspace", "definition of the name; back"},
		{",  .", "callers, callees of the name"}, {"u  i", "its usages, implementations; Enter opens one"},
		{"n  p", "in such a list: next, previous place; e shows more"},
		{"Ctrl+C", "the same with d r i < > , and / forward"},
		{"o  Esc Enter", "open in your editor, at the cursor"},
		{"z", "hide the sidebar; again to restore it"},
		{"m, or drag", "start selecting lines"}, {"y  Esc w", "copy the selected lines"}, {"Y", "copy the full path"},
	}
	if a.sideFocus {
		own = []help{{"Enter", "open the file, or list the folder"}, {"o  Esc Enter", "open the file in your editor"}, {"Y", "copy the full path"}}
	}
	return append(append(move, own...), both...)
}

// readingKey handles the keys that have another meaning here, or none.
func (a *App) readingKey(k string) bool {
	switch k {
	case "2", "3", "R":
		a.msg = noRepo
	case "C", "N", "P", "a", "S":
		a.msg = notPull
	case "n", "p":
		if a.doc.list { // between its places
			return false
		}
		a.msg = notCompared
	case "f", "F":
		a.msg = notCompared
	case "s":
		a.msg = notCompared
		if !a.none() {
			if f, _, _ := a.row(a.cur); f.isPage() {
				a.msg = otherVersion
			}
		}
	default:
		return false
	}
	return true
}
