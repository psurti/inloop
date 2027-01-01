package view

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/psurti/inloop/internal/colour"
	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/merge"
	"github.com/psurti/inloop/internal/resolve"
)

// The conflict screen shows one conflicted file: the left side, the result and
// the right side. It takes the place of the diff until the user leaves it.

const (
	threeWide = 180 // columns from which the three texts are side by side
	quick     = 2 * time.Second
)

const noLine = -1

// mrow is one screen row. It shows a line of each text, or a conflict's header.
type mrow struct {
	part int32
	head bool
	in   int32    // row within a wrapped line
	l    [3]int32 // lines of the left text, the result and the right text
}

type hit struct {
	x0, x1, y int
	key       string
}

type merging struct {
	f        *resolve.File
	cur, top int
	pane     int // which text is copied: 0 left, 1 result, 2 right
	pick     int // where a selection started, or -1
	choice   int // for a whole file, or -1
	sides    int // first row of the sides when they are above the result
	hits     []hit

	text  [3]*file
	rows  []mrow
	heads []int32    // rows with a header, one for each conflict
	first [3][]int32 // each part's first line, and one more for the end
	built []merge.Part
	width int
	tall  int // rows of the tallest conflict, on one side

	copy, copied string // the private copy in the user's editor, and its text
	drafted      bool   // the user knows that drafts cannot be written
}

func (a *App) store() *resolve.Store {
	if a.hooks.Support == "" {
		return nil
	}
	return resolve.NewStore(a.hooks.Support, a.repo.Top)
}

// resolveCurrent opens the conflict screen for the file that the keys act on.
func (a *App) resolveCurrent() {
	var f *file
	if a.sideFocus {
		if f = a.chosen(); f != nil {
			f = a.inChanges(a.listed(), f)
		}
	} else if !a.sideFocus && !a.none() {
		f, _, _ = a.row(a.cur)
		f = a.inChanges(a.doc, f)
	}
	if f == nil || f.Group != doc.Conflicted {
		a.msg = "This file has no conflict"
		return
	}
	a.resolveFile(f.Path, "")
}

// resolveFile opens a conflicted file. note is shown when it is open.
func (a *App) resolveFile(path, note string) {
	st := a.store()
	if st == nil {
		a.msg = "inloop found no folder for its backups, so it cannot resolve conflicts"
		return
	}
	if a.busy != "" {
		return
	}
	a.closeSearch()
	if a.getting != 0 { // a pull request on its way must not open behind the conflict
		a.newAsk()
		a.opening = false
	}
	a.busy = "Opening the conflict"
	a.background(func() {
		f, err := resolve.Open(a.repo, st, path)
		a.arrive(func() {
			a.busy = ""
			if err != nil {
				a.msg = "Cannot open " + path + ": " + err.Error()
				if errors.Is(err, resolve.ErrGone) {
					a.refresh()
					a.noted = true
				}
				return
			}
			a.mg = &merging{f: f, pane: 1, pick: -1, choice: -1}
			a.msg = note
			a.toOpen(0, 1)
			if f.Session != nil && f.Session.Open() == 0 && note == "" {
				a.msg = "No conflict is left in this file. Check the result, then W marks it resolved"
			}
			a.offerDraft()
		})
	})
}

func (a *App) offerDraft() {
	f := a.mg.f
	d, fits := f.Draft()
	if d == nil {
		return
	}
	drop := func() {
		a.store().Drop(f.Path)
		a.msg = "The unsaved decisions are discarded"
	}
	back := func() { a.closeMerge("") }
	if !fits {
		a.askStale(d, back)
		return
	}
	a.ask = &prompt{text: "Unsaved decisions from " + d.Time.Format("2 Jan, 15:04") + ". Enter restores them, d discards them, Esc goes back", yes: func() {
		if err := f.Restore(d); err != nil {
			a.msg = "Could not restore the decisions: " + err.Error()
			return
		}
		a.msg = "Restored. The file changes when you save"
		a.toOpen(0, 1)
	}, keys: map[string]func(){"d": drop}, no: back}
}

