package view

import (
	"fmt"

	"github.com/clipperhouse/displaywidth"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/merge"
	"github.com/psurti/inloop/internal/resolve"
)

// name is a side's name, shortened for buttons and titles.
func (m *merging) name(i, room int) string {
	s := doc.Clean(m.f.Name[i])
	if displaywidth.String(s) <= room {
		return s
	}
	out, w := "", 0
	doc.Walk(s, 0, 0, func(_ int, p string, n int, _ bool) bool {
		if w+n >= room {
			return false
		}
		out += p
		w += n
		return true
	})
	return out + "\u2026"
}

func (a *App) button(f *Frame, x, y, end int, key, label string, st Style) int {
	k := st
	k.FG, k.Bold = fgAccent, true
	at := x
	x = f.text(x, y, end, key, k)
	k.Bold = false
	x = f.text(x+1, y, end, label, k)
	a.mg.hits = append(a.mg.hits, hit{at, min(x, end), y, key})
	return x + 3
}

func (a *App) drawMerge(f *Frame) {
	m := a.mg
	m.hits = m.hits[:0]
	a.drawMergeTop(f)
	if m.f.Session == nil {
		a.drawWhole(f)
		return
	}
	m.build(a)
	a.show()
	y := a.y0()
	px, pw := a.panes()
	title := Style{FG: fgText, BG: bgPanel, Bold: true}
	pane := func(i, y int, s string) {
		st := title
		if i == m.pane {
			st.BG, st.Mark = bgSel, Current
		}
		f.fill(px[i], y, pw[i], st)
		f.text(px[i]+1, y, px[i]+pw[i], s, st)
	}
	open := m.f.Session.Open()
	result := "Result  "
	if open == 0 {
		result += "nothing is undecided"
	} else {
		result += fmt.Sprintf("%d of %d undecided", open, len(m.heads))
	}
	if m.f.Session.Unsaved() {
		result += "  not saved"
	}
	f.fill(0, y, a.W, title)
	pane(0, y, m.name(0, pw[0]-2))
	pane(2, y, m.name(1, pw[2]-2))
	if n := a.mergeSides(); n > 0 {
		a.drawSides(f, y+1, n)
		y += n + 1
	}
	pane(1, y, result)
	y++
	h := a.mergeBody()
	from, to := -1, -1
	if m.pick >= 0 {
		from, to = min(m.pick, m.cur), max(m.pick, m.cur)
	}
	k := 0
	for i := 0; i < h && m.top+i < len(m.rows); i++ {
		r := &m.rows[m.top+i]
		at := m.top + i
		c := look{cur: at == m.cur, pick: at >= from && at <= to}
		if r.head {
			for k < len(m.heads)-1 && int(m.heads[k]) < at {
				k++
			}
			a.drawConflictHead(f, y+i, k, c)
			continue
		}
		p := &m.built[r.part]
		if a.W >= threeWide {
			for s := range 3 {
				a.drawPane(f, px[s], y+i, pw[s], s, p, r, c)
				if s > 0 {
					f.put(px[s]-1, y+i, "\u2502", 1, false, Style{FG: bgSel, BG: bgMain})
				}
			}
		} else {
			a.drawPane(f, px[1], y+i, pw[1], 1, p, r, c)
		}
	}
	a.drawMergeBar(f, y, h)
}

func (a *App) drawMergeTop(f *Frame) {
	m := a.mg
	f.fill(0, 0, a.W, stPanel)
	end := a.W - 1
	if m.f.Kind != resolve.Shell {
		at := a.W - 21
		if m.f.Session != nil {
			at = a.W - 41
			a.button(f, at, 0, a.W, "w", "Save progress", stPanel)
			a.button(f, at+20, 0, a.W, "W", "Mark resolved", stPanel)
		} else {
			a.button(f, at, 0, a.W, "W", "Mark resolved", stPanel)
		}
		end = at - 2
	}
	x := f.text(1, 0, end, "Resolving", stMuted)
	x = f.text(x+1, 0, end, m.f.Path, Style{FG: fgText, BG: bgPanel, Bold: true})
	if n := len(a.conflicted()); n > 1 {
		f.text(x+2, 0, end, fmt.Sprintf("%d conflicted files", n), stMuted)
	}
	if a.y0() == 2 {
		a.drawOperation(f)
	}
}

