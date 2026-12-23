# Spec Delta

## Purpose

Helps a user resolve merge conflicts in the terminal by choosing between sides, while protecting work git or the user has already done in the file.

## ADDED Requirements

### Requirement: Open and leave the conflict screen
A key and a Resolve button on each conflicted file SHALL open that file in the conflict screen. `q` or Ctrl+G SHALL return to the same place in the diff view, asking first about unsaved decisions.

#### Scenario: Opening
- **WHEN** the user presses `v` on a conflicted file in the sidebar or the main area
- **THEN** the conflict screen opens at that file's first undecided conflict

#### Scenario: Opening an ordinary file
- **WHEN** the user presses `v` on a file that is not conflicted
- **THEN** nothing opens, and zm says that the file has no conflict

#### Scenario: Returning
- **WHEN** the user presses `q` in the conflict screen with nothing unsaved
- **THEN** zm shows the diff view with the file's current state, and does not exit

#### Scenario: Moving to another conflicted file
- **WHEN** the user presses `]` with nothing unsaved
- **THEN** the next conflicted file opens

### Requirement: Start from the file as it is now
The result SHALL start as the current working file, including changes git merged cleanly and any edits made before zm opened.

#### Scenario: Some conflicts already fixed by hand
- **WHEN** the user has fixed three of five conflicts in an editor and then opens zm
- **THEN** zm shows two conflicts, and the three fixes are in the result

#### Scenario: Clean change elsewhere in the file
- **WHEN** git merged a change at line 5 and left a conflict at line 20
- **THEN** the change at line 5 is in the result, whatever the user chooses at line 20

### Requirement: Start again on request
The user SHALL be able to rebuild a file's conflicts from git's stored versions. zm SHALL ask first and SHALL save a backup of the working file. The working file SHALL NOT change until the user saves.

#### Scenario: Starting again
- **WHEN** the user confirms starting again on a file they had edited
- **THEN** all its original conflicts return as undecided, and zm shows where the backup is

#### Scenario: Undoing the restart
- **WHEN** the user presses undo after starting again
- **THEN** the earlier result returns

### Requirement: Show both sides and the result
zm SHALL show the left side, the result and the right side. At 180 columns or more they SHALL be three columns. Below that, the two sides SHALL appear above the result.

#### Scenario: Wide window
- **WHEN** the window is 200 columns wide
- **THEN** the result is between the two sides

#### Scenario: Narrow window
- **WHEN** the window is 120 columns wide
- **THEN** the two sides are next to each other, with the result below them

### Requirement: Name each side by its source
Every pane title, action and confirmation SHALL name the branch or commit it refers to. zm SHALL NOT use "yours" or "theirs" alone.

#### Scenario: Merge
- **WHEN** the user is on `main` and merges `feature`
- **THEN** the actions read "Take main" and "Take feature"

#### Scenario: Rebase
- **WHEN** the user rebases their commit onto `main`
- **THEN** the left is labelled `main`, and the right is labelled as the user's commit with its short identifier and title

#### Scenario: Name unavailable
- **WHEN** zm cannot find a branch name for a side
- **THEN** it shows the short commit identifier

#### Scenario: Stash
- **WHEN** the conflicts came from `git stash pop`, for which git records no operation
- **THEN** the sides use the labels in the conflict markers, such as "Updated upstream" and "Stashed changes"

### Requirement: Decide each conflict
For each conflict the user SHALL be able to take the left side, the right side, both, or the original text. zm SHALL show the outcome in the result at once.

#### Scenario: Taking one side
- **WHEN** the user takes the left side
- **THEN** the result shows the left text for that conflict, and it counts as decided

#### Scenario: Taking both
- **WHEN** the user takes the right side and then adds the left
- **THEN** the result shows the right text followed by the left text

#### Scenario: Swapping the order
- **WHEN** the user swaps a conflict where both sides were taken
- **THEN** the two texts change places

#### Scenario: Original text
- **WHEN** the user takes the original
- **THEN** the result shows the text from before either side changed it, and the conflict counts as decided

#### Scenario: No original exists
- **WHEN** both sides added the file independently
- **THEN** the original is not offered

#### Scenario: Original cannot be identified
- **WHEN** hand edits mean that a conflict no longer matches git's stored versions
- **THEN** the original is not offered for that conflict, and zm says why

#### Scenario: Changing a decision
- **WHEN** the user takes the left side and then the right side alone
- **THEN** the right text replaces the left text

