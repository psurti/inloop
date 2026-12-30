package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/psurti/inloop/internal/draft"
	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/github"
	"github.com/psurti/inloop/internal/testrepo"
	"github.com/psurti/inloop/internal/view"
)

func TestRevisions(t *testing.T) {
	for _, x := range []struct{ in, revs, paths, err string }{
		{"HEAD~2", "HEAD~2", "", ""},
		{"main feature", "main feature", "", ""},
		{"main..feature -- a.go -x", "main..feature", "a.go -x", ""},
		{"main -- a -- b", "main", "a -- b", ""},
		{"HEAD --", "HEAD", "", ""},
		{"", "", "", "needs a revision"},
		{"-- a.go", "", "", "needs a revision"},
		{"a b c", "", "", "one or two"},
		{"--cached", "", "", "not a revision"},
		{"HEAD --output=x", "", "", "not a revision"},
	} {
		q, err := revisions(strings.Fields(x.in))
		if x.err != "" {
			if err == nil || !strings.Contains(err.Error(), x.err) {
				t.Errorf("%q: %v", x.in, err)
			}
			continue
		}
		if err != nil || !slices.Equal(q.Revisions, strings.Fields(x.revs)) || !slices.Equal(q.Paths, strings.Fields(x.paths)) {
			t.Errorf("%q: %+v %v", x.in, q, err)
		}
	}
	if _, err := revisions([]string{""}); err == nil {
		t.Error("an empty word is accepted")
	}
}

// Every mistake ends before the screen opens, with status 2.
func TestMistakes(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a", "1\n")
	g.Commit("one")
	t.Chdir(g.Dir)
	// Only git can be found, so that a plain review ends here too.
	p, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nexec '"+p+"' \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	was := saved(t)
	args, out := os.Args, os.Stderr
	defer func() { os.Args, os.Stderr = args, out }()
	start := func(in string) string {
		f, err := os.CreateTemp(t.TempDir(), "")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		os.Args, os.Stderr = append([]string{"inloop"}, strings.Fields(in)...), f
		n := run()
		b, _ := os.ReadFile(f.Name())
		if n != 2 || in != "-" && in != "-x" && strings.Count(string(b), "\n") != 1 || !strings.HasPrefix(string(b), "inloop") {
			t.Errorf("%s: status %d, %s", in, n, b)
		}
		return string(b)
	}
	for _, in := range []string{"-x", "--", "-- -x", "/dev/null", "-", "a:0", "a:1:0", ".:3", "none:3", "none:3:4"} {
		start(in)
	}
	for _, in := range []string{"HEAD", "a b", "-- a b", "none.md"} {
		if s := start(in); !strings.Contains(s, toShow) {
			t.Errorf("%s: %s", in, s)
		}
	}
	// Both forms of a command give the same message. It names show if the words can be revisions.
	for _, x := range []struct {
		short, long string
		words       []string
		hint        bool
	}{
		{"-s", "show", []string{"", "nosuch", "a", "HEAD HEAD HEAD", "HEAD:a", "HEAD -- ../x"}, false},
		{"-d", "diff", []string{"", "HEAD", "HEAD HEAD", "a none", "a/x a", "a a a a"}, true},
		{"-d", "diff", []string{"a .", "/dev/null /dev/null"}, false},
		{"-r", "review", []string{"x", "-r HEAD", "HEAD~2", "main feature", "git@github.com:a/b"}, true},
		{"-w", "watch", []string{"none", "-x", "a", "a b", ". .", "a:1", "a/x"}, false},
		{"-r", "review", []string{"", "https://github.com/a/b", "https://github.com/a/b c", "https://github.com/a"}, false},
	} {
		for _, w := range x.words {
			short, long := start(x.short+" "+w), start(x.long+" "+w)
			if short != long || strings.Contains(long, toShow) != x.hint {
				t.Errorf("%s %s: %s%s", x.long, w, short, long)
			}
		}
	}
	if es, _ := os.ReadDir(cache("projects")); len(es) != 0 {
		t.Error("a copy is left", es)
	}
	screen := os.Stdout
	defer func() { os.Stdout = screen }()
	os.Stdout, _ = os.Open(os.DevNull) // nobody reads the version and the help
	for _, in := range []string{"--version", "--help"} {
		if os.Args = []string{"inloop", in}; run() != 0 {
			t.Error(in)
		}
	}
	if there(support()) || !there(was) {
		t.Error("a start that shows nothing moved the folder of zm")
	}
}

