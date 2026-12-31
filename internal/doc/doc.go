// Package doc describes changed files and their text. It runs no commands and
// knows nothing about the screen.
package doc

import (
	"fmt"
	"strings"
	"time"
)

// Group says where a changed file belongs.
type Group uint8

const (
	InCommit Group = iota
	Conflicted
	Staged
	Unstaged
	Untracked
)

func (g Group) String() string {
	return [...]string{"", "Conflicted", "Staged", "Unstaged", "Untracked"}[g]
}

// Version is one state of a file. A conflicted file has up to three.
type Version struct {
	Name string // old, new, base, ours or theirs
	ID   string // git's identifier, or "" for a working file
	Mode string // git's mode, or "" if this version does not exist
	Size int64
}

func (v Version) Exists() bool { return v.Mode != "" && v.Mode != "000000" }

// File is what git's lists say about a changed file.
type File struct {
	Path, OldPath  string
	Group          Group
	Status         byte   // git's letter: A D M R C T, U conflicted, ? untracked
	Conflict       string // git's two-letter code for a conflicted file
	Marker         int    // length of a conflict marker
	Versions       []Version
	Added, Removed int
	Counted        bool // false if git gave no counts, or an untracked file has not been read
	Binary         bool
	Order          int       // position in git's list, in which git also gives the texts
	Edited         time.Time // when a file of the uncommitted changes was last modified, or zero if it is not there
}

// MaxSize is the largest version that is loaded without being asked for.
const MaxSize = 5 << 20

func (f *File) version(name string) Version {
	for _, v := range f.Versions {
		if v.Name == name {
			return v
		}
	}
	return Version{Name: name}
}

func (f *File) Old() Version { return f.version("old") }
func (f *File) New() Version { return f.version("new") }

func (f *File) TooLarge() bool {
	for _, v := range f.Versions {
		if v.Size > MaxSize {
			return true
		}
	}
	return false
}

// Size gives a size in words.
func Size(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	case n == 1:
		return "1 byte"
	}
	return fmt.Sprintf("%d bytes", n)
}

// Sizes describes the old and new sizes.
func (f *File) Sizes() string {
	if len(f.Versions) == 1 && f.Versions[0].Name == "new" { // it is compared with nothing
		return Size(f.Versions[0].Size)
	}
	var p []string
	for _, v := range f.Versions {
		if v.Exists() {
			p = append(p, v.Name+" "+Size(v.Size))
		} else if v.Name == "old" || v.Name == "new" {
			p = append(p, "no "+v.Name+" version")
		}
	}
	return strings.Join(p, ", ")
}

var conflicts = map[string]string{
	"DD": "both deleted", "AU": "added by us", "UD": "deleted by them", "UA": "added by them",
	"DU": "deleted by us", "AA": "both added", "UU": "both modified",
}

// ConflictText is git's own description of the conflict.
func (f *File) ConflictText() string {
	if s := conflicts[f.Conflict]; s != "" {
		return s
	}
	return "unmerged"
}

func kind(mode string) string {
	switch mode {
	case "120000":
		return "symbolic link"
	case "160000":
		return "submodule"
	case "100755":
		return "executable file"
	}
	return "ordinary file"
}

// Facts lists what the lines of text do not show.
func (f *File) Facts() (s []string) {
	if f.Group == Conflicted {
		return []string{"Conflict: " + f.ConflictText() + ". R resolves it."}
	}
	o, n := f.Old(), f.New()
	switch {
	case o.Exists() && n.Exists() && o.Mode != n.Mode && kind(o.Mode) != kind(n.Mode):
		if o.Mode[:3] == "100" && n.Mode[:3] == "100" {
			s = append(s, "Permission changed: "+o.Mode+" ("+kind(o.Mode)+") to "+n.Mode+" ("+kind(n.Mode)+")")
		} else {
			s = append(s, "Changed from "+kind(o.Mode)+" to "+kind(n.Mode))
		}
	case o.Mode == "160000" || n.Mode == "160000":
		s = append(s, "Submodule. The lines show its old and new commit.")
	case o.Mode == "120000" || n.Mode == "120000":
		s = append(s, "Symbolic link. The lines show its old and new target.")
	}
	if f.Status == 'R' || f.Status == 'C' {
		w := map[byte]string{'R': "Renamed", 'C': "Copied"}[f.Status]
		w += " from " + f.OldPath
		if f.Added == 0 && f.Removed == 0 && !f.Binary {
			w += ". The content is unchanged."
		}
		s = append(s, w)
	}
	if f.Binary {
		s = append(s, "Binary file: "+f.Sizes())
	}
	return
}

