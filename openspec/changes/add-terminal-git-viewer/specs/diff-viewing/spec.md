# Spec Delta

## Purpose

Shows what changed in a set of files, side by side or unified, as changed lines or full files, without the reader losing their place.

## ADDED Requirements

### Requirement: Stack all changed files in one scroll
The main area SHALL show every changed file of the current commit or change set in one continuous scroll. Each file SHALL have a header with its name, folder, and counts of added and removed lines.

#### Scenario: Commit with several files
- **WHEN** the user opens a commit that changes four files
- **THEN** all four can be read by scrolling, without opening each one

#### Scenario: Long file
- **WHEN** the user scrolls into the middle of a long file
- **THEN** that file's header stays visible at the top of the main area

### Requirement: Collapse and expand files
The user SHALL be able to collapse or expand one file or all files. A collapsed file SHALL show only its header.

#### Scenario: Collapsing the current file
- **WHEN** the user collapses the file that holds the current line
- **THEN** its header becomes the current line and stays on screen, and the next file follows directly below it

#### Scenario: Changing the view with files collapsed
- **WHEN** a file is collapsed and the user changes the layout or switches to full files
- **THEN** the file stays collapsed

### Requirement: Side-by-side layout
In side-by-side layout, zm SHALL show the old text on the left and the new text on the right, with line numbers on both sides and matching lines on the same row.

#### Scenario: Lines added
- **WHEN** three lines were added
- **THEN** they appear on the right, with blank rows opposite them on the left

#### Scenario: One side wraps further than the other
- **WHEN** a changed line takes one row on the left and three on the right
- **THEN** the left side is padded so that the next pair of lines starts on the same row

### Requirement: Unified layout
In unified layout, zm SHALL show removed and added lines in one column, with both old and new line numbers. The user SHALL be able to switch between layouts, and the choice SHALL apply to every file.

#### Scenario: Switching layout
- **WHEN** the user switches from side by side to unified
- **THEN** all files change layout, and collapsed files, expanded context and the full-file setting are unchanged

### Requirement: Switch between changed lines and full files
A button at the top right of the main area, and a key, SHALL switch every file in the current commit or change set between changed lines and full files. The button SHALL show which is active.

#### Scenario: Showing full files
- **WHEN** the user presses the button while changed lines are shown
- **THEN** every expanded file with changed text shows its complete text, with changes still marked

#### Scenario: Returning to changed lines
- **WHEN** the user presses the button again
- **THEN** only changed lines and their context are shown, including any context the user had expanded before

### Requirement: Show context around changes
In the changed-lines view, zm SHALL show three unchanged lines around each change, and SHALL let the user reveal more above or below it.

#### Scenario: Expanding context
- **WHEN** the user expands the context above a change
- **THEN** more unchanged lines appear above it, and the current line stays on the same screen row

#### Scenario: Gap fully expanded
- **WHEN** no hidden lines remain between two changes
- **THEN** the control for expanding that gap disappears

### Requirement: Show a current line
The main area SHALL always have one highlighted current line. Movement keys and clicks SHALL move it. Scrolling with the mouse SHALL leave it in place until it would leave the screen, and then SHALL move it to the nearest visible line.

#### Scenario: Moving with keys
- **WHEN** the user presses Ctrl+N
- **THEN** the current line moves down one line, and the view scrolls only if the line would leave the screen

#### Scenario: Scrolling away with the mouse
- **WHEN** the user scrolls until the current line would leave the top of the screen
- **THEN** the first visible line becomes the current line

#### Scenario: Side by side
- **WHEN** the user clicks a line on the left side
- **THEN** that line on the left becomes the current line

### Requirement: Keep the reader's place
zm SHALL keep the current line on the same screen row when the view, layout, context, window size or content changes. If it becomes hidden, the nearest visible line in the same file SHALL become the current line on that row, or the header if the file is collapsed.

#### Scenario: Switching to full files
- **WHEN** the current line is new line 240 on screen row 12, and the user switches to full files
- **THEN** new line 240 is still the current line on screen row 12

#### Scenario: Line hidden by the switch
- **WHEN** the current line is unchanged and far from any change, and the user switches to changed lines
- **THEN** the nearest visible line in the same file becomes the current line on that row

#### Scenario: Near the start or end of the content
- **WHEN** keeping the row would leave empty space above the first line or below the last
- **THEN** the content is aligned to that edge, and the current line remains visible

### Requirement: Move between changes and files
The user SHALL be able to move to the next or previous change, and to the next or previous file, in both views.

#### Scenario: Next change in full-file view
- **WHEN** the user moves to the next change in full-file view
- **THEN** the next changed line comes into view, skipping the unchanged lines between

#### Scenario: Last change
- **WHEN** there is no later change
- **THEN** the view does not move, and zm says that this is the last change

### Requirement: Search the text the view contains
zm SHALL find text on both the old and new sides of every file in the current commit or change set, including collapsed files. It SHALL cover the lines that the current view contains, mark every match, and show how many there are.

#### Scenario: Searching changed lines
- **WHEN** the user searches in the changed-lines view
- **THEN** matches come from changed lines and their visible context, and zm says that full-file view searches more

