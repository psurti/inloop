# Design

## Context

See `proposal.md` for the motivation and `specs/` for the required behaviour. The viewer has been built to this design. Decisions that changed during the build say so.

Four constraints shape the design:

- macOS Terminal and iTerm2 must both work with default settings.
- One view may hold 500 files and 100,000 changed lines. The speed target is in `specs/diff-viewing`, "Remain usable on large changes".
- Viewing must never change the repository.
- The author wants only what is in the specs. Anything else stays out.

The drawing library is tcell v3. The author chose it after trying and measuring two prototypes, as recorded in decision 1.

**Measurements in this document** were made on the author's Mac with macOS 27.2.1, Go 1.27.4 and Apple git 2.54.0, in throwaway repositories. They were single short tests, not benchmarks.

**Terminal check.** On 2026-12-22 a throwaway program recorded what macOS Terminal 2.15 and iTerm2 3.7.10 send and show with default key settings. The author pressed the keys and judged the display.

| Checked | Result in both terminals, unless stated |
| --- | --- |
| Control keys, arrows, Page Up and Down, Home, End, Tab, Enter, Esc, brackets | All arrive. Ctrl+S does not freeze the terminal |
| Option with a key | Types a symbol, such as `√`. Option+Enter arrives as plain Enter |
| Shift+Enter | Arrives as plain Enter |
| Clicks, including past column 100 | Correct position |
| Selecting text with the terminal itself | Works with Fn in Terminal and Option in iTerm2 |
| Full colour, and One Dark in 256 colours | Judged correct by eye |
| Copying with `pbcopy` | Text came back exactly |
| Leaving | The earlier shell text returned |
| Redrawing without flicker (mode 2026) | iTerm2 reports support. Terminal gave no answer |
| Scroll direction | Same as in other applications, confirmed with the prototype |

## Goals / Non-Goals

**Goals:**

- Keep the logic that can lose the reader's place separate from drawing, so that it can be tested without a terminal.
- Load each file once per refresh, so that changing the view needs no git command.
- Leave room for `add-conflict-resolution` without building any of it.

**Non-Goals:**

- No plugin system, general pane system or text editor component.
- No general settings. zm remembers one choice, the colouring engine.
- No automatic refresh.
- No support for other operating systems. The code does not need to prevent it.

## Architecture

```
 git command          files on disk
      |                     |
      v                     v
 +-----------------------------------+
 | Repository reader (read-only)     |
 +-----------------------------------+
      | change lists, complete diffs
      v
 +-----------------------------------+    +------------------+
 | Documents: text of each version,  |--->| Colouring        |
 | changes, state of loading         |<---| (two engines)    |
 +-----------------------------------+    +------------------+
      |
      v
 +-----------------------------------+
 | View: rows, current line, search  |
 +-----------------------------------+
      | rows on screen        ^ actions
      v                       |
 +-----------------------------------+    +------------------+
 | Screen: drawing, keys, mouse      |--->| User's editor    |
 | (tcell)                           |    +------------------+
 +-----------------------------------+
```

**Rules between parts**

- The view receives documents, the window size and the view settings, and returns rows. It runs no commands and knows nothing about the drawing library.
- One loop owns all state. Loading, colouring and refreshing run in the background and send results to it. Each result names the request it answers, so late results for something no longer open are ignored.
- The repository reader has no function that writes.

**What is prepared for `add-conflict-resolution`**

- A file record holds any number of named versions, and any may be missing.
- The record keeps the kind of conflict, and the exact original bytes separate from the cleaned text used for display.
- The operation in progress, such as a merge or rebase, is part of the repository's state.

**What happens when the user opens a commit**

1. The reader asks git for the list of files with line counts, and for the size of each version. The view shows all file headers at once, using the counts to estimate each file's height.
2. The reader loads the files on screen first, and then all the others in the background. Files over 5 MB wait until the user expands them.
3. As each file arrives, its real rows replace the estimate. The current line stays on its row. Only the scrollbar's size and marks change as heights settle.
4. Colours arrive afterwards and change only the appearance of rows.

## Decisions

### 1. Draw with tcell v3

**Chosen by the author** after using both prototypes in macOS Terminal and iTerm2. tcell felt slightly quicker to the author. This overrides the choosing rule below, which pointed to Bubble Tea.

