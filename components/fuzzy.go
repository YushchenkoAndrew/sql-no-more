package components

import (
	"strings"
	"unicode"
)

// fuzzyTerms splits a search into its terms. Like in fzf, every term has to be
// found, in any order.
func fuzzyTerms(query string) []string {
	return strings.Fields(query)
}

// fuzzyMaxText is how much of a cell is searched. Longer values (a JSON column,
// a text body) are cut: nobody sees more of them in a column, and a search that
// reads all of every cell is what makes a big result freeze.
const fuzzyMaxText = 256

// leadingRunes returns the first n runes of text without reading the rest.
func leadingRunes(text string, n int) []rune {
	runes := make([]rune, 0, min(n, len(text)))
	for _, r := range text {
		if len(runes) >= n {
			break
		}
		runes = append(runes, r)
	}

	return runes
}

// fuzzyPositions finds term in text and returns the rune indexes of the
// characters that matched, or nil when it is not there. The text is searched
// ignoring case unless the term holds an upper case letter. The characters
// have to be in order but not next to each other, as long as they stay
// close: a match that spreads over more than twice the term is not a match.
func fuzzyPositions(term, text string) []int {
	needle := []rune(term)
	haystack := leadingRunes(text, fuzzyMaxText)
	if len(needle) == 0 || len(haystack) < len(needle) {
		return nil
	}

	ignoreCase := strings.ToLower(term) == term
	same := func(a, b rune) bool {
		if ignoreCase {
			return unicode.ToLower(a) == unicode.ToLower(b)
		}
		return a == b
	}

	// A run of the exact characters is always the best match.
	for start := 0; start+len(needle) <= len(haystack); start++ {
		found := true
		for i, r := range needle {
			if !same(haystack[start+i], r) {
				found = false
				break
			}
		}

		if found {
			positions := make([]int, len(needle))
			for i := range positions {
				positions[i] = start + i
			}
			return positions
		}
	}

	// Spread out characters count only inside a short window, which also keeps
	// the search linear in the length of the text.
	maxSpan := 2*len(needle) + 2

	var best []int
	for start := range haystack {
		if !same(haystack[start], needle[0]) {
			continue
		}

		positions := []int{start}
		at := start + 1
		for ; at < len(haystack) && at-start < maxSpan && len(positions) < len(needle); at++ {
			if same(haystack[at], needle[len(positions)]) {
				positions = append(positions, at)
			}
		}

		if len(positions) < len(needle) {
			if at >= len(haystack) {
				// The rest of the text cannot hold the term from a later start.
				break
			}
			continue
		}

		if span := positions[len(positions)-1] - positions[0] + 1; best == nil || span < best[len(best)-1]-best[0]+1 {
			best = positions
		}
	}

	return best
}

// fuzzyRowMatches reports whether every term is found in some cell of the row.
func fuzzyRowMatches(row []string, terms []string) bool {
	for _, term := range terms {
		found := false
		for _, cell := range row {
			if fuzzyPositions(term, cell) != nil {
				found = true
				break
			}
		}

		if !found {
			return false
		}
	}

	return true
}

// fuzzyFilterRecords keeps the header and the rows that match the query. An
// empty query keeps everything.
func fuzzyFilterRecords(records [][]string, query string) [][]string {
	terms := fuzzyTerms(query)
	if len(records) == 0 || len(terms) == 0 {
		return records
	}

	filtered := make([][]string, 0, len(records))
	filtered = append(filtered, records[0])
	for _, row := range records[1:] {
		if fuzzyRowMatches(row, terms) {
			filtered = append(filtered, row)
		}
	}

	return filtered
}