// buttons lists what can be done with a conflict now.
func (m *merging) buttons(p *merge.Part, room int) (out [][2]string) {
	add := func(k, l string) { out = append(out, [2]string{k, l}) }
	if p.State == merge.Damaged {
		add("o", "Correct in the editor")
		add("i", "Keep as ordinary text")
		return
	}
	if p.C == nil {
		return
	}
	if p.State == merge.Vanished {
		add("i", "Confirm")
	}
	one := -1
	if p.State == merge.Taken && len(p.Take) == 1 {
		one = p.Take[0]
	}
	if one != 0 {
		add(",", "Take "+m.name(0, room))
	}
	if one != 1 {
		add(".", "Take "+m.name(1, room))
	}
	switch {
	case one == 0:
		add(">", "Add "+m.name(1, room))
	case one == 1:
		add("<", "Add "+m.name(0, room))
	case p.State == merge.Taken:
		add("x", "Swap")
	}
	if p.C.HasOrig && p.State != merge.Original {
		add("0", "Original")
	}
	if p.State == merge.Undecided && !p.C.Git {
		add("i", "Keep as ordinary text")
	}
	return
}

func (m *merging) state(p *merge.Part, room int) string {
	switch p.State {
	case merge.Undecided:
		return "undecided"
	case merge.Damaged:
		return "a marker without a complete conflict"
	case merge.Vanished:
		return "no longer in the text, to be confirmed"
	case merge.Original:
		return "original"
	case merge.Ordinary:
		return "kept as ordinary text"
	case merge.Edited:
		return "edited by hand"
	}
	if len(p.Take) == 2 {
		return m.name(p.Take[0], room) + ", then " + m.name(p.Take[1], room)
	}
	return m.name(p.Take[0], room)
}

func (a *App) drawConflictHead(f *Frame, y, k int, c look) {
	m := a.mg
	p := &m.built[m.rows[m.heads[k]].part]
	st := Style{FG: fgText, BG: bgMarker, Bold: true}
	if p.State.Open() {
		st.FG = fgWarn
	}
	if c.cur {
		st.BG, st.Mark = bgSel, Current
	}
	if c.pick {
		st.BG, st.Mark = bgPick, Current
	}
	f.fill(0, y, a.W-1, st)
	room := max(8, min(28, a.W/7))
	sign := "\u2713"
	if p.State.Open() {
		sign = "?"
	}
	x := f.text(1, y, a.W-1, fmt.Sprintf("%s Conflict %d of %d: %s", sign, k+1, len(m.heads), m.state(p, room)), st)
	x += 3
	st.Bold = false
	for _, b := range m.buttons(p, room) {
		if x+displaywidth.String(b[1])+2 >= a.W-1 {
			break
		}
		x = a.button(f, x, y, a.W-1, b[0], b[1], st)
	}
}