**Results in the real terminals, 2026-12-22.** Each library had 20 runs. All 40 passed the speed, first layout, memory and current-line checks.

| | Bubble Tea v2 | tcell v3 |
| --- | --- | --- |
| Slowest run in macOS Terminal, time met by 95 of 100 key presses | 12.0 ms | 13.2 ms |
| Slowest run in iTerm2, same measure | 14.4 ms | 6.4 ms |
| Quicker in matched runs, same measure | 1 of 20 | 19 of 20 |
| First layout in macOS Terminal | 19 to 23 ms | 2 to 8 ms |
| First layout in iTerm2 | 18 to 25 ms | 38 to 61 ms |
| Highest memory use | 607 MB | 584 MB |
| Code specific to the library | 92 lines | 150 lines |

- **What the rule said.** Comparing the slowest runs, tcell was 8% quicker, which is under the 25% needed. The library with less code would then win.
- **Why the author's choice differs.** The rule used only one run from each library. tcell was quicker in almost every other run, and the extra code is small.
- **What it costs.** zm opens a little later in iTerm2, but still within 100 ms.

In a simulated terminal, both also drew every compared screen correctly, and restored the terminal after quitting, an internal error, and interrupt, terminate and hang-up signals.

**Confirmed by the author by eye:** scrolling in iTerm2 moves the same way as in other applications, and resizing the window redraws without a noticeable delay. Resizing was not timed.

*Alternative:* Bubble Tea v2. Rejected by author: tcell felt quicker.

The rest of this decision records how the comparison was set up.

**Prototypes.** The same small prototype was built with each library. Both use the same view code, so only drawing is written twice. Each shows:

- stacked files with wrapping, in side-by-side and unified layouts
- the full-file switch and the current line
- the sidebar over the diff, and mouse input
- search marks, shading within lines, and colours from gotreesitter

Colours and shading are included because they multiply the number of separately styled pieces on screen.

**Test content**

| Content | What it tests |
| --- | --- |
| Generated commit: 500 files, 100,000 changed lines | The target size |
| Generated commit: one small change in each of 500 files of 2,000 lines | Full-file view, where unchanged text is most of the work |
| One line of 1 MB | Wrapping, shading and colouring of a very long line |
| A merge commit from a real repository of the author's | Ordinary line lengths and mixed languages |
| A file with tabs, combining marks, East Asian text, and emoji including 👨‍👩‍👧, 👍🏽 and ❤️ | Alignment, also after scrolling and partial redraws |

Run each in macOS Terminal and iTerm2, at 120 and 200 columns. That gives 20 runs for each library.

**Checks.** A library passes a check only if it passes in every run. Results are not averaged across runs.

| Check | Pass |
| --- | --- |
| Speed | In each run, at least 95 of 100 key presses finish drawing within 100 ms of zm receiving the key. Cover scrolling, switching to full files, and movement while files load |
| Resizing | The final size is drawn within 100 ms of the last resize event |
| First layout | Within 100 ms of the repository check |
| Current line | It stays on its row, with only the exceptions in `specs/diff-viewing`, "Keep the reader's place" |
| Mouse | Every click acts on the item under the pointer, including where the sidebar covers the diff. Scrolling moves the same way as in other applications |
| Wide characters | The divider stays aligned, and no text covers it |
| Leaving | The terminal is restored in each case in `specs/repository-browsing`, "Return to the shell cleanly" |
| Memory | Peak use is at most 1 GB with every file loaded and coloured. This limit is a starting value |

Timing ends when zm has sent the complete drawing to the terminal. The time the terminal takes to show it cannot be measured from inside zm, so also judge scrolling by eye in both terminals.

**Rule for choosing**

1. If only one library passes every check, choose it.
2. If both pass, compare the time that 95 of 100 key presses meet, in each library's slowest run. If one is at least 25% quicker, choose it.
3. Otherwise choose the one that needed less drawing code.
4. If neither passes every check, stop. Measure where the time or fault lies before changing anything: git, the view code, colouring, the drawing library or the terminal. Then the author decides whether to fix it, change the target or reopen the choice of Go.

**Also tested once, apart from the library choice:**

- textmate-go with the same content, for speed and memory.
- An engine that crashes, and one that passes its time limit. Both must leave zm running with that file uncoloured.

