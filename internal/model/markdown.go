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
var idLine = regexp.MustCompile(`(?m)^<!-- zet-id: ([^\r\n ]+) -->\r?$`)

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

func WithoutID(content string) string { return idLine.ReplaceAllString(content, "") }

func (z *Zettel) parseID() error {
	ids := idLine.FindAllStringSubmatch(z.Content, -1)
	z.HasID = len(ids) > 0
	if !z.HasID {
		return nil
	}
	if len(ids) > 1 {
		return fmt.Errorf("multiple zet IDs in %s", z.Path)
	}
	id, err := url.QueryUnescape(ids[0][1])
	if err != nil || id == "" || strings.ContainsAny(id, "\r\n\x00") {
		return fmt.Errorf("invalid zet ID in %s", z.Path)
	}
	z.ID = id
	return nil
}

var (
	inline = regexp.MustCompile("\x60+[^\x60]*\x60+" + `|\\\[\[[^\]]*\]\]|\[\[[^\[\]\r\n]+\]\]|(?:^|[^\pL\pN_/#\\])#[\pL\pN_][\pL\pN_/-]*`)
	fence  = regexp.MustCompile("^ {0,3}(\x60{3,}|~{3,})")
)

// Scan and rewrite with the same rules so that preview, links and the index
// agree. Keep aliases, inline code, fenced examples and line endings intact.
func markdown(content string, redirects map[string]string, visit func(string, bool)) string {
	var block string
	var out strings.Builder
	for line := range strings.SplitAfterSeq(content, "\n") {
		if block != "" {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, block) && strings.Trim(trimmed, block[:1]) == "" {
				block = ""
			}
		} else if m := fence.FindStringSubmatch(line); m != nil {
			block = m[1]
		} else {
			line = inline.ReplaceAllStringFunc(line, func(token string) string {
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
				} else if visit != nil && token[0] != '\x60' && token[0] != '\\' {
					if _, tag, ok := strings.Cut(token, "#"); ok {
						visit(strings.ToLower(tag), true)
					}
				}
				return token
			})
		}
		out.WriteString(line)
	}
	return out.String()
}

func RewriteLinks(content string, redirects map[string]string) string {
	return markdown(content, redirects, nil)
}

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
