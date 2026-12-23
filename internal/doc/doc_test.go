package doc

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

const head = "diff --git a/x b/x\nindex 1..2 100644\n--- a/x\n+++ b/x\n"

func TestRemovedLineThatLooksLikeAHeader(t *testing.T) {
	ts := Parse(head + "@@ -1,3 +1,3 @@\n--- a query\n-diff --git a/y b/y\n+++ new\n+@@ -1 +1 @@\n select 1;\n" + head + "@@ -1 +1 @@\n-a\n+b\n")
	if len(ts) != 2 {
		t.Fatalf("%d files", len(ts))
	}
	x := ts[0]
	if got := x.SideLines(0); strings.Join(got, "|") != "-- a query|diff --git a/y b/y|select 1;" {
		t.Errorf("old side %q", got)
	}
	if got := x.SideLines(1); strings.Join(got, "|") != "++ new|@@ -1 +1 @@|select 1;" {
		t.Errorf("new side %q", got)
	}
	if n := x.Number(2, 0); n != 3 {
		t.Errorf("last line is number %d", n)
	}
}

func TestEndings(t *testing.T) {
	for _, c := range []struct{ diff, note string }{
		{"@@ -1,2 +1,2 @@\n-a\r\n-b\r\n+a\n+b\n", "Line ending changed from CRLF to LF on 2 lines"},
		{"@@ -1 +1 @@\n-a\n+a\r\n", "Line ending changed from LF to CRLF on 1 line"},
		{"@@ -1 +1 @@\n-a\n\\ No newline at end of file\n+a\n", "A newline was added at the end of the file"},
		{"@@ -1 +1 @@\n-a\n+a\n\\ No newline at end of file\n", "The newline at the end of the file was removed"},
	} {
		x := Parse(head + c.diff)[0]
		if len(x.Notes) != 1 || x.Notes[0] != c.note {
			t.Errorf("%q: notes %q", c.diff, x.Notes)
		}
		if !x.EndingOnly(0) {
			t.Errorf("%q: lines that look the same are not marked", c.diff)
		}
	}
	x := Parse(head + "@@ -1 +1 @@\n-a\r\n+b\r\n")[0]
	if len(x.Notes) != 0 || x.Original(0) != "a\r\n" || x.Line(0) != "a" {
		t.Errorf("notes %q, original %q, shown %q", x.Notes, x.Original(0), x.Line(0))
	}
}

func TestConflictSections(t *testing.T) {
	s := "a\n<<<<<<< HEAD\nours\n||||||| base\nbase\n=======\ntheirs\n>>>>>>> other\nb\n"
	want := []Section{NoSection, MarkerLine, Ours, MarkerLine, Base, MarkerLine, Theirs, MarkerLine, NoSection}
	x := WithConflicts(s, 7)
	if fmt.Sprint(x.Sections) != fmt.Sprint(want) || len(x.Starts) != 1 || x.Starts[0] != 1 || x.Ends[0] != 8 {
		t.Errorf("sections %v, changes %v to %v", x.Sections, x.Starts, x.Ends)
	}
	for _, s := range []string{"<<<<<<< a\nno end\n", "=======\ntitle\n=======\n", "<<<<<<<< eight\n=======\n>>>>>>> x\n"} {
		if x := WithConflicts(s, 7); len(x.Starts) != 0 {
			t.Errorf("%q counts as a conflict", s)
		}
	}
	if x := WithConflicts("<<<<<<<<<< a\n==========\n>>>>>>>>>> b\n", 10); len(x.Starts) != 1 {
		t.Error("a longer marker is not found")
	}
}