### 2. Use the git command as the only source of repository data

git already handles worktrees, renames, attributes, line-ending rules and shallow clones. Using it means that zm agrees with what the user sees in the shell.

- **No writes.** Read commands run with git's optional locks turned off. That is enough for `git status`, but not for `git diff`: a test during the build showed that `git diff` still rewrote the index when a file had been touched. zm therefore also turns off `diff.autoRefreshIndex`. git then lists touched files as changed, so zm keeps only those that `git status` also reports.
- **Safe names.** Output is read in git's zero-separated form, so unusual file names are safe.
- **No programs from repository settings.** External diff, text-conversion and file-monitoring programs are turned off for each command. A test confirmed that `core.fsmonitor` can start a program during `git status`, and that turning it off for the command prevents this.
- **One exception: content filters.** git runs a configured filter, such as Git LFS, when it compares working files. Turning filters off would show wrong diffs. The same filters already run when the user types `git status` or `git diff`.
- **Untracked files** have no diff in git, so the reader reads them from disk and counts their lines then. The 5 MB limit applies to them too.
- **Sizes** come from git's object information for stored versions, and from the file system for working files.

*Alternative:* a Go git library. Not used because it would be a second interpretation of git's rules, and any difference would appear as a wrong diff.

### 3. Ask git for each file's diff with complete context

zm asks for a diff with enough context to include the entire file. One answer then holds the complete old text, the complete new text and the exact changes. The changed-lines view hides rows, and the full-file view shows them all.

- git produced both texts, so its handling of line endings and filters is already applied.
- The reader uses the line counts in each section's heading to know when it ends. It never guesses from how a line begins, so a removed line starting with `-- ` is read correctly.
- Files are requested in small groups.
- Loaded files stay in memory until the user opens something else. If the prototype passes the memory limit, nothing is dropped and reloaded.

In a test, git listed a commit with 500 files and 100,000 changed lines in about 0.05 seconds. It produced every complete diff in about 0.1 seconds, as 2.8 MB. Those lines were very short, so this shows only that git is unlikely to be the slow part.

A conflicted file is not requested as a diff. The reader takes its working text from disk, as `specs/repository-browsing` requires.

*Alternatives:* reading both versions and comparing them in zm, which could disagree with git; or asking git again on each switch, which makes the switch wait.

### 4. Remember the current line, not a scroll position

The place is the file, the old or new side, the line number, how far into a wrapped line, and the screen row. After any change of view, zm finds that line and scrolls until it is back on its row. The exceptions are in `specs/diff-viewing`, "Keep the reader's place". If the file is collapsed, its header becomes the current line.

A line number alone is not enough after a refresh, because lines may have been added above. zm compares the earlier text of that side with the new text, and follows the line through the differences. This comparison only finds the reader's place. It never decides what the diff shows.

One rule therefore covers switching, wrapping, resizing, refreshing, search and late loading.

### 5. Build only the rows near the screen

The view keeps a height for every file and builds rows only for the part on screen and a short distance around it. A file's heights are recalculated when the width, layout or its content changes.

In side-by-side layout, a removed line and its paired added line form one unit. Its height is that of the taller side, which keeps the two sides aligned when only one wraps.

**Unusual emoji widths.** The terminal check found that the two terminals give some emoji different widths:

| Emoji | Usual width | macOS Terminal | iTerm2 |
| --- | --- | --- | --- |
| 👨‍👩‍👧 joined | 2 | 8 | 2 |
| 👍🏽 with a skin tone | 2 | 4 | 2 |
| ❤️ in emoji form | 2 | 1 | 1 |

Counting characters therefore cannot place the divider. zm moves to an exact column before drawing the divider and the right side. The author confirmed by eye that this keeps the divider straight in both terminals. When deciding where to wrap, zm counts the largest known width of such emoji, so that they do not reach the divider. That can leave a few empty columns.

tcell keeps its own idea of character widths, and corrects its position only after some of these emoji. zm therefore gives tcell ordinary placeholder characters in those cells. After each drawing, zm writes the real emoji over them at exact columns, and puts the cursor back. The prototype did this without a wrong screen in the simulated terminal, including when only part of the screen was redrawn.

### 6. Colour whole files, with two engines the user can switch

