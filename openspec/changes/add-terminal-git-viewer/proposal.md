# Proposal

## Why

The author works in a terminal inside git repositories and often needs a short look at a diff before carrying on. Opening Zed for that means leaving the terminal.

Other terminal tools cover much of this. The author already has [ttt](https://github.com/eugenioenko/ttt), a terminal editor with side-by-side diffs and a full-file view. The author does not want it for this, because it brings other features and layouts.

The author's second need, resolving merge conflicts, is a separate change: `add-conflict-resolution`. It starts after this one has been used on real work.

## What Changes

zm is a new command for macOS Terminal and iTerm2. The user runs `zm` in a repository, looks, and quits back to the shell. It never changes files, the index or commits.

- Zed's layout and One Dark colours: a sidebar with Changes and History tabs, and a main area where all changed files are stacked in one scroll and can be collapsed.
- Side-by-side and unified diffs, with wrapped lines, syntax colours, shading of the changed part of a line, and context that can be expanded.
- A button at the top right, also on a key, that switches every file between changed lines and full files. The current line stays in place, and collapsed files stay collapsed.
- In full-file view, marks along the scrollbar that show where the changes are.
- Staged and unstaged edits shown separately in Changes.
- Two colouring engines, tree-sitter and TextMate, with a key to switch between them. zm remembers the choice.
- Text search across all files, using the Emacs keys Ctrl+S and Ctrl+R, or `/`.
- An Open File action that opens the working file in the user's editor.
- A key that refreshes the view after something else changes the repository.
- Mouse input, and Emacs-style keys mixed with macOS habits. No action depends on the Cmd key or on changing terminal settings.
- A sidebar whose edge can be dragged, so that long commit titles can be read. History shows the author, age and short identifier below each title.
- Below 150 columns the sidebar starts hidden, so that diffs stay side by side.
- Conflicted files are listed and shown, but cannot be resolved in this change.

**Not included:** a built-in text editor, staging or committing, conflict resolution, automatic refresh, and a full Zed-like terminal application.

**Checks before building the full product:**

1. Confirm that the planned keys, the mouse, the colours and copying work in both terminals with default settings. Done. The results are in `design.md`.
2. Build two prototypes and choose a drawing library. Done: the author chose tcell. See `design.md`, decision 1.

## Capabilities

### New Capabilities

- `repository-browsing`: starting and leaving zm, the opening screen, the Changes and History tabs, listing conflicted files, refreshing, the commit header, and opening a file in the editor.
- `diff-viewing`: the stacked files, side-by-side and unified layouts, the switch between changed lines and full files, the current line, text search, colouring, and handling of large or unusual files.
- `terminal-compatibility`: keys, mouse, colours, copying, width rules, and safe display of file contents in macOS Terminal and iTerm2.

### Modified Capabilities

None. The project has no existing specifications.

## Impact

- **Code:** a new Go application.
- **Copied code:** none from ttt or [differ](https://github.com/JanSmrcka/differ), a terminal diff viewer. Zed's git interface code is GPL-licensed, so zm follows its behaviour and does not copy its code. The One Dark colours come from Zed's MIT-licensed theme.
- **Libraries:** [gotreesitter](https://github.com/odvcencio/gotreesitter) and [textmate-go](https://github.com/eugenioenko/textmate-go) for colouring. Both use the MIT licence and are before version 1.0. [tcell](https://github.com/gdamore/tcell) v3 for drawing, under the Apache 2.0 licence.
- **Systems used:** the installed `git` command, the user's editor, and macOS `pbcopy` for copying.
- **Undecided:** zm's own licence, and whether it will be shared.
