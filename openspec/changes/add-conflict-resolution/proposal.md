# Proposal

## Why

When a merge or rebase stops on a conflict, the author leaves the terminal and resolves it in GoLand. Usually one side is right. Sometimes both are needed, and sometimes the result needs a small correction.

zm already lists conflicted files and shows them (`add-terminal-git-viewer`), but cannot resolve them. This change adds that, so that the author can stay in the terminal.

**This change starts after the viewer has been used on real work for two weeks.** What is learned there may change it, so it should be reviewed again before any code is written.

## What Changes

- A conflict screen in zm, opened with `v` or a Resolve button on a conflicted file. It shows the left side, the result and the right side, as GoLand does.
- For each conflict, the user takes the left side, the right side, both in either order, or the original text. Each side is named by its branch or commit.
- Corrections are typed in the user's own editor.
- Save progress writes the file and leaves it conflicted. Mark resolved writes the file and stages it.
- Unsaved decisions survive a crash or a closed window.
- Whole-file choices for deleted files, binary files and Git LFS files.
- Some conflicts are explained and left to the shell: files renamed in different ways, submodules, symbolic links, and a file against a folder.

**Not included:** committing, continuing or aborting an operation; a built-in editor; automatic resolution; and checking that the result is valid code.

zm changes files for the first time here. It writes only the file being resolved, and its index entry.

## Capabilities

### New Capabilities

- `conflict-resolution`: opening and leaving the conflict screen, choosing sides, correcting the result, saving, marking files resolved, and protecting existing work.

### Modified Capabilities

None. `add-terminal-git-viewer` words its conflict requirements so that they stay true after this change. If this change does alter one, that must be recorded here as a modification.

## Impact

- **Depends on:** `add-terminal-git-viewer`, which supplies the file list, conflict detection, the operation in progress, drawing and the editor launcher.
- **Code:** two new parts, the conflict session and the conflict writer. The writer is the only part of zm that changes a repository.
- **Copied code:** [ttt](https://github.com/eugenioenko/ttt)'s safe file-writing code may be copied under its MIT licence, with its notice.
- **On disk:** drafts and backups are kept in `~/Library/Application Support/zm/`. They contain source code, so only the user can read them.
