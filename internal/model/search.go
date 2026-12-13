package model

import "strings"

// FTSQuery quotes each term so user input is matched literally instead of
// being parsed as FTS5 query syntax — `foo(` or `"bar` would otherwise be a
// syntax error. Porter stemming still applies inside quoted phrases.
func FTSQuery(query string) string {
	terms := strings.Fields(query)
	for i, t := range terms {
		terms[i] = `"` + strings.ReplaceAll(t, `"`, `""`) + `"`
	}
	return strings.Join(terms, " ")
}
