# zet - Terminal Zettelkasten

A cross-platform (Windows, macOS, Linux) terminal-first zettelkasten tool with
fleet/permanent note types, full-text search, and git auto-commit.

## Features

- **Fleet notes** - raw captures, your inbox of unprocessed thoughts
- **Permanent notes** - refined, atomic, finished notes
- **Backlog** - view all fleet notes at a glance (`zet backlog`)
- **Todo** - an interactive TUI todo list built with [Charmbracelet Bubble Tea](https://github.com/charmbracelet/bubbletea) using Todo+ format (`zet todo`); tag notes with `#todo` and surface them with `zet todo notes`
- **Quick capture** - `zet quick "thought"` with no editor, pure speed
- **Wikilinks** - link notes with `[[slug]]` syntax; navigate with `links` and `backlinks`
- **SQLite FTS5** - full-text search with Porter stemming across all notes
- **Git auto-commit** - every write commits to the backing git repo
- **Pure Go** - no CGO, no C compiler needed; `go build` works everywhere

## Installation

```sh
git clone https://github.com/corysell/zet
cd zet
go install ./cmd/zet
```

This builds the binary and places it in `$GOPATH/bin` (usually `~/go/bin`), making `zet` available everywhere. Make sure `$GOPATH/bin` is on your `PATH`.

## Configuration

Set `ZET_PATH` to your notes directory. If unset, defaults to `~/zet`.

```sh
# Linux/macOS (~/.zshrc or ~/.bashrc)
export ZET_PATH="$HOME/notes"
export EDITOR="nvim"

# Windows (PowerShell profile)
$env:ZET_PATH = "C:\Users\You\notes"
$env:EDITOR = "nvim"
```

Initialize a git repo in your notes folder for auto-commit:

```sh
git -C "$ZET_PATH" init
git -C "$ZET_PATH" remote add origin <your-private-github-repo>
```

## Usage

```sh
zet new "Check Point cert renewal causes OSPF drop"   # create + open in editor
zet q "Look into NetBrain pricing tomorrow"           # quick capture, no editor
zet daily                                             # open today's daily note
zet backlog                                           # see all fleet notes
zet todo                                              # open interactive todo list
zet todo notes                                        # list all notes tagged #todo
zet search "OSPF"                                     # full-text search
zet history                                           # 50 most recently opened
zet last                                              # open most recent note
zet open                                              # fuzzy pick from all notes
zet open fleet                                        # fuzzy pick from fleet only
zet open perm                                         # fuzzy pick from permanent only
zet links                                             # pick a note, show what it links to
zet backlinks                                         # pick a note, show what links to it
zet merge                                             # pick source + destination, merge interactively
zet rm                                                # pick a note to delete
zet perm ~/notes/fleet/20240407141523.md              # promote to permanent
zet fleet ~/notes/permanent/ospf-notes.md             # move back to fleet
zet info                                              # show config paths
zet sync                                              # rebuild index from disk
```

## Commands

| Command | Aliases | Description |
| --- | --- | --- |
| `new <title>` | | Create a fleet note and open in editor |
| `quick <thought>` | `q` | Capture instantly, no editor |
| `daily` | `d` | Open today's daily note (creates if needed) |
| `backlog` | `bl` | List all fleet notes |
| `todo` | `t` | Open the interactive todo list (`todo.md` in editor) |
| `todo notes` | | List all notes tagged `#todo` |
| `permanent [path]` | `perm`, `p` | Promote fleet note to permanent |
| `fleet [path]` | `f` | Move permanent note back to fleet |
| `open [fleet\|perm\|path]` | `o` | Open a note in editor; no arg = all, `fleet`/`perm` filters picker |
| `search [query]` | `s` | Full-text search |
| `history` | `h` | 50 most recently opened notes |
| `last` | `l` | Open most recent note |
| `remove [path]` | `rm` | Pick or specify a note to delete |
| `rename [path]` | `rn` | Rename a note and update its slug |
| `save <path>` | | Re-index a note edited outside zet |
| `sync` | | Rebuild index from disk |
| `links [path]` | `ln` | List notes this note links to via `[[wikilinks]]` |
| `backlinks [path]` | `blk` | List notes that link to this note |
| `merge [src] [dst]` | `mg` | Merge two notes - `:wq` commits, `:q!` cancels |
| `brokenlinks` | | Find notes with dead wikilinks |
| `info` | | Show config paths |

## Acknowledgements

Forked from [Odas0R/zet-cmd](https://github.com/Odas0R/zet-cmd) - thank you for the foundation.

## License

MIT - see [LICENSE](LICENSE).
