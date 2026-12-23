# Spec Delta

## Purpose

Lets a user in a shell open zm on the current git repository, find uncommitted changes or a past commit, and return to the shell with nothing disturbed.

## ADDED Requirements

### Requirement: Start in the current repository
zm SHALL open on the git repository that contains the current directory, including when started from a subdirectory or a linked worktree.

#### Scenario: Started from a subdirectory
- **WHEN** the user runs `zm` in a subdirectory of a repository
- **THEN** zm shows the changes and history of the whole repository

#### Scenario: Started outside a repository
- **WHEN** the user runs `zm` in a directory that is not in a git repository
- **THEN** zm prints a one-line message saying so and exits with a non-zero status, without taking over the screen

#### Scenario: Git is not installed
- **WHEN** the `git` command cannot be found
- **THEN** zm prints a message saying that git is required and exits with a non-zero status

### Requirement: Show a first screen quickly
zm SHALL first check that it is in a repository. It SHALL then draw its layout within 100 ms, without waiting for changes or history to load, and SHALL accept keys from that moment.

#### Scenario: Slow repository
- **WHEN** git takes two seconds to list the changes
- **THEN** the layout and a loading message appear within 100 ms of the repository check, and the user can quit at once

### Requirement: Return to the shell cleanly
zm SHALL quit with one key from the sidebar and the diff view. It SHALL restore the terminal's earlier contents and settings after quitting, after an internal error, and when told to stop by an interrupt, hang-up or terminate signal. A forced kill cannot be handled.

#### Scenario: Quitting
- **WHEN** the user presses `q` while viewing a diff
- **THEN** zm exits, and the shell shows what was on screen before zm started

#### Scenario: Unexpected failure
- **WHEN** zm stops because of an internal error
- **THEN** the terminal's normal input, cursor and mouse behaviour are restored, and an error message is printed

### Requirement: Choose the opening screen from the repository's state
zm SHALL open on conflicted files if there are any, otherwise on Changes if there are uncommitted changes, otherwise on History.

#### Scenario: Conflicts exist
- **WHEN** the repository has conflicted files and other uncommitted changes
- **THEN** zm opens on Changes with the first conflicted file in view

#### Scenario: Uncommitted changes exist
- **WHEN** there are uncommitted changes and no conflicts
- **THEN** zm opens on Changes with the first changed file in view

#### Scenario: Nothing has changed
- **WHEN** there are no uncommitted changes
- **THEN** zm opens on History and shows the newest commit

#### Scenario: Repository with no commits or changes
- **WHEN** the repository has no commits and no files
- **THEN** zm shows a message that there is nothing to display

### Requirement: Show an operation in progress
zm SHALL show when a merge, rebase, cherry-pick or revert is in progress, on every screen, even if no conflicts remain.

#### Scenario: Rebase paused after conflicts were resolved
- **WHEN** a rebase is paused and no conflicted files remain
- **THEN** zm shows that the rebase is still in progress, with the git command that continues it

### Requirement: List uncommitted changes
The Changes tab SHALL list conflicted, staged, unstaged and untracked files in separate groups, each with its path, its kind of change, and counts of added and removed lines. Conflicted files SHALL show git's description of the conflict in place of counts.

#### Scenario: File with staged and unstaged edits
- **WHEN** a file has some edits staged and other edits not staged
- **THEN** it appears in both groups, and each entry shows only that group's edits

#### Scenario: Untracked file
- **WHEN** a new file has not been added to git
- **THEN** it appears as untracked, its whole content is shown as added, and its line count appears once it has been read

#### Scenario: Ignored file
- **WHEN** a file is ignored by git
- **THEN** it is not listed

### Requirement: Open the combined changes at the chosen file
Choosing an entry in Changes SHALL show all changed files in one scroll, positioned at the chosen entry.

#### Scenario: Choosing a file
- **WHEN** the user presses Enter on the third file in Changes
- **THEN** the main area moves to that file, and the other files can be reached by scrolling

### Requirement: List commits
The History tab SHALL list commits reachable from the current commit, newest first. Each entry SHALL show its title on one row, and its author, age and short identifier on the row below. zm SHALL load older commits as the user reaches the end.

#### Scenario: Long history
- **WHEN** the user scrolls past the commits already loaded
- **THEN** older commits are added until the first commit is reached

#### Scenario: Long title
- **WHEN** a commit title is wider than the sidebar
- **THEN** it is cut and ends with an ellipsis, and more of it appears when the user widens the sidebar

#### Scenario: Long author name
- **WHEN** the author, age and short identifier do not fit on their row
- **THEN** the author's name is cut, and the age and identifier remain whole

#### Scenario: Clicking the second row
- **WHEN** the user clicks the author, age or identifier of a commit
- **THEN** that commit opens

### Requirement: Open a commit deliberately
In History, moving the highlight SHALL NOT change the main area. Enter or a click SHALL open the commit.

