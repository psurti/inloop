# Instructions for agents

inloop is a terminal viewer for git diffs, merge conflicts, GitHub pull requests and single
files, written in Go for macOS and Linux. `README.md` describes what it does and its keys.

## Worktrees are mandatory for features and fixes

**Make every feature and every fix in its own git worktree, on its own branch from
`main`.** This holds for all changes to code, tests and build files, however small. Never
make one in the main folder, neither on `main` nor on a branch checked out there. Several sessions share that folder, and
switching branches or stashing in it disturbs the others.

Before the first edit, see where you are:

    git worktree list          # the first entry is the main folder
    git rev-parse --show-toplevel

If you are already in a worktree made for this feature or fix, use it. Otherwise make one beside
the main folder, and do all the work there:

    git worktree add -b short-name ../inloop.short-name main

- One feature or fix for each worktree. Do not use another session's worktree.
- If the main folder has changes that you did not make, leave them alone. Do not stash,
  reset or commit them.
- `../zm.prod` holds the `prod` branch. Do not change either unless the user asks.
- Changes to documentation alone, such as a typo in the README, may be made on `main`.

Merge only when the user asks. History is linear, so rebase in the worktree, run the
checks again, then fast-forward from the main folder:

    git rebase main                        # in the worktree
    git merge --ff-only short-name         # in the main folder, with main checked out
    git worktree remove ../inloop.short-name
    git branch -d short-name

If git refuses to remove the worktree or the branch, it holds unsaved work. Tell the user
instead of forcing it.

## Commands

    make                          # compile ./inloop
    make fmt                      # format
    make test                     # all tests, with the speed checks
    make check                    # formatting, modules, vet, race tests, govulncheck, build
    make dist                     # the files of a release, in dist/
    make screens REPO=path        # compare screens in a simulated terminal
    go test -run Name ./internal/view

`make` sets build tags that leave out four tree-sitter grammars under the GPL or the MPL, `NO_GRAMMARS` in the
Makefile. Build what others get only with `make`, never with a plain `go build`.

Before you call a feature or fix done, run `make check` and `make test`: the race detector in
`check` skips the speed checks. `make check` needs the network. If you changed drawing,
keys or pages, also run `make screens`. Report what failed or was skipped.

## Where code goes

| Package | Purpose |
| --- | --- |
| `main.go` | Arguments, settings, and connecting the packages |
| `internal/doc` | Changed files and their text. Runs no commands, knows nothing about the screen |
| `internal/files` | Reads files and folders that the user names by path, without git. Never writes |
| `internal/git` | Reads repositories through the `git` command. Only `write.go` has commands that change one |
| `internal/draft` | Keeps comments that the user has not sent, and the record of a review being sent, outside the repository. Runs no commands |
| `internal/github` | Reads pull requests through `gh`. Only `send.go` has requests that change something on GitHub |
| `internal/lsp` | Asks language servers about names |
| `internal/merge` | Decisions about a conflicted file. Runs no commands, writes no files |
| `internal/resolve` | Writes resolved files and their index entries |
| `internal/colour` | Syntax colours, from two engines |
| `internal/page` | Markdown and Mermaid as rows of a page |
| `internal/view` | What is on the screen and what keys do. Knows nothing about the terminal library |
| `internal/term` | The terminal: drawing, keys, mouse, clipboard, editor |
| `internal/testrepo` | Throwaway repositories for tests |
| `install.sh` | Installs a release, for `curl ... \| sh`. Uses plain `sh`, and never edits the shell's files |
| `tools/notices` | Prints the licenses of everything compiled into inloop, for `make dist` |
| `test/install` | Tests `install.sh` with stand-ins for `curl` and `gh`, without the network |
| `test/all` | Runs all tests for `make test` and `make race`, those of `internal/view` and `internal/git` in several processes. It lists the tests that measure time, which must run alone |
| `test/terminal` | Python tests in a simulated terminal, using the `inloopdebug` build |

Keep these boundaries. In particular:

- Only resolving conflicts may change the user's files. inloop never commits, continues or
  aborts. To GitHub it sends only comments that the user wrote and confirmed in the list of `S`.
- Never test sending on a real pull request. `internal/testrepo` has a stand-in that takes reviews.
- Text from repositories, commands and GitHub can hold control characters. Print it
  outside the full-screen view, such as to stderr, only through `doc.Clean`.
- Prefer single keys for new actions in the diff view. Update the `?` help and the key
  tables in `README.md` with them.
- Use `internal/testrepo` in tests, never the user's own repositories.

## Local instructions

Also follow @AGENTS.local.md, which says where documents go. Git ignores it, so in a worktree,
read it from the main folder, the first entry of `git worktree list`. Go on without it if it
does not exist.

## Commits and pushing

- Commit only when the user asks. The subject is a short imperative sentence without a
  prefix or full stop, such as "Move a cursor along the current line". The body says in
  plain words what changed for the user and why.
- Push only when the user asks. `inloop` goes only to `psurti/inloop` on GitHub.
- Push a version tag or run the Release workflow only when the user asks. Both publish a release.