### Requirement: Make undecided conflicts obvious
zm SHALL mark undecided conflicts in the result, show how many remain in the file and how many files remain, and let the user move to the next undecided conflict.

#### Scenario: One conflict left
- **WHEN** four of five conflicts are decided
- **THEN** zm shows that one remains, and one key moves to it

### Requirement: Correct the result in the user's editor
The user SHALL be able to open the result in their editor at the current conflict. The editor SHALL work on a private copy, and the working file SHALL NOT change until the user saves in zm.

#### Scenario: Small correction
- **WHEN** the user fixes a line, saves and closes the editor
- **THEN** the result in zm includes the fix, and the working file is unchanged

#### Scenario: Conflict disappears during editing
- **WHEN** an undecided conflict is no longer present after editing
- **THEN** zm says which one, and counts it as decided only after the user confirms

#### Scenario: Damaged markers
- **WHEN** the edited text has an incomplete set of conflict markers
- **THEN** zm keeps the text and points to the damaged place, which the user must correct or confirm as intended

#### Scenario: Editor fails or returns at once
- **WHEN** the editor reports an error, or closes immediately without a change
- **THEN** zm keeps the earlier result and explains what happened

### Requirement: Treat marker-like text safely
zm SHALL count every complete conflict section as undecided. The user SHALL be able to confirm that marker-like text is intended, one place at a time, except where it matches a conflict git recorded.

#### Scenario: Example markers in a tutorial
- **WHEN** a conflicted file also contains example markers that belong in it, and the user confirms that place
- **THEN** the text is kept exactly, and that place no longer prevents marking the file resolved

#### Scenario: Trying to confirm a real conflict
- **WHEN** the user tries to confirm a section that matches one of git's conflicts
- **THEN** zm refuses and asks for a decision

#### Scenario: Section changed by hand
- **WHEN** a complete section no longer matches any of git's conflicts
- **THEN** the user can take a side or confirm it as intended

### Requirement: Protect hand edits
zm SHALL ask before an action replaces text the user edited by hand.

#### Scenario: Swapping after an edit
- **WHEN** the user edits a conflict by hand and then tries to swap its order
- **THEN** zm warns that the edit will be lost, and does nothing unless the user confirms

### Requirement: Undo within a file
The user SHALL be able to undo and redo each decision, swap and editor visit in the current file until it is marked resolved or closed. One editor visit SHALL be one step.

#### Scenario: Undoing an editor visit
- **WHEN** the user returns from the editor and presses undo once
- **THEN** the result is exactly as it was before the editor opened

### Requirement: Save progress without resolving
Save progress SHALL write the result to the working file, with standard markers for undecided conflicts, and SHALL NOT stage it.

#### Scenario: Stopping halfway
- **WHEN** the user decides 18 of 20 conflicts, saves progress and quits
- **THEN** reopening zm shows the 18 decisions in the result, and two conflicts

#### Scenario: Saving twice
- **WHEN** the user saves progress, decides another conflict and saves again
- **THEN** the second save succeeds, because zm recognises the file it wrote

### Requirement: Mark a file resolved
Mark resolved SHALL write the result and stage that file only. zm SHALL refuse while the file has undecided conflicts, or damaged markers that the user has neither corrected nor confirmed.

#### Scenario: All conflicts decided
- **WHEN** the user marks a fully decided file as resolved
- **THEN** git no longer records it as unmerged, the staged content equals the result, and no other file or index entry changed

#### Scenario: Conflicts remain
- **WHEN** one conflict is undecided
- **THEN** zm refuses and moves to that conflict

#### Scenario: Staging fails
- **WHEN** the file is written but git cannot stage it because its index is locked
- **THEN** zm says that the file was written but not staged, and offers to try again

#### Scenario: Conflicted file without markers
- **WHEN** a text file has no undecided conflicts when it is opened, but git still records it as unmerged
- **THEN** zm shows the result and asks the user to confirm it before staging

### Requirement: Never lose work on leaving
zm SHALL ask whether to save, discard or stay when the user leaves a file or quits with unsaved decisions. After a crash or a closed window, zm SHALL offer to restore them.

#### Scenario: Quitting with unsaved decisions
- **WHEN** the user presses `q` or `]` with unsaved decisions
- **THEN** zm asks whether to save progress, discard or stay

#### Scenario: Discarding
- **WHEN** the user discards
- **THEN** decisions since the last save are dropped, and the working file and index do not change

