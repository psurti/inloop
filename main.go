// zm shows git changes and commits in the terminal, and helps to resolve merge
// conflicts.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"

	"zm/internal/colour"
	"zm/internal/doc"
	"zm/internal/git"
	"zm/internal/page"
	"zm/internal/term"
	"zm/internal/view"
)

const usage = `zm shows the uncommitted changes and the commits of the git repository in the
current folder. It changes a file only when you resolve its merge conflicts.

usage: zm

Press ? inside zm for its keys. Set NO_COLOR=1 to turn colour off.
`

func main() {
	doc.AppleTerminal = os.Getenv("TERM_PROGRAM") == "Apple_Terminal"
	page.Child() // does not return in a hidden copy
	os.Exit(run())
}

func run() int {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "-h", "--help", "help":
			fmt.Print(usage)
			return 0
		case "-v", "--version", "version":
			fmt.Println("zm", version())
			return 0
		}
		fmt.Fprint(os.Stderr, "zm takes no arguments\n\n", usage)
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "zm:", doc.Clean(err.Error()))
		return 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel() // stops git commands that still run
	dir, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	repo, err := git.Open(ctx, dir)
	if err != nil {
		return fail(err)
	}
	wake := make(chan struct{}, 1)
	a := view.New(repo, loadEngine(), view.Hooks{
		Wake: func() {
			select {
			case wake <- struct{}{}:
			default:
			}
		},
		Copy:       term.Copy,
		SaveEngine: saveEngine,
		Helper:     page.NewHelper(ctx),
		Support:    support(),
	})
	sig, err := term.Run(a, wake)
	if err != nil {
		return fail(err)
	}
	if s, ok := sig.(syscall.Signal); ok {
		return 128 + int(s)
	}
	return 0
}

func version() string {
	if i, ok := debug.ReadBuildInfo(); ok {
		return i.Main.Version
	}
	return "unknown"
}

// The colouring engine is the one choice that zm remembers. It works normally
// if the file cannot be read or written.
func engineFile() string {
	if d := support(); d != "" {
		return filepath.Join(d, "engine")
	}
	return ""
}

// support is zm's own folder in ~/Library/Application Support.
func support() string {
	d, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "zm")
}

func loadEngine() colour.Engine {
	b, _ := os.ReadFile(engineFile())
	if strings.TrimSpace(string(b)) == "textmate" {
		return colour.TextMate
	}
	return colour.TreeSitter
}

func saveEngine(e colour.Engine) {
	p := engineFile()
	if p == "" || os.MkdirAll(filepath.Dir(p), 0o755) != nil {
		return
	}
	s := map[colour.Engine]string{colour.TreeSitter: "tree-sitter", colour.TextMate: "textmate"}[e]
	os.WriteFile(p, []byte(s+"\n"), 0o644)
}
