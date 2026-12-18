package db

import (
	"regexp"
	"strings"
)

// SearchWords splits a search text on whitespace into the words that
// search_words_match finds, and their patterns (escaped for regular
// expressions) that search_words_start ranks by. Both are nil for a text
// without words.
func SearchWords(text string) ([]string, []string) {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil, nil
	}
	patterns := make([]string, len(words))
	for k, w := range words {
		patterns[k] = regexp.QuoteMeta(w)
	}
	return words, patterns
}