// askStale offers to rescue decisions that no longer belong to the file.
func (a *App) askStale(d *resolve.Draft, no func()) {
	a.ask = &prompt{text: "Unsaved decisions for " + d.Path + " no longer fit it. s saves their result as a separate file, d discards them", keys: map[string]func(){
		"s": func() {
			p, err := a.store().Export(d)
			a.msg = "Saved as " + tilde(p)
			if err != nil {
				a.msg = err.Error()
			}
		},
		"d": func() {
			a.store().Drop(d.Path)
			a.msg = "The unsaved decisions are discarded"
		},
	}, no: no}
}

// offerDrafts runs once, after the start.
func (a *App) offerDrafts(ds []*resolve.Draft) {
	if len(ds) == 0 || a.ask != nil || a.mg != nil {
		return
	}
	d := ds[0]
	if !slices.Contains(a.conflicted(), d.Path) {
		a.askStale(d, nil)
		return
	}
	a.ask = &prompt{text: "inloop has unsaved decisions for " + d.Path + ". Enter opens them, Esc leaves them for later", yes: func() { a.resolveFile(d.Path, "") }}
}

func tilde(p string) string {
	if h, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, h+"/") {
		return "~" + p[len(h):]
	}
	return p
}

// conflicted lists the paths that still have conflicts, as far as inloop knows.
func (a *App) conflicted() (ps []string) {
	for _, f := range a.changes.files {
		if f.Group == doc.Conflicted {
			ps = append(ps, f.Path)
		}
	}
	return
}

func (a *App) closeMerge(note string) {
	a.mg = nil
	wraps.Clear()
	a.refresh()
	a.msg, a.noted = note, note != ""
}

// leave asks about unsaved decisions, and then goes on.
func (a *App) leave(next func()) {
	m := a.mg
	if m.f.Session == nil || !m.f.Session.Unsaved() {
		next()
		return
	}
	a.ask = &prompt{text: "There are unsaved decisions. s saves progress, d discards them, Esc stays", keys: map[string]func(){
		"s": func() { a.save(next) },
		"d": func() {
			a.store().Drop(m.f.Path)
			next()
		},
	}}
}

// run does something slow. Keys wait until it has finished.
func (a *App) run(what string, fn func() error, then func(error)) {
	a.busy = what
	a.background(func() {
		err := fn()
		a.post(func() {
			a.busy = ""
			then(err)
		})
	})
}

func (a *App) save(next func()) {
	m := a.mg
	if m.f.Session == nil {
		a.msg = "Choose a version, then W marks the file resolved"
		return
	}
	a.run("Saving", m.f.Save, func(err error) {
		if err != nil {
			a.failed(err)
			return
		}
		a.msg = "Saved, not staged. " + left(m.f.Session.Open())
		if next != nil {
			next()
		}
	})
}

func left(n int) string {
	if n == 0 {
		return "Nothing is undecided. W marks the file resolved"
	}
	return plural(n, "conflict is", "conflicts are") + " undecided"
}

func (a *App) failed(err error) {
	m := a.mg
	again := func() {
		a.mg = nil
		a.resolveFile(m.f.Path, "Read again")
	}
	switch {
	case errors.Is(err, resolve.ErrOutside) && m.f.Session != nil:
		a.ask = &prompt{text: "Nothing was written: " + err.Error() + ". s saves your result as a separate file, R reads the file again, Esc stays", keys: map[string]func(){
			"s": func() {
				p, err := m.f.SaveCopy()
				a.msg = "Your result is in " + tilde(p)
				if err != nil {
					a.msg = err.Error()
				}
			},
			"R": func() {
				a.store().Drop(m.f.Path)
				again()
			},
		}}
	case errors.Is(err, resolve.ErrOutside): // a whole file has no result to save
		a.ask = &prompt{text: sentence(err.Error()) + ". R reads the file again, Esc stays", keys: map[string]func(){"R": again}}
	case errors.Is(err, resolve.ErrNotStaged):
		a.msg = err.Error() + ". W tries again"
	default:
		a.msg = err.Error()
	}
}

