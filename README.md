# zet-cmd

`zet-cmd` is the project and repository. It installs a single command, `zet`, which every example below uses.

A terminal Zettelkasten for Windows, macOS, and Linux. Capture an idea in a **fleet** note, turn it into a **permanent** note when it's ready, or write about your day in the **journal**. Everything you write lives in Markdown. SQLite powers local search, links, and history.

[Install](#install) · [Quick start](#quick-start) · [Journal](#journal) · [Upgrading](#upgrading-and-syncing) · [Git backups](#git-backups) · [Commands](#commands)

## Install

Use Go 1.26 or later. The build uses pure Go and needs no C compiler.

Install the latest version directly with Go:

```sh
go install github.com/corysell/zet-cmd/cmd/zet@latest
zet --version
```

Use `@main` instead of `@latest` for unreleased changes.

Or build from a clone:

```sh
git clone https://github.com/corysell/zet-cmd.git
cd zet-cmd
go install ./cmd/zet
zet --version
```

Either way the binary is named `zet`.

If your shell can't find `zet`, add the directory from `go env GOBIN` to your `PATH`. If that setting is empty, use the `bin` directory under `go env GOPATH`, usually `~/go/bin`.

Interactive pickers use [fzf](https://github.com/junegunn/fzf). Install [bat](https://github.com/sharkdp/bat) for highlighted previews. For editing, set `EDITOR` to a command that waits for you to close the file, such as `nvim` or `code --wait`. Otherwise zet looks for `nvim`, `vim`, then `nano`.

## Quick start

Run `zet info` to see where zet stores your files. The default root is `~/zet`. To use another directory, set `ZET_PATH` before capturing your first note. Git is optional.

**PowerShell** (add to `$PROFILE` to keep these settings)

```powershell
$env:ZET_PATH = "$HOME\notes"
$env:EDITOR = "nvim"
```

**Bash or Zsh** (add to `~/.bashrc` or `~/.zshrc`)

```sh
export ZET_PATH="$HOME/notes"
export EDITOR="nvim"
```

Try a capture and a search without opening an editor.

```sh
zet q "Read about route filtering #networking"
zet backlog
zet search --fleet --tag networking "routing"
```

Run `zet last` to flesh out the note in your editor. Use `zet perm` to pick a fleet note and move it to `permanent/`. The timestamp filename becomes a slug derived from the title. `zet fleet` moves a permanent note back to the inbox.

| Inside the notes directory | What lives there |
| --- | --- |
| `fleet/` | Quick captures and notes in progress |
| `permanent/` | Notes you promoted, such as `ospf-basics.md` |
| `journal/` | One file per local day, unless you set `ZET_JOURNAL_PATH` |
| `todo.md` | Interactive Todo+ task list opened by `zet todo` |
| `.zet.db` | Local SQLite index and visit history. Keep it out of Git. |

## Finding and connecting notes

`zet open` searches fleet and permanent notes with fzf. Narrow the picker with `zet open fleet` or `zet open perm`. `zet pick` and `zet search` without arguments open the same picker. A file path can be absolute or relative to your current directory.

```sh
zet new "OSPF"
zet search "OSPF"
zet tags networking
zet search --perm --tag networking "OSPF"
zet todo notes
zet links
zet backlinks
zet brokenlinks
```

Put flags before the query. Search uses SQLite FTS5 with Porter stemming, so `routing` matches `route`. Combine `--tag` with one scope. Tags are case-insensitive and counted once per note. `zet todo notes` finds `#todo`, which is distinct from `#todos`. Tags can include letters, numbers, underscores, hyphens, and slashes, with at least one letter. Issue numbers such as `#123`, six- or eight-digit colours such as `#1f2335`, and link targets such as `[Install](#install)` are not tags. Search covers the words you wrote, not file paths or the metadata lines.

Link to another title with `[[ospf]]` or give it a label with `[[ospf|routing]]`. The parser skips inline code and fenced examples. If multiple titles produce the same link target, `zet brokenlinks` reports the ambiguity. Give the notes distinct titles to resolve it.

Use `zet rename` to change a heading and update incoming links in ordinary notes. From your notes directory, preview the affected paths before renaming an existing permanent note.

```sh
zet rename --dry-run permanent/ospf.md "OSPF Basics"
zet rename permanent/ospf.md "OSPF Basics"
```

This changes `[[ospf|routing]]` to `[[ospf-basics|routing]]`. Editing a heading directly leaves incoming links untouched.

`zet merge` opens a temporary document containing the current destination and source. **Saving and closing removes the source**, keeps the destination ID, and redirects incoming links. Quit without saving to cancel. An empty result or a concurrent change to an input aborts the merge. Rename and merge leave journal entries unchanged.

## Journal

**The default journal shares the notes Git repository.** Journal changes are committed locally when Git is configured. A later `zet push` sends those commits to the notes remote. Quick append text may also appear in your shell history. Use the editor for sensitive text.

Run `zet j` to open today in your editor. If you write nothing in a new day, no entry is kept. Pass text to append immediately. All positional words are entry text, so `zet j yesterday` writes “yesterday” into today's file. Use flags before the text to select a different day.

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

The journal uses one Markdown file per local day in a flat directory. Appends use the current local time, even when writing about another day. For example, `journal/20261213-sunday.md` might look like this.

```markdown
# Sunday, December 13, 2026

## 20:47

Played cards with the kids. #family

<!-- zet-id: journal-20261213 -->
```

### Finding past entries

In `zet open journal`, type a date such as `2026-04-08` or `20260408`, a weekday, a tag or part of the text. You can also open an existing journal file directly, for example `zet open journal/20260408-wednesday.md` from the notes directory. To create a missing day, use `zet j --date YYYY-MM-DD`.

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

For separate storage, set `ZET_JOURNAL_PATH` before writing or migrating. The path names the journal directory itself. A separate journal auto-commits only if it has its own Git repository. Configure and push that repository independently. Changing the variable does not move existing entries.

```powershell
$env:ZET_JOURNAL_PATH = "$HOME\private-journal"
$env:ZET_JOURNAL_REMINDER = "true"
```

```sh
export ZET_JOURNAL_PATH="$HOME/private-journal"
export ZET_JOURNAL_REMINDER=true
```

Reminders are off by default. When enabled, `zet backlog` or `zet todo` shows a short prompt at most once per local day if you have not written yet. There is no background process.

### Moving older daily notes

```sh
zet j --migrate --dry-run
zet j --migrate
```

Preview the moves first. The migration recognizes fleet files named like `20260408-wednesday-daily.md`, checks the weekday, preserves the body, replaces the old ID and updates generated headings. It stops on destination conflicts, refreshes the notes index and commits affected paths where Git is configured. Unmigrated daily files remain ordinary fleet notes. Previous Git history still contains their earlier versions. If a daily note already exists for the selected date, zet asks you to migrate it before writing another entry.

## Upgrading and syncing

The first run upgrades the local database automatically. Run `zet sync` after restoring a backup or editing multiple files outside zet. It reads regular Markdown files directly inside `fleet/` and `permanent/`, refreshes links and tags, and drops missing files from the index. Keep a nonempty title on the first line, normally `# Title`.

**Plain `zet sync` leaves Markdown untouched.** Use `zet save path/to/note.md` to index one external edit and record a visit. Saving a changed note can update its timestamp lines and commit the file if Git is enabled.

New fleet notes have a UTC timestamp in the filename and local `created:` and `modified:` times in the file. The creation date stays readable after promotion. A separate ID comment keeps the note's identity stable through renames, moves, and index rebuilds.

```markdown
# OSPF Basics

See [[route-filtering]].

created: 2026-04-08 09:15
modified: 2026-12-13 20:47
tags: #networking

<!-- zet-id: ABC123 -->
```

Keep the ID when moving a note. Remove it from a copy intended to become a new note. Duplicate IDs stop sync and leave the previous index intact. A file that is empty or has no title is skipped with a warning, and `zet remove <path>` can delete it. ID comments inside fenced code blocks are treated as examples.

For older notes, `zet sync --assign-ids` writes missing ID comments and commits the affected files when Git is enabled. Without a comment, identity depends on the filename and local index. See [moving older daily notes](#moving-older-daily-notes) for the separate journal migration.

## Git backups

To enable automatic commits, initialize a dedicated Git repository in your **notes directory**. The commands below run from that directory. For a new repository, create a `.gitignore` file there with the line `/.zet.db*` before running these commands.

```sh
git init
git add .gitignore
git commit -m "Ignore the local zet database"
```

Once the repository exists, zet commits the files a command changes, including any manual edits in those files. Unrelated staged files stay staged. If a commit fails, zet reports the error and keeps the saved notes.

To connect an empty **private** remote, replace the example URL with your own and review the commits first. The default journal shares this repository. For separate storage, see [privacy and backups](#privacy-and-backups).

```sh
git remote add origin https://github.com/YOUR-USER/YOUR-PRIVATE-NOTES.git
git push -u origin HEAD
```

After the upstream is set, `zet push` commits pending changes to `fleet/*.md`, `permanent/*.md`, and `todo.md`, pulls with rebase, refreshes the index, and pushes the branch. This sends all local commits, including journal entries committed by zet. Push an external journal repository separately.

If two machines edit different parts of one note, `zet push` combines them and keeps the later `modified:` time. If they changed the same lines, it names the files, undoes the pull and pushes nothing. Run `git pull --rebase` yourself to resolve the conflict, then `zet push` again. While a rebase or merge is unfinished, zet still saves notes but does not commit them.

If an older version tracked SQLite files, `zet push` stops. Add the ignore rule above, then untrack the local files and commit the change. Earlier copies remain in Git history.

```sh
git rm --cached --ignore-unmatch -- .zet.db .zet.db-shm .zet.db-wal .zet.db-journal
```

## Commands

Run `zet --help` for the full list or `zet journal --help` for one command. Output is plain text when piped or when `NO_COLOR` is set. Optional paths generally open a picker when omitted.

| Command | Aliases | Description |
| --- | --- | --- |
| `new <title>` | | Create a fleet note and open in editor |
| `quick <thought>` | `q` | Capture instantly, no editor |
| `journal [thought...]` | `j`, `daily`, `d` | Open a day or append a timestamped entry |
| `backlog` | `bl` | List all fleet notes |
| `todo` | `t` | Open the interactive todo list (`todo.md`) |
| `todo notes` | `todo n` | List all notes tagged `#todo` |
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
| `save <path>` | | Index a changed note and update timestamps |
| `sync [--assign-ids]` | | Rebuild the index, optionally adding missing ID comments |
| `push` | | Commit managed Markdown files, pull, sync and push |
| `links [path]` | `ln` | List notes this note links to via `[[wikilinks]]` |
| `backlinks [path]` | `blk` | List notes that link to this note |
| `merge [src] [dst]` | `mg` | Save to merge and remove the source, or quit without saving to cancel |
| `brokenlinks` | | Report missing and ambiguous wikilink targets |
| `info` | | Show config paths |

## Development

`make test` runs the tests and `make lint` the static checks. CI runs the tests on Linux, macOS, and Windows, and the static checks once. The Neovim plugin has its own test: `nvim --clean --headless -l contrib/nvim/test.lua`.

To release, push a tag such as `v0.5.0`. The version shown by `zet --version` comes from that tag, and a workflow publishes the binaries.

`modernc.org/libc` must stay at the exact version listed in the `go.mod` of `modernc.org/sqlite`. Check it after updating dependencies.

## Acknowledgements

Forked from [Odas0R/zet-cmd](https://github.com/Odas0R/zet-cmd) - thank you for the foundation.

## License

MIT - see [LICENSE](LICENSE).