**Chosen by the author.** zm ships with gotreesitter, which is the default, and textmate-go. Each side of a file is coloured as a complete text, so comments and strings that span lines are correct.

Both engines coloured the same 4,319-line Go file:

| | gotreesitter 0.59.0 | textmate-go 0.7.0 |
| --- | --- | --- |
| Time to colour the file | 21 ms at first, then 8 to 10 ms | 67 ms at first, then 43 to 45 ms |
| Languages included | 206 | 124 |
| Size of a test program | 30 MB | 4.2 MB |
| Multi-line comment and string | Correct | Correct |
| Bold and inline code in Markdown | Needs extra setup | Correct |

**What the second engine adds:** the author can compare them on real code, Markdown looks better, and each covers languages that the other lacks.

- **One boundary.** An engine takes a file name and text and returns ranges, each with a name from zm's own short list, such as comment, string, keyword, function and type. One Dark colours are assigned to that list once. Each engine needs its own table from its names to the list.
- **Switching** colours the files on screen first and keeps the earlier result in memory, so switching back is immediate.
- **Language gaps.** If the chosen engine does not know a language, the other is used for that file.
- **Stopping.** Each engine is called with its own documented time limit, set to two seconds for a file. In textmate-go, one long pattern search can pass the limit before it stops, so zm ignores a result that arrives late.
- **Failure.** A crash inside an engine is caught in the background task that called it. After a crash, an error or a time limit, that file stays plain. zm does not try the other engine, because a slow file would then cost twice.
- **Versions** of both libraries are fixed and upgraded deliberately, because neither has reached version 1.0.
- **The remembered choice** is one value in `~/Library/Application Support/zm/`. zm works normally if it cannot be read or written.

*Alternatives:*

- **Only gotreesitter, or choosing one after the prototype.** Rejected by author, who wants to switch between them. The cost is two colour tables to maintain and test.
- **Chroma.** Rejected by author, who chose tree-sitter when this was first decided. Chroma matches patterns and builds no syntax tree. textmate-go already fills the pattern-matching role, so Chroma would add a third set of names without a new ability.
- **The official tree-sitter library for Go.** Rejected by author, who chose gotreesitter. It needs a C compiler and a separately added package for each language.

### 7. Refresh when asked

**Chosen by the author.** `r` reloads the repository's state. zm also reloads when the command that opened the editor finishes. Some editors, such as VS Code and Zed, return at once and stay open. The user then presses `r` after saving.

A refresh asks git for everything again and replaces the documents. Until the new content is ready, the old content stays on screen and usable.

*Alternative:* automatic refresh, by asking git every second or by watching the file system. Rejected by author. zm is opened for a short look, and automatic refresh needs more work to be correct. For example, git's status summary does not change when a file already listed as modified is edited again. Reconsider it if pressing `r` becomes a nuisance.

### 8. Write zm's own small application, and copy narrow parts

**Chosen by the author.**

