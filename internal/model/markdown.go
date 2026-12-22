package model

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/gosimple/slug"
)

// Keep the ID in the file, independent of its title, filename or SQLite row.
// Escape legacy filenames so they can round-trip through the comment.
var idLine = regexp.MustCompile(`^<!-- zet-id: ([^\r\n ]+) -->\r?$`)

// WithID appends the ID comment to content.
func WithID(content, id string) string {
	newline := "\n"
	if strings.Contains(content, "\r\n") {
		newline = "\r\n"
	}
	if !strings.HasSuffix(content, "\n") {
		content += newline
	}
	return content + "<!-- zet-id: " + url.QueryEscape(id) + " -->" + newline
}

// WithoutID blanks the ID comment. Examples inside code blocks are kept.
func WithoutID(content string) string {
	lines := strings.Split(content, "\n")
	code := closedCode(lines)
	for i, line := range lines {
		if !code[i] && idLine.MatchString(line) {
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}

func (z *Zettel) parseID() error {
	z.HasID = false
	lines := strings.Split(z.Content, "\n")
	code := closedCode(lines)
	for i, line := range lines {
		m := idLine.FindStringSubmatch(line)
		if m == nil || code[i] {
			continue
		}
		if z.HasID {
			return z.invalid("multiple zet IDs")
		}
		id, err := url.QueryUnescape(m[1])
		if err != nil || id == "" || strings.ContainsAny(id, "\r\n\x00") {
			return z.invalid("invalid zet ID")
		}
		z.ID, z.HasID = id, true
	}
	return nil
}

// InvalidNoteError reports a file whose content cannot be a note, such as an
// empty file. It is never returned for a failure to read the file.
type InvalidNoteError struct{ Path, Reason string }

func (e *InvalidNoteError) Error() string { return fmt.Sprintf("%s in %s", e.Reason, e.Path) }

func (z *Zettel) invalid(reason string) error { return &InvalidNoteError{z.Path, reason} }

var (
	inline = regexp.MustCompile("\x60+[^\x60]*\x60+" + `|\\\[\[[^\]]*\]\]|\[\[[^\[\]\r\n]+\]\]|\]\([^()\r\n]*\)|(?:^|[^\pL\pN_/#\\])#[\pL\pN_][\pL\pN_/-]*`)
	// The info string after a backtick fence cannot contain a backtick;
	// otherwise the line is inline code such as ```this```.
	fence = regexp.MustCompile("^ {0,3}(?:(\x60{3,})[^\x60]*|(~{3,}).*)$")
	hex   = regexp.MustCompile(`^(?:[0-9a-f]{6}|[0-9a-f]{8})$`)
	digit = regexp.MustCompile(`[0-9]`)
	alpha = regexp.MustCompile(`\pL`)
)

// codeLines marks the lines that belong to fenced code blocks, fences
// included. open is the index of a fence that is never closed, or -1. As in
// CommonMark, such a block runs to the end of the file.
func codeLines(lines []string) (code []bool, open int) {
	code = make([]bool, len(lines))
	open = -1
	var block string
	for i, line := range lines {
		if block != "" {
			code[i] = true
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, block) && strings.Trim(trimmed, block[:1]) == "" {
				block, open = "", -1
			}
		} else if m := fence.FindStringSubmatch(strings.TrimRight(line, "\r\n")); m != nil {
			code[i] = true
			block, open = m[1]+m[2], i
		}
	}
	return code, open
}

// closedCode is codeLines for zet's own trailer. The ID and timestamps sit at
// the end of the file, so a forgotten closing fence must not hide them: that
// would add another copy on every save.
func closedCode(lines []string) []bool {
	code, open := codeLines(lines)
	if open >= 0 {
		clear(code[open:])
	}
	return code
}

// isTag rejects issue numbers (#123) and colours (#1f2335), which are far more
// common in notes than tags of that shape.
func isTag(name string) bool {
	return alpha.MatchString(name) && (!hex.MatchString(name) || !digit.MatchString(name))
}

// Scan and rewrite with the same rules so that preview, links and the index
// agree. Keep aliases, inline code, fenced examples and line endings intact.
func markdown(content string, redirects map[string]string, visit func(string, bool)) string {
	lines := strings.SplitAfter(content, "\n")
	code, _ := codeLines(lines)
	for i, line := range lines {
		if code[i] {
			continue
		}
		lines[i] = inline.ReplaceAllStringFunc(line, func(token string) string {
			if strings.HasPrefix(token, "[[") {
				target, alias, hasAlias := strings.Cut(token[2:len(token)-2], "|")
				key := slug.Make(strings.TrimSpace(target))
				if key == "" {
					return token
				}
				if visit != nil {
					visit(key, false)
				}
				if next, ok := redirects[key]; ok {
					if hasAlias {
						next += "|" + alias
					}
					return "[[" + next + "]]"
				}
			} else if visit != nil && token[0] != '\x60' && token[0] != '\\' && !strings.HasPrefix(token, "](") {
				if _, tag, ok := strings.Cut(token, "#"); ok {
					if tag = strings.ToLower(tag); isTag(tag) {
						visit(tag, true)
					}
				}
			}
			return token
		})
	}
	return strings.Join(lines, "")
}

// RewriteLinks replaces wikilink targets, keyed by slug.
func RewriteLinks(content string, redirects map[string]string) string {
	return markdown(content, redirects, nil)
}

// ParseReferences collects the wikilinks and tags in the content.
func (z *Zettel) ParseReferences() {
	z.Links = nil
	z.Tags = nil
	tags, links := map[string]bool{}, map[string]bool{}
	markdown(z.Content, nil, func(key string, isTag bool) {
		if isTag {
			if !tags[key] {
				z.Tags = append(z.Tags, key)
				tags[key] = true
			}
		} else if !links[key] && key != z.Slug {
			z.Links = append(z.Links, &Zettel{Slug: key})
			links[key] = true
		}
	})
}
