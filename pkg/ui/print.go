package ui

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/corysell/zet-cmd/internal/model"
)

const (
	reset  = "\033[0m"
	bold   = "\033[1m"
	dim    = "\033[2m"
	cyan   = "\033[36m"
	yellow = "\033[33m"
	green  = "\033[32m"
	red    = "\033[31m"
	blue   = "\033[34m"
	gray   = "\033[90m"
)

func header(title string) {
	width := 60
	line := strings.Repeat("─", max(0, width-len(title)-3))
	fmt.Printf("%s%s── %s %s%s\n", bold, cyan, title, line, reset)
}

func footer() {
	fmt.Printf("%s%s%s\n", gray, strings.Repeat("─", 60), reset)
}

func relativeTime(t time.Time) string {
	if t.IsZero() {
		return "unknown"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 48*time.Hour:
		return "yesterday"
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return t.Format("Jan 2, 2006")
	}
}

func typeTag(t string) string {
	switch t {
	case "fleet":
		return fmt.Sprintf("%s%s fleet %s", yellow, bold, reset)
	case "journal":
		return fmt.Sprintf("%s%s journal %s", cyan, bold, reset)
	case "permanent":
		return fmt.Sprintf("%s%s perm  %s", green, bold, reset)
	default:
		return fmt.Sprintf("%s%s note  %s", blue, bold, reset)
	}
}

// PrintZettels displays a formatted list of notes with type tags and timestamps.
func PrintZettels(title string, zettels []*model.Zettel) {
	if len(zettels) == 0 {
		fmt.Printf("\n  %s%snothing here yet%s\n\n", bold, gray, reset)
		return
	}

	fmt.Println()
	header(fmt.Sprintf("%s (%d)", title, len(zettels)))
	fmt.Println()

	for _, z := range zettels {
		tag := typeTag(z.Type)
		stamp := z.UpdatedAt.T
		if !z.VisitedAt.T.IsZero() {
			stamp = z.VisitedAt.T
		}
		updated := relativeTime(stamp)
		fmt.Printf("  %s %s%s%s\n", tag, bold, z.Title, reset)
		fmt.Printf("      %s%s%s  %s%s%s\n", gray, z.Path, reset, dim, updated, reset)
		fmt.Println()
	}

	footer()
	fmt.Println()
}

// PrintSuccess prints a green check mark followed by the message.
func PrintSuccess(msg string) {
	fmt.Printf("%s%s✓%s %s\n", bold, green, reset, msg)
}

// PrintInfo prints a cyan arrow followed by the message.
func PrintInfo(msg string) {
	fmt.Printf("%s%s→%s %s\n", bold, cyan, reset, msg)
}

// PrintError prints a red X followed by the message.
func PrintError(msg string) {
	fmt.Fprintf(os.Stderr, "%s%s✗%s %s\n", bold, red, reset, msg)
}
