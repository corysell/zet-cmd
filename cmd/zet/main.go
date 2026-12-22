package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/corysell/zet-cmd/internal/config"
	"github.com/corysell/zet-cmd/internal/migrate"
	"github.com/corysell/zet-cmd/internal/repository"
	"github.com/corysell/zet-cmd/pkg/database"
	"github.com/corysell/zet-cmd/pkg/fs"
	"github.com/corysell/zet-cmd/pkg/ui"
	"github.com/urfave/cli/v2"
)

func main() {
	cfg := config.New()

	db := database.NewDatabase(database.NewDatabaseOptions{
		URL:                cfg.DatabaseURL,
		MaxOpenConnections: 1,
		MaxIdleConnections: 1,
	})
	zr := repository.NewZettelRepository(db, cfg)

	// Commands open the notes folder just before they run, so --version,
	// --help and shell completion never create files.
	start := func() error {
		if err := cfg.Create(); err != nil {
			return err
		}
		if err := db.Connect(); err != nil {
			return fmt.Errorf("cannot connect to database: %w", err)
		}
		// Migrations run automatically — no manual setup required.
		if err := migrate.Up(db.DB.DB); err != nil {
			return fmt.Errorf("migration failed: %w", err)
		}
		if err := zr.Backfill(context.Background()); err != nil {
			return fmt.Errorf("index upgrade: %w", err)
		}
		return nil
	}

	open := func(c *cli.Context) error {
		if c.NArg() > 1 {
			return errors.New("expected a single scope or file path")
		}
		return openEntry(zr, c.Args().First(), fs.Editor)
	}
	app := &cli.App{
		Name:                 "zet",
		Version:              version(),
		Usage:                "A zettelkasten for the terminal",
		UsageText:            "zet <command> [args]",
		EnableBashCompletion: true,
		// The built-in help command claims "h", which belongs to history. With
		// our own helpCommand, the --help flag has to be added here as well.
		HideHelpCommand: true,
		Flags:           []cli.Flag{cli.HelpFlag},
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
					return editNote(zr, zet.Path, "zet: "+title, fs.Editor)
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
					return fs.GitCommit(cfg.Root, "zet: "+title, zet.Path)
				},
			},
			journalCommand(zr),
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
					journalReminder(cfg, db.DB.DB, time.Now())
					return nil
				},
			},
			{
				Name:      "todo",
				Aliases:   []string{"t"},
				Usage:     "Open your structured todo list",
				ArgsUsage: "[subcommand]",
				Description: "Opens $ZET_PATH/todo.md in the interactive task list (creates it from a template if needed).\n" +
					"The file uses Todo+ format — compatible with the Todo+ VSCode extension.\n\n" +
					"   zet todo          open todo.md\n" +
					"   zet todo notes    list all notes containing #todo",
				Action: func(_ *cli.Context) error {
					journalReminder(cfg, db.DB.DB, time.Now())
					if err := TodoOpen(cfg); err != nil {
						return fmt.Errorf("todo: %w", err)
					}
					return nil
				},
				Subcommands: []*cli.Command{
					{
						Name:        "notes",
						Aliases:     []string{"n"},
						Usage:       "List notes tagged #todo",
						Description: "Finds notes tagged #todo.\nAdd #todo anywhere in a note body to surface it here.",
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
					"timestamp filename to a slug derived from the note's title.\n\n" +
					"   fleet/20260408060117.md  →  permanent/ospf-route-filtering.md\n\n" +
					"If no path is given, opens fzf to pick from fleet notes only.\n" +
					"Use 'zet fleet <path>' to move a note back if you change your mind.",
				Action: func(c *cli.Context) error {
					path := c.Args().First()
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
					plan, err := moveNote(zr, path, "permanent")
					if err != nil {
						return fmt.Errorf("permanent: %w", err)
					}
					ui.PrintSuccess(fmt.Sprintf("promoted → %s", plan.result.Path))
					return fs.GitCommit(cfg.Root, "zet: promote "+plan.result.Title, plan.paths()...)
				},
			},
			{
				Name:      "fleet",
				Aliases:   []string{"f"},
				Usage:     "Move a permanent note back to fleet",
				ArgsUsage: "[path]",
				Description: "Reverses a promotion — moves a note from permanent/ back to fleet/\n" +
					"naming the file after its title.\n\n" +
					"If no path is given, opens fzf to pick from permanent notes only.",
				Action: func(c *cli.Context) error {
					path := c.Args().First()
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
					plan, err := moveNote(zr, path, "fleet")
					if err != nil {
						return fmt.Errorf("fleet: %w", err)
					}
					ui.PrintSuccess(fmt.Sprintf("moved to fleet → %s", plan.result.Path))
					return fs.GitCommit(cfg.Root, "zet: fleet "+plan.result.Title, plan.paths()...)
				},
			},
			{
				Name:        "open",
				Aliases:     []string{"o"},
				Usage:       "Fuzzy-pick or open an existing file",
				ArgsUsage:   "[fleet|perm|permanent|journal|j|all|path]",
				Description: "Defaults to fleet and permanent. Use journal or j for private entries, or all to include them with notes.",
				Action:      open,
			},
			tagsCommand(zr),
			{
				Name:      "search",
				Aliases:   []string{"s"},
				Usage:     "Full-text search by query, tag and note type",
				ArgsUsage: "[query]",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "tag", Usage: "filter by exact tag"},
					&cli.BoolFlag{Name: "perm", Aliases: []string{"permanent"}, Usage: "permanent notes only"},
					&cli.BoolFlag{Name: "fleet", Usage: "fleet notes only"},
					&cli.BoolFlag{Name: "journal", Usage: "search only the journal"},
					&cli.BoolFlag{Name: "all", Usage: "include personal journal entries"},
				},
				Description: "Search with FTS5 and Porter stemming, or run without arguments for fzf.",
				Action: func(c *cli.Context) error {
					kind := ""
					for _, scope := range []string{"perm", "fleet", "journal", "all"} {
						if c.Bool(scope) {
							if kind != "" {
								return errors.New("choose one of --perm, --fleet, --journal or --all")
							}
							kind = scope
						}
					}
					if kind == "perm" {
						kind = "permanent"
					}
					tag := c.String("tag")
					if c.NArg() == 0 && tag == "" && kind == "" {
						return open(c)
					}
					query := strings.Join(c.Args().Slice(), " ")
					zettels, err := searchScope(c.Context, zr, query, tag, kind)
					if err != nil {
						return fmt.Errorf("search: %w", err)
					}
					ui.PrintZettels(fmt.Sprintf(`SEARCH "%s"`, query), zettels)
					return nil
				},
			},
			historyCommand(zr),
			lastCommand(zr),
			{
				Name:        "remove",
				Flags:       []cli.Flag{&cli.BoolFlag{Name: "yes", Aliases: []string{"y"}, Usage: "skip confirmation"}},
				Aliases:     []string{"rm"},
				Usage:       "Delete a note from disk and the index",
				ArgsUsage:   "[path]",
				Description: "Permanently deletes the note file and removes it from the database.\nThis cannot be undone (unless you have git history in your notes repo).\n\nIf no path is given, opens fzf to pick a note interactively.",
				Action: func(c *cli.Context) error {
					path := c.Args().First()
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
					if !c.Bool("yes") && !fs.InputConfirm("Remove "+path+"?") {
						return nil
					}
					zet, err := Remove(zr, path)
					if err != nil {
						return fmt.Errorf("remove: %w", err)
					}
					ui.PrintSuccess(fmt.Sprintf("removed %s", zet.Title))
					return fs.GitCommit(cfg.Root, "zet: remove "+zet.Title, zet.Path)
				},
			},
			{
				Name:        "save",
				Usage:       "Re-index a note edited outside of zet",
				ArgsUsage:   "<path>",
				Description: "Updates the database to reflect changes made to a note file directly\n(e.g. in your file manager or another editor). Also updates timestamps on changed notes and resolves wikilinks.\nYou don't need this after 'zet new', 'zet open', or 'zet pick' — those\nindex automatically.",
				Action: func(c *cli.Context) error {
					if c.NArg() == 0 {
						return cli.ShowCommandHelp(c, "save")
					}
					zet, err := Save(zr, c.Args().First())
					if err != nil {
						return fmt.Errorf("save: %w", err)
					}
					ui.PrintSuccess(fmt.Sprintf("indexed %s", zet.Title))
					return fs.GitCommit(cfg.Root, "zet: save "+zet.Title, zet.Path)
				},
			},
			{
				Name:        "sync",
				Flags:       []cli.Flag{&cli.BoolFlag{Name: "assign-ids", Usage: "write stable ID comments into legacy Markdown files"}},
				Usage:       "Rebuild the entire index from disk",
				Description: "Indexes top-level Markdown files in fleet/ and permanent/, resolves\nwikilinks, and removes database entries for files that no longer exist.\nUse this after bulk file operations or if the index gets out of sync.",
				Action: func(c *cli.Context) error {
					fn := Sync
					if c.Bool("assign-ids") {
						fn = assignIDs
					}
					if err := fn(zr); err != nil {
						return fmt.Errorf("sync: %w", err)
					}
					ui.PrintSuccess("synced")
					return nil
				},
			},
			linksCommand(zr),
			backlinksCommand(zr),
			brokenLinksCommand(zr),
			{
				Name:      "pick",
				Aliases:   []string{"pk"},
				Usage:     "Alias for open (requires fzf for interactive selection)",
				ArgsUsage: "[fleet|perm|permanent|journal|j|all|path]",
				Action:    open,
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
						sourcePath = args[0]
						dst, err := Pick(zr, "Merge destination> ")
						if err != nil {
							return fmt.Errorf("merge: %w", err)
						}
						if dst == nil {
							return nil
						}
						destPath = dst.Path
					default:
						sourcePath = args[0]
						destPath = args[1]
					}

					if sourcePath == destPath {
						return fmt.Errorf("merge: source and destination cannot be the same note")
					}

					plan, err := mergeNotes(zr, sourcePath, destPath, fs.Editor)
					if err != nil {
						return fmt.Errorf("merge: %w", err)
					}
					if plan == nil {
						ui.PrintInfo("merge cancelled — no changes made")
						return nil
					}
					if err := fs.GitCommit(cfg.Root, "zet: merge into "+destPath, plan.paths()...); err != nil {
						return err
					}
					ui.PrintSuccess(fmt.Sprintf("merged into %s", destPath))
					return nil
				},
			},
			{
				Name:        "rename",
				Aliases:     []string{"rn"},
				Usage:       "Rename a note and rewrite its backlinks",
				ArgsUsage:   "[path] [title]",
				Flags:       []cli.Flag{&cli.BoolFlag{Name: "dry-run", Usage: "show affected paths without writing files"}},
				Description: "Updates the title, permanent filename and inbound wikilinks. Omitting the title prompts for it.",
				Action: func(c *cli.Context) error {
					path := c.Args().First()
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

					if existing, err := readNote(zr, path); err == nil {
						ui.PrintInfo(fmt.Sprintf("current title: %s", existing.Title))
					}

					newTitle := strings.TrimSpace(strings.Join(c.Args().Tail(), " "))
					if newTitle == "" {
						newTitle = strings.TrimSpace(fs.Input("New title: "))
					}
					if newTitle == "" {
						return fmt.Errorf("rename: title cannot be empty")
					}

					plan, err := planRename(zr, path, newTitle)
					if err == nil && c.Bool("dry-run") {
						for _, file := range plan.paths() {
							fmt.Println(file)
						}
						return nil
					}
					if err == nil {
						err = plan.apply(zr)
					}
					if err != nil {
						return fmt.Errorf("rename: %w", err)
					}

					ui.PrintSuccess(fmt.Sprintf("renamed → %s", plan.result.Path))
					return fs.GitCommit(cfg.Root, "zet: rename "+plan.result.Title, plan.paths()...)
				},
			},
			{
				Name:        "push",
				Usage:       "Commit, pull, and push the notes repo to remote",
				Description: "Commits changes to managed Markdown files, does a 'git pull --rebase',\nthen pushes to the remote. Requires your notes folder to be a git repo\nwith a remote configured.",
				Action: func(_ *cli.Context) error {
					if err := GitPush(zr); err != nil {
						return fmt.Errorf("push: %w", err)
					}
					ui.PrintSuccess("pushed")
					return nil
				},
			},
			mergeDriverCommand(),
			helpCommand(),
			{
				Name:        "info",
				Usage:       "Show current configuration paths",
				Description: "Prints the root, fleet, permanent, journal and database paths zet is using.\nSet ZET_PATH to change where your notes live (defaults to ~/zet).",
				Action: func(_ *cli.Context) error {
					ui.PrintField("root", cfg.Root)
					ui.PrintField("fleet", cfg.FleetRoot)
					ui.PrintField("permanent", cfg.PermanentRoot)
					ui.PrintField("journal", cfg.JournalRoot)
					ui.PrintField("database", cfg.DatabasePath)
					return nil
				},
			},
		},
	}

	prepare(app.Commands, start)

	err := app.Run(os.Args)
	if db.DB != nil {
		db.DB.Close()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "zet: %v\n", err)
		os.Exit(1)
	}
}