// tint gives a line of a conflict its colours. off is its line in the part.
func (m *merging) tint(p *merge.Part, i int, off int32) (Style, Role, string) {
	st := Style{FG: fgText, BG: bgMain}
	sides := [2]struct {
		bg, cur Role
		sign    string
	}{{bgOurs, bgOursCur, "<"}, {bgTheirs, bgTheirsCur, ">"}}
	if p.State == merge.Plain || p.State == merge.Ordinary {
		return st, bgCur, " "
	}
	if i != 1 && p.C != nil {
		s := sides[i/2]
		used := p.State == merge.Undecided || p.State == merge.Vanished
		for _, t := range p.Take {
			used = used || t == i/2 && p.State != merge.Original
		}
		if !used {
			return Style{FG: fgMuted, BG: bgBlank}, bgCur, " "
		}
		st.BG = s.bg
		return st, s.cur, s.sign
	}
	switch p.State {
	case merge.Taken:
		s := sides[p.Take[0]]
		if len(p.Take) == 2 && off >= int32(len(doc.Plain(p.C.Side[p.Take[0]]).Lines)) {
			s = sides[p.Take[1]]
		}
		st.BG = s.bg
		return st, s.cur, s.sign
	case merge.Original:
		st.BG = bgPanel
		return st, bgCur, "|"
	case merge.Edited:
		st.BG = bgAdd
		return st, bgAddCur, "*"
	}
	st.BG = bgMarker
	return st, bgSel, "!"
}

func (a *App) drawPane(f *Frame, x, y, w, i int, p *merge.Part, r *mrow, c look) {
	m := a.mg
	mine := i == m.pane
	l := r.l[i]
	if l < 0 {
		st := Style{FG: fgMuted, BG: bgBlank}
		if i == 1 && p.State == merge.Undecided {
			st.BG = bgMarker
		}
		light(&st, look{cur: c.cur, pick: c.pick && mine})
		f.fill(x, y, w, st)
		return
	}
	st, cur, sign := m.tint(p, i, l-m.first[i][r.part])
	if c.cur {
		st.BG = cur
		if mine {
			st.Mark = Current
		}
	}
	if c.pick && mine {
		st.BG, st.Mark = bgPick, Current
	}
	f.fill(x, y, w, st)
	n := st
	n.FG = fgMuted
	gutter := sideGutter
	if i == 1 {
		gutter = mergeGutter
	}
	if r.in == 0 {
		if i == 1 {
			f.text(x, y, x+6, fmt.Sprintf("%5d", l+1), n)
			f.text(x+6, y, x+7, sign, n)
		} else {
			f.text(x, y, x+1, sign, n)
		}
	}
	a.drawCode(f, x+gutter, y, a.paneCols(i), m.text[i], &vrow{unit: l, a: l, b: l}, l, 1, int(r.in), st)
}

func (a *App) drawSides(f *Frame, y, n int) {
	m := a.mg
	px, pw := a.panes()
	k := m.near()
	for i := range n {
		f.fill(0, y+i, a.W, Style{FG: fgText, BG: bgMain})
		f.put(px[2]-1, y+i, "\u2502", 1, false, Style{FG: bgSel, BG: bgMain})
	}
	if k < 0 {
		return
	}
	part := int(m.rows[m.heads[k]].part)
	p := &m.built[part]
	if p.C == nil {
		f.text(1, y, a.W, "This marker belongs to no complete conflict", Style{FG: fgMuted, BG: bgMain})
		return
	}
	type row struct{ l, in int32 }
	var rows [2][]row
	for s, i := range []int{0, 2} {
		t := m.text[i].text
		for l := m.first[i][part]; l < m.first[i][part+1]; l++ {
			for in := range height(t, l, a.paneCols(i)) {
				rows[s] = append(rows[s], row{l, in})
			}
		}
	}
	most := max(len(rows[0]), len(rows[1]))
	show := n
	if most > n {
		show--
	}
	m.sides = max(0, min(m.sides, most-show))
	for s, i := range []int{0, 2} {
		for j := 0; j < show; j++ {
			r := mrow{part: int32(part), l: [3]int32{noLine, noLine, noLine}}
			if m.sides+j < len(rows[s]) {
				x := rows[s][m.sides+j]
				r.l[i], r.in = x.l, x.in
			} else if m.sides+j >= most {
				break
			}
			a.drawPane(f, px[i], y+j, pw[i], i, p, &r, look{})
		}
	}
	if most > n {
		s := fmt.Sprintf(" Conflict %d: rows %d to %d of %d.  } and { show more", k+1, m.sides+1, m.sides+show, most)
		f.fill(0, y+n-1, a.W, stMuted)
		f.text(0, y+n-1, a.W, s, stMuted)
	}
}

