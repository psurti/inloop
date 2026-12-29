// inloop shows git changes and commits in the terminal, and helps to resolve merge
// conflicts. It also shows files and folders that are named by their path.
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/psurti/inloop/internal/colour"
	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/draft"
	"github.com/psurti/inloop/internal/files"
	"github.com/psurti/inloop/internal/git"
	"github.com/psurti/inloop/internal/github"
	"github.com/psurti/inloop/internal/page"
	"github.com/psurti/inloop/internal/term"
	"github.com/psurti/inloop/internal/view"
)

const usage = `inloop shows the uncommitted changes and the commits of the git repository in
the current folder. It changes a file only when you resolve its merge conflicts.

usage: inloop                                    uncommitted changes and history
       inloop -r REVISION [-- PATH...]           a commit and the working files
       inloop -r REVISION REVISION [-- PATH...]  two commits
       inloop review [ADDRESS]                   open pull requests on GitHub
       inloop diff OLD NEW [NAME]                two files, or two folders
       inloop PATH                               a file, or files of a folder
       inloop FILE:LINE[:COLUMN]                 a file at a line

-r takes the revisions that git diff takes:

  inloop -r HEAD~2              everything since that commit, uncommitted changes too
  inloop -r HEAD~2^!            that commit alone
  inloop -r main feature        two branches. main..feature means the same
  inloop -r main...feature      what feature changed since it left main

inloop review needs GitHub's command gh, and fetches the commits of each pull request
that you open. It creates no branch. It sends only comments that you write there,
after you confirm a list of them. To follow names through the code, or to open a file
in the editor, it checks out the pull request in a temporary worktree, and removes that
when it ends.

inloop review https://github.com/owner/name shows those of any project, and an address
that ends in /pull/7 opens that one. Unless the current folder is in a clone of the
project, inloop downloads the files of a pull request to a temporary copy when you open
it, and the history when you first press B. It removes the copy when it ends, unless you
changed something there.

inloop diff compares two paths, with or without a repository. NAME is what to call a file.
To make inloop the tool of git difftool:

  git config --global diff.tool inloop
  git config --global difftool.inloop.cmd 'inloop diff "$LOCAL" "$REMOTE" "$MERGED"'

git difftool then opens inloop for one file after the other, and git difftool -d opens it once
for all of them.

inloop PATH shows a file as it is now, inside or outside a repository, and Markdown as a
page. It shows no changes. For a file called review or diff, type inloop ./review or
inloop ./diff. inloop FILE:120 or FILE:120:8 starts at that line and column, in the text
of a Markdown file. If a file has that whole name, inloop opens that one instead.

Press ? inside inloop for its keys. Set NO_COLOR=1 to turn colour off.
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

// pair reads the words after diff. git gives an empty name where it has none.
func pair(ctx context.Context, args []string) (*git.Repo, *git.Comparison, error) {
	if len(args) < 2 || len(args) > 3 {
		return nil, nil, errors.New("diff takes two files or two folders. For a file called diff, use inloop ./diff")
	}
	name := ""
	if len(args) == 3 {
		name = args[2]
	}
	return git.OpenPair(ctx, args[0], args[1], name)
}

// path reads the words that name a file or a folder.
func path(args []string) (*files.Target, error) {
	if args[0] == "--" {
		args = args[1:]
	}
	if len(args) != 1 {
		return nil, errors.New("give one path. To compare revisions, use inloop -r")
	}
	t, err := files.Find(args[0])
	return &t, err
}

func run() int {
	var ask *git.Question
	wrong := func(err error) int {
		fmt.Fprintln(os.Stderr, "inloop:", doc.Clean(err.Error()))
		return 2
	}
	review, two := false, false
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
		case "diff":
			two = true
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
			fmt.Println("inloop", version())
			return 0
		default:
			if w := os.Args[1]; w == "--" || !strings.HasPrefix(w, "-") {
				var err error
				if read, err = path(os.Args[1:]); err != nil {
					return wrong(err)
				}
			}
		}
		if ask == nil && !review && !two && read == nil {
			fmt.Fprintf(os.Stderr, "inloop does not know %q\n\n%s", os.Args[1], usage)
			return 2
		}
	}
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "inloop:", doc.Clean(err.Error()))
		return 1
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel() // stops git commands that still run
	var dir string
	var repo *git.Repo
	var cmp *git.Comparison
	var err error
	if two {
		if repo, cmp, err = pair(ctx, os.Args[2:]); err != nil {
			return wrong(err)
		}
	} else if read == nil {
		if dir, err = os.Getwd(); err != nil {
			return fail(err)
		}
		// By its address, a project can be read from any folder.
		if repo, err = git.Open(ctx, dir); err != nil && (place == nil || err == git.ErrNoGit) {
			return fail(err)
		}
	}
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
	}
	if err = adopt(); err != nil {
		return fail(err)
	}
	if review {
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
			fmt.Fprintln(os.Stderr, "inloop:", doc.Clean(s))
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

// inloop remembers two choices, the colouring engine and the theme, each in a file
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

// support is inloop's own folder in ~/Library/Application Support, or in ~/.config on Linux.
func support() string {
	d, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "inloop")
}

// adopt moves what the user saved while inloop was called zm: choices, conflict
// decisions, backups and comments that are not sent. It does so once, and never
// if inloop has a folder already. After an error, inloop must not go on: it would
// make a folder of its own, and then nothing would ever be moved.
func adopt() error {
	to := support()
	if to == "" {
		return nil
	}
	from := filepath.Join(filepath.Dir(to), "zm")
	for wait := time.Now().Add(patience); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Lstat(to); err == nil {
			return nil // moved earlier, or by another inloop just now
		} else if errors.Is(err, syscall.ENOTDIR) {
			return nil // the home folder is a file, such as /dev/null, so zm saved nothing there
		} else if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("inloop cannot look for the folder of zm, as inloop was called before. Make sure that you can open %s: %w", filepath.Dir(to), err)
		}
		if i, err := os.Stat(from); err != nil {
			// The second look finds a link to a disk that is not there now.
			if _, e := os.Lstat(from); errors.Is(e, fs.ErrNotExist) {
				return nil
			}
			return fmt.Errorf("the folder of zm, as inloop was called before, cannot be read. If it is a link, connect its disk or remove the link: %w", err)
		} else if !i.IsDir() {
			return nil
		}
		// Comments that zm is sending would stay listed as not sent in the new folder.
		unlock, err := draft.LockThere(from)
		if err == draft.ErrBusy {
			if time.Now().Before(wait) { // it can also be another inloop, which is quick
				continue
			}
			return errors.New("zm, as inloop was called before, is sending comments. Start inloop again when that is done")
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) { // without a folder for comments, none are being sent
			return fmt.Errorf("the folder of zm, as inloop was called before, cannot be locked. Quit zm, and rename %s to %s: %w", from, to, err)
		}
		err = os.Rename(from, to)
		if unlock != nil {
			unlock()
		}
		if err == nil {
			return nil
		}
		if _, e := os.Lstat(to); e == nil {
			return nil
		}
		return fmt.Errorf("the folder of zm, as inloop was called before, cannot be renamed. Rename %s to %s: %w", from, to, err)
	}
}

// patience is how long adopt waits for another program that uses the folder.
const patience = time.Second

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
		return nil, errors.New("inloop found no folder for a temporary copy of the project")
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
	return filepath.Join(d, "inloop", name)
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
