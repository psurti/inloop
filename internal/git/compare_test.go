package git

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/testrepo"
)

func compared(t testing.TB, r *Repo, words ...string) *Comparison {
	t.Helper()
	c, err := r.Resolve(Question{Dir: r.Top, Revisions: words})
	if err == nil {
		err = r.Compare(c)
	}
	if err != nil {
		t.Fatalf("%q: %v", words, err)
	}
	return c
}

// history has two branches, a merge of both, and tags.
//
//	first - second - left ---- merge (main)
//	             \- right (feature) -/
func branches(t *testing.T) (*testrepo.Repo, map[string]string) {
	g := testrepo.New(t)
	id := map[string]string{}
	g.Write("a", "1\n")
	g.Write("sub/s", "1\n")
	id["first"] = g.Commit("first")
	g.Write("a", "2\n")
	id["second"] = g.Commit("fix a...b")
	g.Git("tag", "light")
	g.Git("tag", "-a", "-m", "x", "heavy")
	g.Git("tag", "-a", "-m", "x", "blob", "HEAD:a")
	g.Git("checkout", "-q", "-b", "feature")
	g.Write("r", "right\n")
	id["right"] = g.Commit("right")
	g.Git("checkout", "-q", "main")
	g.Write("sub/s", "left\n")
	id["left"] = g.Commit("left")
	g.Git("merge", "-q", "--no-ff", "-m", "merge", "feature")
	id["merge"] = g.Git("rev-parse", "HEAD")
	g.Git("branch", "a", "feature") // a file has this name too
	g.Git("checkout", "-q", "--orphan", "alone")
	g.Commit("alone")
	g.Git("checkout", "-q", "main")
	return g, id
}

func TestResolve(t *testing.T) {
	g, id := branches(t)
	r := open(t, g.Dir)
	short := func(s string) string { return g.Git("rev-parse", "--short", id[s]) }
	id["nothing"], id[""] = emptyTree(id["first"]), ""
	for _, x := range []struct{ words, base, commit, from, to string }{
		{"HEAD", "merge", "", "HEAD", "working files"},
		{"main", "merge", "", "main", "working files"},
		{"@{0}", "merge", "", "@{0}", "working files"},
		{"HEAD~2", "second", "", "HEAD~2", "working files"},
		{"light", "second", "", "light", "working files"},
		{"heavy", "second", "", "heavy", "working files"},
		{"a", "right", "", "a", "working files"},
		{":/left", "left", "", ":/left", "working files"},
		{":/fix|a...b", "second", "", ":/fix a...b", "working files"},
		{"HEAD^{/a...b}", "second", "", "HEAD^{/a...b}", "working files"},
		{"heavy feature", "second", "right", "heavy", "feature"},
		{"heavy..feature", "second", "right", "heavy", "feature"},
		{"HEAD~1..HEAD~3", "left", "first", "HEAD~1", "HEAD~3"},
		{"HEAD~1..", "left", "merge", "HEAD~1", "HEAD"},
		{"..feature", "merge", "right", "HEAD", "feature"},
		{"HEAD~1...feature", "second", "right", "common ancestor " + short("second"), "feature"},
		{"feature...HEAD~1", "second", "left", "common ancestor " + short("second"), "HEAD~1"},
		{"light...", "second", "merge", "common ancestor " + short("second"), "HEAD"},
		{"main...light", "second", "second", "common ancestor " + short("second"), "light"},
		{"light^!", "first", "second", short("first"), "light"},
		{"heavy^!", "first", "second", short("first"), "heavy"},
		{"main^!", "left", "merge", short("left"), "main"},
		{"HEAD~3^!", "nothing", "first", "nothing", "HEAD~3"},
		{"main^-", "left", "merge", short("left"), "main"},
		{"main^-2", "right", "merge", short("right"), "main"},
	} {
		words := strings.Fields(x.words)
		for i := range words {
			words[i] = strings.ReplaceAll(words[i], "|", " ")
		}
		c, err := r.Resolve(Question{Dir: g.Dir, Revisions: words})
		if err != nil {
			t.Errorf("%s: %v", x.words, err)
			continue
		}
		if c.Base != id[x.base] || c.Commit != id[x.commit] || c.From != x.from || c.To != x.to {
			t.Errorf("%s: %+v, want %s %s", x.words, c, id[x.base], id[x.commit])
		}
		if strings.HasPrefix(x.words, "HEAD~3^!") || x.words == "main^!" {
			continue // git shows a merge with all its parents, and lists nothing for the first commit
		}
		want := g.Git(append(append([]string{"diff", "--name-only"}, words...), "--")...)
		var got []string
		for _, f := range compared(t, r, words...).Files {
			got = append(got, f.Path)
		}
		if strings.Join(got, "\n") != want {
			t.Errorf("%s: listed %q, git %q", x.words, got, want)
		}
	}
}

