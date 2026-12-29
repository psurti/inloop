package term

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/psurti/inloop/internal/view"
)

func TestLineArgs(t *testing.T) {
	for _, c := range []struct {
		editor, want string
		known        bool
	}{
		{"vim", "+40 /a b", true}, {"/usr/bin/nano -w", "+40 /a b", true}, {"emacsclient -nw", "+40 /a b", true},
		{"code --wait", "--goto /a b:40", true}, {"zed --wait", "/a b:40", true},
		{`"/Applications/My Editor/bin/code" -w`, "--goto /a b:40", true}, {`/Apps/My\ Editor/hx`, "/a b:40", true},
		{"strange", "/a b", false}, {"", "/a b", false},
	} {
		a, ok := lineArgs(c.editor, "/a b", 40)
		if strings.Join(a, " ") != c.want || ok != c.known {
			t.Errorf("%s: %q %v", c.editor, a, ok)
		}
	}
	if a, ok := lineArgs("strange", "/a", 0); len(a) != 1 || !ok {
		t.Error("without a line there is nothing to report")
	}
}

func TestEditRunsThroughTheShell(t *testing.T) {
	d := t.TempDir()
	out := filepath.Join(d, "out")
	ed := filepath.Join(d, "vi")
	os.WriteFile(ed, []byte("#!/bin/sh\nprintf '%s|' \"$@\" > '"+out+"'\n"), 0o755)
	if _, err := edit(&view.Edit{Command: ed + " -x", Path: "/tmp/$(touch bad) 'q'", Line: 7}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != "-x|+7|/tmp/$(touch bad) 'q'|" {
		t.Errorf("the editor got %q", b)
	}
	if note, err := edit(&view.Edit{Command: "false", Path: "/x", Line: 7}); err == nil || !strings.Contains(note, "7") {
		t.Errorf("%q %v", note, err)
	}
}

func TestWaitArg(t *testing.T) {
	for in, want := range map[string]string{
		"vim": "", "nano": "", "emacsclient -t": "",
		"code": "--wait", "/usr/local/bin/zed": "--wait", `"/Applications/My Apps/subl" -n`: "--wait",
		"code --wait": "", "subl -w": "", "gvim": "--nofork", "mvim -f": "",
	} {
		if got := waitArg(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

func TestColumnArgs(t *testing.T) {
	before := "\tl\u00f6\U0001f44d(" // 9 bytes, 5 characters, 6 in JavaScript
	for in, want := range map[string]string{
		"vim -f": "+call cursor(40,10)|/a b", "nvim": "+call cursor(40,10)|/a b", "zed --wait": "/a b:40:6",
		"code": "--goto|/a b:40:7", "emacs": "", "nano": "", "hx": "", "strange": "", "": "",
	} {
		if got := strings.Join(columnArgs(in, "/a b", 40, before), "|"); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
	if columnArgs("vim", "/a", 40, "") != nil || columnArgs("vim", "/a", 0, "x") != nil {
		t.Error("a column without a line or text")
	}
}

func TestVimOpensAtTheCharacter(t *testing.T) {
	if _, err := os.Stat("/usr/bin/vim"); err != nil {
		t.Skip("needs vim")
	}
	d := t.TempDir()
	f, out := filepath.Join(d, "a.go"), filepath.Join(d, "out")
	os.WriteFile(f, []byte("one\n\tl\u00f6ad(path, name)\n"), 0o600)
	args := columnArgs("vim", f, 2, "\tl\u00f6ad(path, ")
	c := exec.Command("/usr/bin/vim", append([]string{"-u", "NONE", "-N", "-es", args[1], args[0]}, "-c", "call writefile([expand('<cword>')], '"+out+"')", "-c", "q")...)
	c.Run()
	if b, _ := os.ReadFile(out); string(b) != "name\n" {
		t.Errorf("vim is on %q", b)
	}
}
