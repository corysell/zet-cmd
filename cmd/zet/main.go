package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/corysell/zet/internal/config"
	"github.com/corysell/zet/internal/migrate"
	"github.com/corysell/zet/internal/model"
	"github.com/corysell/zet/internal/repository"
	"github.com/corysell/zet/pkg/database"
	"github.com/corysell/zet/pkg/fs"
	"github.com/corysell/zet/pkg/ui"
	"github.com/urfave/cli/v2"
)

func main() {
	cfg := config.New()

	db := database.NewDatabase(database.NewDatabaseOptions{
		URL:                cfg.DatabaseURL,
		MaxOpenConnections: 1,
		MaxIdleConnections: 1,
	})
	if err := db.Connect(); err != nil {
		log.Fatalf("zet: cannot connect to database: %v", err)
	}

	// Migrations run automatically — no manual setup required.
	if err := migrate.Up(db.DB.DB); err != nil {
		log.Fatalf("zet: migration failed: %v", err)
	}

	zr := repository.NewZettelRepository(db, cfg)

	app := &cli.App{
		Name:                 "zet",
		Version:              "0.2.0",
		Usage:                "A zettelkasten for the terminal",
		UsageText:            "zet <command> [args]",
		EnableBashCompletion: true,
		Commands: []*cli.Command{
			{
				Name:        "new",
				Usage:       "Create a fleet note and open it in your editor",
				ArgsUsage:   "<title>",
				Description: "Creates a timestamped note in your fleet inbox and opens it in $EDITOR.\nAfter you close the editor the note is indexed and committed to git.",
				Action: func(c *cli.Context) error {
					if c.NArg() == 0 {
						return cli.ShowCommandHelp(c, "new")
					}
					title := strings.Join(c.Args().Slice(), " ")
					zet, err := New(zr, title)
					if err != nil {
						return fmt.Errorf("new: %w", err)
					}
					ui.PrintSuccess(fmt.Sprintf("created %s", zet.Path))
					if err := fs.Editor(zet.Path); err != nil {
						return fmt.Errorf("new: cannot open editor: %w", err)
					}
					if _, err := Save(zr, zet.Path); err != nil {
						ui.PrintError(fmt.Sprintf("warning: could not index note: %v", err))
					}
					fs.GitCommit(cfg.Root, "zet: "+title)
					return nil
				},
			},
			{
				Name:        "quick",
				Aliases:     []string{"q"},
				Usage:       "Capture a thought instantly without opening an editor",
				ArgsUsage:   "<thought>",
				Description: "Creates a fleet note from the title alone — no editor opens.\nUse this for fast captures when you don't want to break your flow.\nThe note can be fleshed out later with 'zet pick' or 'zet last'.",
				Action: func(c *cli.Context) error {
					if c.NArg() == 0 {
						return cli.ShowCommandHelp(c, "quick")
					}
					title := strings.Join(c.Args().Slice(), " ")
					zet, err := Quick(zr, title)
					if err != nil {
						return fmt.Errorf("quick: %w", err)
					}
					ui.PrintSuccess(fmt.Sprintf("captured → %s", zet.Path))
					fs.GitCommit(cfg.Root, "zet: "+title)
					return nil
				},
			},
			{
				Name:        "daily",
				Aliases:     []string{"d"},
				Usage:       "Open today's daily note (creates it if needed)",
				Description: "Opens a daily note for today in your editor. If today's note\n" +
					"doesn't exist yet, creates it in fleet/ with the date as the title.\n" +
					"Run it multiple times throughout the day to keep appending.",
				Action: func(_ *cli.Context) error {
					zet, created, err := Daily(zr)
					if err != nil {
						return fmt.Errorf("daily: %w", err)
					}
					if created {
						ui.PrintSuccess(fmt.Sprintf("created %s", zet.Path))
					}
					if err := fs.Editor(zet.Path); err != nil {
						return fmt.Errorf("daily: cannot open editor: %w", err)
					}
					if _, err := Save(zr, zet.Path); err != nil {
						ui.PrintError(fmt.Sprintf("warning: could not index note: %v", err))
					}
					fs.GitCommit(cfg.Root, "zet: daily")
					return nil
				},
			},
			{
				Name:        "backlog",
				Aliases:     []string{"bl"},
				Usage:       "List all fleet (unprocessed) notes",
				Description: "Shows every note in your fleet inbox — these are raw captures waiting\nto be processed or promoted to permanent.",
				Action: func(_ *cli.Context) error {
					zettels, err := Backlog(zr)
					if err != nil {
						return fmt.Errorf("backlog: %w", err)
					}
					ui.PrintZettels("BACKLOG", zettels)
					return nil
				},
			},
			{
				Name:      "todo",
				Aliases:   []string{"t"},
				Usage:     "Open your structured todo list",
				ArgsUsage: "[subcommand]",
				Description: "Opens $ZET_PATH/todo.md in $EDITOR (creates it from a template if needed).\n" +
					"The file uses Todo+ format — compatible with the Todo+ VSCode extension.\n\n" +
					"   zet todo          open todo.md\n" +
					"   zet todo notes    list all notes containing #todo",
				Action: func(_ *cli.Context) error {
					if err := TodoOpen(cfg); err != nil {
						return fmt.Errorf("todo: %w", err)
					}
					return nil
				},
				Subcommands: []*cli.Command{
					{
						Name:        "notes",
						Aliases:     []string{"n"},
						Usage:       "List all notes containing #todo",
						Description: "Finds every note whose content contains the literal text '#todo'.\nAdd #todo anywhere in a note body to surface it here.",
						Action: func(_ *cli.Context) error {
							zettels, err := Todo(zr)
							if err != nil {
								return fmt.Errorf("todo notes: %w", err)
							}
							ui.PrintZettels("TODOS IN NOTES", zettels)
							return nil
						},
					},
				},
			},
			{
				Name:      "permanent",
				Aliases:   []string{"perm", "p"},
				Usage:     "Promote a fleet note to permanent",
				ArgsUsage: "[path]",
				Description: "Moves a note from fleet/ to permanent/ and renames it from its\n" +
					"timestamp ID to a slug derived from the note's title.\n\n" +
					"   fleet/20260408060117.md  →  permanent/ospf-route-filtering.md\n\n" +
					"If no path is given, opens fzf to pick from fleet notes only.\n" +
					"Use 'zet fleet <path>' to move a note back if you change your mind.",
				Action: func(c *cli.Context) error {
					path := absPath(c.Args().First())
					if path == "" {
						zet, err := pickFiltered(zr, "Promote to permanent> ", "fleet")
						if err != nil {
							return fmt.Errorf("permanent: %w", err)
						}
						if zet == nil {
							return nil
						}
						path = zet.Path
					}
					zet, err := Permanent(zr, path)
					if err != nil {
						return fmt.Errorf("permanent: %w", err)
					}
					ui.PrintSuccess(fmt.Sprintf("promoted → %s", zet.Path))
					fs.GitCommit(cfg.Root, "zet: promote "+zet.Title)
					return nil
				},
			},
			{
				Name:      "fleet",
				Aliases:   []string{"f"},
				Usage:     "Move a permanent note back to fleet",
				ArgsUsage: "[path]",
				Description: "Reverses a promotion — moves a note from permanent/ back to fleet/\n" +
					"keeping its existing filename.\n\n" +
					"If no path is given, opens fzf to pick from permanent notes only.",
				Action: func(c *cli.Context) error {
					path := absPath(c.Args().First())
					if path == "" {
						zet, err := pickFiltered(zr, "Move to fleet> ", "permanent")
						if err != nil {
							return fmt.Errorf("fleet: %w", err)
						}
						if zet == nil {
							return nil
						}
						path = zet.Path
					}
					zet, err := Fleet(zr, path)
					if err != nil {
						return fmt.Errorf("fleet: %w", err)
					}
					ui.PrintSuccess(fmt.Sprintf("moved to fleet → %s", zet.Path))
					fs.GitCommit(cfg.Root, "zet: fleet "+zet.Title)
					return nil
				},
			},
			{
				Name:        "open",
				Aliases:     []string{"o"},
				Usage:       "Open a note in your editor",
				ArgsUsage:   "[fleet|perm|permanent|path]",
				Description: "Opens the note at the given path in $EDITOR and re-indexes it on close.\nWith no args: fzf picker across all notes.\nWith 'fleet', 'perm', or 'permanent': fzf picker filtered to that type.",
				Action: func(c *cli.Context) error {
					arg := c.Args().First()
					var path string
					switch arg {
					case "", "fleet", "perm", "permanent":
						typeFilter := map[string]string{
							"fleet":     "fleet",
							"perm":      "permanent",
							"permanent": "permanent",
						}[arg]
						prompt := map[string]string{
							"fleet":     "Open fleet> ",
							"perm":      "Open permanent> ",
							"permanent": "Open permanent> ",
							"":          "Open> ",
						}[arg]
						zet, err := pickFiltered(zr, prompt, typeFilter)
						if err != nil {
							return fmt.Errorf("open: %w", err)
						}
						if zet == nil {
							return nil
						}
						path = zet.Path
					default:
						path = absPath(arg)
					}
					zet := &model.Zettel{Path: path}
					if !zet.IsValid(cfg) {
						return fmt.Errorf("open: invalid path %s", path)
					}
					if err := fs.Editor(zet.Path); err != nil {
						return fmt.Errorf("open: %w", err)
					}
					if _, err := Save(zr, zet.Path); err != nil {
						ui.PrintError(fmt.Sprintf("warning: could not index note: %v", err))
					}
					fs.GitCommit(cfg.Root, "zet: edit "+path)
					return nil
				},
			},
			{
				Name:        "search",
				Aliases:     []string{"s"},
				Usage:       "Full-text search across all notes",
				ArgsUsage:   "[query]",
				Description: "With a query: FTS5 search with Porter stemming — 'routing' matches 'route'.\nWithout a query: opens fzf to fuzzy-search titles and content interactively,\nthen opens the selected note in your editor.\nThe '#' character is stripped by the tokenizer — use 'zet todo' for tag lookups.",
				Action: func(c *cli.Context) error {
					if c.NArg() == 0 {
						zet, err := Pick(zr, "")
						if err != nil {
							return fmt.Errorf("search: %w", err)
						}
						if zet == nil {
							return nil
						}
						if err := fs.Editor(zet.Path); err != nil {
							return fmt.Errorf("search: cannot open editor: %w", err)
						}
						if _, err := Save(zr, zet.Path); err != nil {
							ui.PrintError(fmt.Sprintf("warning: could not index note: %v", err))
						}
						fs.GitCommit(cfg.Root, "zet: edit "+zet.Path)
						return nil
					}
					query := strings.Join(c.Args().Slice(), " ")
					zettels, err := Search(zr, query)
					if err != nil {
						return fmt.Errorf("search: %w", err)
					}
					ui.PrintZettels(fmt.Sprintf(`SEARCH "%s"`, query), zettels)
					return nil
				},
			},
			{
				Name:        "history",
				Aliases:     []string{"h"},
				Usage:       "List the 50 most recently opened notes",
				Description: "Shows notes ordered by when you last opened them in zet, most recent first.",
				Action: func(_ *cli.Context) error {
					zettels, err := History(zr)
					if err != nil {
						return fmt.Errorf("history: %w", err)
					}
					ui.PrintZettels("HISTORY", zettels)
					return nil
				},
			},
			{
				Name:        "last",
				Aliases:     []string{"l"},
				Usage:       "Open the most recently edited note",
				Description: "Looks up the top entry in your history and opens it directly in $EDITOR.",
				Action: func(_ *cli.Context) error {
					zet, err := Last(zr)
					if err != nil {
						return fmt.Errorf("last: %w", err)
					}
					ui.PrintInfo(fmt.Sprintf("%s  %s", zet.Title, zet.Path))
					if err := fs.Editor(zet.Path); err != nil {
						return fmt.Errorf("last: %w", err)
					}
					if _, err := Save(zr, zet.Path); err != nil {
						ui.PrintError(fmt.Sprintf("warning: could not index note: %v", err))
					}
					fs.GitCommit(cfg.Root, "zet: edit "+zet.Path)
					return nil
				},
			},
			{
				Name:        "remove",
				Aliases:     []string{"rm"},
				Usage:       "Delete a note from disk and the index",
				ArgsUsage:   "[path]",
				Description: "Permanently deletes the note file and removes it from the database.\nThis cannot be undone (unless you have git history in your notes repo).\n\nIf no path is given, opens fzf to pick a note interactively.",
				Action: func(c *cli.Context) error {
					path := absPath(c.Args().First())
					if path == "" {
						zet, err := Pick(zr, "Remove> ")
						if err != nil {
							return fmt.Errorf("remove: %w", err)
						}
						if zet == nil {
							return nil
						}
						path = zet.Path
					}
					zet, err := Remove(zr, path)
					if err != nil {
						return fmt.Errorf("remove: %w", err)
					}
					ui.PrintSuccess(fmt.Sprintf("removed %s", zet.Title))
					fs.GitCommit(cfg.Root, "zet: remove "+zet.Title)
					return nil
				},
			},
			{
				Name:        "save",
				Usage:       "Re-index a note edited outside of zet",
				ArgsUsage:   "<path>",
				Description: "Updates the database to reflect changes made to a note file directly\n(e.g. in your file manager or another editor). Also resolves wikilinks.\nYou don't need this after 'zet new', 'zet open', or 'zet pick' — those\nindex automatically.",
				Action: func(c *cli.Context) error {
					if c.NArg() == 0 {
						return cli.ShowCommandHelp(c, "save")
					}
					zet, err := Save(zr, absPath(c.Args().First()))
					if err != nil {
						return fmt.Errorf("save: %w", err)
					}
					ui.PrintSuccess(fmt.Sprintf("indexed %s", zet.Title))
					fs.GitCommit(cfg.Root, "zet: save "+zet.Title)
					return nil
				},
			},
			{
				Name:        "sync",
				Usage:       "Rebuild the entire index from disk",
				Description: "Walks every file in fleet/ and permanent/, re-indexes them all, resolves\nwikilinks, and removes database entries for files that no longer exist.\nUse this after bulk file operations or if the index gets out of sync.",
				Action: func(_ *cli.Context) error {
					if err := Sync(zr); err != nil {
						return fmt.Errorf("sync: %w", err)
					}
					ui.PrintSuccess("synced")
					return nil
				},
			},
			{
				Name:      "links",
				Aliases:   []string{"ln"},
				Usage:     "Show notes this note links to",
				ArgsUsage: "[path]",
				Description: "Lists every note that this note points to via [[wikilinks]].\n" +
					"If no path is given, opens fzf to pick a note interactively.",
				Action: func(c *cli.Context) error {
					path := absPath(c.Args().First())
					if path == "" {
						zet, err := Pick(zr, "")
						if err != nil {
							return fmt.Errorf("links: %w", err)
						}
						if zet == nil {
							return nil
						}
						path = zet.Path
					}
					zettels, err := Links(zr, path)
					if err != nil {
						return fmt.Errorf("links: %w", err)
					}
					ui.PrintZettels("LINKS", zettels)
					return nil
				},
			},
			{
				Name:      "backlinks",
				Aliases:   []string{"blk"},
				Usage:     "Show notes that link to this note",
				ArgsUsage: "[path]",
				Description: "Lists every note that references this note via [[wikilinks]].\n" +
					"If no path is given, opens fzf to pick a note interactively.",
				Action: func(c *cli.Context) error {
					path := absPath(c.Args().First())
					if path == "" {
						zet, err := Pick(zr, "")
						if err != nil {
							return fmt.Errorf("backlinks: %w", err)
						}
						if zet == nil {
							return nil
						}
						path = zet.Path
					}
					zettels, err := Backlinks(zr, path)
					if err != nil {
						return fmt.Errorf("backlinks: %w", err)
					}
					ui.PrintZettels("BACKLINKS", zettels)
					return nil
				},
			},
			{
				Name:        "brokenlinks",
				Usage:       "Find notes with wikilinks pointing to missing notes",
				Description: "Scans all notes for [[wikilinks]] and reports any whose target slug\ndoes not exist in the index. Run 'zet sync' first if results look wrong.",
				Action: func(_ *cli.Context) error {
					zettels, err := BrokenLinks(zr)
					if err != nil {
						return fmt.Errorf("brokenlinks: %w", err)
					}
					ui.PrintZettels("BROKEN LINKS", zettels)
					return nil
				},
			},
			{
				Name:        "pick",
				Aliases:     []string{"pk"},
				Usage:       "Fuzzy-pick any note to open (requires fzf)",
				Description: "Pipes all notes into fzf for interactive fuzzy selection, then opens\nthe chosen note in $EDITOR. Install bat for a syntax-highlighted preview.",
				Action: func(_ *cli.Context) error {
					zet, err := Pick(zr, "")
					if err != nil {
						return fmt.Errorf("pick: %w", err)
					}
					if zet == nil {
						return nil
					}
					if err := fs.Editor(zet.Path); err != nil {
						return fmt.Errorf("pick: %w", err)
					}
					if _, err := Save(zr, zet.Path); err != nil {
						ui.PrintError(fmt.Sprintf("warning: could not index note: %v", err))
					}
					fs.GitCommit(cfg.Root, "zet: edit "+zet.Path)
					return nil
				},
			},
			{
				Name:      "merge",
				Aliases:   []string{"mg"},
				Usage:     "Merge two notes into one",
				ArgsUsage: "[source] [destination]",
				Description: "Opens a temporary file containing the destination note with the source\n" +
					"note's content appended below a separator. Edit and reorganise as needed.\n\n" +
					"   :wq  — commits the merge: destination is updated, source is deleted\n" +
					"   :q!  — cancels: both files are left completely untouched\n\n" +
					"With no arguments, fzf opens twice — first to pick the source, then the\n" +
					"destination. Both can be fleet or permanent notes.",
				Action: func(c *cli.Context) error {
					args := c.Args().Slice()
					var sourcePath, destPath string

					switch len(args) {
					case 0:
						src, err := Pick(zr, "Merge source> ")
						if err != nil {
							return fmt.Errorf("merge: %w", err)
						}
						if src == nil {
							return nil
						}
						sourcePath = src.Path

						dst, err := Pick(zr, "Merge destination> ")
						if err != nil {
							return fmt.Errorf("merge: %w", err)
						}
						if dst == nil {
							return nil
						}
						destPath = dst.Path
					case 1:
						sourcePath = absPath(args[0])
						dst, err := Pick(zr, "Merge destination> ")
						if err != nil {
							return fmt.Errorf("merge: %w", err)
						}
						if dst == nil {
							return nil
						}
						destPath = dst.Path
					default:
						sourcePath = absPath(args[0])
						destPath = absPath(args[1])
					}

					if sourcePath == destPath {
						return fmt.Errorf("merge: source and destination cannot be the same note")
					}

					saved, err := Merge(zr, sourcePath, destPath)
					if err != nil {
						return fmt.Errorf("merge: %w", err)
					}
					if !saved {
						ui.PrintInfo("merge cancelled — no changes made")
						return nil
					}

					if _, err := Save(zr, destPath); err != nil {
						ui.PrintError(fmt.Sprintf("warning: could not index destination: %v", err))
					}
					if _, err := Remove(zr, sourcePath); err != nil {
						ui.PrintError(fmt.Sprintf("warning: could not remove source: %v", err))
					}
					fs.GitCommit(cfg.Root, "zet: merge into "+destPath)
					ui.PrintSuccess(fmt.Sprintf("merged into %s", destPath))
					return nil
				},
			},
			{
				Name:      "rename",
				Aliases:   []string{"rn"},
				Usage:     "Rename a note and update its slug",
				ArgsUsage: "[path]",
				Description: "Updates the note's title line and re-derives its slug from the new title.\n" +
					"For permanent notes the file is also renamed to match the new slug.\n\n" +
					"Wikilinks in other notes that reference the old slug are left untouched —\n" +
					"run 'zet brokenlinks' afterwards to find and resolve them manually.\n\n" +
					"If no path is given, opens fzf to pick a note interactively.",
				Action: func(c *cli.Context) error {
					path := absPath(c.Args().First())
					if path == "" {
						zet, err := Pick(zr, "")
						if err != nil {
							return fmt.Errorf("rename: %w", err)
						}
						if zet == nil {
							return nil
						}
						path = zet.Path
					}

					existing := &model.Zettel{Path: path}
					if err := zr.Get(context.Background(), existing); err == nil {
						ui.PrintInfo(fmt.Sprintf("current title: %s", existing.Title))
					}

					newTitle := strings.TrimSpace(fs.Input("New title: "))
					if newTitle == "" {
						return fmt.Errorf("rename: title cannot be empty")
					}

					zet, err := Rename(zr, path, newTitle)
					if err != nil {
						return fmt.Errorf("rename: %w", err)
					}

					ui.PrintSuccess(fmt.Sprintf("renamed → %s", zet.Path))
					fs.GitCommit(cfg.Root, "zet: rename "+zet.Title)
					return nil
				},
			},
			{
				Name:        "push",
				Usage:       "Commit, pull, and push the notes repo to remote",
				Description: "Stages and commits any uncommitted changes, does a 'git pull --rebase',\nthen pushes to the remote. Requires your notes folder to be a git repo\nwith a remote configured.",
				Action: func(_ *cli.Context) error {
					if err := GitPush(cfg.Root); err != nil {
						return fmt.Errorf("push: %w", err)
					}
					ui.PrintSuccess("pushed")
					return nil
				},
			},
			{
				Name:        "info",
				Usage:       "Show current configuration paths",
				Description: "Prints the root, fleet, permanent, and database paths zet is using.\nSet ZET_PATH to change where your notes live (defaults to ~/zet).",
				Action: func(_ *cli.Context) error {
					fmt.Printf("\n  \033[1mroot\033[0m       %s\n", cfg.Root)
					fmt.Printf("  \033[1mfleet\033[0m      %s\n", cfg.FleetRoot)
					fmt.Printf("  \033[1mpermanent\033[0m  %s\n", cfg.PermanentRoot)
					fmt.Printf("  \033[1mdatabase\033[0m   %s\n\n", cfg.DatabaseURL)
					return nil
				},
			},
		},
	}

	if err := app.Run(os.Args); err != nil {
		log.Fatal(err)
	}
}