#### Scenario: Moving through commits
- **WHEN** the user moves the highlight down five commits
- **THEN** the main area still shows the commit that was open

#### Scenario: Opening a commit
- **WHEN** the user presses Enter on a commit
- **THEN** the main area shows its author, date and full message, followed by its changed files

### Requirement: Compare merge commits with their first parent
zm SHALL show a merge commit as its difference from its first parent, and SHALL label it as a merge.

#### Scenario: Merged pull request
- **WHEN** the user opens the merge commit of a pull request
- **THEN** zm shows the files that the merge brought into the branch

#### Scenario: First commit
- **WHEN** the user opens a commit that has no parent
- **THEN** every file in it is shown as added

#### Scenario: Parent missing from a shallow clone
- **WHEN** a commit's parent is not present because the clone is shallow
- **THEN** zm says that the parent is unavailable, and does not present every file as newly added

### Requirement: Refresh on request
A key SHALL reload the repository's current state. zm SHALL also reload when the command that opened the user's editor finishes. The current line SHALL be followed if text was added or removed above it.

#### Scenario: File edited elsewhere
- **WHEN** another program adds ten lines above the current line, and the user refreshes
- **THEN** the same text is still the current line, on the same screen row, with its new line number

#### Scenario: Current line removed
- **WHEN** the current line no longer exists after a refresh
- **THEN** the nearest remaining line in the same file becomes the current line

#### Scenario: Second edit to a modified file
- **WHEN** a file already listed as modified is edited again, and the user refreshes
- **THEN** zm shows the new edit

#### Scenario: File edited from zm
- **WHEN** the user edits a file through Open File and closes the editor
- **THEN** the diff shows the edit without a separate refresh

#### Scenario: Editor returns at once
- **WHEN** the editor's command finishes at once while its window stays open
- **THEN** later edits appear when the user refreshes

#### Scenario: Open commit is no longer reachable
- **WHEN** the open commit stops being reachable from the current branch
- **THEN** zm keeps showing it until the user opens something else

### Requirement: Use git's record to decide what is conflicted
zm SHALL treat a file as conflicted exactly when git records it as unmerged, whether or not it contains conflict markers.

#### Scenario: Markers without a conflict
- **WHEN** a tutorial file contains example conflict markers but git does not record it as unmerged
- **THEN** zm does not list it as conflicted

#### Scenario: Conflict without markers
- **WHEN** git records a file as unmerged and it has no markers
- **THEN** zm lists it as conflicted

### Requirement: Show conflicted files without changing them
In the diff view, zm SHALL show a conflicted file's working text in one column, compared with nothing, and SHALL NOT allow changes there. Conflict sections SHALL count as changes for moving between changes and for the changed-lines view.

#### Scenario: Viewing a conflicted file
- **WHEN** the user moves to a conflicted file in the diff view
- **THEN** its text is shown with conflict sections marked, and a notice says that it cannot be resolved in this view

#### Scenario: Describing the conflict
- **WHEN** git records that one side deleted the file and the other changed it
- **THEN** zm shows git's own description, such as "deleted by us", without guessing about renames

#### Scenario: No working file
- **WHEN** a conflicted path has no file in the working folder
- **THEN** zm shows only the header and git's description

### Requirement: Open a file in the user's editor
Open File SHALL open the working file at the current line, in the editor git is configured to use, and SHALL return to the same place in zm when the editor closes.

#### Scenario: Opening from Changes
- **WHEN** the user chooses Open File on line 40 of an unstaged change
- **THEN** the editor opens the file at line 40

#### Scenario: Opening from History
- **WHEN** the user chooses Open File in a past commit, and the file has changed since
- **THEN** the working file opens at the nearest matching line, after a notice that the line may have moved

#### Scenario: File no longer exists
- **WHEN** the file is not in the working folder
- **THEN** zm says so and does not open the editor

#### Scenario: Editor without a known way to receive a line number
- **WHEN** zm does not know how to pass a line number to the editor
- **THEN** the file opens at its start, and zm shows the line number

#### Scenario: No editor configured
- **WHEN** no editor has been configured
- **THEN** the file opens in `vi`

### Requirement: Never change the repository while viewing
While viewing, zm SHALL NOT change any file, index entry, ref, stash or git setting.

#### Scenario: Viewing session
- **WHEN** the user browses changes and commits, uses every viewing action, and quits
- **THEN** the working files, the index and all refs are identical to before

#### Scenario: Zed staging keys
- **WHEN** the user presses Space or Backspace, which stage and restore files in Zed
- **THEN** nothing changes in the repository

#### Scenario: Repository settings name a program
- **WHEN** the repository's settings name an external diff, text-conversion or file-monitoring program
- **THEN** zm does not run it

#### Scenario: Another git command is running
- **WHEN** zm reads the repository while another git command is running
- **THEN** zm does not take a lock that would make the other command fail
