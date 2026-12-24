package merge

import (
	"errors"
	"slices"
	"strings"
)

// Kind is what a step does.
type Kind string

const (
	Only    Kind = "only" // take one side and nothing else
	Add     Kind = "add"  // take one side as well
	Orig    Kind = "original"
	Swap    Kind = "swap"
	Confirm Kind = "confirm" // keep marker-like text, or accept a conflict that vanished
	Edit    Kind = "edit"
	Restart Kind = "restart"
)

// Step is one action. Repeating all steps gives the same result again, so a
// draft only has to hold the starting text and the steps.
type Step struct {
	Kind Kind
	At   int    `json:",omitempty"` // which part
	Side int    `json:",omitempty"`
	Text string `json:",omitempty"` // the complete text, for Edit and Restart
}

// ErrEdited asks the caller to warn that the user's own words would be lost.
var ErrEdited = errors.New("this conflict was edited by hand")

type Session struct {
	info  Info
	start string
	steps []Step
	hist  [][]Part // the state before the first step, and after each one
	at    int      // steps that apply now; later ones can be redone
	saved int      // steps that are in the working file, or -1
}

func New(text string, info Info) *Session {
	s := &Session{info: info, start: text}
	s.hist = [][]Part{s.fresh(text)}
	return s
}

func (s *Session) fresh(text string) []Part {
	n := Dividers(text, s.info.Marker)
	ps := s.info.parse(text, true, false)
	for _, p := range ps {
		if p.State == Undecided {
			n -= Dividers(p.Text, s.info.Marker)
		}
	}
	if n > s.info.Divider { // one of them is left over from a conflict
		ps = s.info.parse(text, true, true)
	}
	s.info.match(ps)
	return ps
}

// Parts is the present state. The caller must not change it.
func (s *Session) Parts() []Part { return s.hist[s.at] }

// Text is the result. Undecided conflicts keep their markers.
func (s *Session) Text() string { return join(s.Parts()) }

func join(ps []Part) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.Text)
	}
	return b.String()
}

// Open counts the parts that prevent marking the file resolved.
func (s *Session) Open() (n int) {
	for _, p := range s.Parts() {
		if p.State.Open() {
			n++
		}
	}
	return
}

// Unsaved is true if there are steps that the working file does not have.
func (s *Session) Unsaved() bool { return s.at != s.saved }

// Saved notes that the working file now holds the result.
func (s *Session) Saved() { s.saved = s.at }

func (s *Session) Undo() bool {
	if s.at == 0 {
		return false
	}
	s.at--
	return true
}

func (s *Session) Redo() bool {
	if s.at == len(s.steps) {
		return false
	}
	s.at++
	return true
}

// Steps gives the starting text and the steps that apply now.
func (s *Session) Steps() (string, []Step) { return s.start, s.steps[:s.at] }

// Replay repeats the steps of a draft.
func Replay(text string, info Info, steps []Step) (*Session, error) {
	s := New(text, info)
	for _, x := range steps {
		if err := s.Do(x, true); err != nil {
			return nil, err
		}
	}
	s.saved = -1
	return s, nil
}

// Again repeats the steps of a draft with what this session knows about git.
func (s *Session) Again(text string, steps []Step) (*Session, error) {
	return Replay(text, s.info, steps)
}

// Do applies a step. Without sure, it refuses to replace text that was edited
// by hand.
func (s *Session) Do(x Step, sure bool) error {
	now := s.Parts()
	var next []Part
	switch x.Kind {
	case Restart:
		next = s.fresh(x.Text)
	case Edit:
		next = s.edited(now, x.Text)
	default:
		if x.At < 0 || x.At >= len(now) || now[x.At].State == Plain {
			return errors.New("move to a conflict first")
		}
		p, err := s.decide(now[x.At], x, sure)
		if err != nil {
			return err
		}
		next = slices.Clone(now)
		next[x.At] = p
	}
	s.steps = append(s.steps[:s.at:s.at], x)
	s.hist = append(s.hist[:s.at+1:s.at+1], next)
	s.at++
	if s.saved >= s.at { // that state can no longer be reached
		s.saved = -1
	}
	return nil
}

func (s *Session) decide(p Part, x Step, sure bool) (Part, error) {
	if x.Kind == Confirm {
		switch {
		case p.State == Vanished:
			p.State = Edited
		case p.State == Undecided && p.C.Git:
			return p, errors.New("git recorded this conflict, so it needs a decision")
		case p.State == Undecided || p.State == Damaged:
			p.State = Ordinary
		default:
			return p, errors.New("there is nothing to confirm here")
		}
		return p, nil
	}
	if p.C == nil {
		return p, errors.New("this marker belongs to no complete conflict. Correct it in your editor, or confirm it as ordinary text")
	}
	if (p.State == Edited || p.State == Vanished) && !sure {
		return p, ErrEdited
	}
	switch x.Kind {
	case Only, Add:
		if x.Side != Left && x.Side != Right {
			return p, errors.New("there is no such side")
		}
		take := []int{x.Side}
		if x.Kind == Add && p.State == Taken {
			if slices.Contains(p.Take, x.Side) {
				return p, errors.New("this side is already in the result")
			}
			take = append(slices.Clone(p.Take), x.Side)
		}
		return taken(p.C, take), nil
	case Swap:
		if p.State == Edited && len(p.Take) == 2 || p.State == Taken && len(p.Take) == 2 {
			return taken(p.C, []int{p.Take[1], p.Take[0]}), nil
		}
		return p, errors.New("only two sides can change places")
	case Orig:
		if !p.C.HasOrig {
			return p, errors.New(strings.ToLower(p.C.NoOrig[:1]) + p.C.NoOrig[1:])
		}
		return Part{State: Original, Text: p.C.Orig, C: p.C}, nil
	}
	return p, errors.New("unknown step")
}