func helpCommand() *cli.Command {
	return &cli.Command{
		Name:      "help",
		Usage:     "Show all commands, or help for one command",
		ArgsUsage: "[command]",
		Action: func(c *cli.Context) error {
			if c.NArg() == 0 {
				return cli.ShowAppHelp(c)
			}
			if c.App.Command(c.Args().First()) == nil {
				return fmt.Errorf("unknown command %q", c.Args().First())
			}
			return cli.ShowCommandHelp(c.Lineage()[1], c.Args().First())
		},
	}
}

// prepare runs start before the action of every command that uses notes. It
// also stops the CLI library from adding a "help" subcommand to each command,
// which would swallow captures such as "zet q help wanted".
func prepare(commands []*cli.Command, start func() error) {
	for _, cmd := range commands {
		cmd.HideHelpCommand = true
		prepare(cmd.Subcommands, start)
		if action := cmd.Action; action != nil && !slices.Contains([]string{"info", "help", mergeDriver}, cmd.Name) {
			cmd.Action = func(c *cli.Context) error {
				if err := start(); err != nil {
					return err
				}
				return action(c)
			}
		}
	}
}

// version comes from the module version or Git tag the binary was built from.
func version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return "dev"
	}
	return strings.TrimPrefix(info.Main.Version, "v")
}
