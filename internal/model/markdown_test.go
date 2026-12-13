package model

import (
	"strings"
	"testing"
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
