package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/corysell/zet-cmd/internal/model"
	"github.com/urfave/cli/v2"
)

const mergeDriver = "merge-driver"

// mergeDriverCommand is run by Git during "zet push", never by a person. It
// settles the modified: line and leaves everything else to Git's own merge.
func mergeDriverCommand() *cli.Command {
	return &cli.Command{
		Name:   mergeDriver,
		Hidden: true,
		Action: func(c *cli.Context) error {
			if c.NArg() != 3 {
				return errors.New("expected base, ours and theirs")
			}
			conflicts, err := mergeNoteFiles(c.Args().Get(0), c.Args().Get(1), c.Args().Get(2))
			if err != nil {
				return err
			}
			if conflicts {
				return cli.Exit("", 1)
			}
			return nil
		},
	}
}

// mergeNoteFiles writes the merge of three versions to ours.
func mergeNoteFiles(base, ours, theirs string) (conflicts bool, err error) {
	paths := []string{base, ours, theirs}
	var versions []string
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			return false, err
		}
		versions = append(versions, string(data))
	}
	for i, content := range model.AlignModified(versions...) {
		if err := os.WriteFile(paths[i], []byte(content), 0600); err != nil {
			return false, err
		}
	}
	err = exec.Command("git", "merge-file", "-L", "ours", "-L", "base", "-L", "theirs", ours, base, theirs).Run()
	var exit *exec.ExitError
	// The exit status is the number of conflicts, or 255 for an error.
	if errors.As(err, &exit) && exit.ExitCode() > 0 && exit.ExitCode() < 128 {
		return true, nil
	}
	return false, err
}

// mergeConfig enables the driver for a single Git command, so nothing has to
// be installed in the user's repository or global configuration.
func mergeConfig(dir string) (config []string, cleanup func(), err error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, nil, err
	}
	// Our file replaces the user's global attributes, so start from those.
	var attributes []byte
	if path := globalAttributes(dir); path != "" {
		if attributes, err = os.ReadFile(path); err != nil && !os.IsNotExist(err) {
			return nil, nil, err
		}
	}
	f, err := os.CreateTemp("", "zet-attributes-*")
	if err != nil {
		return nil, nil, err
	}
	cleanup = func() { os.Remove(f.Name()) }
	_, err = fmt.Fprintf(f, "%s\nfleet/*.md merge=zet-note\npermanent/*.md merge=zet-note\n", attributes)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	quoted := "'" + strings.ReplaceAll(filepath.ToSlash(exe), "'", `'\''`) + "'"
	return []string{
		"core.attributesFile=" + filepath.ToSlash(f.Name()),
		"merge.zet-note.driver=" + quoted + " " + mergeDriver + " %O %A %B",
	}, cleanup, nil
}

func globalAttributes(dir string) string {
	out, err := exec.Command("git", "-C", dir, "config", "--type=path", "--get", "core.attributesFile").Output()
	if path := strings.TrimSpace(string(out)); err == nil && path != "" {
		return path
	}
	root := os.Getenv("XDG_CONFIG_HOME")
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		root = filepath.Join(home, ".config")
	}
	return filepath.Join(root, "git", "attributes")
}
