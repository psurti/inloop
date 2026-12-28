// zm shows git changes and commits in the terminal, and helps to resolve merge
// conflicts. It also shows files and folders that are named by their path.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"

	"zm/internal/colour"
	"zm/internal/doc"
	"zm/internal/files"
	"zm/internal/git"
	"zm/internal/github"
	"zm/internal/page"
	"zm/internal/term"
	"zm/internal/view"
)

const usage = `zm shows the uncommitted changes and the commits of the git repository in the
current folder. It changes a file only when you resolve its merge conflicts.

usage: zm                                      uncommitted changes and history
       zm -r REVISION [-- PATH...]             a commit and the working files
       zm -r REVISION REVISION [-- PATH...]    two commits
       zm review [ADDRESS]                     the open pull requests on GitHub
       zm PATH                                 a file, or the files of a folder
       zm FILE:LINE[:COLUMN]                   a file at a line

-r takes the revisions that git diff takes:

  zm -r HEAD~2              everything since that commit, uncommitted changes too
  zm -r HEAD~2^!            that commit alone
  zm -r main feature        two branches. main..feature means the same
  zm -r main...feature      what feature changed since it left main

zm review needs GitHub's command gh, and fetches the commits of each pull request
that you open. It creates no branch. It sends only comments that you write there,
after you confirm a list of them. To follow names through the code, or to open a file
in the editor, it checks out the pull request in a temporary worktree, and removes that
when it ends.

zm review https://github.com/owner/name shows those of any project, and an address that
ends in /pull/7 opens that one. Unless the current folder is in a clone of the project, zm
downloads the files of a pull request to a temporary copy when you open it, and the history
when you first press B. It removes the copy when it ends, unless you changed something there.

zm PATH shows a file as it is now, inside or outside a repository, and Markdown as a
page. It shows no changes. For a file called review, type zm ./review, because zm review
shows pull requests. zm FILE:120 or FILE:120:8 starts at that line and column, in the
text of a Markdown file. If a file has that whole name, zm opens that one instead.

Press ? inside zm for its keys. Set NO_COLOR=1 to turn colour off.
`

func main() {
	doc.AppleTerminal = os.Getenv("TERM_PROGRAM") == "Apple_Terminal"
	page.Child() // does not return in a hidden copy
	os.Exit(run())
}

// revisions reads the words after -r. git explains the revisions later.
func revisions(args []string) (q git.Question, err error) {
	q.Revisions = args
	if i := slices.Index(args, "--"); i >= 0 {
		q.Revisions, q.Paths = args[:i], args[i+1:]
	}
	for _, w := range q.Revisions {
		if w == "" || w[0] == '-' {
			return q, fmt.Errorf("%q is not a revision", w)
		}
	}
	switch n := len(q.Revisions); {
	case n == 0:
		return q, errors.New("-r needs a revision, such as HEAD~2 or main..feature")
	case n > 2:
		return q, errors.New("-r takes one or two revisions. Put paths after --")
	}
	return q, nil
}

// path reads the words that name a file or a folder.
func path(args []string) (*files.Target, error) {
	if args[0] == "--" {
		args = args[1:]
	}
	if len(args) != 1 {
		return nil, errors.New("give one path. To compare revisions, use zm -r")
	}
	t, err := files.Find(args[0])
	return &t, err
}