func TestRefuses(t *testing.T) {
	g, _ := branches(t)
	r := open(t, g.Dir)
	many := testrepo.New(t) // enough commits for two identifiers that start alike
	many.Commits(400)
	alike, seen := "", map[string]bool{}
	for _, id := range strings.Fields(many.Git("rev-list", "main")) {
		if seen[id[:4]] {
			alike = id[:4]
		}
		seen[id[:4]] = true
	}
	refuse := func(r *Repo, want string, paths []string, words ...string) {
		t.Helper()
		_, err := r.Resolve(Question{Dir: r.Top, Revisions: words, Paths: paths})
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "\n") {
			t.Errorf("%q: %v", words, err)
		}
	}
	out := filepath.Join(t.TempDir(), "out")
	refuse(r, "cannot find", nil, "--output="+out)
	refuse(r, "cannot find", nil, "HEAD", "--output="+out)
	if _, err := os.Stat(out); err == nil {
		t.Error("git wrote a file")
	}
	refuse(r, "cannot find the revision nosuch", nil, "nosuch")
	refuse(r, "Put paths after --", nil, "sub/s")
	refuse(r, "cannot find", nil, "HEAD~9")
	g.Git("branch", "both", "light")
	g.Git("tag", "both", "light") // git warns about this name, and finds it
	refuse(r, "cannot find the revision both..nosuch", nil, "both..nosuch")
	refuse(r, "cannot find the revision both~5", nil, "both~5")
	if c := compared(t, r, "both", "main"); c.From != "both" {
		t.Errorf("%+v", c)
	}
	refuse(r, "cannot find", nil, "HEAD~3^-")
	refuse(r, "cannot find", nil, "..")
	refuse(r, "no upstream", nil, "main@{upstream}")
	refuse(r, "does not name a commit", nil, "HEAD:a")
	refuse(r, "does not name a commit", nil, "HEAD:sub")
	refuse(r, "does not name a commit", nil, "HEAD~1:sub..HEAD:sub")
	refuse(r, "does not name a commit", nil, "blob")
	refuse(r, "no common ancestor", nil, "main...alone")
	refuse(r, "one or two sides", nil, "^HEAD")
	refuse(r, "one or two sides", nil, "main^@")
	refuse(r, "one or two sides", nil, "light^@")
	refuse(r, "two sides already", nil, "light..main", "feature")
	refuse(r, "two sides already", nil, "feature", "main^!")
	refuse(r, "one or two", nil)
	refuse(r, "outside repository", []string{"../x"}, "HEAD")
	refuse(r, "magic", []string{":(foo)x"}, "HEAD")
	if alike == "" {
		t.Fatal("no two identifiers start alike")
	}
	refuse(open(t, many.Dir), "too short", nil, alike)
	refuse(open(t, testrepo.New(t).Dir), "cannot find", nil, "HEAD")

	d := filepath.Join(t.TempDir(), "shallow")
	g.Git("clone", "-q", "--depth", "1", "file://"+g.Dir, d)
	refuse(open(t, d), "shallow clone", nil, "HEAD^!")
	refuse(open(t, d), "cannot find", nil, "HEAD^-")
}