#### Scenario: Discarding after saving progress
- **WHEN** the user saves progress, decides two more conflicts and discards
- **THEN** the working file still holds the saved progress, and the two later decisions are gone

#### Scenario: Terminal closed
- **WHEN** the terminal window closes while there are unsaved decisions
- **THEN** the next start of zm in that repository offers to restore them, and the working file is unchanged until the user saves

### Requirement: Keep a backup of the original file
Before zm changes a file for the first time, it SHALL save a backup outside the repository that only the user can read. zm SHALL tell the user where it is, and SHALL delete it after 14 days.

#### Scenario: Returning to the file as it was
- **WHEN** the user has saved progress and wants the file as it was before zm
- **THEN** the backup holds those exact bytes, and help shows where it is

#### Scenario: Backup cannot be saved
- **WHEN** the backup cannot be written
- **THEN** zm does not change the file, and says why

### Requirement: Refuse to overwrite outside changes
Before writing, zm SHALL check that the working file is as zm last read or wrote it, and that git's stored versions and the operation in progress have not changed. If not, it SHALL write nothing and keep the user's result.

#### Scenario: File changed in another editor
- **WHEN** another program changed the file after zm opened it
- **THEN** zm does not overwrite it, and offers to reload it or save the result as a separate copy

#### Scenario: Refreshing with unsaved decisions
- **WHEN** the user refreshes in the conflict screen
- **THEN** zm says whether anything changed outside it, and keeps the decisions

#### Scenario: Merge aborted elsewhere
- **WHEN** the user runs `git merge --abort` in another window and then marks the file resolved in zm
- **THEN** zm writes nothing and says that the merge has ended

### Requirement: Preserve everything outside the chosen text
Saving SHALL leave all bytes outside decided conflicts and hand edits unchanged, along with the file's permissions, line endings and final newline.

#### Scenario: Windows line endings
- **WHEN** the file uses Windows line endings and the user takes both sides or the original
- **THEN** every line in the saved file still uses them

#### Scenario: First side has no final newline
- **WHEN** both sides are taken and the first has no newline at its end
- **THEN** zm adds one between them, so that the two texts do not join on one line

#### Scenario: Text zm cannot decode
- **WHEN** the file is not valid text in an encoding zm supports
- **THEN** zm offers only whole-file choices

### Requirement: Resolve conflicts that have no lines to merge
zm SHALL offer named whole-file choices for files deleted on one side, binary files and Git LFS files. A choice SHALL take effect only when the user marks the file resolved.

#### Scenario: Deleted on one side and edited on the other
- **WHEN** `main` deleted a file that `feature` edited
- **THEN** zm offers "Delete the file (main)" and "Keep the edited file (feature)"

#### Scenario: Deleted on one side and not edited on the other
- **WHEN** the remaining version is the same as the original, for example because it was only renamed
- **THEN** zm offers "Keep the file" and does not say that it was edited

#### Scenario: Choosing deletion
- **WHEN** the user chooses deletion and marks the file resolved
- **THEN** the file is removed and the deletion is staged, and no empty file is left behind

#### Scenario: Binary file
- **WHEN** an image was changed on both sides
- **THEN** the user can keep either complete version

#### Scenario: Git LFS file
- **WHEN** a file stored with Git LFS was changed on both sides
- **THEN** the user can keep either complete version, and zm does not offer choices within the pointer text

### Requirement: Identify conflicts zm does not resolve
zm SHALL list rename, submodule, symbolic link and file-versus-folder conflicts with the paths involved, and SHALL direct the user to the shell.

#### Scenario: Renamed differently on each side
- **WHEN** both sides renamed the same file to different names
- **THEN** zm shows each path git lists with git's description, and offers no action that would change them

#### Scenario: Symbolic link
- **WHEN** a symbolic link was changed on both sides
- **THEN** zm shows both targets and directs the user to the shell, although git describes it like an ordinary conflict

### Requirement: Say what to do next
When no conflicted files remain, zm SHALL say whether an operation is still in progress and show the command that finishes it. zm SHALL NOT commit, continue or abort it.

#### Scenario: Last file resolved in a rebase
- **WHEN** the user resolves the last conflicted file during a rebase
- **THEN** zm says that the rebase is not finished, and shows `git rebase --continue`

#### Scenario: Stash
- **WHEN** the last conflict is resolved, no operation is in progress, and the markers named "Stashed changes"
- **THEN** zm says that git keeps the stash entry after a conflict, and shows `git stash drop` for when it is no longer needed