// Line is one line of text. Unchanged lines are stored once for both sides.
type Line struct {
	Off, N, W uint32
	Simple    bool // printable ASCII only: one byte is one column
	NoEOL     bool // the text ends here without a newline
	CR        bool // ends in a carriage return, which N leaves out
}

// Unit pairs an old line with a new line. Either may be missing (-1).
type Unit struct {
	O, N   int32
	Change bool
}

// Section is what one unit of a conflicted file belongs to.
type Section uint8

const (
	NoSection Section = iota
	MarkerLine
	Ours
	Base
	Theirs
)

// Text is the complete old and new text of a file. It never changes after it
// is made, so background tasks may read it.
type Text struct {
	Buf          string
	Lines        []Line
	Units        []Unit
	Starts, Ends []int32 // units where each change starts, and one past its end
	Sections     []Section
	One          bool     // one column, compared with nothing
	Notes        []string // changes that the lines alone do not make clear
	count        [2][]int32
}

// Line gives the visible part of a line.
func (t *Text) Line(l int32) string {
	x := t.Lines[l]
	return t.Buf[x.Off : x.Off+x.N]
}

// Original gives a line as it was, including its ending.
func (t *Text) Original(l int32) string {
	x := t.Lines[l]
	n := x.N
	if x.CR {
		n++
	}
	s := t.Buf[x.Off : x.Off+n]
	if !x.NoEOL {
		s += "\n"
	}
	return s
}

func measure(s string, off uint32) Line {
	cr := strings.HasSuffix(s, "\r")
	if cr {
		s = s[:len(s)-1]
	}
	l := Line{Off: off, N: uint32(len(s)), Simple: true, CR: cr}
	for i := 0; i < len(s); i++ {
		if s[i] < ' ' || s[i] > '~' {
			l.Simple = false
			break
		}
	}
	if l.Simple {
		l.W = l.N
		return l
	}
	col := 0
	Walk(s, 0, 0, func(_ int, _ string, w int, _ bool) bool { col += w; return true })
	l.W = uint32(col)
	return l
}

// finish works out everything that follows from the lines and units.
func (t *Text) finish() {
	t.Starts, t.Ends, t.Notes = nil, nil, nil
	var last [2]int32
	last[0], last[1] = -1, -1
	n := [2]int32{}
	crlf, lf := 0, 0
	for i, u := range t.Units {
		if i%256 == 0 {
			t.count[0] = append(t.count[0], n[0])
			t.count[1] = append(t.count[1], n[1])
		}
		if u.O >= 0 {
			last[0] = u.O
			n[0]++
		}
		if u.N >= 0 {
			last[1] = u.N
			n[1]++
		}
		if u.Change && (i == 0 || !t.Units[i-1].Change) {
			t.Starts = append(t.Starts, int32(i))
		}
		if u.Change && (i+1 == len(t.Units) || !t.Units[i+1].Change) {
			t.Ends = append(t.Ends, int32(i+1))
		}
		if t.EndingOnly(int32(i)) {
			if o, w := t.Lines[u.O], t.Lines[u.N]; o.CR && !w.CR {
				lf++
			} else if !o.CR && w.CR {
				crlf++
			}
		}
	}
	lines := func(n int) string {
		if n == 1 {
			return "1 line"
		}
		return fmt.Sprintf("%d lines", n)
	}
	if lf > 0 {
		t.Notes = append(t.Notes, "Line ending changed from CRLF to LF on "+lines(lf))
	}
	if crlf > 0 {
		t.Notes = append(t.Notes, "Line ending changed from LF to CRLF on "+lines(crlf))
	}
	if last[0] >= 0 && last[1] >= 0 && last[0] != last[1] {
		if o, w := t.Lines[last[0]].NoEOL, t.Lines[last[1]].NoEOL; o && !w {
			t.Notes = append(t.Notes, "A newline was added at the end of the file")
		} else if !o && w {
			t.Notes = append(t.Notes, "The newline at the end of the file was removed")
		}
	}
}