func TestSeveralCommonAncestors(t *testing.T) {
	g := testrepo.New(t)
	g.Commit("0")
	g.Git("checkout", "-q", "-b", "x")
	g.Write("x", "1\n")
	x := g.Commit("x")
	g.Git("checkout", "-q", "main")
	g.Write("m", "1\n")
	m := g.Commit("m")
	g.Git("merge", "-q", "-m", "mx", x)
	g.Git("checkout", "-q", "x")
	g.Git("merge", "-q", "-m", "xm", m)
	g.Write("x2", "1\n")
	g.Commit("x2")
	r := open(t, g.Dir)
	for _, w := range []string{"main...x", "x...main"} {
		c := compared(t, r, w)
		_, want, _ := strings.Cut(g.Git("diff", "--name-only", w), "\n") // after a warning
		if len(c.Files) != len(strings.Fields(want)) || len(c.Files) == 0 || c.Files[0].Path != strings.Fields(want)[0] {
			t.Errorf("%s: %q, git %q", w, list(c.Files), want)
		}
	}
}

func TestComparePaths(t *testing.T) {
	g := testrepo.New(t)
	for _, p := range []string{"a.go", "b.txt", "sub/a.go", "sub/b.txt", "sub/deep/c.go"} {
		g.Write(p, "1\n")
	}
	g.Commit("one")
	for _, p := range []string{"a.go", "b.txt", "sub/a.go", "sub/b.txt", "sub/deep/c.go"} {
		g.Write(p, "2\n")
	}
	g.Commit("two")
	sub := filepath.Join(g.Dir, "sub")
	r := open(t, sub)
	for _, x := range []struct{ dir, paths, want string }{
		{g.Dir, "sub", "sub/a.go sub/b.txt sub/deep/c.go"},
		{g.Dir, "*.go", "a.go sub/a.go sub/deep/c.go"},
		{sub, "a.go", "sub/a.go"},
		{sub, ".", "sub/a.go sub/b.txt sub/deep/c.go"},
		{sub, ":/a.go", "a.go"},
		{sub, "../b.txt deep", "b.txt sub/deep/c.go"},
		{sub, ". :!*.go", "sub/b.txt"},
		{sub, "nothing", ""},
	} {
		c, err := r.Resolve(Question{Dir: x.dir, Revisions: []string{"HEAD~1", "HEAD"}, Paths: strings.Fields(x.paths)})
		if err == nil {
			err = r.Compare(c)
		}
		if err != nil {
			t.Errorf("%s: %v", x.paths, err)
			continue
		}
		var got []string
		for _, f := range c.Files {
			got = append(got, f.Path)
		}
		if strings.Join(got, " ") != x.want {
			t.Errorf("%s: %q", x.paths, got)
		}
		for i, l := range r.Load(c.Base, c.Commit, c.Files) {
			if l.Err != nil || len(l.Text.Units) != 1 && len(l.Text.Units) != 2 {
				t.Errorf("%s: %+v", c.Files[i].Path, l)
			}
		}
	}
}