func (a *App) drawMergeBar(f *Frame, y, h int) {
	m := a.mg
	tot := max(len(m.rows), 1)
	marks := map[int]bool{}
	for _, r := range m.heads {
		if m.built[m.rows[r].part].State.Open() {
			marks[min(h-1, int(r)*h/max(tot, h))] = true
		}
	}
	for i := range h {
		st := Style{FG: fgWarn, BG: bgPanel}
		if tot > h && i >= m.top*h/tot && i <= (m.top+h)*h/tot {
			st.BG, st.Mark = bgSel, Current
		}
		s := " "
		if marks[i] {
			s = "\u2590"
		}
		f.put(a.W-1, y+i, s, 1, false, st)
	}
}

// drawWhole shows a conflict that has no lines to merge.
func (a *App) drawWhole(f *Frame) {
	m := a.mg
	st := Style{FG: fgText, BG: bgMain}
	y := a.y0() + 1
	line := func(s string, st Style) {
		for _, c := range wrapText(s, a.W-4) {
			if y < a.H-1 {
				f.text(2, y, a.W-1, c, st)
			}
			y++
		}
	}
	for i, s := range m.f.Facts {
		s2 := st
		if i == 0 {
			s2.FG = fgWarn
		}
		line(s, s2)
	}
	y++
	for i, k := range []string{",", ".", "0"} {
		o := m.f.Options[i]
		if o == nil || y >= a.H-1 {
			continue
		}
		s2 := Style{FG: fgText, BG: bgPanel}
		mark := "  "
		if m.choice == i {
			s2.BG, s2.Mark, s2.Bold, mark = bgSel, Current, true, "\u2713 "
		}
		f.fill(2, y, a.W-4, s2)
		x := f.text(3, y, a.W-3, mark, s2)
		a.button(f, x, y, a.W-3, k, o.Text, s2)
		y += 2
	}
	if m.f.Kind == resolve.Whole {
		line("W marks the file resolved. Until then nothing changes.", Style{FG: fgMuted, BG: bgMain})
	}
}

// wrapText breaks a notice between words.
func wrapText(s string, w int) (out []string) {
	line, n := "", 0
	word, wn := "", 0
	put := func() {
		if n+wn > w && n > 0 {
			out = append(out, line)
			line, n = "", 0
		}
		line, n = line+word, n+wn
		word, wn = "", 0
	}
	doc.Walk(s, 0, 0, func(_ int, p string, k int, _ bool) bool {
		word, wn = word+p, wn+k
		if p == " " || wn >= w {
			put()
		}
		return true
	})
	put()
	return append(out, line)
}

func (a *App) mergeHelp() []help {
	h := []help{
		{",  .", "take the left, the right side alone"}, {"<  >", "add the left, the right side"},
		{"x  0", "swap the order, take the original"}, {"n  p", "next, previous undecided conflict"},
		{"u  U", "undo, redo"}, {"o  Esc Enter", "correct the result in your editor"},
		{"i", "confirm what inloop is not sure about"},
		{"w", "save progress, without staging"}, {"W", "mark the file resolved, and stage it"},
		{"A", "start this file again"}, {"]  [", "next, previous conflicted file"},
		{"}  {", "scroll the sides above the result"},
		{"Left  Right, Ctrl+B Ctrl+F", "which text y copies"}, {"m, or drag", "start selecting lines"}, {"y  Esc w", "copy the selected lines"},
		{"Y", "copy the path"}, {"t", "colours: tree-sitter or TextMate"}, {"T", "theme: dark, light or reader"}, {"r", "check for changes outside inloop"},
		{"q  Ctrl+G", "back to the diff view"},
	}
	if st := a.store(); st != nil {
		h = append(h, help{"", ""}, help{"", "Files as they were before inloop changed them, for 14 days:"}, help{"", tilde(st.Backups())})
	}
	return h
}
