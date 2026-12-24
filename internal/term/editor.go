package term

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"zm/internal/view"
)

// lineArgs gives the arguments that open a file at a line. The second result
// is false if zm does not know the editor.
func lineArgs(editor, path string, line int) ([]string, bool) {
	if line <= 0 {
		return []string{path}, true
	}
	switch program(editor) {
	case "vi", "vim", "nvim", "view", "gvim", "mvim", "ex", "nano", "pico", "emacs", "emacsclient", "mg", "micro", "kak", "joe", "jed", "ne", "gedit":
		return []string{fmt.Sprintf("+%d", line), path}, true
	case "code", "code-insiders", "codium", "vscodium", "cursor", "windsurf":
		return []string{"--goto", fmt.Sprintf("%s:%d", path, line)}, true
	case "zed", "zed-preview", "zeditor", "subl", "hx", "helix":
		return []string{fmt.Sprintf("%s:%d", path, line)}, true
	}
	return []string{path}, false
}

// waitArg is the option for editors whose command returns at once. It is empty
// for others, and if the user's command has it already.
func waitArg(editor string) string {
	long, short := "", ""
	switch program(editor) {
	case "code", "code-insiders", "codium", "vscodium", "cursor", "windsurf", "zed", "zed-preview", "zeditor", "subl", "mate":
		long, short = "--wait", "-w"
	case "gvim", "mvim":
		long, short = "--nofork", "-f"
	}
	for _, x := range strings.Fields(editor) {
		if x == long || x == short {
			return ""
		}
	}
	return long
}

// program takes the name out of a command such as "/usr/bin/vim -f".
func program(editor string) string {
	e := strings.TrimSpace(editor)
	if e == "" {
		return ""
	}
	if q := e[0]; q == '"' || q == '\'' {
		if i := strings.IndexByte(e[1:], q); i >= 0 {
			return filepath.Base(e[1 : 1+i])
		}
	}
	var b strings.Builder
	for i := 0; i < len(e) && e[i] != ' ' && e[i] != '\t'; i++ {
		if e[i] == '\\' && i+1 < len(e) {
			i++
		}
		b.WriteByte(e[i])
	}
	return filepath.Base(b.String())
}

// edit runs the editor as git does, through the shell, and waits for it.
func edit(e *view.Edit) (string, error) {
	args, known := lineArgs(e.Command, e.Path, e.Line)
	if w := waitArg(e.Command); e.Wait && w != "" {
		args = append([]string{w}, args...)
	}
	c := exec.Command("/bin/sh", append([]string{"-c", e.Command + ` "$@"`, e.Command}, args...)...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	// Ctrl+C belongs to the editor while it runs.
	quiet := make(chan os.Signal, 4)
	signal.Notify(quiet, syscall.SIGINT, syscall.SIGQUIT)
	defer signal.Stop(quiet)
	err := c.Run()
	if !known {
		return fmt.Sprintf("zm cannot pass a line number to this editor. The line is %d", e.Line), err
	}
	return "", err
}