#### Scenario: Searching full files
- **WHEN** the user searches in full-file view
- **THEN** matches come from the complete text of every file

#### Scenario: Match in a collapsed file
- **WHEN** the user moves to a match inside a collapsed file
- **THEN** that file expands and the match comes into view

#### Scenario: No matches
- **WHEN** the text is not found
- **THEN** zm says so, and the view does not move

#### Scenario: Files not searched
- **WHEN** a file is binary, or is over 5 MB and has not been expanded
- **THEN** zm says how many files were not searched

### Requirement: Search as the user types
zm SHALL update matches while the user types, and SHALL let them move to the next or previous match. Capital letters SHALL matter only if the user types one.

#### Scenario: Large commit
- **WHEN** some files have not loaded when the search starts
- **THEN** matches found so far are usable, and the count updates until every file has been searched

#### Scenario: Lower-case search
- **WHEN** the user types `error`
- **THEN** `error` and `Error` both match

#### Scenario: Search with a capital letter
- **WHEN** the user types `Error`
- **THEN** only `Error` matches

#### Scenario: Cancelling a search
- **WHEN** the user cancels the search
- **THEN** the marks disappear, and the view returns to where the search began

#### Scenario: Accepting a match
- **WHEN** the user presses Enter on a match
- **THEN** the search closes and the view stays there

### Requirement: Mark changes along the scrollbar
In full-file view, zm SHALL mark where changes are along the scrollbar.

#### Scenario: Changes far apart
- **WHEN** a file has changes near its start and its end
- **THEN** marks appear at the matching positions on the scrollbar

### Requirement: Highlight what changed within a line
When a removed line is paired with an added line, zm SHALL shade the part that differs more strongly than the rest.

#### Scenario: One word changed
- **WHEN** one word differs between the old and new line
- **THEN** only that word has the stronger shade on each side

### Requirement: Colour code by language
zm SHALL colour code according to the file's language, including comments and strings that span several lines. If the language is unknown, zm SHALL show plain text.

#### Scenario: Change inside a multi-line comment
- **WHEN** only the middle of a multi-line comment is visible
- **THEN** it is coloured as a comment

#### Scenario: Colouring is slow
- **WHEN** colouring is not finished when a file's text is ready
- **THEN** the text appears first, and colours are added without moving it

#### Scenario: Colouring fails
- **WHEN** an engine reports an error or passes its time limit on a file
- **THEN** that file is shown without colour, and the rest of zm keeps working

### Requirement: Switch between two colouring engines
zm SHALL include two colouring engines, tree-sitter and TextMate, and a key SHALL switch between them for every file. zm SHALL start with tree-sitter, and SHALL remember the user's last choice.

#### Scenario: Switching engines
- **WHEN** the user switches the colouring engine
- **THEN** the colours change, zm names the engine now in use, and no text moves

#### Scenario: Next start
- **WHEN** the user chose TextMate and starts zm again, in any repository
- **THEN** zm uses TextMate

#### Scenario: Language known to only one engine
- **WHEN** the chosen engine does not know a file's language and the other does
- **THEN** zm uses the other engine for that file

#### Scenario: Saved choice cannot be read
- **WHEN** the saved choice is missing or damaged
- **THEN** zm starts normally with tree-sitter

### Requirement: Show every changed line exactly
zm SHALL show every added and removed line with its true content and line number, matching git's own result.

#### Scenario: Removed line that looks like a patch header
- **WHEN** a removed line begins with `-- `, such as an SQL comment
- **THEN** it is shown as removed, and later line numbers are correct

#### Scenario: Change in line endings or final newline
- **WHEN** only a line ending or the final newline changed
- **THEN** zm says so, and does not show two lines that look identical

### Requirement: Describe files that have no ordinary text diff
zm SHALL state what happened to a file when there are no text lines to compare.

#### Scenario: Binary file
- **WHEN** a binary file changed
- **THEN** zm shows that it is binary, with its old and new sizes

#### Scenario: Renamed file
- **WHEN** a file was renamed without other changes
- **THEN** its header shows the old and new paths, and zm says that the content is unchanged

#### Scenario: Permission change
- **WHEN** only a file's executable permission changed
- **THEN** zm shows the old and new permission

#### Scenario: Submodule or symbolic link
- **WHEN** a submodule or symbolic link changed
- **THEN** zm shows the old and new commit or target

### Requirement: Remain usable on large changes
On a commit of 500 files and 100,000 changed lines, zm SHALL finish drawing within 100 ms of receiving a key for at least 95 of every 100 key presses, including while files are still loading.

#### Scenario: Switching a large commit to full files
- **WHEN** the user switches a 500-file commit to full files
- **THEN** the files on screen are drawn, and zm keeps accepting keys while others load

#### Scenario: Very large file
- **WHEN** the old or new version of a file is larger than 5 MB
- **THEN** it starts collapsed with its size shown, and loads only if the user expands that file itself, not with "expand all"

#### Scenario: File cannot be read
- **WHEN** one file fails to load
- **THEN** its section shows the reason, and the other files still work
