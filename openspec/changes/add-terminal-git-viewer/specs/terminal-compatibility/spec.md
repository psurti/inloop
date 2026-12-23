# Spec Delta

## Purpose

Makes every zm action available in macOS Terminal and iTerm2 with their default settings, with matching colours where the terminal allows, at common window sizes, and safe with untrusted file contents.

## ADDED Requirements

### Requirement: Work in both terminals without setup
Every zm action SHALL work in macOS Terminal and iTerm2 with a new, unchanged profile.

#### Scenario: New profile
- **WHEN** the user runs zm in either terminal with default settings
- **THEN** every action listed in zm's help can be performed from the keyboard

### Requirement: Never require keys that terminals withhold
Every action SHALL have a key that does not use Cmd, Option, or Shift combined with Enter. zm SHALL also accept Option combinations when the terminal sends them.

#### Scenario: Switching tabs
- **WHEN** the user presses `1` or `2`
- **THEN** zm shows Changes or History, as Cmd+1 and Cmd+2 do in Zed

#### Scenario: Option combinations sent as Esc
- **WHEN** the user presses Esc and then Enter on a file
- **THEN** zm opens the file, as Option+Enter does in Zed

### Requirement: Use Esc to cancel or to start a two-key command
Esc SHALL at once close an open prompt, search, menu or overlay. If nothing is open, zm SHALL show that it is waiting and allow two seconds for a second key. A second key with no Esc command SHALL act as it does alone.

#### Scenario: Something is open
- **WHEN** the user presses Esc during a search
- **THEN** the search is cancelled without waiting for another key

#### Scenario: Slow second key
- **WHEN** nothing is open, and the user presses Esc and then `v` 1.3 seconds later
- **THEN** zm moves up one page

#### Scenario: No second key
- **WHEN** nothing is open, and two seconds pass after Esc
- **THEN** zm stops waiting, and nothing else changes

#### Scenario: Second key has no Esc command
- **WHEN** nothing is open, and the user presses Esc and then `q`
- **THEN** zm quits, as `q` does alone

### Requirement: Emacs and macOS movement keys
zm SHALL support both Emacs movement keys and the arrow, Page Up, Page Down, Home and End keys.

#### Scenario: Moving by line
- **WHEN** the user presses Ctrl+N or the down arrow
- **THEN** zm moves down one line or entry

#### Scenario: Moving by page
- **WHEN** the user presses Ctrl+V or Page Down
- **THEN** zm moves down one page

#### Scenario: Moving to the end
- **WHEN** the user presses Esc and then `>`, or End
- **THEN** zm moves to the end

### Requirement: Refresh key
`r` SHALL refresh the view from any screen where text is not being typed.

#### Scenario: Refreshing
- **WHEN** the user presses `r` in the sidebar or the main area
- **THEN** zm reloads the repository's state

#### Scenario: Typing in a search
- **WHEN** the user types `r` in a search
- **THEN** it is added to the search text

### Requirement: Search keys
Ctrl+S SHALL search forward and Ctrl+R backward, as in Emacs. `/` SHALL also start a search. Pressing Ctrl+S or Ctrl+R again SHALL move to the next or previous match.

#### Scenario: Repeating a search
- **WHEN** the user presses Ctrl+S, types a word, and presses Ctrl+S again
- **THEN** zm moves to the next match

#### Scenario: Terminal flow control
- **WHEN** the user presses Ctrl+S in either terminal
- **THEN** the search starts, and terminal output does not freeze

#### Scenario: Cancelling with Ctrl+G
- **WHEN** the user presses Ctrl+G during a search
- **THEN** the search is cancelled

### Requirement: Ctrl+G only backs out
Ctrl+G SHALL close the innermost prompt, menu or overlay. It SHALL NOT quit zm, discard work or start a git command.

#### Scenario: Prompt is open
- **WHEN** the user presses Ctrl+G while a prompt is open
- **THEN** only the prompt closes

#### Scenario: Nothing to close
- **WHEN** the user presses Ctrl+G with nothing open
- **THEN** nothing changes

### Requirement: Show available keys
zm SHALL always show the keys for quit, help, sidebar, full files, next change, search and refresh. It SHALL list every key for it when the user presses `?`.

#### Scenario: Opening help
- **WHEN** the user presses `?`
- **THEN** zm lists each action available on the current screen with its keys

### Requirement: Support the mouse
Scrolling, choosing entries, switching tabs, collapsing files, expanding context, changing the sidebar's width and pressing buttons SHALL all work with the mouse.

#### Scenario: Scrolling over the inactive area
- **WHEN** the pointer is over the sidebar while the main area has focus, and the user scrolls
- **THEN** the sidebar scrolls

