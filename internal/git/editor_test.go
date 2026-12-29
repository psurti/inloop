package git

import (
	"context"
	"os"
	"testing"

	"github.com/psurti/inloop/internal/testrepo"
)

// A repository around the file must not choose the program.
func TestEditorOutsideRepositories(t *testing.T) {
	g := testrepo.New(t)
	g.Git("config", "core.editor", "from-the-repository")
	for _, v := range []string{"GIT_EDITOR", "VISUAL", "EDITOR"} {
		t.Setenv(v, "")
		os.Unsetenv(v)
	}
	mine := t.TempDir() + "/config"
	if err := os.WriteFile(mine, []byte("[core]\n\teditor = my-own\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", mine)
	t.Chdir(g.Dir)
	t.Setenv("GIT_DIR", g.Dir+"/.git")
	if s := Editor(context.Background()); s != "my-own" {
		t.Error(s)
	}
	os.Unsetenv("GIT_DIR")
	if s := Editor(context.Background()); s != "my-own" {
		t.Error(s)
	}
	r, err := Open(context.Background(), g.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if s := r.Editor(); s != "from-the-repository" {
		t.Error("in a repository: ", s)
	}
	t.Setenv("PATH", "")
	if s := Editor(context.Background()); s != "vi" {
		t.Error("without git: ", s)
	}
}
