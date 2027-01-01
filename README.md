<img src="assets/icon.svg" width="64" height="64" alt="">

# inloop

**Stay `inloop` on AI-written code.**

AI agents can edit six files before you finish a sip of coffee. `inloop` is the fast, focused terminal viewer built for the human half of the cycle. It makes Git diffs, merge conflicts, pull requests, and source files easier to understand. It combines side-by-side and unified views, Markdown pages, syntax highlighting, code navigation, and staged conflict resolution in one keyboard-driven interface, giving developers a clear, polished alternative to switching between their terminal, editor, and GitHub.

![Live iTerm2 feature reel for inloop: Git diffs, revisions, history, Markdown, Mermaid, standalone files, Go navigation, themes, merge conflicts, and pull requests](assets/inloop-demo.gif)

**Built to read, not to rewrite.**

- **Safe by default:** Only resolving conflicts changes your files. `inloop` never commits, continues or aborts.
- **Local until you confirm:** Your review comments stay on your computer, marked `○`, until you confirm the list of them. Then they go to GitHub as one review. `inloop` sends nothing else.
- **Separate checkout for pull requests:** Opening a pull request adds its commits to `.git`, without a branch or tag. Following a name in it, or `o`, also checks out its files in a temporary worktree, which `inloop` removes when it ends.
- **Context in one keystroke:** See who last changed a line (`B`). With a [language server](#language-servers), go to the definition of a name (`d`), its callers (`,`) and its usages (`u`).

## Install

On macOS and Linux, and on Windows in [WSL](https://learn.microsoft.com/windows/wsl/install) with Ubuntu:

    curl -fsSL https://raw.githubusercontent.com/psurti/inloop/main/install.sh | sh

On Windows, run this and `inloop` itself in the Ubuntu terminal. `inloop` does not run directly on
Windows, in PowerShell or the Command Prompt.

This installs the newest [release](#release) as `~/.local/bin/inloop`, after checking its checksum.
Run it again to update. For another version or folder, put the settings before `sh`, not before `curl`:

    curl ... | INLOOP_VERSION=v0.4.1 INLOOP_INSTALL_DIR="$HOME/bin" sh

Or compile it yourself:

    git clone https://github.com/psurti/inloop.git && cd inloop
    make install         # needs Go 1.27.5 or later; `make` alone compiles ./inloop

Some short names for `~/.zshrc` or `~/.bashrc`, if you like. `install.sh` prints the first four, as
the version it installed needs them, but does not add them:

    alias il='inloop'                    # your current changes
    alias ilv='inloop review'            # pull requests on GitHub
    alias ilb='inloop show main...HEAD'  # this branch. Change main if yours has another name
    alias ill='inloop show HEAD~1 HEAD'  # the last commit
    alias ild='inloop diff'              # two files or folders, from v0.4.0 on
    alias ilw='inloop watch'             # your current changes, kept up to date

`inloop` was called `zm` up to version 0.2.1. When it first starts, it takes over the settings, unsaved conflict
decisions, backups and unsent comments of `zm`. Before that, save and close the editor windows that
`zm` opened, and quit `zm`.

## Use

    cd some/repository && inloop    # or il

Four commands have a short form that means the same:

| Short | Long | Shows |
| --- | --- | --- |
| `-s` | `show` | Commits, branches or tags |
| `-d` | `diff` | Two files or two folders |
| `-r` | `review` | Pull requests on GitHub |
| `-w` | `watch` | Your changes, kept up to date |

Your changes are listed as conflicted, unstaged, untracked and staged files. In each group, the file
that was edited last comes first.

To see changes as they are made, for example by a coding agent or another editor:

    inloop -w                        # in the current folder's repository
    inloop -w some/repository        # in another one, from anywhere

`inloop` then looks at the repository about once a second, and less often if it is slow. Edits, staging,
commits and branch switches appear by themselves, and the cursor stays on its line. While you
search, select or read a message, updates wait. If you name a folder in another repository, `inloop`
asks once before it starts a language server there. For a file called `watch`, type `inloop ./watch`.

To compare commits, branches or tags, name them as for `git diff`:

    inloop show HEAD~2                 # that commit and your files now
    inloop show HEAD~2^!               # that commit alone
    inloop show main feature           # two branches; main..feature means the same
    inloop show main...feature -- src  # what feature changed in src since it left main

With one name, this is not like `git show`: it shows everything since that commit. Add `^!` for the
commit alone. Up to version 0.3.0, this command was `inloop -r`.

To compare two files or two folders, with or without a repository:

    inloop diff old.go new.go
    inloop diff release-1/ release-2/

git can use this as its diff tool:

    git config --global diff.tool inloop
    git config --global difftool.inloop.cmd 'inloop diff "$LOCAL" "$REMOTE" "$MERGED"'

Then `git difftool -d` opens all changed files in one inloop, and `git difftool` one after the
other. git asks before each of those, unless you add `-y` or set `difftool.prompt` to `false`.
Both take what `git diff` takes, such as `--staged`.

In a folder, a file with the same content under another name is shown as renamed. Blame, history
and following names need a repository, so they do not work there. For a file called `diff`, type
`inloop ./diff`.

To read the open pull requests of a project on GitHub, with [gh](https://cli.github.com)
installed and logged in:

    inloop review                                         # of the current folder's project, or ilv
    inloop review https://github.com/owner/name           # of any project, without a clone
    inloop review https://github.com/owner/name/pull/7    # and open that one

Pull requests that wait for your review are at the top of the list, and drafts at the bottom. The newest
come first among each.

Descriptions are shown as pages, with their HTML formatted. Enter opens a folded section.
The text above says whether the tests and other checks pass, and names those that failed. `Y` on
a name copies the address of its log.

With an address, inloop uses the current folder if it is in a clone of that project. Otherwise it
downloads the files of the pull request to a temporary copy, and removes the copy when it
ends, unless you changed something in it. The first `B` downloads the project's history, which
can take a while for a large project. There are no changes or history to list then, and inloop asks
before it starts a language server. Comments that you have not sent stay on this computer, as in a clone.

To read a file as it is now, inside or outside a repository:

    inloop notes.md                  # Markdown opens as a page
    inloop ~/notes                   # the files of a folder, and its README
    inloop main.go:120               # at a line, and main.go:120:8 at a column of it too
    inloop ./review                  # a file called review, because inloop review shows pull requests
    inloop ./show                    # and one called show

This shows no changes. `b` lists the files of the folder, `v` switches between the page and
its text, and `r` reads the file again. Keys for changes and commits say that they do not
work there. With a line, Markdown opens as text, because a page has no line numbers. If a
file is really called `main.go:120`, inloop opens that one. Following names works as in a diff.

Press `?` for all keys. The main ones:

| Keys | Action |
| --- | --- |
| `q` | Quit |
| `1` `2` `b` | Changes, History, show or hide the sidebar |
| `3` | Compare: the files of `inloop show` or `inloop diff`, and back to that comparison. With `inloop review`: the open pull request, and again for the list |
| `n` `p`, `]` `[` | Next and previous change, next and previous file |
| `f` | Changed lines or full files |
| `v` | Switch a Markdown file from its page to its diff, and back. A pull request's description as a page, or its original text |
| `z` | Maximize the file at the cursor: only that file, without the sidebar. A new or deleted file then takes the full width, without the empty side. Again to restore the view, as showing the sidebar also does. `]` and `[` show the next and previous file |
| `s` | Side by side or unified. On a page, one page or old and new |
| Left, Right | Move the cursor along the line. Option with them, or Esc `b` and Esc `f`, moves by word |
| Ctrl+A, Ctrl+E | Start and end of the line |
| `x` | Side by side: the old or the new side, for the cursor and for copying with `y` |
| `/` or Ctrl+S | Search |
| `F` | Find a file by a part of its path, in your changes, a comparison or the open pull request. The list narrows as you type: `rule json` finds paths with both words. Enter opens the file, and Esc goes back |
| `:` | Go to a line of the file at the cursor. Type `120`, or `120:8` for a column too, and Enter. Backspace leads back |
| `o` | Open the file in the editor git uses, at the cursor in Vim and VS Code, and at the line in others |
| `B` | Show the message of the commit that last changed the line. The bottom line names that commit when the cursor rests. Enter opens it at that line, and Backspace leads back. `B` on its old text goes further back |
| `C` | In a pull request: show the unresolved comments on the line. Such lines have a `●` before their number. On a file's header, those on the file. Ctrl+V and the Page keys scroll a long one |
| `a` | In a pull request: write a comment in your editor, on the line, on the lines selected with `m`, or on the file at its header. After `C`, write a reply. `a` there again changes it, and an empty text drops it. It stays on this computer, marked `○`, until you send it |
| `S` | In a pull request: list all your comments that are not sent. `y` in that list sends them to GitHub, as one review. Nothing else does |
| `N` `P` | Next and previous unresolved comment, or one of yours that is not sent, across files. With the comments open, show those there |
| `w` `W` | Next and previous name in the code |
| `d` | Go to the definition of the name at the cursor |
| Backspace | Back to where you were |
| `,` `.` | List the functions that call it, or that it calls |
| `u` `i` | List its usages, or go to its implementations. In a list, Enter opens the place |
| Ctrl+C | The same in another form: `d` `r` `i` `<` `>`, `,` back, and `/` forward |
| `t` `T` | Switch the colouring engine, tree-sitter or TextMate. Switch the theme: One Dark, One Light, or Reader Light, which shows pages much like the browser extension Markdown Reader |
| `r` | Refresh. `inloop -w` does so by itself |
| `R` | Resolve the conflicts of the current file |

### Language servers

Following names needs a language server: `gopls` for Go, `vtsls` for TypeScript and
JavaScript, `basedpyright` for Python, or `rust-analyzer` for Rust. A pull request
from a fork asks first, because a server may run code from the files it reads. `inloop PATH`
asks once for each project, except for the repository you are in. The project is the
repository around the file, or the nearest folder with a file such as `go.mod` or
`package.json`, or else the file's own folder.

### Conflicts

On the conflict screen:

| Keys | Action |
| --- | --- |
| `,` `.` | Take the left or the right side alone |
| `<` `>` | Add the left or the right side after what is taken |
| `0` `x` | Take the original text, swap the order of both sides |
| `n` `p` | Next and previous undecided conflict |
| `o` | Correct the result in your editor |
| `u` `U` | Undo, redo |
| `w` | Save progress. git still lists the file as conflicted |
| `W` | Mark the file resolved, which writes and stages it |
| `T` | Switch the theme |
| `]` `[` `q` | Next and previous conflicted file, back to the diff view |

### Pages and settings

Markdown files open as pages, except those with conflicts. On a page, changed parts have
a `+`, and `-` shows where text was removed; `v` shows the exact changes. Mermaid
diagrams are pictures in iTerm2 3.7 or later, and drawn as text in other terminals,
inside tmux, with `NO_COLOR`, and if the pictures' font lacks a letter. If inloop finds
that a text drawing is incomplete, it shows the diagram's source instead.

inloop keeps the colouring engine chosen with `t`, the theme chosen with `T`, and
unsaved conflict decisions in its per-user configuration directory. Backups of files
it changes while resolving conflicts are kept for 14 days. Only you can read them.

## Test

    make check                        # formatting, modules, vet, tests, govulncheck, build
    make test                         # only the tests
    make screens REPO=path/to/repo    # compare screens in a simulated terminal. Conflicts are made in its own folder
    INLOOP_DOCS=path/to/folder go test -v -run Documents ./internal/page    # read every Markdown file below it
    INLOOP_REPOS=path/to/repo go test ./internal/git     # compare with git on more repositories

`make help` lists the rest.

GitHub runs `make check` on macOS and Linux and `make dist` for every pull request. It leaves out the speed
checks of `make test`, because its computers are not equally quick. Run those yourself.

## Release

A release has inloop for macOS and Linux, each for Arm and Intel processors. To make one, push a tag:

    git tag v1.2.3 && git push origin v1.2.3

Or run the Release workflow on GitHub with a version, which makes the tag after the checks
pass:

    gh workflow run release.yml -f version=v1.2.3

Add `-f publish=false` to only check and build, without a tag or a release. A version such as
`v1.2.3-rc.1` becomes a pre-release, which `install.sh` installs only with `INLOOP_VERSION`. See [Install](#install).

macOS blocks a copy downloaded with a browser, because Apple has not notarized it.

On Linux, inloop copies with `wl-copy`, `xclip` or `xsel`. Without one of these, or over ssh, it asks
the terminal to copy, which some terminals ignore, and tmux too unless `set-clipboard` is `on`.

## License

Copyright 2026 Prashant Surti. inloop is licensed under the [Apache License 2.0](LICENSE).
The archives of a release also have `THIRD_PARTY_NOTICES`, with the licenses of the software compiled into inloop.
`make dist` collects them, and fails if a module has none.

The tree-sitter grammars of Caddy, disassembly, jq and Nim are under the GPL or the MPL, so `make` leaves them
out, and these files have no colours. A plain `go build` includes them. Do not pass on a program built that way.
