package term

import (
	"encoding/base64"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// Copy puts text on the clipboard.
func Copy(s string) error {
	cs := copiers(runtime.GOOS, os.Getenv)
	var err error
	for _, args := range cs {
		c := exec.Command(args[0], args[1:]...)
		c.Env = append(os.Environ(), "LC_CTYPE=UTF-8") // otherwise pbcopy loses some text
		c.Stdin = strings.NewReader(s)
		if err = c.Run(); err == nil {
			return nil
		}
	}
	if runtime.GOOS == "darwin" {
		return err
	}
	// Without such a program, or over ssh, the terminal can do it. It does not
	// say whether it did.
	t, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer t.Close()
	_, err = t.WriteString(askTerminal(s))
	return err
}

// copiers gives the commands that can reach the clipboard, the best one first.
func copiers(system string, env func(string) string) (cs [][]string) {
	if system == "darwin" {
		return [][]string{{"pbcopy"}}
	}
	if env("WAYLAND_DISPLAY") != "" {
		cs = append(cs, []string{"wl-copy"})
	}
	if env("DISPLAY") != "" {
		cs = append(cs, []string{"xclip", "-selection", "clipboard"}, []string{"xsel", "--clipboard", "--input"})
	}
	return cs
}

// askTerminal is the request to a terminal to put text on the clipboard, OSC 52.
func askTerminal(s string) string {
	return "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(s)) + "\x1b\\"
}
