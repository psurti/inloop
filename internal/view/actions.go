package view

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/psurti/inloop/internal/doc"
)

func (a *App) copy(s, done string) {
	if err := a.hooks.Copy(s); err != nil {
		a.msg = "Could not copy: " + err.Error()
		return
	}
	a.msg = done
}

// picked gives the selected rows of the screen, first and last.
func (a *App) picked() (int, int) {
	if a.pick == nil {
		return a.cur, a.cur
	}
	lo, hi := a.window() // hidden files are never selected
	y := max(lo, min(a.find(*a.pick), hi-1))
	return min(y, a.cur), max(y, a.cur)
}

// copyLines copies the original text of the selected lines, or of the current
// line. In side by side it takes the side of the current line.
func (a *App) copyLines() {
	var b strings.Builder
	from, to := a.picked()
	n := 0
	name := "" // of the side, where there are two
	fi, i, _ := a.locate(from)
	fe, e, _ := a.locate(to)
	for ; fi <= fe; fi, i = fi+1, 0 {
		f, L := a.doc.files[fi], a.lay[fi]
		if L.page != nil {
			end := len(L.rows)
			if fi == fe {
				end = e + 1
			}
			s, k := f.copySource(L.page, L.rows[i:end], a.side)
			b.WriteString(s)
			n += k
			if k > 0 && L.page.two {
				name = sideName[a.side] + " "
			}
			continue
		}
		for ; i < len(L.rows) && (fi < fe || i <= e); i++ {
			r := &L.rows[i]
			if r.kind != kCode {
				continue
			}
			l := r.b
			if a.cfg.split && a.side == 0 || l < 0 && !a.cfg.split {
				l = r.a
			}
			if l < 0 {
				continue
			}
			b.WriteString(f.text.Original(l))
			n++
			if a.cfg.split && !r.one && f.only() < 0 {
				name = sideName[a.side] + " "
			}
		}
	}
	if n == 0 {
		a.msg = "There is no text to copy on this side"
		return
	}
	s := b.String()
	if a.pick == nil {
		s = strings.TrimRight(s, "\r\n")
	}
	a.pick = nil
	a.copy(s, "Copied "+plural(n, name+"line", name+"lines"))
}

func (a *App) copyName() {
	f, _, _ := a.row(a.cur)
	if f.message {
		if c := a.checkHere(); c != nil {
			if c.URL == "" {
				a.msg = "GitHub gives no address for this check"
				return
			}
			a.copy(c.URL, "Copied the check's address")
			return
		}
		if p := a.doc.pull; p != nil {
			a.copy(p.URL, "Copied the pull request's address")
			return
		}
		a.copy(a.doc.commit.ID, "Copied the commit identifier")
		return
	}
	if f.read {
		a.copy(f.abs, "Copied the path")
		return
	}
	a.copy(f.Path, "Copied the path")
}

// openFile opens the working file in the user's editor, at the line that
// matches the current one.
func (a *App) openFile() {
	if a.none() {
		return
	}
	f, r, _ := a.row(a.cur)
	if f.message {
		a.msg = "Move to a file first"
		return
	}
	d, abs, name := a.doc, f.abs, f.Path // the loop may change the file while the task runs
	line := 0                            // counted from 1 in the new text; 0 if not known
	t := f.text
	if f.hasText() && (r.kind == kCode || r.kind == kPage) {
		for u := a.mark().unit; u < int32(len(t.Units)); u++ { // a removed line: the next one
			if t.Units[u].N >= 0 {
				line = t.Number(u, 1)
				break
			}
		}
		if line == 0 {
			line = max(1, len(t.Side(1)))
		}
	}
	before, text := a.before(), ""
	if before != "" {
		text = t.Line(r.b)
	}
	// A pull request opens in its own worktree. Older commits open the working
	// file, where the user can go on, if there is one.
	own := d.pull != nil || d.still || a.repo.Hidden()
	if own && a.coming() {
		return
	}
	past := !own && (d.commit != nil || d.compare != nil && d.compare.Commit != "")
	folder := func() (string, error) {
		if f.read { // its full path is known
			return "", nil
		}
		if a.repo.Paired() && abs == "" {
			return "", errors.New("there is no new version of it")
		}
		return a.repo.Top, nil
	}
	run := a.background
	show := a.arrive
	if own {
		s := a.siteOf(d)
		ctx, n, say := a.seek("Opening " + f.Path)
		folder = func() (string, error) { return a.folder(ctx, s, say) }
		run = a.overNet
		show = func(fn func()) { a.found(n, fn) }
	}
	run(func() {
		dir, gone := folder()
		path := abs
		if path == "" {
			path = filepath.Join(dir, filepath.FromSlash(name))
		}
		moved, err := false, error(nil)
		line, col := line, ""
		info, e := os.Stat(path)
		switch {
		case gone != nil:
			err = gone
		case e != nil && own:
			err = errors.New("this version does not have the file")
		case e != nil && f.read:
			err = errors.New("it cannot be found any more")
		case e != nil && f.pair:
			err = errors.New("it cannot be found any more")
			if l, e := os.Lstat(path); e == nil && l.Mode()&os.ModeSymlink != 0 {
				err = errors.New("the link leads to no file")
			}
		case e != nil:
			err = errors.New("the file is not in the working folder")
		case info.IsDir():
			err = errors.New("it is a folder")
		case f.pair && !info.Mode().IsRegular():
			err = errors.New("the link leads to no file")
		case line > 0 && info.Size() < 4*doc.MaxSize:
			if b, e := os.ReadFile(path); e == nil {
				now := doc.Added(string(b)).SideLines(1)
				i, _ := doc.Follow(t.SideLines(1), now, line-1)
				moved = past && strings.Join(now, "\n") != strings.Join(t.SideLines(1), "\n")
				line = i + 1
				if i < len(now) && now[i] == text { // otherwise the cursor's place is not known
					col = before
				}
			}
		}
		editor := ""
		if err == nil {
			editor = a.editor()
		}
		show(func() {
			if err != nil {
				a.msg = "Cannot open " + f.label() + ": " + err.Error()
				return
			}
			start := func() { a.Edit = &Edit{Command: editor, Path: path, Line: line, Before: col} }
			if moved {
				a.ask = &prompt{text: "This file has changed since this commit, so the line may have moved. Enter opens it, Esc cancels", yes: start}
				return
			}
			start()
		})
	})
}

// Edited is called when the editor's command has finished. The note says what
// the user should know, such as a line number that could not be passed on.
func (a *App) Edited(note string, err error) {
	if fn := a.after; fn != nil {
		a.after = nil
		fn(note, err)
		return
	}
	a.refresh()
	if err != nil {
		note = "The editor failed: " + err.Error()
	}
	a.msg = note
	a.noted = note != ""
}
