package journal

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/corysell/zet-cmd/internal/model"
	"github.com/corysell/zet-cmd/pkg/fs"
)

// Only accept names produced by the old daily command, including the actual
// weekday. Keep user-edited headings and body text. Never replace a journal.
func (s Store) Migration() ([]fs.Change, error) {
	paths, err := fs.List(s.Fleet)
	if err != nil {
		return nil, err
	}
	var changes []fs.Change
	for _, path := range paths {
		name := filepath.Base(path)
		if !strings.HasSuffix(name, "-daily.md") {
			continue
		}
		day, ok := Day(strings.TrimSuffix(name, "-daily.md") + ".md")
		if !ok {
			continue
		}
		dest := s.Path(day)
		if _, err := os.Lstat(dest); err == nil {
			return nil, fmt.Errorf("migration conflict: %s already exists, kept %s", dest, path)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		z := model.Zettel{Path: path}
		if err = z.Parse(string(data)); err != nil {
			return nil, err
		}
		body := model.WithoutID(z.Content)
		oldTitle := "# " + day.Format(time.DateOnly+" Monday") + " Daily"
		line, _, _ := strings.Cut(body, "\n")
		if strings.TrimSuffix(line, "\r") == oldTitle {
			body = "# " + day.Format("Monday, January 2, 2006") + body[len(oldTitle):]
		}
		changes = append(changes,
			fs.Change{Path: dest, After: []byte(model.WithID(body, ID(day)))},
			fs.Change{Path: path, Before: data})
	}
	return changes, nil
}
