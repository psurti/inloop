package lsp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProject(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	for _, p := range []string{".git", "go.mod", "loose", "mod/sub", "repo/.git", "repo/mod/sub", "linked"} {
		os.MkdirAll(filepath.Join(home, p), 0o755)
	}
	for _, p := range []string{"mod/go.mod", "repo/mod/go.mod", "linked/.git", "mod/sub/package.json"} {
		os.WriteFile(filepath.Join(home, p), nil, 0o644)
	}
	for in, want := range map[string]string{
		"x.go":       "", // the home folder has .git and go.mod, and is no project all the same
		"loose/x.go": "loose", "mod/sub/x.go": "mod", "mod/sub/x.ts": "mod/sub", "repo/mod/sub/x.go": "repo", "linked/x.go": "linked",
	} {
		s, err := For(in)
		if err != nil {
			t.Fatal(err)
		}
		if want != "" {
			want = filepath.Join(home, want)
		}
		if got := s.Project(filepath.Join(home, in)); got != want {
			t.Errorf("%s: %q, not %q", in, got, want)
		}
	}
	s, _ := For("x.go")
	if got := s.Project("/x.go"); got != "" {
		t.Error("/: ", got)
	}
}

func TestHere(t *testing.T) {
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"a/.git", "a/sub", "a/in/.git", "b/sub"} {
		os.MkdirAll(filepath.Join(top, p), 0o755)
	}
	os.Symlink(filepath.Join(top, "a"), filepath.Join(top, "link"))
	for _, c := range []struct {
		in, project string
		want        bool
	}{
		{"a", "a", true}, {"a/sub", "a", true}, {"link/sub", "a", true},
		{"a", "a/in", false}, {"a/in", "a", false}, {"b/sub", "a", false}, {"b/sub", "b", false},
	} {
		t.Chdir(filepath.Join(top, c.in))
		if got := Here(filepath.Join(top, c.project)); got != c.want {
			t.Errorf("in %s, %s: %v", c.in, c.project, got)
		}
	}
}