func (a *App) finish() {
	m := a.mg
	switch {
	case m.f.Kind == resolve.Shell:
		a.msg = "inloop cannot resolve this conflict. Use the shell"
		return
	case m.f.Kind == resolve.Whole && m.choice < 0:
		a.msg = "Choose a version first"
		return
	case m.f.Session != nil && m.f.Session.Open() > 0:
		n := m.f.Session.Open()
		a.toOpen(m.cur, 1)
		a.msg = "Not yet: " + plural(n, "conflict is", "conflicts are") + " undecided"
		return
	}
	a.run("Marking the file resolved", func() error { return m.f.Resolve(m.choice) }, func(err error) {
		if err != nil {
			a.failed(err)
			return
		}
		ps := a.conflicted()
		i := slices.Index(ps, m.f.Path)
		if i >= 0 {
			ps = slices.Delete(ps, i, i+1)
		}
		if len(ps) == 0 {
			a.closeMerge(resolve.Next(a.repo, m.f.Stash))
			return
		}
		note := m.f.Path + " is resolved. " + plural(len(ps), "conflicted file remains", "conflicted files remain")
		a.closeMerge(note)
		a.resolveFile(ps[max(0, i)%len(ps)], note)
	})
}

func (a *App) nextConflicted(n int) {
	ps := a.conflicted()
	i := slices.Index(ps, a.mg.f.Path) + n
	if i < 0 || i >= len(ps) {
		a.msg = map[int]string{1: "This is the last conflicted file", -1: "This is the first conflicted file"}[n]
		return
	}
	a.leave(func() {
		a.mg = nil
		a.resolveFile(ps[i], "")
	})
}

// step applies a decision to the conflict at the current line.
func (a *App) step(k merge.Kind, side int) {
	m := a.mg
	i := m.part()
	if i < 0 {
		a.msg = "Move to a conflict first. n goes to the next undecided one"
		return
	}
	a.apply(merge.Step{Kind: k, At: i, Side: side})
}

func (a *App) apply(x merge.Step) {
	m := a.mg
	do := func(sure bool) error {
		if err := m.f.Session.Do(x, sure); err != nil {
			return err
		}
		a.decided(x.At)
		return nil
	}
	err := do(false)
	if errors.Is(err, merge.ErrEdited) {
		a.ask = &prompt{text: "This replaces text that you edited by hand. Enter replaces it, Esc keeps it", yes: func() { do(true) }}
	} else if err != nil {
		a.msg = sentence(err.Error())
	}
}