func TestFollow(t *testing.T) {
	f := func(s string) []string { return strings.Fields(s) }
	for _, c := range []struct {
		old, new string
		i, want  int
		exact    bool
	}{
		{"a b c", "x y a b c", 1, 3, true},
		{"a b c", "a b c", 2, 2, true},
		{"a b c d", "a c d", 1, 1, false},
		{"a b c", "", 1, 0, false},
		{"a dup b dup c", "a dup new b dup c", 3, 4, true},
		{"a b c d e", "a X c Y e", 2, 2, true},
	} {
		if j, ok := Follow(f(c.old), f(c.new), c.i); j != c.want || ok != c.exact {
			t.Errorf("%s -> %s line %d: got %d %v", c.old, c.new, c.i, j, ok)
		}
	}
	// A line that exists once in both texts, with no reordering, is found.
	r := rand.New(rand.NewSource(1))
	for n := 0; n < 3000; n++ {
		var old, new []string
		where := map[string]int{}
		for i := 0; i < r.Intn(40); i++ {
			l := fmt.Sprint("line ", i)
			if r.Intn(4) == 0 {
				l = "}"
			}
			old = append(old, l)
			if r.Intn(5) == 0 {
				continue
			}
			for r.Intn(5) == 0 {
				new = append(new, fmt.Sprint("new ", r.Int()))
			}
			where[l] = len(new)
			new = append(new, l)
		}
		for i, l := range old {
			j, ok := Follow(old, new, i)
			if len(new) > 0 && (j < 0 || j >= len(new)) {
				t.Fatalf("line %d of %d", j, len(new))
			}
			if ok && old[i] != new[j] {
				t.Fatalf("followed %q to %q", old[i], new[j])
			}
			if w, there := where[l]; there && l != "}" && (j != w || !ok) {
				t.Fatalf("%q went to %d, want %d\n%q\n%q", l, j, w, old, new)
			}
		}
	}
}

func TestSafeText(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b[2J":        "\u241b[2J",
		"a\u202eb":       "a<202E>b",
		"\u009b31m":      "<009B>31m",
		"zero\u200bwide": "zero<200B>wide",
		"bad\xffbyte":    "bad\ufffdbyte",
		"a\tb":           "a   b",
		"\x7f\r":         "\u2421\u240d",
	} {
		if got := Clean(in); got != want {
			t.Errorf("%q becomes %q, want %q", in, got, want)
		}
	}
	// Whatever comes in, no control character may come out.
	r := rand.New(rand.NewSource(2))
	for n := 0; n < 20000; n++ {
		var b []byte
		for i := 0; i < r.Intn(12); i++ {
			switch r.Intn(3) {
			case 0:
				b = append(b, byte(r.Intn(256)))
			case 1:
				b = append(b, string(rune(r.Intn(0x3000)))...)
			default:
				b = append(b, []string{"\u200d", "\ufe0f", "\U0001f3fd", "\U0001f469", "e\u0301", "\u061c", "\u2066"}[r.Intn(7)]...)
			}
		}
		for _, c := range Clean(string(b)) {
			if c < ' ' || c >= 0x7f && c < 0xa0 || c >= 0x202a && c <= 0x202e || c >= 0x2066 && c <= 0x2069 || c == 0x61c || c == 0x200e || c == 0x200f {
				t.Fatalf("%q lets %U through", b, c)
			}
		}
	}
}

func TestWidths(t *testing.T) {
	defer func(v bool) { AppleTerminal = v }(AppleTerminal)
	for _, c := range []struct {
		s            string
		apple, iterm uint32
	}{{"\u65e5\u672c", 4, 4}, {"\U0001f468\u200d\U0001f469\u200d\U0001f467", 8, 2}, {"\U0001f44d\U0001f3fd", 4, 2}, {"\u2764\ufe0f", 1, 1}, {"e\u0301", 1, 1}, {"\U0001f1ec\U0001f1e7", 2, 2}, {"a\tb", 5, 5}} {
		AppleTerminal = true
		a := measure(c.s, 0).W
		AppleTerminal = false
		if i := measure(c.s, 0).W; a != c.apple || i != c.iterm {
			t.Errorf("%q: %d in Terminal and %d in iTerm2, measured %d and %d", c.s, a, i, c.apple, c.iterm)
		}
	}
}
