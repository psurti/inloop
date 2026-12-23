# Design

## Context

See `proposal.md` for the motivation and `specs/` for the required behaviour. This change builds on the parts described in the `add-terminal-git-viewer` design.

git behaves in ways that make careless conflict tools lose work. Each was checked on the author's Mac with Apple git 2.54.0, in throwaway repositories:

| Behaviour | Consequence for zm |
| --- | --- |
| After a conflict, the working file already contains git's clean merges. The stored versions do not | Starting from a stored version would drop those merges |
| Fixing a conflict by hand does not change the stored versions | Rebuilding from them would erase the fix |
| `git add` accepts a file that still has conflict markers | git will not stop zm from staging a broken file |
| In a rebase, git's "ours" is the branch being rebased onto, and "theirs" is the user's commit | The words "ours" and "theirs" mislead |
| When one side deletes a file and the other edits it, there are no markers | Markers cannot be used to find every conflict |

## Goals / Non-Goals

**Goals:**

- Never lose a clean merge, an earlier hand edit or a decision.
- Make the usual case, one side for each conflict, one key press.
- Keep everything that writes in one small part that can be tested alone.

**Non-Goals:**

- No text editing inside zm.
- No commit, continue or abort.
- No automatic choice of a side.

## Terms

- **Stored versions:** the original, left and right versions that git keeps in its index during a conflict.
- **Result:** the text that zm would write now. It exists only in memory until saved.
- **Draft:** unsaved decisions, kept outside the repository so that they survive a crash.
- **Backup:** a copy of the file's bytes, taken before zm changes the file for the first time or starts it again.

## Architecture

```
 stored versions   working file        user's editor (private copy)
        |               |                        |
        v               v                        v
 +-------------------------------------------------------+
 | Conflict session: conflicts, steps, result, undo      |---> Draft
 +-------------------------------------------------------+
        | result to write
        v
 +-------------------------------------------------------+
 | Conflict writer: check, back up, write, stage, verify |---> Backup
 +-------------------------------------------------------+
        |
        v
 one file, and its index entry
```

The session cannot write to the repository. The writer makes no decisions about content.

## Decisions

### 1. Start from the working file, and keep a list of steps

The session reads the working file and finds its conflict sections with a strict reader. The reader uses git's marker length for that file, because a repository can change it. Text outside the sections is kept as exact bytes.

Decisions are kept as a list of steps. The result is worked out from the starting file and the steps, so undo removes the last step. An editor visit is one step that holds the complete text.

*Alternative:* build the result from git's stored versions, as some merge tools do. Not used because of the first two behaviours in Context.

### 2. Rebuild git's own conflict to find the original text

By default, git's markers do not include the original text. zm merges the three stored versions again with the original included, and matches each conflict in the file to one in the rebuilt text. It offers the original only where both sides still match.

The stored versions must first be read through git's own line-ending conversion and content filters. zm does this with `git cat-file --filters`. Tests with one file and two conflicts gave:

| Repository setting | Rebuilt from filtered versions | Rebuilt from raw versions |
| --- | --- | --- |
| No conversion | Identical | Identical |
| Windows line endings by attribute | Identical | Different |
| Windows line endings by `core.autocrlf` | Identical | Different |
| Content filter that changes letters | Identical apart from the label | Different |

These used the default merge method and the same labels as git. If a rebuild does not match, zm does not offer the original for that conflict. Nothing else depends on the match.

### 3. Treat marker-like text by where it came from

| Text in the result | What zm does |
| --- | --- |
| A complete section that matches one of git's conflicts | Undecided. It must be decided, and cannot be confirmed as ordinary text |
| A complete section that matches none, for example after a hand edit | Undecided. The user takes a side, or confirms that it is ordinary text |
| An incomplete set of markers | Damaged. The user corrects it in the editor, or confirms that it is ordinary text |

Each place is confirmed separately. Mark resolved is refused until every place is decided, corrected or confirmed. A confirmation is a step, so it can be undone.

Confirmation is needed because some files, such as a tutorial about git, contain markers on purpose.

### 4. Name the sides from git's record

| Operation | Left | Right |
| --- | --- | --- |
| Merge | Current branch | Branch or commit being merged |
| Rebase | Branch or commit being rebased onto | The user's commit |
| Cherry-pick | Current branch | Commit being picked |
| Revert | Current branch | The version before the commit being reverted |
| None recorded, for example after `git stash pop` | The label in the markers | The label in the markers |

git records no operation for a stash. A test showed that its markers read "Updated upstream" and "Stashed changes", so zm uses those. If there are no markers either, zm says "left version" and "right version".

### 5. Decide which conflicts zm can resolve

zm uses the versions git has stored, and their file types:

| git's record | Treatment |
| --- | --- |
| Changed on both sides, or added on both sides | Conflict by conflict |
| The same, but binary, not decodable, or a Git LFS pointer | Whole-file choice |
| Deleted on one side only, with an original stored | Whole-file choice, or delete |
| Only one version stored | Explain, and leave to the shell |
| Any version is a symbolic link or submodule | Explain, and leave to the shell |

Two tests shaped this table:

- A file renamed on one side and deleted on the other has the same record as one edited and deleted. zm therefore says "edited" only if the remaining version differs from the original. Otherwise it says "kept".
- Without Git LFS installed, git puts conflict markers inside the LFS pointer file. Choosing line by line could produce a broken pointer, so zm recognises pointers in the stored versions.