func run() int {
	var ask *git.Question
	wrong := func(err error) int {
		fmt.Fprintln(os.Stderr, "zm:", doc.Clean(err.Error()))
		return 2
	}
	review := false
	var place *github.Address // of the project to review, or nil for that of the current folder
	var read *files.Target
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "-r":
			q, err := revisions(os.Args[2:])
			if err != nil {
				return wrong(err)
			}
			ask = &q
		case "review":
			if len(os.Args) > 3 {
				return wrong(errors.New("review takes only one address"))
			}
			if len(os.Args) == 3 {
				p, err := github.ParseAddress(os.Args[2])
				if err != nil {
					return wrong(err)
				}
				place = &p
			}
			review = true
		case "-h", "--help", "help":
			fmt.Print(usage)
			return 0
		case "-v", "--version", "version":
			fmt.Println("zm", version())
			return 0
		default:
			if w := os.Args[1]; w == "--" || !strings.HasPrefix(w, "-") {
				var err error
				if read, err = path(os.Args[1:]); err != nil {
					return wrong(err)
				}
			}
		}
		if ask == nil && !review && read == nil {
			fmt.Fprintf(os.Stderr, "zm does not know %q\n\n%s", os.Args[1], usage)
			return 2
		}
	}
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "zm:", doc.Clean(err.Error()))
		return 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel() // stops git commands that still run
	var dir string
	var repo *git.Repo
	var err error
	if read == nil {
		if dir, err = os.Getwd(); err != nil {
			return fail(err)
		}
		// By its address, a project can be read from any folder.
		if repo, err = git.Open(ctx, dir); err != nil && (place == nil || err == git.ErrNoGit) {
			return fail(err)
		}
	}
	var cmp *git.Comparison
	if ask != nil {
		ask.Dir = dir
		if cmp, err = repo.Resolve(*ask); err != nil {
			return wrong(err)
		}
	}
	var hub *github.Client
	number := 0
	if review {
		if hub, err = github.New(dir); err != nil {
			return wrong(err)
		}
		if place != nil {
			hub.Project, number = place.Project(), place.Number
			if repo, err = source(ctx, repo, place); err != nil {
				return fail(err)
			}
		}
		hub.Dir = repo.Top
	}
	go git.SweepCopies(ctx, cache("projects"))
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
		Theme:      loadTheme(),
		SaveTheme:  saveTheme,
		Mono:       os.Getenv("NO_COLOR") != "",
		Helper:     page.NewHelper(ctx),
		Support:    support(),
		Trees:      cache("worktrees"),
		Compare:    cmp,
		Review:     hub,
		Pull:       number,
		Read:       read,
	})
	defer func() {
		for _, s := range a.Close() {
			fmt.Fprintln(os.Stderr, "zm:", doc.Clean(s))
		}
	}()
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

// zm remembers two choices, the colouring engine and the theme, each in a file
// of its own. It works normally if a file cannot be read or written.
func load(choice string) string {
	d := support()
	if d == "" {
		return ""
	}
	b, _ := os.ReadFile(filepath.Join(d, choice))
	return strings.TrimSpace(string(b))
}

func save(choice, s string) {
	d := support()
	if d == "" || os.MkdirAll(d, 0o755) != nil {
		return
	}
	os.WriteFile(filepath.Join(d, choice), []byte(s+"\n"), 0o644)
}

// support is zm's own folder in ~/Library/Application Support, or in ~/.config on Linux.
func support() string {
	d, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "zm")
}

// source gives the repository for the pull requests of a project: the one of
// the current folder if it is a clone of the project, or else a hidden copy.
func source(ctx context.Context, here *git.Repo, p *github.Address) (*git.Repo, error) {
	if here != nil {
		if _, err := here.RemoteFor(p.Project(), nil); err == nil {
			return here, nil
		}
	}
	below := cache("projects")
	if below == "" {
		return nil, errors.New("zm found no folder for a temporary copy of the project")
	}
	gh, err := exec.LookPath("gh")
	if err != nil {
		return nil, github.ErrNoGh
	}
	r, err := git.NewCopy(ctx, below, p.URL(), gh)
	if err != nil {
		return nil, fmt.Errorf("the temporary copy of the project cannot be made: %w", err)
	}
	for _, s := range git.Strays { // for language servers and the editor
		os.Unsetenv(s)
	}
	return r, nil
}

// cache is a folder for temporary worktrees or copies. Backups and searches of
// the computer leave it out.
func cache(name string) string {
	d, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "zm", name)
}

func loadEngine() colour.Engine {
	if load("engine") == "textmate" {
		return colour.TextMate
	}
	return colour.TreeSitter
}

func saveEngine(e colour.Engine) {
	save("engine", map[colour.Engine]string{colour.TreeSitter: "tree-sitter", colour.TextMate: "textmate"}[e])
}

var themeNames = map[*view.Theme]string{view.OneDark: "one-dark", view.OneLight: "one-light", view.ReaderLight: "reader-light"}

func loadTheme() *view.Theme {
	name := load("theme")
	for t, n := range themeNames {
		if n == name {
			return t
		}
	}
	return view.OneDark
}

func saveTheme(t *view.Theme) { save("theme", themeNames[t]) }