func sentence(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// decided keeps the draft and puts the current line on a conflict's header.
func (a *App) decided(part int) {
	m := a.mg
	if err := m.f.Keep(); err != nil && !m.drafted {
		m.drafted = true
		a.msg = "Unsaved decisions would not survive a crash: " + err.Error()
	}
	row := m.cur - m.top
	m.build(a)
	for _, y := range m.heads {
		if int(m.rows[y].part) == part {
			m.cur = int(y)
			m.top = m.cur - row
			break
		}
	}
	m.pick = -1
	a.show()
}

func (a *App) undo(ok bool, none string, was []merge.Part) {
	if !ok {
		a.msg = none
		return
	}
	now := a.mg.f.Session.Parts()
	i := 0
	for i < len(now)-1 && i < len(was) && now[i].State == was[i].State && now[i].Text == was[i].Text && slices.Equal(now[i].Take, was[i].Take) {
		i++
	}
	a.decided(i)
}

// part gives the conflict at the current line, or -1.
func (m *merging) part() int {
	if m.cur >= len(m.rows) {
		return -1
	}
	i := int(m.rows[m.cur].part)
	if m.built[i].State == merge.Plain {
		return -1
	}
	return i
}

// near gives the number of the conflict at or after the current line, or of the
// last one. It is -1 if there are none.
func (m *merging) near() int {
	for k := len(m.heads) - 1; k >= 0; k-- {
		if int(m.heads[k]) <= m.cur && (k == len(m.heads)-1 || m.part() == int(m.rows[m.heads[k]].part)) {
			return k
		}
	}
	for k, y := range m.heads {
		if int(y) > m.cur {
			return k
		}
	}
	return len(m.heads) - 1
}

// toOpen moves to an undecided conflict from row y on, and starts again at the
// other end if there is none.
func (a *App) toOpen(y, dir int) {
	m := a.mg
	if m.f.Session == nil {
		return
	}
	m.build(a)
	n := len(m.heads)
	first := -1
	for k := range m.heads {
		if dir < 0 {
			k = n - 1 - k
		}
		h := int(m.heads[k])
		if !m.built[m.rows[h].part].State.Open() {
			continue
		}
		if first < 0 {
			first = h
		}
		if dir > 0 && h >= y || dir < 0 && h <= y {
			first = h
			break
		}
	}
	if first < 0 {
		if n > 0 && y > 0 {
			a.msg = "Nothing is undecided. W marks the file resolved"
		}
		return
	}
	m.cur, m.sides = first, 0
	if h := a.mergeBody(); m.cur < m.top+1 || m.cur >= m.top+h*2/3 {
		m.top = m.cur - h/4
	}
	a.show()
}

// show keeps the current line on the screen.
func (a *App) show() {
	m := a.mg
	h := a.mergeBody()
	m.cur = max(0, min(m.cur, len(m.rows)-1))
	m.top = max(min(m.top, m.cur, len(m.rows)-h), m.cur-h+1, 0)
}

func (a *App) mergeMove(y int) {
	was := a.mg.near()
	a.mg.cur = y
	a.show()
	if a.mg.near() != was {
		a.mg.sides = 0
	}
}

func (a *App) mergeKey(k string) {
	m := a.mg
	if a.busy != "" {
		a.msg = "Please wait"
		return
	}
	switch k {
	case "q":
		a.leave(func() { a.closeMerge("") })
		return
	case "?":
		a.help, a.helpTop = true, 0
		return
	case "]":
		a.nextConflicted(1)
		return
	case "[":
		a.nextConflicted(-1)
		return
	case "W":
		a.finish()
		return
	case "w":
		a.save(nil)
		return
	case "r":
		a.run("Checking", m.f.Check, func(err error) {
			a.msg = "Nothing changed outside inloop"
			if err != nil {
				a.msg = sentence(err.Error()) + ". Your decisions are kept"
			}
		})
		return
	case "t":
		a.common(k)
		m.colour(a)
		return
	case "T":
		a.common(k)
		return
	}
	if m.f.Session == nil {
		c := map[string]int{",": 0, ".": 1, "0": 2}
		if i, ok := c[k]; ok && m.f.Options[i] != nil {
			m.choice = i
			a.msg = "W marks the file resolved with this choice"
		}
		return
	}
	s, h := m.f.Session, a.mergeBody()
	switch k {
	case "ctrl+n", "down":
		a.mergeMove(m.cur + 1)
	case "ctrl+p", "up":
		a.mergeMove(max(0, m.cur-1))
	case "ctrl+v", "pgdown":
		m.top += h - 2
		a.mergeMove(m.cur + h - 2)
	case "esc v", "pgup":
		m.top -= h - 2
		a.mergeMove(m.cur - h + 2)
	case "esc <", "home":
		a.mergeMove(0)
	case "esc >", "end":
		a.mergeMove(len(m.rows) - 1)
	case "ctrl+b", "left":
		m.pane = max(0, m.pane-1)
	case "ctrl+f", "right":
		m.pane = min(2, m.pane+1)
	case "{":
		m.sides = max(0, m.sides-3)
	case "}":
		m.sides += 3 // drawing limits it
	case "n":
		a.toOpen(m.cur+1, 1)
	case "p":
		a.toOpen(m.cur-1, -1)
	case ",":
		a.step(merge.Only, merge.Left)
	case ".":
		a.step(merge.Only, merge.Right)
	case "<":
		a.step(merge.Add, merge.Left)
	case ">":
		a.step(merge.Add, merge.Right)
	case "0":
		a.step(merge.Orig, 0)
	case "x":
		a.step(merge.Swap, 0)
	case "i":
		a.step(merge.Confirm, 0)
	case "u":
		was := s.Parts()
		a.undo(s.Undo(), "There is nothing to undo", was)
	case "U":
		was := s.Parts()
		a.undo(s.Redo(), "There is nothing to redo", was)
	case "A":
		a.ask = &prompt{text: "Start this file again with all of git's conflicts? inloop keeps a backup. Enter starts again, Esc stays", yes: func() {
			if err := m.f.Restart(); err != nil {
				a.msg = sentence(err.Error())
				return
			}
			a.msg = "Started again. u undoes this, and ? shows where the backup is"
			a.decided(0)
			a.toOpen(0, 1)
		}}
	case "o", "esc enter":
		a.correct()
	case "m":
		m.pick = m.cur
		a.msg = "Selecting. Move to extend, y to copy, Ctrl+G to stop"
	case "y", "esc w":
		a.mergeCopy()
	case "Y":
		a.copy(m.f.Path, "Copied the path")
	case "b", "1", "2", "3", "f", "s", "v", "/", "ctrl+s", "ctrl+r":
		a.msg = "This key works in the diff view. q goes back"
	}
}

func (a *App) mergeCopy() {
	m := a.mg
	from, to := m.cur, m.cur
	if m.pick >= 0 {
		from, to = min(m.pick, m.cur), max(m.pick, m.cur)
	}
	var b strings.Builder
	n := 0
	last := int32(noLine)
	for _, r := range m.rows[from : to+1] {
		if l := r.l[m.pane]; !r.head && l >= 0 && l != last {
			b.WriteString(m.text[m.pane].text.Original(l))
			last = l
			n++
		}
	}
	if n == 0 {
		a.msg = "There is no text to copy here"
		return
	}
	s := b.String()
	if m.pick < 0 {
		s = strings.TrimRight(s, "\r\n")
	}
	m.pick = -1
	a.copy(s, "Copied "+plural(n, "line", "lines")+" of "+[]string{"the left side", "the result", "the right side"}[m.pane])
}

// correct opens a private copy of the result in the user's editor.
func (a *App) correct() {
	m := a.mg
	if m.copy != "" {
		if s, err := m.f.Edited(m.copy); err == nil && s != m.copied { // saved after the editor's command returned
			a.takeEdit(s)
			return
		}
		a.store().Forget(m.copy)
		m.copy = ""
	}
	text := m.f.Session.Text()
	line := 1
	if m.cur < len(m.rows) { // the lines that the result has before this part
		p := m.rows[m.cur].part
		for _, x := range m.built[:p] {
			line += strings.Count(x.Text, "\n")
		}
		if r := m.rows[m.cur]; !r.head && r.l[1] >= 0 {
			y := m.cur
			for y > 0 && m.rows[y-1].part == p && !m.rows[y-1].head {
				y--
			}
			if f := m.rows[y].l[1]; f >= 0 {
				line += int(r.l[1] - f)
			}
		}
	}
	p, err := a.store().Copy(m.f.Path, text)
	if err != nil {
		a.msg = "Could not make a copy for the editor: " + err.Error()
		return
	}
	m.copy, m.copied = p, text
	var editor string
	a.run("Opening the editor", func() error { editor = a.repo.Editor(); return nil }, func(error) {
		began := time.Now()
		a.Edit = &Edit{Command: editor, Path: p, Line: line, Wait: true}
		a.after = func(note string, err error) { a.corrected(note, err, time.Since(began) < quick) }
	})
}

func (a *App) corrected(note string, err error, fast bool) {
	m := a.mg
	s, bad := m.f.Edited(m.copy)
	switch {
	case err != nil:
		a.msg = "The editor failed, so the result is unchanged: " + err.Error()
	case bad != nil:
		a.msg = "The result is unchanged: " + bad.Error()
	case s != m.copied:
		a.takeEdit(s)
		return
	case fast: // it may still be open in another window
		a.msg = "The editor returned at once. If it is still open, save there, and then press o here to load the text"
		return
	default:
		a.msg = note
		if note == "" {
			a.msg = "Nothing was changed"
		}
	}
	a.store().Forget(m.copy)
	m.copy = ""
}

func (a *App) takeEdit(s string) {
	m := a.mg
	a.store().Forget(m.copy)
	m.copy = ""
	line := m.resultLine()
	if err := m.f.Session.Do(merge.Step{Kind: merge.Edit, Text: s}, true); err != nil {
		a.msg = err.Error()
		return
	}
	a.msg = "The correction is in the result. The file changes when you save"
	a.decided(-1)
	m.toLine(line)
	a.show()
	n := 0
	for _, y := range m.heads {
		p := m.built[m.rows[y].part]
		n++
		if p.State == merge.Vanished || p.State == merge.Damaged {
			m.cur = int(y)
			a.show()
			a.msg = fmt.Sprintf("Conflict %d is no longer in the text. i confirms that it is decided", n)
			if p.State == merge.Damaged {
				a.msg = "This marker belongs to no complete conflict. o corrects it, i keeps it as ordinary text"
			}
			return
		}
	}
}

// resultLine and toLine keep the reader's place when the parts change.
func (m *merging) resultLine() int32 {
	for y := m.cur; y >= 0; y-- {
		if y < len(m.rows) && m.rows[y].l[1] >= 0 {
			return m.rows[y].l[1]
		}
	}
	return 0
}

func (m *merging) toLine(l int32) {
	for y := range m.rows {
		if m.rows[y].l[1] >= l {
			m.cur = y
			return
		}
	}
}

// panes gives the start and width of each text. With the sides above the
// result, the result has the whole width.
func (a *App) panes() (x, w [3]int) {
	all := a.W - 1
	if a.W >= threeWide {
		p := (all - 2) / 3
		return [3]int{0, p + 1, all - p}, [3]int{p, all - 2*p - 2, p}
	}
	p := (all - 1) / 2
	return [3]int{0, 0, p + 1}, [3]int{p, all, all - p - 1}
}

const (
	mergeGutter = 8 // number and sign, in the result
	sideGutter  = 2 // only a sign
)

func (a *App) paneCols(i int) int {
	_, w := a.panes()
	if i == 1 {
		return max(8, w[1]-mergeGutter)
	}
	return max(8, w[i]-sideGutter)
}

// mergeSides is how many rows the sides take above the result, without titles.
func (a *App) mergeSides() int {
	if a.W >= threeWide || a.mg.f.Session == nil {
		return 0
	}
	return max(3, min((a.body()-2)*2/5, a.mg.tall))
}

// mergeBody is how many rows of m.rows fit on the screen.
func (a *App) mergeBody() int {
	n := a.body() - 1 // titles
	if s := a.mergeSides(); s > 0 {
		n -= s + 1
	}
	return max(1, n)
}

func sideText(p *merge.Part, i int) string {
	switch {
	case i == 1 && p.State == merge.Undecided:
		return ""
	case i == 1 || p.C == nil || p.State == merge.Ordinary:
		return p.Text
	}
	return p.C.Side[i/2]
}

// build lays the file out again if the parts or the width have changed.
func (m *merging) build(a *App) {
	ps := m.f.Session.Parts()
	if a.W == m.width && len(ps) == len(m.built) && (len(ps) == 0 || &ps[0] == &m.built[0]) {
		return
	}
	resized := a.W != m.width && m.width != 0
	line := m.resultLine()
	m.width, m.built = a.W, ps
	from := &m.first
	*from = [3][]int32{}
	for i := range m.text {
		var b strings.Builder
		n := int32(0)
		for k := range ps {
			from[i] = append(from[i], n)
			s := sideText(&ps[k], i)
			b.WriteString(s)
			n += int32(strings.Count(s, "\n"))
			if s != "" && !strings.HasSuffix(s, "\n") {
				n++
			}
		}
		from[i] = append(from[i], n)
		if t := m.text[i]; t == nil || t.text.Buf != b.String() {
			m.text[i] = &file{File: &doc.File{Path: m.f.Path}, text: doc.Plain(b.String()), loaded: true}
		}
	}
	three := a.W >= threeWide
	cols := [3]int{a.paneCols(0), a.paneCols(1), a.paneCols(2)}
	m.tall = 0
	for k := range ps {
		for _, i := range []int{0, 2} {
			if ps[k].State == merge.Plain || three {
				continue
			}
			n := 0
			for l := from[i][k]; l < from[i][k+1] && n < a.H; l++ {
				n += int(height(m.text[i].text, l, cols[i]))
			}
			m.tall = max(m.tall, n)
		}
	}
	m.rows, m.heads = m.rows[:0], m.heads[:0]
	for k := range ps {
		if ps[k].State != merge.Plain {
			m.heads = append(m.heads, int32(len(m.rows)))
			m.rows = append(m.rows, mrow{part: int32(k), head: true, l: [3]int32{noLine, noLine, noLine}})
		}
		n := from[1][k+1] - from[1][k]
		if three {
			n = max(n, from[0][k+1]-from[0][k], from[2][k+1]-from[2][k])
		}
		for j := range n {
			r := mrow{part: int32(k), l: [3]int32{noLine, noLine, noLine}}
			h := int32(1)
			for i := range r.l {
				if l := from[i][k] + j; (three || i == 1) && l < from[i][k+1] {
					r.l[i] = l
					h = max(h, height(m.text[i].text, l, cols[i]))
				}
			}
			for r.in = 0; r.in < h; r.in++ {
				m.rows = append(m.rows, r)
			}
		}
	}
	if resized {
		m.toLine(line)
		m.top = m.cur - a.mergeBody()/3
	}
	m.colour(a)
}

// colour asks for the colours of the three texts.
func (m *merging) colour(a *App) {
	e := a.engine
	for i, f := range m.text {
		if f == nil || f.colours[e] != nil || f.colouring[e] {
			continue
		}
		f.colouring[e] = true
		same := (*file)(nil) // plain parts often make two texts equal
		for _, g := range m.text[:i] {
			if g.text.Buf == f.text.Buf {
				same = g
			}
		}
		if same != nil {
			m.text[i] = same
			continue
		}
		t, path := f.text, f.Path
		job := func(c *colour.Colourer) {
			r := c.Colour(e, path, t)
			a.post(func() { f.colouring[e], f.colours[e] = false, &r })
		}
		select {
		case a.paint <- job:
		default:
			f.colouring[e] = false // busy: it stays plain until the next change
		}
	}
}

func (m *merging) colouring(e colour.Engine) bool {
	return slices.ContainsFunc(m.text[:], func(f *file) bool { return f != nil && f.colouring[e] })
}

func (a *App) mergeMouse(x, y int, b string) {
	m := a.mg
	first := a.y0() + 1
	if s := a.mergeSides(); s > 0 {
		first += s + 1
	}
	switch b {
	case "up", "down":
		n := map[string]int{"up": -3, "down": 3}[b]
		switch {
		case a.help:
			a.helpTop += n / 3
		case m.f.Session == nil:
		case y < first-1 && a.mergeSides() > 0:
			m.sides = max(0, m.sides+n)
		default:
			h := a.mergeBody()
			m.top = max(0, min(m.top+n, len(m.rows)-h))
			a.mergeMove(max(m.top, min(m.cur, m.top+h-1)))
		}
		return
	case "drag":
		if a.selecting && y >= first && m.f.Session != nil {
			if m.pick < 0 {
				m.pick = m.cur
			}
			m.cur = m.top + y - first
			a.show()
		}
		return
	case "release":
		a.selecting = false
		return
	}
	a.msg = ""
	if a.dismiss() {
		return
	}
	m.pick = -1
	for _, h := range m.hits {
		if y == h.y && x >= h.x0 && x < h.x1 {
			if h.y >= first && m.f.Session != nil { // a button of that conflict
				m.cur = m.top + y - first
			}
			a.mergeKey(h.key)
			return
		}
	}
	if m.f.Session == nil || y < first || y >= a.H-1 {
		return
	}
	px, pw := a.panes()
	if a.W >= threeWide {
		for i := range px {
			if x >= px[i] && x < px[i]+pw[i] {
				m.pane = i
			}
		}
	}
	a.mergeMove(m.top + y - first)
	a.selecting = true
}