Two different renames appear as three separate entries, and each stores only one version. A file against a folder also stores only one version.

### 6. Write in a fixed order, and check at each step

For Mark resolved:

1. Check that the working file, the stored versions and the operation in progress are what zm expects. If not, stop.
2. If zm has not yet changed this file, save a backup.
3. Write the result to a temporary file in the same folder, with the same permissions. Repeat the check of the working file, then rename the temporary file into place.
4. Run `git add` for that path only.
5. Check that git no longer lists the file as unmerged, and that the staged content is what git makes from the result.

**What zm expects** is the file's bytes as zm last read or wrote them. After its own save, zm therefore compares with what it wrote, and saving twice works.

**Save progress** stops after step 3.

**If step 4 fails,** the file is already correct on disk. zm says that it is not staged and offers to try again. A test with a locked index confirmed that git reports the failure and keeps the conflict record.

**Whole-file choices** use the same steps, with the filtered stored version as the result. To delete a file, `git rm` replaces steps 3 and 4. A test confirmed that this removes the file, stages the deletion and clears the conflict. It also removes the folder if that is now empty.

**If the working file is itself a symbolic link** when git records an ordinary file, zm refuses to write.

*Alternative:* write directly into the existing file. Not used because a crash halfway would leave a damaged file. The cost is that a file with several hard links is separated from the others, which is accepted as uncommon in repositories.

### 7. Keep drafts and backups apart

Both are stored in `~/Library/Application Support/zm/`, in a folder for each working folder, because linked worktrees can have separate conflicts.

| | Draft | Backup |
| --- | --- | --- |
| Holds | The starting bytes and all steps | The file's bytes before zm changed it |
| Written | After every step | Before the first write, and before starting again |
| Used for | Offering to restore after a crash | Returning to the file as it was before zm |
| Deleted | When saved, marked resolved or discarded | After 14 days |

A draft records the stored versions and working file it belongs to. If they no longer match, zm does not apply it. It offers to save the draft's result as a separate file.

**Discard** drops the decisions made since the last save, or since opening if there was none. It never changes the working file.

### 8. Correct text in the user's editor

zm writes the result to a private copy with the same file name extension, and opens it with the launcher from the viewer. It adds the wait option for editors known to return at once, such as VS Code and Zed. For an unknown editor that returns at once without a change, zm says so and lets the user reload the copy later.

### 9. Build this into zm

*Alternatives:*

- **Act only as a tool for `git mergetool`.** git would start zm once for each file. Not used, because the user would leave the viewer to start it, git would handle saving and staging, and there would be no place for a list of remaining files. It could be added later.
- **Open GoLand's merge window from zm.** Not used, because it leaves the terminal.
- **Use ttt's merge editor.** Rejected by author with the rest of ttt. It also allows finishing with unreviewed conflicts, which zm must refuse.

## Keys

`v` or the Resolve button opens the conflict screen from a conflicted file. These keys apply there. Movement, help and copying work as in the viewer. `r` checks whether the file, the stored versions or the operation changed outside zm, and never drops decisions.

| Action | Keys |
| --- | --- |
| Take left only; take right only | `,`; `.` |
| Add left; add right | `<`; `>` |
| Take the original; swap the order | `0`; `x` |
| Next or previous undecided conflict | `n`; `p` |
| Correct in the editor | `e` |
| Confirm that marker-like text is ordinary text | `i` |
| Undo; redo | `u`; `U` |
| Save progress; mark resolved | `w`; `W` |
| Start this file again (asks first) | `A` |
| Next or previous conflicted file | `]`; `[` |
| Return to the diff view | `q` |

`<` and `>` are Shift with `,` and `.`, so the same two keys choose a side alone or add it. For whole-file choices, `,` and `.` choose the version named on each button, and `W` confirms.

## Testing

- **Real conflicts:** build merges, rebases, cherry-picks, reverts and stashes in temporary repositories. Include every row in decision 5, Windows line endings, a content filter, a changed marker length, and Git LFS both installed and not installed.
- **Stopping at each step:** stop zm by force at every step in decision 6. No decision or earlier text may be lost, and the file must be either the old or the new version in full.
- **Outside changes:** change the file, the index and the operation at each step before the rename.
- **Only one file changes:** record the files, index and refs, and compare. Only the chosen file and its entry may differ.
- **Random steps:** apply random decisions, edits, undo and redo, and check that bytes outside the conflicts never change.

## Risks / Trade-offs

- **Another program writes the file between the last check and the rename** → That program's change is lost. A backup does not contain it, because the backup is older. The gap is very short but cannot be removed.
- **Taking both sides can produce broken code** → The result is always visible, but zm does not check that code is valid.
- **Drafts and backups hold source code outside the repository** → Only the user can read the folder, and files are deleted as in decision 7. Deletion happens when zm starts, so they stay longer if zm is not used.
- **A program run by `git add`** → Content filters run, as they do in the shell.
- **Three columns are too narrow at the author's usual 120 columns** → The two sides appear above the result instead. Judge this in use.

## Migration Plan

1. Finish the viewer's two-week trial. Then review this change again and correct it.
2. Build the session, the writer and their tests, without a screen.
3. Build the screen.
4. Use it on copies of real conflicted repositories before relying on it.

To remove the feature, delete the two parts and the `~/Library/Application Support/zm/` drafts and backups. Files already resolved are ordinary git content.

## Open Questions

- Should the sides-above-result layout be used at every width? Most conflicts here need only one side or both. Decide after the first use.
