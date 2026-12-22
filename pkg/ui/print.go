package ui

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/corysell/zet-cmd/internal/model"
	"github.com/mattn/go-isatty"
)

type palette struct{ reset, bold, dim, cyan, yellow, green, red, blue, gray string }

// Colour only what a person will read, so output can be piped and searched.
// See https://no-color.org for NO_COLOR.
func paletteFor(f *os.File) palette {
	if os.Getenv("NO_COLOR") != "" || !(isatty.IsTerminal(f.Fd()) || isatty.IsCygwinTerminal(f.Fd())) {
		return palette{}
	}
	return palette{
		reset: "\033[0m", bold: "\033[1m", dim: "\033[2m", cyan: "\033[36m", yellow: "\033[33m",
		green: "\033[32m", red: "\033[31m", blue: "\033[34m", gray: "\033[90m",
	}
}

var (
	out    = paletteFor(os.Stdout)
	errOut = paletteFor(os.Stderr)
)

func header(title string) {
	width := 60
	line := strings.Repeat("─", max(0, width-len(title)-3))
	fmt.Printf("%s%s── %s %s%s\n", out.bold, out.cyan, title, line, out.reset)
}

func footer() {
	fmt.Printf("%s%s%s\n", out.gray, strings.Repeat("─", 60), out.reset)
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
		return fmt.Sprintf("%s%s fleet %s", out.yellow, out.bold, out.reset)
	case "journal":
		return fmt.Sprintf("%s%s journal %s", out.cyan, out.bold, out.reset)
	case "permanent":
		return fmt.Sprintf("%s%s perm  %s", out.green, out.bold, out.reset)
	default:
		return fmt.Sprintf("%s%s note  %s", out.blue, out.bold, out.reset)
	}
}

// PrintZettels displays a formatted list of notes with type tags and timestamps.
func PrintZettels(title string, zettels []*model.Zettel) {
	if len(zettels) == 0 {
		fmt.Printf("\n  %s%snothing here yet%s\n\n", out.bold, out.gray, out.reset)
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
		fmt.Printf("  %s %s%s%s\n", tag, out.bold, z.Title, out.reset)
		fmt.Printf("      %s%s%s  %s%s%s\n", out.gray, z.Path, out.reset, out.dim, updated, out.reset)
		fmt.Println()
	}

	footer()
	fmt.Println()
}

// PrintSuccess prints a green check mark followed by the message.
func PrintSuccess(msg string) {
	fmt.Printf("%s%s✓%s %s\n", out.bold, out.green, out.reset, msg)
}

// PrintInfo prints a cyan arrow followed by the message.
func PrintInfo(msg string) {
	fmt.Printf("%s%s→%s %s\n", out.bold, out.cyan, out.reset, msg)
}

// PrintField prints one aligned "name value" line.
func PrintField(name, value string) {
	fmt.Printf("  %s%-10s%s %s\n", out.bold, name, out.reset, value)
}

// PrintWarning prints a yellow exclamation mark followed by the message.
func PrintWarning(msg string) {
	fmt.Fprintf(os.Stderr, "%s%s!%s %s\n", errOut.bold, errOut.yellow, errOut.reset, msg)
}

// PrintError prints a red X followed by the message.
func PrintError(msg string) {
	fmt.Fprintf(os.Stderr, "%s%s✗%s %s\n", errOut.bold, errOut.red, errOut.reset, msg)
}
