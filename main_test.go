package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zm/internal/git"
	"zm/internal/github"
	"zm/internal/testrepo"
	"zm/internal/view"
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
	args, out := os.Args, os.Stderr
	defer func() { os.Args, os.Stderr = args, out }()
	for _, in := range []string{"-r", "-r nosuch", "-r a", "-r HEAD HEAD HEAD", "-r HEAD:a", "-r HEAD -- ../x", "HEAD", "-x", "review x", "review -r HEAD", "review", "review https://github.com/a/b", "review https://github.com/a/b c", "review https://github.com/a", "review git@github.com:a/b", "a b", "-- a b", "--", "none.md", "-- -x", "/dev/null", "-", "a:0", "a:1:0", ".:3", "none:3", "none:3:4"} {
		f, err := os.CreateTemp(t.TempDir(), "")
		if err != nil {
			t.Fatal(err)
		}
		os.Args, os.Stderr = append([]string{"zm"}, strings.Fields(in)...), f
		n := run()
		b, _ := os.ReadFile(f.Name())
		if n != 2 || (strings.HasPrefix(in, "-r") || strings.HasPrefix(in, "review") || in != "-" && in != "-x") && strings.Count(string(b), "\n") != 1 || !strings.HasPrefix(string(b), "zm") {
			t.Errorf("%s: status %d, %s", in, n, b)
		}
	}
	if es, _ := os.ReadDir(cache("projects")); len(es) != 0 {
		t.Error("a copy is left", es)
	}
}

func TestPath(t *testing.T) {
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(d)
	for _, n := range []string{"a.md", "review", "-x"} {
		if err := os.WriteFile(n, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for in, want := range map[string]string{"a.md": "/a.md", "./review": "/review", "-- review": "/review", "-- -x": "/-x", ".": "", "a.md:12:5": "/a.md"} {
		if got, err := path(strings.Fields(in)); err != nil || got.Path != d+want || got.Dir != (in == ".") {
			t.Errorf("%s: %v %v", in, got, err)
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
		t.Setenv("GIT_PREFIX", "elsewhere/") // of those that zm removes, one that does no harm in a clone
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

// The theme is the same after zm starts again. An unknown one is One Dark.
func TestSavedTheme(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	if got := loadTheme(); got != view.OneDark {
		t.Errorf("zm begins with %s", got.Name)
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