// EndingOnly is true if a pair differs only in how its lines end.
func (t *Text) EndingOnly(u int32) bool {
	x := t.Units[u]
	return x.Change && x.O >= 0 && x.N >= 0 && x.O != x.N && t.Line(x.O) == t.Line(x.N)
}

func (u Unit) line(side int) int32 {
	if side == 0 {
		return u.O
	}
	return u.N
}

// Number gives a unit's line number on one side, counted from 1.
func (t *Text) Number(u int32, side int) int {
	n := t.count[side][u/256]
	for i := u / 256 * 256; i <= u; i++ {
		if t.Units[i].line(side) >= 0 {
			n++
		}
	}
	return int(n)
}

// Side lists the units that hold each line of one side, in order.
func (t *Text) Side(side int) []int32 {
	var s []int32
	for i, u := range t.Units {
		if u.line(side) >= 0 {
			s = append(s, int32(i))
		}
	}
	return s
}

// SideLines gives the text of one side, line by line.
func (t *Text) SideLines(side int) []string {
	var s []string
	for _, u := range t.Units {
		if l := u.line(side); l >= 0 {
			s = append(s, t.Line(l))
		}
	}
	return s
}

func split(buf string) (lines []Line) {
	for pos := 0; pos < len(buf); {
		i := strings.IndexByte(buf[pos:], '\n')
		no := i < 0
		if no {
			i = len(buf) - pos
		}
		l := measure(buf[pos:pos+i], uint32(pos))
		l.NoEOL = no
		lines = append(lines, l)
		pos += i + 1
	}
	return
}

// Plain makes text that is compared with nothing, such as a commit message.
func Plain(s string) *Text {
	t := &Text{Buf: s, Lines: split(s), One: true}
	for i := range t.Lines {
		t.Units = append(t.Units, Unit{int32(i), int32(i), false})
	}
	t.finish()
	return t
}

// Added makes the text of a new file.
func Added(s string) *Text {
	t := &Text{Buf: s, Lines: split(s)}
	for i := range t.Lines {
		t.Units = append(t.Units, Unit{-1, int32(i), true})
	}
	t.finish()
	return t
}

// Marked is Plain with some lines, counted from 0, that stand out as changes do.
func Marked(s string, lines []int) *Text {
	t := Plain(s)
	for _, l := range lines {
		t.Units[l].Change = true
	}
	t.count = [2][]int32{}
	t.finish()
	return t
}

// WithConflicts makes the text of a conflicted working file, and finds the
// sections that git marked.
func WithConflicts(s string, marker int) *Text {
	t := Plain(s)
	t.Sections = make([]Section, len(t.Units))
	is := func(i int, c byte) bool {
		l := t.Line(int32(i))
		n := 0
		for n < len(l) && l[n] == c {
			n++
		}
		return n == marker && (n == len(l) || l[n] == ' ')
	}
	for i := 0; i < len(t.Units); i++ {
		if !is(i, '<') {
			continue
		}
		// A section counts only if it is complete.
		mid, base, end := -1, -1, -1
		for j := i + 1; j < len(t.Units); j++ {
			if is(j, '<') {
				break
			}
			if mid < 0 && base < 0 && is(j, '|') {
				base = j
			} else if mid < 0 && is(j, '=') {
				mid = j
			} else if mid >= 0 && is(j, '>') {
				end = j
				break
			}
		}
		if end < 0 {
			continue
		}
		for j := i; j <= end; j++ {
			sec := Ours
			switch {
			case j == i || j == base || j == mid || j == end:
				sec = MarkerLine
			case j > mid:
				sec = Theirs
			case base >= 0 && j > base:
				sec = Base
			}
			t.Sections[j] = sec
			t.Units[j].Change = true
		}
		i = end
	}
	t.count = [2][]int32{}
	t.finish()
	return t
}