- **Using or extending [ttt](https://github.com/eugenioenko/ttt).** Rejected by author: it brings other features and layouts that the author does not want.
- **Forking [differ](https://github.com/JanSmrcka/differ).** Set aside when the author approved a new application. It shows one file at a time and is built around sending review comments to coding agents.
- **Adding the full-file switch to Zed.** Set aside because it does not give a terminal tool.

Small, self-contained parts of differ and ttt may be copied, with their MIT notices. Candidates are ttt's text-width code and differ's editor launcher. Each copied part needs its own tests in zm. No code is copied or translated from Zed's git interface, which is GPL-licensed.

### 9. Open the editor git would use

zm asks git which editor it is configured to use, hands the terminal over, and redraws when the command finishes. It passes the line number in the form used by vi-like editors, Emacs, nano, VS Code and Zed. For any other editor, it opens the file and shows the line number.

To find the line from a past commit, zm compares that commit's version with the working file, using the method in decision 4.

### 10. Let the user set the sidebar's width

**Requested by the author** after using the prototype, where the sidebar was fixed at 38 columns and cut off long commit titles.

The sidebar starts at 38 columns. Dragging its right edge, or pressing `{` and `}`, changes the width. zm accepts a press on the edge or the column to its right, because one column is a small target. The keys move it by 4 columns. `<` and `>` stay free for `add-conflict-resolution`.

- **Limits.** The sidebar is never narrower than 24 columns. Beside the diff, it leaves the main area at least 60 columns. Over the diff, it leaves 4.
- **Drawing.** Several drag events may arrive between two drawings. zm uses only the latest, because each new width means wrapping the lines again.
- **Not remembered.** The width returns to 38 when zm restarts. The colouring engine is still the only stored choice.

History entries take two rows, as in Zed: the title, then author, age and short identifier.

## Keys

No key below needs Cmd or Option, or depends on Shift+Enter. Capital letters and symbols use Shift in the ordinary way. "Esc x" means pressing Esc and then the key, which also matches Option with that key if the user has set the terminal to send it. With default settings neither terminal does.

zm allows two seconds for the second key. In the terminal check, the author took between 0.5 and 1.3 seconds, so the earlier limit of 500 ms would have failed every time. Waiting does not delay cancelling, because Esc closes anything open at once. A selection is the exception: Esc then waits, so that Esc w can copy it. Ctrl+G, or Esc twice, stops selecting.

| Action | Keys |
| --- | --- |
| Quit; help; back out | `q`; `?`; Ctrl+G or Esc |
| Refresh | `r` |
| Changes; History; show or hide sidebar | `1`; `2`; `b` |
| Move between sidebar and diff | Tab |
| Narrower or wider sidebar | `{`; `}` |
| Line down or up | Ctrl+N or Down; Ctrl+P or Up |
| Page down or up | Ctrl+V or Page Down; Esc v or Page Up |
| Start or end | Esc < or Home; Esc > or End |
| Next or previous change | `n`; `p` |
| Next or previous file | `]`; `[` |
| Open a sidebar entry; collapse or expand a file | Enter |
| Collapse or expand all files | `c` |
| Changed lines or full files | `f` |
| Side by side or unified | `s` |
| Expand context below; above | `e`; `E` |
| Switch colouring engine | `t` |
| Search forward or backward | Ctrl+S or `/`; Ctrl+R |
| Open File | `o` or Esc Enter |
| Old side; new side | Left or Ctrl+B; Right or Ctrl+F |
| Start selecting; copy selection | `m` or drag; Esc w or `y` |
| Copy path or commit identifier | `Y` |

Space and Backspace do nothing, because they stage and restore files in Zed. `v` is reserved for `add-conflict-resolution`.

## Testing

- **View and current line:** automatic tests without a terminal. They apply random sequences of switching, collapsing, resizing, refreshing and late loading, and check the row after each step.
- **Agreement with git:** compare zm's added and removed lines with git's for every commit in several repositories.
- **Repository safety:** record the files, index and refs, run every action, and compare.
- **Repository settings:** name a harmless test program in each setting listed in decision 2, and check that it does not run.
- **Colouring:** run both engines on the same samples for the languages the author uses, including text that spans lines and damaged code. They must agree on comments, strings, keywords and numbers.
- **Terminals:** repeat the checks in decision 1 by hand in both terminals before each release.

## Risks / Trade-offs

- **A colouring library stalls or changes** → Time limits and fixed versions, as in decision 6. Either engine can be removed, and files without colour remain readable.
- **Loading everything uses too much memory** → The prototype peaked at 607 MB. If the full product passes 1 GB, the author chooses between a lower file-size limit and dropping files far from the screen.
- **The view is out of date because the user forgot to refresh** → The refresh key is always shown. zm changes nothing, so an old view cannot damage work.
- **A content filter from the repository's settings runs** → Accepted, as explained in decision 2.
- **zm grows towards a full editor** → Any feature that is not in the specs needs a new change and the author's approval.

## Migration Plan

There is nothing to migrate. Work proceeds in this order, and each step must pass before the next begins:

1. Check that the keys, mouse, colours and copying work in both terminals. **Done.**
2. Build both prototypes and choose a library. **Done.**
3. Build the viewer. **Done.**
4. Use it for real work for two weeks, and fix what gets in the way. `add-conflict-resolution` starts after this.

To stop using zm, delete the program and its folder in `~/Library/Application Support/`. It leaves nothing in any repository.

## Open Questions

- Will zm be shared, and under what licence? This must be settled before publishing it, and does not affect the design.
- Which languages should be included to keep the program small? All of them are included now, and the program is 39 MB.