func TestPath(t *testing.T) {
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(d)
	for _, n := range []string{"a.md", "review", "show", "watch", "-x"} {
		if err := os.WriteFile(n, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for in, want := range map[string]string{"a.md": "/a.md", "./review": "/review", "-- review": "/review", "./show": "/show", "-- show": "/show", "./watch": "/watch", "-- watch": "/watch", "-- -x": "/-x", ".": "", "a.md:12:5": "/a.md"} {
		if got, err := path(strings.Fields(in)); err != nil || got.Path != d+want || got.Dir != (in == ".") {
			t.Errorf("%s: %v %v", in, got, err)
		}
	}
}

// A folder is watched from anywhere, also if git was told to use another repository.
func TestWatched(t *testing.T) {
	other := testrepo.New(t)
	other.Commit("other")
	g := testrepo.New(t)
	g.Write("sub/a.txt", "a\n")
	g.Commit("one")
	tree := filepath.Join(filepath.Dir(g.Dir), "tree")
	g.Git("worktree", "add", "-q", tree)
	link := filepath.Join(filepath.Dir(g.Dir), "link")
	if err := os.Symlink(g.Dir, link); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Dir(g.Dir))
	for in, want := range map[string]string{g.Dir: g.Dir, filepath.Base(g.Dir): g.Dir, g.Dir + "/sub/": g.Dir, "tree": tree, "link": g.Dir} {
		for _, s := range git.Strays {
			t.Setenv(s, "")
			os.Unsetenv(s)
		}
		os.Setenv("GIT_DIR", filepath.Join(other.Dir, ".git"))
		os.Setenv("GIT_WORK_TREE", other.Dir)
		dir, err := watched([]string{in})
		if err != nil {
			t.Fatal(in, err)
		}
		r, err := around(t.Context(), dir)
		if err != nil || r.Top != want {
			t.Errorf("%s: %+v %v", in, r, err)
			continue
		}
		if s, err := r.Changes(); err != nil || s.Branch != map[bool]string{true: "tree", false: "main"}[want == tree] {
			t.Errorf("%s: %+v %v", in, s, err)
		}
	}
	if dir, err := watched(nil); dir != "" || err != nil {
		t.Error("the current folder:", dir, err)
	}

	// Outside a repository, inloop names the folder and ends with status 1.
	none := t.TempDir()
	args, was := os.Args, os.Stderr
	defer func() { os.Args, os.Stderr = args, was }()
	for _, w := range []string{"-w", "watch"} {
		f, err := os.CreateTemp(t.TempDir(), "")
		if err != nil {
			t.Fatal(err)
		}
		os.Args, os.Stderr = []string{"inloop", w, none}, f
		n := run()
		f.Close()
		b, _ := os.ReadFile(f.Name())
		if s := string(b); n != 1 || strings.Count(s, "\n") != 1 || !strings.Contains(s, filepath.Base(none)+" is not in a git repository") {
			t.Errorf("%s: status %d, %s", w, n, s)
		}
	}
}

func TestThemeIsRemembered(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	if loadTheme() != view.OneDark {
		t.Error("the first theme is not One Dark")
	}
	for _, x := range []*view.Theme{view.OneLight, view.OneDark} {
		if saveTheme(x); loadTheme() != x {
			t.Errorf("%s was not remembered", x.Name)
		}
	}
	for text, want := range map[string]*view.Theme{"one-light": view.OneLight, " one-light \n\n": view.OneLight, "one-dark\n": view.OneDark, "": view.OneDark, "\x00blue": view.OneDark} {
		if err := os.WriteFile(filepath.Join(support(), "theme"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if loadTheme() != want {
			t.Errorf("%q does not give %s", text, want.Name)
		}
	}
}

// By its address, a project is read from the user's clone or from a hidden copy.
func TestSource(t *testing.T) {
	h := testrepo.NewHub(t)
	t.Setenv("HOME", t.TempDir()) // which holds the cache
	t.Setenv("XDG_CACHE_HOME", "")
	at := github.Address{Host: "github.com", Owner: "acme", Name: "app"}
	with := func(remotes ...string) string {
		g := testrepo.New(t)
		for i := 0; i < len(remotes); i += 2 {
			g.Git("remote", "add", remotes[i], remotes[i+1])
		}
		return g.Dir
	}
	bare, broken := t.TempDir(), t.TempDir()
	h.Git("init", "-q", "--bare", bare)
	os.WriteFile(filepath.Join(broken, ".git"), []byte("gitdir: /nowhere\n"), 0o644)
	for name, x := range map[string]struct {
		dir   string
		clone bool
	}{
		"origin":        {h.Mine.Dir, true},
		"upstream":      {with("origin", "git@github.com:me/app", "upstream", "git@github.com:acme/app"), true},
		"another":       {with("origin", "https://github.com/me/other"), false},
		"another host":  {with("origin", "git@gitlab.com:acme/app"), false},
		"ssh alias":     {with("origin", "work:acme/app"), false},
		"no repository": {t.TempDir(), false},
		"bare":          {bare, false},
		"broken":        {broken, false},
	} {
		here, _ := git.Open(t.Context(), x.dir)
		t.Setenv("GIT_PREFIX", "elsewhere/") // of those that inloop removes, one that does no harm in a clone
		r, err := source(t.Context(), here, &at)
		if err != nil {
			t.Fatal(name, err)
		}
		if r.Hidden() == x.clone {
			t.Errorf("%s: hidden %v", name, r.Hidden())
		}
		if _, stays := os.LookupEnv("GIT_PREFIX"); stays != x.clone {
			t.Errorf("%s: GIT_PREFIX stays %v", name, stays)
		}
		os.Unsetenv("GIT_PREFIX")
		if r.Hidden() {
			if !strings.Contains(r.Top, cache("projects")+"/") {
				t.Error(name, r.Top)
			}
			r.RemoveCopy()
		}
	}
	if es, _ := os.ReadDir(cache("projects")); len(es) != 0 {
		t.Error(es)
	}
}

// The theme is the same after inloop starts again. An unknown one is One Dark.
func TestSavedTheme(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	if got := loadTheme(); got != view.OneDark {
		t.Errorf("inloop begins with %s", got.Name)
	}
	for _, th := range view.Themes {
		saveTheme(th)
		if got := loadTheme(); got != th {
			t.Errorf("%s was saved, and %s came back", th.Name, got.Name)
		}
	}
	save("theme", "no-such-theme")
	if got := loadTheme(); got != view.OneDark {
		t.Errorf("an unknown theme gives %s", got.Name)
	}
}

const pull = "https://github.com/acme/app/pull/12"

// saved makes the folder of zm, as inloop was called before, in the home folder
// of a test. It holds a theme and a comment that is not sent.
func saved(t *testing.T) (dir string) {
	t.Helper()
	dir = filepath.Join(filepath.Dir(support()), "zm")
	s, err := draft.New(dir, pull)
	if err == nil {
		err = s.Put(&draft.Draft{Pull: pull, Path: "a.go", Text: "not sent", Time: time.Now(), OnFile: true})
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "theme"), []byte("one-light\n"), 0o644)
	}
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func there(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// home gives the test a home folder of its own.
func home(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
}

// has fails unless a folder holds what saved made.
func has(t *testing.T, dir string) {
	t.Helper()
	s, _ := draft.New(dir, pull)
	if ds, err := s.List(); err != nil || len(ds) != 1 || ds[0].Text != "not sent" {
		t.Error("the comment is not there", ds, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "theme")); string(b) != "one-light\n" {
		t.Errorf("the theme is %q", b)
	}
}

func TestAdopt(t *testing.T) {
	home(t)
	if err := adopt(); err != nil || there(support()) {
		t.Fatal("without a folder of zm:", err)
	}
	was := saved(t)
	if err := adopt(); err != nil || there(was) {
		t.Fatal("the folder of zm is still there:", err)
	}
	has(t, support())
	if loadTheme() != view.OneLight {
		t.Error("the theme is lost")
	}
	if unlock, err := draft.Lock(support()); err != nil {
		t.Error("comments cannot be sent after the move:", err)
	} else {
		unlock()
	}
	// A zm that still runs makes a folder again. It must not replace the new one.
	saved(t)
	os.WriteFile(filepath.Join(was, "theme"), []byte("one-dark\n"), 0o644)
	if err := adopt(); err != nil || !there(was) {
		t.Error("with both folders:", err)
	}
	has(t, support())
}

// The first zm had no folder for comments, and so no lock.
func TestAdoptWithoutComments(t *testing.T) {
	home(t)
	was := saved(t)
	os.RemoveAll(filepath.Join(was, "comments"))
	if err := adopt(); err != nil || there(was) || loadTheme() != view.OneLight {
		t.Error(err)
	}
}

// If the folder moved while zm sends, the sent comments would be listed again.
func TestAdoptWhileSending(t *testing.T) {
	home(t)
	was := saved(t)
	unlock, err := draft.Lock(was)
	if err != nil {
		t.Fatal(err)
	}
	if err := adopt(); err == nil || !strings.Contains(err.Error(), "is sending") || there(support()) {
		t.Error(err)
	}
	has(t, was)
	unlock()
	if err := adopt(); err != nil {
		t.Error(err)
	}
	has(t, support())
}

func TestAdoptFails(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("nothing is forbidden to root")
	}
	home(t)
	was := saved(t)
	above := filepath.Dir(was)
	os.Chmod(above, 0o500)
	defer os.Chmod(above, 0o700)
	if err := adopt(); err == nil || !strings.Contains(err.Error(), was) || !strings.Contains(err.Error(), support()) || there(support()) {
		t.Error(err)
	}
	has(t, was)
}

// Whatever is wrong with the old folder, inloop stops and leaves it alone.
func TestAdoptStops(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("nothing is forbidden to root")
	}
	for name, x := range map[string]struct {
		path func(was string) string // what may not be read
		want string
	}{
		"lock":   {func(was string) string { return filepath.Join(was, "comments", "lock") }, "cannot be locked. Quit zm, and rename "},
		"folder": {func(was string) string { return filepath.Dir(was) }, "cannot look for the folder of zm"},
	} {
		home(t)
		was := saved(t)
		if name == "lock" {
			unlock, err := draft.Lock(was) // makes the file
			if err != nil {
				t.Fatal(err)
			}
			unlock()
		}
		p := x.path(was)
		i, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		os.Chmod(p, 0)
		err = adopt()
		os.Chmod(p, i.Mode().Perm())
		if err == nil || !strings.Contains(err.Error(), x.want) || there(support()) {
			t.Errorf("%s: %v", name, err)
		}
		has(t, was)
	}
}

// The folder can be a link, also to a disk that is not there now.
func TestAdoptLink(t *testing.T) {
	home(t)
	was := saved(t)
	disk := filepath.Join(t.TempDir(), "disk")
	os.Rename(was, disk+" away")
	if err := os.Symlink(disk, was); err != nil {
		t.Fatal(err)
	}
	if err := adopt(); err == nil || !strings.Contains(err.Error(), "cannot be read") || !there(was) || there(support()) {
		t.Error("without the disk:", err)
	}
	os.Rename(disk+" away", disk)
	if err := adopt(); err != nil || there(was) {
		t.Error(err)
	}
	has(t, support())
}

func TestAdoptWithoutHome(t *testing.T) {
	home(t)
	t.Setenv("HOME", "")
	if err := adopt(); err != nil {
		t.Error(err)
	}
}

// Where no folder of zm can be, inloop starts as if it had never been called zm.
func TestAdoptFile(t *testing.T) {
	home(t)
	was := filepath.Join(filepath.Dir(support()), "zm")
	os.MkdirAll(filepath.Dir(was), 0o700)
	if err := os.WriteFile(was, []byte("a file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := adopt(); err != nil || !there(was) || there(support()) {
		t.Error("with a file called zm:", err)
	}
	t.Setenv("HOME", was)
	if err := adopt(); err != nil {
		t.Error("with a file as the home folder:", err)
	}
}

// Several can start at once. None of them may stop, or bring the old folder back.
func TestAdoptTogether(t *testing.T) {
	for range 20 {
		home(t)
		was := saved(t)
		var all sync.WaitGroup
		for range 8 {
			all.Go(func() {
				if err := adopt(); err != nil {
					t.Error(err)
				}
			})
		}
		all.Wait()
		if there(was) {
			t.Error("the folder of zm is there again")
		}
		has(t, support())
	}
}

// A start moves the folder before it makes a temporary copy, which fails here. If
// the folder cannot move, the start ends before that.
func TestStartAdopts(t *testing.T) {
	home(t)
	was := saved(t)
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\nexit 1\n"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	c := filepath.Dir(filepath.Dir(cache("projects")))
	os.MkdirAll(filepath.Dir(c), 0o700)
	if err := os.WriteFile(c, nil, 0o600); err != nil { // no folder can be made in a file
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	args, out := os.Args, os.Stderr
	defer func() { os.Args, os.Stderr = args, out }()
	os.Args = []string{"inloop", "review", "https://github.com/acme/app"}
	os.Stderr, _ = os.CreateTemp(t.TempDir(), "")
	unlock, err := draft.Lock(was)
	if err != nil {
		t.Fatal(err)
	}
	n := run()
	unlock()
	if b, _ := os.ReadFile(os.Stderr.Name()); n != 1 || !strings.Contains(string(b), "is sending") || strings.Count(string(b), "\n") != 1 || there(support()) {
		t.Errorf("while zm sends: status %d, %s", n, b)
	}
	has(t, was)
	if n := run(); n != 1 {
		t.Error("status", n)
	}
	if there(was) {
		t.Error("the folder of zm has not moved")
	}
	has(t, support())
}