func TestCompareWithWorkingFiles(t *testing.T) {
	g := testrepo.New(t)
	for _, n := range []string{"changed", "staged", "deleted", "old", "mode", "touched", "same"} {
		g.Write(n, n+"\n1\n2\n3\n4\n")
	}
	for _, n := range []string{"bin", "bin touched", "bin\ttab"} {
		g.Write(n, "\x00"+n)
	}
	g.Commit("one")
	g.Write("same", "other\n")
	g.Commit("two")
	time.Sleep(1100 * time.Millisecond) // so that git trusts its recorded times
	g.Write("changed", "changed\n1\n2\n3\n5\n")
	g.Write("staged", "staged\n1\n2\n3\n6\n")
	g.Git("add", "staged")
	os.Remove(filepath.Join(g.Dir, "deleted"))
	g.Git("mv", "old", "renamed")
	os.Chmod(filepath.Join(g.Dir, "mode"), 0o755)
	g.Write("bin", "\x00other")
	g.Write("same", "same\n1\n2\n3\n4\n") // as it was in the first commit
	g.Write("untracked", "x\n")
	later := time.Now().Add(time.Second)
	for _, n := range []string{"touched", "bin touched", "bin\ttab"} {
		os.Chtimes(filepath.Join(g.Dir, n), later, later)
	}
	r := open(t, g.Dir)
	c := compared(t, r, "HEAD~1")
	if got, want := list(c.Files), []string{" M bin +0 -0", " M changed +1 -1", " D deleted +0 -5", " M mode +0 -0", " R renamed +0 -0", " M staged +1 -1"}; !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	ls := r.Load(c.Base, c.Commit, c.Files)
	for i, l := range ls {
		f := c.Files[i]
		if l.Err != nil {
			t.Errorf("%s: %v", f.Path, l.Err)
			continue
		}
		if f.Path == "changed" && strings.Join(l.Text.SideLines(1), "") != "changed1235" {
			t.Errorf("%q", l.Text.SideLines(1))
		}
	}
	g.Write("bin\ttab", "\x00new")
	if got := list(compared(t, r, "HEAD").Files); !slices.Contains(got, " M bin\ttab +0 -0") || slices.Contains(got, " M bin touched +0 -0") {
		t.Errorf("%q", got)
	}
	g.Write("changed", "changed\n1\n2\n3\n4\n") // changes back after the list was made
	ls = r.Load(c.Base, c.Commit, c.Files[1:3])
	if ls[0].Err == nil || ls[1].Err != nil {
		t.Errorf("%v %v", ls[0].Err, ls[1].Err)
	}
}

func TestCompareDuringConflict(t *testing.T) {
	g := testrepo.New(t)
	g.Conflict("f", "1\n", "ours\n", "theirs\n")
	r := open(t, g.Dir)
	c := compared(t, r, "HEAD")
	if len(c.Files) != 1 || c.Files[0].Group != doc.InCommit {
		t.Fatalf("%q", list(c.Files))
	}
	l := r.Load(c.Base, c.Commit, c.Files)[0]
	if l.Err != nil || !strings.HasPrefix(strings.Join(l.Text.SideLines(1), "|"), "<<<<<<< HEAD|ours|") {
		t.Errorf("%+v", l)
	}
}

// Both sides rebuilt from every file must equal the text that git has stored,
// for commits that do not follow each other too.
func TestCompareAgreesWithGit(t *testing.T) {
	g := testrepo.New(t)
	rnd := rand.New(rand.NewSource(3))
	for i := range 12 {
		for range 5 {
			p := fmt.Sprintf("d%d/f%d", rnd.Intn(2), rnd.Intn(5))
			if rnd.Intn(4) == 0 {
				os.Remove(filepath.Join(g.Dir, p))
				continue
			}
			var b strings.Builder
			for range rnd.Intn(12) {
				fmt.Fprintf(&b, "line %d\n", rnd.Intn(6))
			}
			g.Write(p, b.String()+[]string{"", "no newline"}[rnd.Intn(2)])
		}
		g.Commit(fmt.Sprint(i))
	}
	r := open(t, g.Dir)
	n := 0
	for range 40 {
		a, b := fmt.Sprintf("HEAD~%d", rnd.Intn(12)), fmt.Sprintf("HEAD~%d", rnd.Intn(12))
		c := compared(t, r, a+".."+b)
		want := g.Git("diff", "-M", "--name-status", a, b)
		if want == "" != (len(c.Files) == 0) || want != "" && len(strings.Split(want, "\n")) != len(c.Files) {
			t.Errorf("%s %s: %q, git %q", a, b, list(c.Files), want)
		}
		for i, l := range r.Load(c.Base, c.Commit, c.Files) {
			if l.Err != nil {
				t.Errorf("%s %s %s: %v", a, b, c.Files[i].Path, l.Err)
				continue
			}
			n++
			compare(t, r, &Commit{Short: a + ".." + b}, c.Files[i], l.Text)
		}
	}
	t.Log(n, "files agree")
}
