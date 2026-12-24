package merge

import (
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

const two = "top\n<<<<<<< main\nleft\n=======\nright\n>>>>>>> feature\nmiddle\n<<<<<<< main\nl2\n=======\n>>>>>>> feature\nend\n"

func info() Info {
	return Info{Marker: 7, Known: []Known{{[2]string{"left\n", "right\n"}, "orig\n", true}, {[2]string{"l2\n", ""}, "o2\n", true}}}
}

func do(t *testing.T, s *Session, k Kind, at, side int) {
	t.Helper()
	if err := s.Do(Step{Kind: k, At: at, Side: side}, false); err != nil {
		t.Fatal(err)
	}
}

func is(t *testing.T, s *Session, want string, open int) {
	t.Helper()
	if g := s.Text(); g != want {
		t.Errorf("result is\n%q, not\n%q", g, want)
	}
	if s.Open() != open {
		t.Errorf("%d open, not %d", s.Open(), open)
	}
}

func TestDecisions(t *testing.T) {
	s := New(two, info())
	is(t, s, two, 2)
	rest := two[strings.Index(two, "middle"):]
	do(t, s, Only, 1, Left)
	is(t, s, "top\nleft\n"+rest, 1)
	do(t, s, Add, 1, Right)
	is(t, s, "top\nleft\nright\n"+rest, 1)
	do(t, s, Swap, 1, 0)
	is(t, s, "top\nright\nleft\n"+rest, 1)
	do(t, s, Orig, 1, 0)
	is(t, s, "top\norig\n"+rest, 1)
	do(t, s, Only, 3, Right)
	is(t, s, "top\norig\nmiddle\nend\n", 0)
	for s.Undo() {
	}
	is(t, s, two, 2)
	for s.Redo() {
	}
	is(t, s, "top\norig\nmiddle\nend\n", 0)
	for _, x := range []Step{{Kind: Only}, {Kind: Confirm, At: 1}, {Kind: Swap, At: 3}, {Kind: Only, At: 99}, {Kind: Only, At: 1, Side: 5}} {
		if s.Do(x, false) == nil {
			t.Errorf("%+v was accepted", x)
		}
	}
}

func TestSavedState(t *testing.T) {
	s := New(two, info())
	if s.Unsaved() {
		t.Error("unsaved at the start")
	}
	do(t, s, Only, 1, Left)
	s.Saved()
	do(t, s, Only, 3, Left)
	if !s.Unsaved() || !s.Undo() || s.Unsaved() || !s.Undo() || !s.Unsaved() {
		t.Error("wrong")
	}
	do(t, s, Only, 1, Right) // the saved state is gone
	if !s.Unsaved() {
		t.Error("another decision counts as saved")
	}
}

func TestOriginal(t *testing.T) {
	why := func(text string, in Info) string {
		t.Helper()
		s := New(text, in)
		err := s.Do(Step{Kind: Orig, At: 1}, false)
		if err == nil {
			return ""
		}
		return err.Error()
	}
	for _, c := range []struct {
		text string
		in   Info
		want string
	}{
		{two, info(), ""},
		{strings.Replace(two, "left", "mine", 1), info(), "changed by hand"},
		{two, Info{Marker: 7, NoOrig: "Both sides added this file"}, "both sides added"},
		{two, Info{Marker: 7, Known: []Known{{Side: [2]string{"left\n", "right\n"}}}}, "divided"},
		{two, Info{Marker: 7, Known: []Known{{[2]string{"left\n", "right\n"}, "a\n", true}, {[2]string{"left\n", "right\n"}, "b\n", true}}}, "several"},
		{strings.Replace(two, "left\n", "left\n||||||| base\nin the file\n", 1), Info{Marker: 7}, ""},
		{strings.Replace(two, "left\n", "left\n||||||| base\n<<<<<<<<< x\n", 1), Info{Marker: 7}, "holds a conflict"},
	} {
		if g := why(c.text, c.in); !strings.Contains(g, c.want) || (g == "") != (c.want == "") {
			t.Errorf("%q, not %q", g, c.want)
		}
	}
}

func TestLineEndings(t *testing.T) {
	crlf := strings.ReplaceAll(two, "\n", "\r\n")
	in := info()
	for i := range in.Known {
		for k := range in.Known[i].Side {
			in.Known[i].Side[k] = strings.ReplaceAll(in.Known[i].Side[k], "\n", "\r\n")
		}
		in.Known[i].Orig = strings.ReplaceAll(in.Known[i].Orig, "\n", "\r\n")
	}
	s := New(crlf, in)
	do(t, s, Orig, 1, 0)
	do(t, s, Only, 3, Left)
	is(t, s, "top\r\norig\r\nmiddle\r\nl2\r\nend\r\n", 0)

	// The left version has no newline at its end, but git's marker needs one.
	end := "a\n<<<<<<< m\nL\n=======\nR\n>>>>>>> f\n"
	s = New(end, Info{Marker: 7, Side: [2]string{"a\nL", "a\nR\n"}})
	do(t, s, Only, 1, Left)
	is(t, s, "a\nL", 0)
	do(t, s, Add, 1, Right)
	is(t, s, "a\nL\nR\n", 0)
	do(t, s, Swap, 1, 0)
	is(t, s, "a\nR\nL", 0)
	s = New(strings.ReplaceAll(end, "\n", "\r\n"), Info{Marker: 7, Side: [2]string{"a\r\nL", "a\r\nR"}})
	do(t, s, Only, 1, Left)
	do(t, s, Add, 1, Right)
	is(t, s, "a\r\nL\r\nR", 0)
}

func TestEditing(t *testing.T) {
	edit := func(s *Session, text string) {
		t.Helper()
		if err := s.Do(Step{Kind: Edit, Text: text}, false); err != nil {
			t.Fatal(err)
		}
		if s.Text() != text {
			t.Errorf("the edited text changed to %q", s.Text())
		}
	}
	states := func(s *Session) string {
		var o []string
		for _, p := range s.Parts() {
			o = append(o, [...]string{"plain", "undecided", "damaged", "vanished", "taken", "original", "ordinary", "edited"}[p.State])
		}
		return strings.Join(o, " ")
	}
	want := func(s *Session, w string) {
		t.Helper()
		if g := states(s); g != w {
			t.Errorf("states are %q, not %q", g, w)
		}
	}
	s := New(two, info())
	do(t, s, Only, 1, Left)
	edit(s, strings.Replace(s.Text(), "top\n", "top\nnew line\n", 1))
	want(s, "plain taken plain undecided plain")
	do(t, s, Add, 1, Right) // still a decision that can change
	edit(s, strings.Replace(s.Text(), "left\n", "left, corrected\n", 1))
	want(s, "plain edited plain undecided plain")
	if err := s.Do(Step{Kind: Swap, At: 1}, false); !errors.Is(err, ErrEdited) {
		t.Errorf("swapping an edited conflict: %v", err)
	}
	if err := s.Do(Step{Kind: Swap, At: 1}, true); err != nil {
		t.Error(err)
	}
	s.Undo()
	want(s, "plain edited plain undecided plain")

	edit(s, "top\nleft, corrected\nright\nmiddle\nwritten by hand\nend\n") // the second conflict is gone
	want(s, "plain edited plain vanished plain")
	is(t, s, s.Text(), 1)
	do(t, s, Confirm, 3, 0)
	is(t, s, s.Text(), 0)
	s.Undo()
	s.Undo()
	want(s, "plain edited plain undecided plain")

	edit(s, strings.Replace(s.Text(), ">>>>>>> feature\nend", "end", 1)) // a broken section
	want(s, "plain edited plain damaged plain damaged plain")
	if s.Do(Step{Kind: Only, At: 3}, false) == nil {
		t.Error("a side was taken from a broken section")
	}
	do(t, s, Confirm, 3, 0)
	do(t, s, Confirm, 5, 0)
	is(t, s, s.Text(), 0)
	s.Undo()
	is(t, s, s.Text(), 1)

	s = New(two, info())
	edit(s, strings.NewReplacer("<<<<<<< main\nleft", "left", ">>>>>>> feature\nmiddle", "middle").Replace(two)) // only the divider is left
	if s.Open() != 2 {
		t.Errorf("a lone divider: %s", states(s))
	}
	edit(s, "")
	if s.Open() == 0 {
		t.Error("emptying the file decides everything")
	}
}

func TestMarkerLikeText(t *testing.T) {
	tut := "Example:\n<<<<<<< HEAD\nyours\n=======\ntheirs\n>>>>>>> x\n" + two
	s := New(tut, info())
	do(t, s, Confirm, 1, 0)
	if err := s.Do(Step{Kind: Confirm, At: 3}, false); err == nil {
		t.Error("one of git's conflicts was confirmed as ordinary text")
	}
	do(t, s, Only, 3, Left)
	do(t, s, Only, 5, Left)
	is(t, s, "Example:\n<<<<<<< HEAD\nyours\n=======\ntheirs\n>>>>>>> x\ntop\nleft\nmiddle\nl2\nend\n", 0)

	title := "Title\n=======\ntext\n"
	if s := New(title, Info{Marker: 7, Divider: 1}); s.Open() != 0 {
		t.Error("the underline of a title counts as damaged")
	}
	if s := New(title, Info{Marker: 7}); s.Open() != 1 {
		t.Error("a divider that git's versions do not have was not found")
	}
	long := strings.NewReplacer("<<<<<<<", "<<<<<<<<<<", "=======", "==========", ">>>>>>>", ">>>>>>>>>>").Replace(two)
	if s := New(long, Info{Marker: 10}); s.Open() != 2 {
		t.Error("longer markers were not found")
	}
}

func TestReplayAndRestart(t *testing.T) {
	s := New(two, info())
	do(t, s, Only, 1, Left)
	s.Do(Step{Kind: Edit, Text: strings.Replace(s.Text(), "left", "LEFT", 1)}, true)
	do(t, s, Only, 3, Left)
	text, steps := s.Steps()
	r, err := Replay(text, info(), steps)
	if err != nil || r.Text() != s.Text() || !r.Unsaved() {
		t.Errorf("%v %q", err, r.Text())
	}
	was := s.Text()
	s.Do(Step{Kind: Restart, Text: two}, true)
	is(t, s, two, 2)
	s.Undo()
	is(t, s, was, 0)
}

// Whatever the steps are, text outside the conflicts never changes, undo and
// redo are exact, and an edited text is kept byte for byte.
func TestRandomSteps(t *testing.T) {
	for seed := range int64(300) {
		r := rand.New(rand.NewSource(seed))
		var text, bones strings.Builder
		in := Info{Marker: 7}
		nl := []string{"\n", "\r\n"}[r.Intn(2)]
		some := func(n int) string {
			var b strings.Builder
			for range r.Intn(n) {
				fmt.Fprintf(&b, "%d%s", r.Intn(9), nl)
			}
			return b.String()
		}
		for i := range 1 + r.Intn(6) {
			p := fmt.Sprintf("plain %d%s", i, nl) + some(4)
			text.WriteString(p)
			bones.WriteString(p)
			k := Known{[2]string{some(4), some(4)}, some(3), true}
			in.Known = append(in.Known, k)
			text.WriteString("<<<<<<< a" + nl + k.Side[0] + "=======" + nl + k.Side[1] + ">>>>>>> b" + nl)
		}
		text.WriteString("tail")
		bones.WriteString("tail")
		s := New(text.String(), in)
		if s.Text() != text.String() {
			t.Fatal("reading changed the text")
		}
		var texts []string
		edited := false
		for range 60 {
			texts = append(texts[:s.at:s.at], s.Text())
			x := Step{Kind: []Kind{Only, Add, Orig, Swap, Confirm, Only, Add}[r.Intn(7)], At: r.Intn(len(s.Parts()) + 1), Side: r.Intn(2)}
			if seed%2 == 0 && r.Intn(6) == 0 {
				l := lines(s.Text())
				i := r.Intn(len(l) + 1)
				j := min(len(l), i+r.Intn(4))
				x = Step{Kind: Edit, Text: strings.Join(l[:i], "") + some(3) + strings.Join(l[j:], "")}
				edited = true
			}
			was := s.Open()
			if s.Do(x, true) == nil && x.Kind == Edit {
				if s.Text() != x.Text {
					t.Fatalf("seed %d: an edit was changed", seed)
				}
				if was > 0 && s.Open() == 0 {
					for _, p := range s.hist[s.at-1] {
						if p.State == Undecided || p.State == Vanished {
							t.Fatalf("seed %d: an edit decided a conflict by itself", seed)
						}
					}
				}
			}
			if n := r.Intn(4); n == 0 && s.Undo() {
				if s.at < len(texts) && s.Text() != texts[s.at] {
					t.Fatalf("seed %d: undo is not exact", seed)
				}
			}
			if !edited {
				var b strings.Builder
				for _, p := range s.Parts() {
					if p.State == Plain {
						b.WriteString(p.Text)
					}
				}
				if b.String() != bones.String() {
					t.Fatalf("seed %d: text outside the conflicts changed", seed)
				}
			}
		}
		a, steps := s.Steps()
		if q, err := Replay(a, in, steps); err != nil || q.Text() != s.Text() || q.Open() != s.Open() {
			t.Fatalf("seed %d: the draft gives another result: %v", seed, err)
		}
	}
}
