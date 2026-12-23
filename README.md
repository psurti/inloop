<img src="assets/icon.svg" width="64" height="64" alt="">

# zm

Created in [T3 Code](https://t3.codes).

A quick look at git changes from the terminal, for macOS Terminal and iTerm2. It
shows uncommitted changes and commits side by side or unified, as changed lines
or full files, in Zed's layout and One Dark colours. It never changes the
repository.

## Use

    go build -o zm .     # needs Go 1.27 or later
    cd some/repository && zm

Press `?` for all keys. The main ones:

| Keys | Action |
| --- | --- |
| `q` | Quit |
| `1` `2` `b` | Changes, History, show or hide the sidebar |
| `n` `p`, `]` `[` | Next and previous change, next and previous file |
| `f` | Changed lines or full files |
| `/` or Ctrl+S | Search |
| `o` | Open the file in the editor git uses |
| `r` | Refresh |

zm remembers one thing, the colouring engine chosen with `t`, in
`~/Library/Application Support/zm/`.

## Test

    go test ./...
    ZM_REPOS=path/to/repo go test ./internal/git     # compare with git on more repositories
    go build -tags zmdebug -o zm-debug . && python3 test/terminal/screens.py path/to/repo

The requirements and design are in `openspec/changes/add-terminal-git-viewer/`.