func taken(c *Conflict, take []int) Part {
	t := c.Side[take[0]]
	if len(take) == 2 {
		u := c.Side[take[1]]
		if t != "" && u != "" && !strings.HasSuffix(t, "\n") {
			if strings.Contains(c.Section, "\r\n") {
				t += "\r"
			}
			t += "\n"
		}
		t += u
	}
	return Part{State: Taken, Text: t, Take: take, C: c}
}

// edited finds the parts again in a text that the user changed. Parts that the
// user did not touch keep their state.
func (s *Session) edited(old []Part, text string) []Part {
	a, b := []string{}, lines(text)
	from := make([]int, len(old)+1)
	for i, p := range old {
		a = append(a, lines(p.Text)...)
		from[i+1] = len(a)
	}
	to := align(a, b)
	before := func(i int) int { // just after the last kept line before old line i
		for i--; i >= 0; i-- {
			if to[i] >= 0 {
				return to[i] + 1
			}
		}
		return 0
	}
	after := func(i int) int { // the first kept line from old line i on
		for ; i < len(a); i++ {
			if to[i] >= 0 {
				return to[i]
			}
		}
		return len(b)
	}
	var out []Part
	done := 0 // lines of b that are in out
	add := func(end int, strict bool) {
		if end > done {
			out = append(out, s.info.parse(strings.Join(b[done:end], ""), end == len(b), strict)...)
			done = end
		}
	}
	for i, p := range old {
		if p.State == Plain {
			continue
		}
		lo, hi := from[i], from[i+1]
		x, y := before(lo), after(hi)
		if hi > lo && to[lo] >= 0 {
			x = to[lo]
		}
		if hi > lo && to[hi-1] >= 0 {
			y = to[hi-1] + 1
		}
		if hi == lo { // it is empty; new text here is outside it
			y = x
		}
		x = max(x, done)
		y = max(x, y)
		add(x, false)
		t := strings.Join(b[x:y], "")
		if t == p.Text {
			out, done = append(out, p), y
			continue
		}
		marks := slices.ContainsFunc(b[x:y], s.info.marker)
		switch {
		case marks || p.State == Damaged || p.State == Ordinary:
			add(y, p.State == Undecided || p.State == Vanished)
		case p.State == Undecided || p.State == Vanished:
			out, done = append(out, Part{State: Vanished, Text: t, C: p.C}), y
		default:
			out, done = append(out, Part{State: Edited, Text: t, Take: p.Take, C: p.C}), y
		}
	}
	add(len(b), false)
	s.info.match(out)
	return out
}

// align pairs equal lines of two texts, in order. Lines that occur once in
// both are fixed points. It gives -1 for a line that has no partner.
func align(a, b []string) []int {
	to := make([]int, len(a))
	for i := range to {
		to[i] = -1
	}
	type box struct{ a0, a1, b0, b1 int }
	todo := []box{{0, len(a), 0, len(b)}}
	for len(todo) > 0 {
		x := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for x.a0 < x.a1 && x.b0 < x.b1 && a[x.a0] == b[x.b0] {
			to[x.a0] = x.b0
			x.a0, x.b0 = x.a0+1, x.b0+1
		}
		for x.a0 < x.a1 && x.b0 < x.b1 && a[x.a1-1] == b[x.b1-1] {
			x.a1, x.b1 = x.a1-1, x.b1-1
			to[x.a1] = x.b1
		}
		if x.a0 == x.a1 || x.b0 == x.b1 {
			continue
		}
		type spot struct{ n, m, b int }
		seen := map[string]*spot{}
		for _, l := range a[x.a0:x.a1] {
			if seen[l] == nil {
				seen[l] = &spot{}
			}
			seen[l].n++
		}
		for j := x.b0; j < x.b1; j++ {
			if p := seen[b[j]]; p != nil {
				p.m++
				p.b = j
			}
		}
		var once [][2]int
		for i := x.a0; i < x.a1; i++ {
			if p := seen[a[i]]; p.n == 1 && p.m == 1 {
				once = append(once, [2]int{i, p.b})
			}
		}
		fixed := rising(once)
		if len(fixed) == 0 {
			continue
		}
		pa, pb := x.a0, x.b0
		for _, f := range fixed {
			to[f[0]] = f[1]
			todo = append(todo, box{pa, f[0], pb, f[1]})
			pa, pb = f[0]+1, f[1]+1
		}
		todo = append(todo, box{pa, x.a1, pb, x.b1})
	}
	return to
}

// rising picks the longest run of pairs whose second numbers go up.
func rising(v [][2]int) [][2]int {
	var tail []int
	prev := make([]int, len(v))
	for i := range v {
		k, _ := slices.BinarySearchFunc(tail, v[i][1], func(t, x int) int { return v[t][1] - x })
		prev[i] = -1
		if k > 0 {
			prev[i] = tail[k-1]
		}
		if k == len(tail) {
			tail = append(tail, i)
		} else {
			tail[k] = i
		}
	}
	out := make([][2]int, len(tail))
	if len(tail) == 0 {
		return out
	}
	for k, i := len(tail)-1, tail[len(tail)-1]; k >= 0; k-- {
		out[k] = v[i]
		i = prev[i]
	}
	return out
}
