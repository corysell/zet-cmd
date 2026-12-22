package model

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestMarkdown(t *testing.T) {
	var z Zettel
	examples := "\r\n`[[old]] #inline`\r\n~~~go\r\n[[old]] #code\r\n~~~\r\n\\[[old]]\r\n"
	data := "# Title\r\n[[old|label]] #Net #net #Été #net/ops" + examples
	if err := z.Parse(data); err != nil {
		t.Fatal(err)
	}
	if len(z.Links) != 1 || z.Links[0].Slug != "old" || strings.Join(z.Tags, ",") != "net,été,net/ops" {
		t.Fatal(z.Tags, z.Links)
	}
	if got := RewriteLinks(data, map[string]string{"old": "new"}); got != strings.Replace(data, "old", "new", 1) {
		t.Fatal(got)
	}
}

func TestTags(t *testing.T) {
	for content, want := range map[string]string{
		"[Install](#install) [x](page.md#part)":         "",
		"issue #123, colours #ff0000 #1f2335 #12ab34cd": "",
		"&#39;quoted&#39;":                              "",
		"#e2e #b2b #facade #2026-goals #v2":             "e2e,b2b,facade,2026-goals,v2",
		"(#paren) [#bracket]":                           "paren,bracket",
		"```foo``` #after\n#next":                       "after,next",
		"````\n```\n#code\n````\n#text":                 "text",
	} {
		z := Zettel{Content: content}
		z.ParseReferences()
		if got := strings.Join(z.Tags, ","); got != want {
			t.Errorf("%q: got %q, want %q", content, got, want)
		}
	}
}

func TestIDInCodeBlock(t *testing.T) {
	const example = "```markdown\n<!-- zet-id: ABC123 -->\n```\n"
	content := WithID("# Docs\n\n"+example, "real")
	z := Zettel{}
	if err := z.Parse(content); err != nil || z.ID != "real" {
		t.Fatal(z.ID, err)
	}
	if got := WithoutID(content); !strings.Contains(got, example) || strings.Contains(got, "real") {
		t.Fatalf("%q", got)
	}
	z = Zettel{ID: "file"}
	if err := z.Parse("# Docs\n" + example); err != nil || z.HasID || z.ID != "file" {
		t.Fatal(z, err)
	}
	var invalid *InvalidNoteError
	if err := z.Parse(WithID(content, "second")); !errors.As(err, &invalid) {
		t.Fatal("two real IDs accepted", err)
	}
}

// Stamping again must find the lines stamped before, whatever surrounds them.
func TestStampOnce(t *testing.T) {
	first := time.Date(2026, 1, 2, 3, 4, 0, 0, time.Local)
	for name, content := range map[string]string{
		"plain":           "# T\ntext\n",
		"no newline":      "# T",
		"unclosed fence":  "# T\n\n```sh\necho hi\n",
		"inline backtick": "# T\n\n```foo``` is code\n",
		"tags":            "# T\n\ntags:\n",
		"crlf":            "# T\r\ntext\r\n",
		"mixed endings":   "# T\r\ntext\nmore\n",
	} {
		t.Run(name, func(t *testing.T) {
			got := WithID(content, "x")
			for i := range 3 {
				got = StampMetadata(got, first, first.Add(time.Duration(i)*time.Hour)) + "edit\n"
			}
			if strings.Count(got, "created: ") != 1 || strings.Count(got, "modified: ") != 1 || !strings.Contains(got, "modified: 2026-01-02 05:04") {
				t.Fatalf("%q", got)
			}
			if strings.Count(got, "\nedit\n") < 1 || strings.Contains(got, ":04edit") {
				t.Fatalf("appended text joined a metadata line: %q", got)
			}
			z := Zettel{}
			if err := z.Parse(got); err != nil || z.ID != "x" || !z.CreatedAt.T.Equal(first) {
				t.Fatal(z.ID, z.CreatedAt, err)
			}
		})
	}
}

func TestAlignModified(t *testing.T) {
	got := AlignModified("a\nmodified: 2026-01-01 10:00\n", "b\r\nmodified: 2026-01-03 10:00\r\n", "c\n")
	want := []string{"a\nmodified: 2026-01-03 10:00\n", "b\r\nmodified: 2026-01-03 10:00\r\n", "c\n"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%q != %q", got[i], want[i])
		}
	}
}
