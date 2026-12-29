package page

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if race { // which makes a slow computer need more than inloop's own limit
		Limit = 10 * time.Second
	}
	Child()
	// In a program with the race detector, each hidden copy sleeps a second at its end.
	os.Setenv("GORACE", "atexit_sleep_ms=0 "+os.Getenv("GORACE"))
	os.Exit(m.Run())
}

func dump(d *Doc, l *Lines) string {
	var b strings.Builder
	for _, r := range l.All {
		x := 0
		for _, s := range r.Segs {
			t := s.S
			if t == "" {
				t = l.Shown(&d.Parts[r.Part])[s.From:s.To]
			}
			b.WriteString(strings.Repeat(" ", max(0, int(s.X)-x)))
			b.WriteString(t)
			x = max(x, int(s.X)) + width(t)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func none(string, int) *Drawing { return nil }

func render(s string, w int) string {
	d := Read([]byte(s))
	return dump(d, d.Layout(w, none))
}

// TestDocuments checks every Markdown file below a folder, and shows one file:
// INLOOP_DOCS=folder INLOOP_MD=file go test -v -run Documents ./internal/page
func TestDocuments(t *testing.T) {
	h := NewHelper(context.Background())
	if f := os.Getenv("INLOOP_MD"); f != "" {
		b, _ := os.ReadFile(f)
		d, err := h.Read(string(b))
		if err != nil {
			t.Fatal(err)
		}
		fmt.Println(dump(d, d.Layout(100, func(s string, w int) *Drawing { return h.Draw(Want{Src: s, W: w}) })))
	}
	dir := os.Getenv("INLOOP_DOCS")
	if dir == "" {
		t.Skip("INLOOP_DOCS is not set")
	}
	files, drawings, reasons := 0, 0, map[string]int{}
	filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(p, ".md") {
			return nil
		}
		b, _ := os.ReadFile(p)
		s := strings.ReplaceAll(string(b), "\r\n", "\n")
		if s == "" {
			return nil
		}
		if !strings.HasSuffix(s, "\n") {
			s += "\n"
		}
		files++
		check(t, s)
		for _, q := range Read([]byte(s)).Parts {
			if q.Kind == Diagram {
				drawings++
				reasons[h.Draw(Want{Src: q.Text, W: 112}).Reason]++
			}
		}
		return nil
	})
	t.Log(files, "files,", drawings, "diagrams:", reasons)
}

var tag = regexp.MustCompile(`(?s)<!--.*?-->|<[^>]*>`)

// Every word that the specification's own output shows must be on the page.
func TestNothingLost(t *testing.T) {
	out, _ := filepath.Glob(filepath.Join(os.Getenv("HOME"), "go/pkg/mod/github.com/yuin/goldmark@v1.8.8/_test/spec.json"))
	if len(out) == 0 {
		t.Skip("goldmark's examples are not here")
	}
	b, _ := os.ReadFile(out[0])
	var ex []struct {
		Markdown, HTML string
		Example        int
	}
	if err := json.Unmarshal(b, &ex); err != nil || len(ex) < 600 {
		t.Fatal(err, len(ex))
	}
	bad := 0
	for _, e := range ex {
		got := strings.Join(strings.Fields(render(e.Markdown, 200)), " ")
		for _, w := range strings.Fields(html.UnescapeString(tag.ReplaceAllString(e.HTML, " "))) {
			if !strings.Contains(got, w) {
				t.Errorf("example %d lost %q\n%s\n---\n%s", e.Example, w, e.Markdown, got)
				bad++
				break
			}
		}
		check(t, e.Markdown)
		if bad > 12 {
			t.FailNow()
		}
	}
}

// check tests what must be true for every document at every width.
func check(t *testing.T, s string) {
	t.Helper()
	d := Read([]byte(s))
	for _, w := range []int{12, 40, 117} {
		l := d.Layout(w, none)
		last, seen := int32(-1), map[int32]string{}
		for i, r := range l.All {
			if r.Src < last {
				t.Fatalf("row %d of %q goes back in the source, from %d to %d\n%s", i, s, last, r.Src, dump(d, l))
			}
			last = r.Src
			if int(r.Src) > len(s) {
				t.Fatalf("row %d of %q lies outside the source", i, s)
			}
			p := &d.Parts[r.Part]
			for _, g := range r.Segs {
				if g.S == "" {
					seen[r.Part] += l.Shown(p)[g.From:g.To]
					if n := width(strings.TrimRight(l.Shown(p)[g.From:g.To], " ")); n > int(g.W) && n > 2 {
						t.Fatalf("%q is wider than %d in %q", l.Shown(p)[g.From:g.To], g.W, s)
					}
				}
			}
		}
		for i := range d.Parts {
			p := &d.Parts[i]
			if p.Kind == Row {
				continue // its cells are side by side
			}
			if p.Kind == Source && p.Table > 0 && l.raw[p.Table] {
				continue
			}
			if want := strings.ReplaceAll(p.Text, "\n", ""); seen[int32(i)] != want {
				t.Fatalf("%q shows %q instead of %q at %d", s, seen[int32(i)], want, w)
			}
		}
	}
	covered := make([]bool, len(d.Starts))
	for _, p := range d.Parts {
		if p.From < 0 || p.To <= p.From || int(p.To) > len(d.Starts) {
			t.Fatalf("part %+v of %q has wrong lines", p, s)
		}
		for i := p.Outer[0]; i < p.Outer[1]; i++ {
			covered[i] = true
		}
	}
	for i, l := range strings.Split(strings.TrimSuffix(s, "\n"), "\n") {
		if !covered[i] && strings.Trim(l, "> \t\ufeff") != "" && !strings.Contains(s, "]:") {
			t.Fatalf("line %d of %q is nowhere", i, s)
		}
	}
}

func TestSlow(t *testing.T) {
	h := NewHelper(context.Background())
	began := time.Now()
	if _, err := h.Read(strings.Repeat("*a_ ", 100000)); err != errSlow {
		t.Error("not stopped:", err)
	}
	if d := time.Since(began); d > Limit+time.Second {
		t.Error("stopped after", d)
	}
	if _, err := h.run("nonsense", "", nil, &Doc{}); err == nil {
		t.Error("a failing copy was not noticed")
	}
	if d, err := h.Read("# Hello\n"); err != nil || len(d.Parts) != 1 {
		t.Error(d, err)
	}
}

func TestSpeed(t *testing.T) {
	h := NewHelper(context.Background())
	one := "# Title\n\nSome *text* with a [link](https://example.com/a) and `code` that is long enough to wrap over two rows of a page, I think.\n\n- item one\n- item two\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n```go\nfunc main() {}\n```\n\n"
	s := strings.Repeat(one, (1<<20)/len(one))
	b := time.Now()
	d, err := h.Read(s)
	if err != nil {
		t.Fatal(err)
	}
	r := time.Since(b)
	b = time.Now()
	l := d.Layout(110, none)
	t.Logf("1 MB: read %v, laid out %v, %d parts, %d rows", r, time.Since(b), len(d.Parts), len(l.All))
}

// flow makes a random flowchart and the labels that its drawing must show.
func flow(r *rand.Rand) (string, []string) {
	shapes := [][2]string{{"[", "]"}, {"(", ")"}, {"{", "}"}, {"((", "))"}, {"([", "])"}, {"[(", ")]"}, {"[[", "]]"}, {"{{", "}}"}}
	n := 3 + r.Intn(8)
	b, ls := "flowchart "+[]string{"TD", "LR"}[r.Intn(2)]+"\n", []string{}
	for i := range n {
		s := shapes[r.Intn(len(shapes))]
		ls = append(ls, fmt.Sprintf("Node%dx", i))
		b += fmt.Sprintf("  n%d%s%s%s\n", i, s[0], ls[i], s[1])
	}
	for i := 1; i < n; i++ {
		l := fmt.Sprintf("lab%dx", i)
		b += fmt.Sprintf([]string{"  n%d -->|%s| n%d\n", "  n%d -- %s --> n%d\n", "  n%d -. %s .-> n%d\n", "  n%d == %s ==> n%d\n"}[r.Intn(4)], r.Intn(i), l, i)
		ls = append(ls, l)
	}
	return b, ls
}

func TestDrawings(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	drawn, turned, narrow := 0, 0, 0
	for range 300 {
		s, ls := flow(r)
		g := drawDiagram(s, 110)
		if g.Reason == tooWide {
			narrow++
		}
		if g.Reason != "" {
			continue
		}
		drawn++
		if g.Turned {
			turned++
		}
		all := strings.Join(g.Lines, "\n")
		for _, l := range ls {
			if !strings.Contains(all, l) {
				t.Errorf("%s is missing from\n%s\n%s", l, s, all)
			}
		}
		for _, l := range g.Lines {
			if width(l) > 110 {
				t.Error("too wide:", l)
			}
		}
	}
	t.Logf("of 300: %d drawn, %d of them turned, %d too wide", drawn, turned, narrow)
	if drawn < 200 {
		t.Error("too few drawings")
	}
}

func TestReasons(t *testing.T) {
	for s, want := range map[string]string{
		"wibble\n  a": "inloop cannot draw this type of diagram: wibble",
		"%% note\nflowchart LR\n  style A fill:#fff\n  A[Start --> B\n": "This diagram has a mistake: ",
		"": "inloop cannot draw this type of diagram: it has no type",
	} {
		g := drawDiagram(s, 100)
		if !strings.HasPrefix(g.Reason, want) || strings.Contains(g.Reason, "line 4") {
			t.Errorf("%q gives %q", s, g.Reason)
		}
	}
	h := NewHelper(context.Background())
	if g := h.Draw(Want{Src: "sequenceDiagram\n  A->>B: Hi", W: 80}); g.Reason != "" || len(g.Lines) == 0 {
		t.Errorf("%+v", g)
	}
}

func TestRandomText(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	bits := []string{"# ", "- ", "1. ", "> ", "```", "~~~\n", "\n", "\n", "\n\n", "    ", "|", "a | b\n--|--\n", "*", "**", "_", "`", "[a](b)", "[^1]", "[^1]: ", "[a]: b\n",
		"<b>", "<!--", "&amp;", "\\", "word ", "\u65e5\u672c", "\U0001f44d\U0001f3fd", "\t", "---\n", "===\n", "![i](j)", "[ ] ", "[!NOTE]\n", "http://x.y ", "~~", "\ufeff", "\x00", "\xff", "\x1b"}
	for range 20000 {
		s := ""
		for range r.Intn(14) {
			s += bits[r.Intn(len(bits))]
		}
		check(t, s+"\n")
	}
}