### Requirement: Copy original text
zm SHALL let the user copy selected lines, a commit identifier or a file path to the macOS clipboard. Copied code SHALL be the original text.

#### Scenario: Copying wrapped code from one side
- **WHEN** the user copies three lines from the right side, one of which is wrapped
- **THEN** the clipboard holds those three lines, without line numbers, added line breaks or text from the left side

#### Scenario: Selecting with the terminal
- **WHEN** the user holds the terminal's own key for bypassing mouse capture and drags
- **THEN** the terminal's normal text selection works

### Requirement: Adapt to the window width
At 150 columns or more, zm SHALL show the sidebar. Below 150 it SHALL start with the sidebar hidden and keep diffs side by side. Below 100 it SHALL use unified layout.

#### Scenario: 120 columns
- **WHEN** zm starts in a window 120 columns wide
- **THEN** the sidebar is hidden, and the diff is side by side across the full width

#### Scenario: Shrinking with the sidebar open
- **WHEN** the window shrinks from 200 to 120 columns while the sidebar is shown
- **THEN** the sidebar hides, and returns if the window reaches 150 columns again, unless the user hid it

#### Scenario: Choosing a layout below 100 columns
- **WHEN** the user presses the layout key below 100 columns
- **THEN** the layout stays unified, and zm says that the choice applies from 100 columns

#### Scenario: Window becomes narrow and then wide again
- **WHEN** the window shrinks below 100 columns and returns to 120
- **THEN** the layout becomes unified, and then returns to the user's chosen layout

#### Scenario: Window too small
- **WHEN** the window is under 40 columns wide or 10 rows high
- **THEN** zm asks for a larger window, and recovers when it is enlarged

### Requirement: Bring back a hidden sidebar
A key SHALL show or hide the sidebar at any width. Below 150 columns, the sidebar SHALL cover part of the diff until the user opens an entry or dismisses it.

#### Scenario: Choosing a commit at 120 columns
- **WHEN** the user presses `2` at 120 columns and opens a commit
- **THEN** History appears over the diff, then hides, and the commit fills the full width

#### Scenario: Hiding the sidebar in a wide window
- **WHEN** the user hides the sidebar in a wide window
- **THEN** it stays hidden until the user shows it again or restarts zm

### Requirement: Change the sidebar's width
Dragging the sidebar's edge, or pressing keys, SHALL change its width while it is shown. The sidebar SHALL stay at least 24 columns wide. Beside the diff, it SHALL leave the main area at least 60 columns. The width SHALL last until zm quits, and the current line SHALL stay on its row.

#### Scenario: Reading a long commit title
- **WHEN** the user drags the sidebar's edge to the right in History
- **THEN** the sidebar follows the pointer, and shows more of each title

#### Scenario: Dragging too far
- **WHEN** the user drags the edge past a limit
- **THEN** the sidebar stops at that limit

#### Scenario: Over the diff
- **WHEN** the user widens the sidebar in a window below 150 columns
- **THEN** it covers more of the diff, and the diff's lines do not wrap differently

#### Scenario: Hiding and showing again
- **WHEN** the user changes the width, hides the sidebar and shows it again
- **THEN** it has the width that the user chose

### Requirement: Use Zed's One Dark colours
zm SHALL use Zed's One Dark colours when the terminal supports full colour, and the nearest 256-colour equivalents when it does not.

#### Scenario: Only 256 colours available
- **WHEN** the terminal does not report full-colour support
- **THEN** added, removed and unchanged lines, and the stronger shading within lines, remain distinguishable

#### Scenario: Colour turned off
- **WHEN** the `NO_COLOR` environment variable is set
- **THEN** zm uses no colour, and added and removed lines are marked with `+` and `-`

### Requirement: Display repository content safely
zm SHALL show control characters in file contents, paths, branch names, author names and commit messages as visible symbols, and SHALL NOT send them to the terminal as commands.

#### Scenario: File containing terminal commands
- **WHEN** a file contains a sequence that would clear the screen or set the clipboard
- **THEN** zm shows it as visible symbols, and the terminal is unaffected

#### Scenario: Text that reorders itself
- **WHEN** a line contains hidden characters that change text direction
- **THEN** zm makes those characters visible

### Requirement: Align wide characters
zm SHALL keep columns aligned when text contains tabs, emoji, combining marks or East Asian characters.

#### Scenario: Emoji in a side-by-side diff
- **WHEN** a line on the left contains an emoji
- **THEN** the divider and the right side stay aligned with the rows above and below

#### Scenario: Emoji that the terminal draws at an unusual width
- **WHEN** a line on the left contains a joined emoji, an emoji with a skin tone or a heart in emoji form
- **THEN** the divider stays aligned in both terminals, and no text covers it
