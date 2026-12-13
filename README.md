# zet - Terminal Zettelkasten

A cross-platform (Windows, macOS, Linux) terminal-first zettelkasten tool with
fleet/permanent note types, full-text search, and git auto-commit.

## Features

- **Fleet notes** - raw captures, your inbox of unprocessed thoughts
- **Permanent notes** - refined, atomic, finished notes
- **Backlog** - view all fleet notes at a glance (`zet backlog`)
- **Journal** - append thoughts with `zet j "text"` or open the day in your editor with `zet j`.
- **Todo** - an interactive TUI todo list built with [Charmbracelet Bubble Tea](https://github.com/charmbracelet/bubbletea) using Todo+ format (`zet todo`); tag notes with `#todo` and surface them with `zet todo notes`
- **Quick capture** - `zet quick "thought"` with no editor, pure speed
- **Wikilinks** - link with `[[slug]]` or `[[slug|display text]]`. Rename and merge update incoming links.
- **Tags** - list exact tag counts and combine tags with full-text and type filters.
- **SQLite FTS5** - full-text search with Porter stemming across all notes
- **Git auto-commit** - commit the notes changed by a command in a dedicated notes repository
- **Pure Go** - no CGO, no C compiler needed; `go build` works everywhere

## Installation

```sh
git clone https://github.com/corysell/zet
cd zet
go install ./cmd/zet
```

This builds the binary and places it in `$GOPATH/bin` (usually `~/go/bin`), making `zet` available everywhere. Make sure `$GOPATH/bin` is on your `PATH`.

Use Go 1.24.2 or later. Interactive note pickers require `fzf`. Install `bat` for highlighted previews. Choose a blocking editor such as `nvim` or `code --wait` so zet can read your changes on exit.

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
git init "$ZET_PATH"
git -C "$ZET_PATH" remote add origin <your-private-github-repo>
```

### Upgrading to 0.3.0

The first run upgrades SQLite, repairs old search entries, and indexes tags and link aliases from cached notes. Run `zet sync` to pick up changes made outside zet. Sync reads regular Markdown files directly in `fleet/` and `permanent/`. Keep a nonempty title on the first line, normally `# Title`.

New notes carry a stable ID in an HTML comment such as `<!-- zet-id: ABC123 -->`. Keep this line when editing or moving a note. Remove it from a copy intended to become a separate note. Duplicate IDs stop sync and leave the previous index intact.

Ordinary sync leaves Markdown untouched. To give all legacy files persistent IDs, run `zet sync --assign-ids` once. This appends missing ID comments and commits the affected files if Git is enabled. Rename, promotion, demotion, and merge also preserve the identity of the resulting note. Legacy files without comments still depend on the local index and filename.

### Git behavior

Auto-commit runs only when the notes root has its own Git repository. It includes changes in the affected files, including manual edits to those files. Unrelated staged files stay staged. If a commit fails, zet reports the error and keeps the saved notes.

Add `/.zet.db*` to the notes repository's `.gitignore` to hide the local SQLite cache from manual Git commands. If earlier versions committed SQLite files, remove them from tracking with `git rm --cached --ignore-unmatch -- .zet.db .zet.db-shm .zet.db-wal .zet.db-journal` inside the notes repository and commit that change. Existing Git history still contains earlier copies. `zet push` checks for tracked database files, commits managed Markdown changes, pulls with rebase, syncs the index, and pushes to the configured upstream.

## Journal

Run `zet j` to open today in your editor. Pass text to append immediately. All positional words are entry text, so `zet j yesterday` writes “yesterday” into today's file. Use flags before the text to select a different day.

```sh
zet j "Played cards with the kids. #family"
zet j --yesterday
zet j --date 2026-04-08 "A thought I wanted to keep."
zet j --list                       # newest dates first
zet open journal                   # match dates, weekdays, text or tags with fzf
zet open j                         # same picker as zet j --pick
zet open all                       # explicitly mix notes and journal entries
zet j --random                     # open an existing day
zet j --on-this-day                # list this calendar date in previous years
zet search --journal --tag family
zet search --journal "cards"
zet search --all "cards"           # include both notes and journal entries
```

The journal uses one Markdown file per local day in a flat directory. Appends use the current local time, even when writing about another day. For example, `journal/20261213-sunday.md` could contain

```markdown
# Sunday, December 13, 2026

## 20:47

Played cards with the kids. #family

<!-- zet-id: journal-20261213 -->
```

### Finding past entries in 0.4.1

In `zet open journal`, type a date such as `2026-04-08` or `20260408`, a weekday, a tag or part of the text. You can also open an existing journal file directly, for example `zet open ~/zet/journal/20260408-wednesday.md`. To create a missing day, use `zet j --date YYYY-MM-DD`.

Pass `--journal` to limit these commands to the journal or `--all` to include ordinary notes as well. Put flags before paths and tag names.

| Command | Result |
| --- | --- |
| `zet tags --journal` | Count each tag once per journal day |
| `zet tags --all family` | Find notes and journal days tagged `#family` |
| `zet history --journal` | Show up to 50 recently visited days, in visit order |
| `zet last --journal` | Reopen the most recently visited day |
| `zet links --journal` | Pick a journal day and show the notes it references |
| `zet backlinks --journal` | Pick an ordinary note and show journal days that reference it |
| `zet brokenlinks --journal` | Report missing or ambiguous targets in journal text without editing it |

Journal history begins with visits made in 0.4.1, including quick appends. The local SQLite database stores a hash of each visited journal path and the time of the visit. It reads the matching files only when journal history is requested. Moving the journal directory starts a separate history. Use `zet j --list` for all dates in calendar order.

### Privacy and backups

Journal entries stay out of ordinary search, pickers, history, backlog, tags, tasks and backlinks. Explicit journal searches build a temporary in-memory index from disk. Use `zet links <journal-file>` to follow outgoing wikilinks. Renaming or merging notes leaves journal text alone.

**The default journal shares the notes Git repository.** Journal changes are committed locally when Git is configured. A later `zet push` sends those commits to the notes remote. Quick append text may also appear in your shell history. Use the editor for sensitive text.

For separate storage, set `ZET_JOURNAL_PATH` before writing or migrating. The path names the journal directory itself. A separate journal auto-commits only if it has its own Git repository. Configure and push that repository independently. Changing the variable does not move existing entries.

```powershell
$env:ZET_JOURNAL_PATH = "$HOME\private-journal"
$env:ZET_JOURNAL_REMINDER = "true"
```

Reminders are off by default. When enabled, `zet backlog` or `zet todo` shows a short prompt at most once per local day if you have not written yet. There is no background process.

### Moving older daily notes

```sh
zet j --migrate --dry-run
zet j --migrate
```

Preview the moves first. The migration recognizes fleet files named like `20260408-wednesday-daily.md`, checks the weekday, preserves the body, replaces the old ID and updates generated headings. It stops on destination conflicts, refreshes the notes index and commits affected paths where Git is configured. Unmigrated daily files remain ordinary fleet notes. Previous Git history still contains their earlier versions. If a daily note already exists for the selected date, zet asks you to migrate it before writing another entry.

## Usage

```sh
zet new "Check Point cert renewal causes OSPF drop"   # create + open in editor
zet q "Look into NetBrain pricing tomorrow"           # quick capture, no editor
zet j                                                 # open today's journal
zet j "Played cards with the kids. #family"            # append without opening an editor
zet backlog                                           # see all fleet notes
zet todo                                              # open interactive todo list
zet todo notes                                        # list all notes tagged #todo
zet search "OSPF"                                     # full-text search
zet tags                                              # tag counts by note
zet tags networking                                   # notes tagged #networking
zet search --tag networking --perm "OSPF"             # put filters before the query
zet rename --dry-run ~/notes/permanent/ospf.md "OSPF Basics"
zet history                                           # 50 most recently opened
zet last                                              # open most recent note
zet open                                              # fleet and permanent only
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
| `journal [thought...]` | `j`, `daily`, `d` | Open a day or append a timestamped entry |
| `backlog` | `bl` | List all fleet notes |
| `todo` | `t` | Open the interactive todo list (`todo.md`) |
| `todo notes` | | List all notes tagged `#todo` |
| `permanent [path]` | `perm`, `p` | Promote fleet note to permanent |
| `fleet [path]` | `f` | Move permanent note back to fleet |
| `open [scope or path]` | `o` | Pick from ordinary notes, restrict to `fleet`, `perm` or `journal`, or use `all` for everything |
| `pick [scope or path]` | `pk` | Same behavior as `open` |
| `search [query]` | `s` | Filter with `--tag name` and one of `--perm`, `--fleet`, `--journal`, `--all` |
| `tags [name]` | | List counts or notes with a tag |
| `history` | `h` | 50 most recently opened notes |
| `last` | `l` | Open most recent note |
| `remove [path]` | `rm` | Confirm deletion, or use `--yes` to skip confirmation |
| `rename [path] [title]` | `rn` | Rewrite the title and backlinks. Preview paths with `--dry-run` |
| `save <path>` | | Re-index a note edited outside zet |
| `sync [--assign-ids]` | | Rebuild the index, optionally adding missing ID comments |
| `push` | | Commit managed Markdown files, pull, sync and push |
| `links [path]` | `ln` | List notes this note links to via `[[wikilinks]]` |
| `backlinks [path]` | `blk` | List notes that link to this note |
| `merge [src] [dst]` | `mg` | Merge two notes - `:wq` commits, `:q!` cancels |
| `brokenlinks` | | Report missing and ambiguous wikilink targets |
| `info` | | Show config paths |

## Links and tags

Use `zet rename` to change a title and rewrite incoming links in one operation. For example, renaming “OSPF” to “OSPF Basics” turns `[[ospf|routing]]` into `[[ospf-basics|routing]]`. Changing a heading directly in your editor does not rewrite other files. Run `zet brokenlinks` to check for unresolved or ambiguous targets.

Merge opens a temporary document using the current files. Saving redirects references from the source to the destination and keeps the destination ID. Quit without saving to cancel. An empty result or a concurrent change to an input aborts the operation.

Tags are case-insensitive and counted once per note. `#todo` and `#todos` are distinct. Tags may contain letters, numbers, underscores, hyphens and slashes. The parser skips inline code and fenced code examples.

## Acknowledgements

Forked from [Odas0R/zet-cmd](https://github.com/Odas0R/zet-cmd) - thank you for the foundation.

## License

MIT - see [LICENSE](LICENSE).
