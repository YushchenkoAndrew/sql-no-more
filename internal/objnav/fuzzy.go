package objnav

import (
	"strings"
	"unicode"
)

// The scores of a match. They are small integers, so that the order is the same
// on every machine.
const (
	scoreChar        = 16
	bonusConsecutive = 14
	bonusStart       = 12
	bonusBoundary    = 10
	bonusCamel       = 8
	bonusExact       = 60
	gapOpen          = 3
	gapExtend        = 1
	leadingCap       = 6
	impossible       = -1 << 30
)

// Match says whether the query is found in the text, and how well. The characters
// of a term must all be in the text, in order, not necessarily next to each other;
// a query of several words (separated by spaces) needs every word to match. Case
// is ignored unless the query has a capital letter in it. The score is higher for
// a match that starts at the beginning of the text or of a word, that has its
// characters together, and that is the whole text. positions are the runes of the
// text that were matched.
func Match(query, text string) (score int, positions []int, ok bool) {
	terms := strings.Fields(query)
	if len(terms) == 0 {
		return 0, nil, true
	}

	runes := []rune(text)
	seen := map[int]bool{}

	for _, term := range terms {
		s, at, found := matchTerm([]rune(term), runes)
		if !found {
			return 0, nil, false
		}

		score += s

		for _, p := range at {
			seen[p] = true
		}
	}

	for i := range runes {
		if seen[i] {
			positions = append(positions, i)
		}
	}

	if len(terms) == 1 && strings.EqualFold(terms[0], text) {
		score += bonusExact
	}

	return score, positions, true
}

func fold(r rune, sensitive bool) rune {
	if sensitive {
		return r
	}

	return unicode.ToLower(r)
}

func boundaryBonus(text []rune, j int) int {
	if j == 0 {
		return bonusStart
	}

	prev, cur := text[j-1], text[j]

	switch {
	case prev == '.' || prev == '_' || prev == '-' || prev == ' ' || prev == '/':
		return bonusBoundary
	case unicode.IsLower(prev) && unicode.IsUpper(cur):
		return bonusCamel
	}

	return 0
}

// matchTerm is the best way to find the characters of one term in the text, in
// order: dynamic programming over (character of the term, place in the text), in
// time proportional to the product of the two lengths.
func matchTerm(term, text []rune) (int, []int, bool) {
	m, n := len(term), len(text)
	if m == 0 || m > n {
		return 0, nil, m == 0
	}

	sensitive := false

	for _, r := range term {
		if unicode.IsUpper(r) {
			sensitive = true
		}
	}

	// best[i][j]: the best score with term[i] matched at text[j]; from[i][j]: where
	// term[i-1] was.
	best := make([][]int, m)
	from := make([][]int, m)

	for i := range best {
		best[i] = make([]int, n)
		from[i] = make([]int, n)

		for j := range best[i] {
			best[i][j] = impossible
			from[i][j] = -1
		}
	}

	for i := 0; i < m; i++ {
		run, runAt := impossible, -1

		for j := 0; j < n; j++ {
			// run is the best way to have term[i-1] somewhere before text[j-1],
			// with the gap that leaves already paid.
			if i > 0 {
				if j >= 2 {
					candidate := best[i-1][j-2]
					if candidate > impossible && (run == impossible || candidate-gapOpen > run-gapExtend) {
						run, runAt = candidate-gapOpen, j-2
					} else if run != impossible {
						run -= gapExtend
					}
				}
			}

			if fold(text[j], sensitive) != fold(term[i], sensitive) {
				continue
			}

			gain := scoreChar + boundaryBonus(text, j)

			if i == 0 {
				best[i][j] = gain - min(j, leadingCap)

				continue
			}

			choice, at := impossible, -1

			if j >= 1 && best[i-1][j-1] > impossible {
				choice, at = best[i-1][j-1]+bonusConsecutive, j-1
			}

			if run > impossible && run > choice {
				choice, at = run, runAt
			}

			if choice == impossible {
				continue
			}

			best[i][j], from[i][j] = choice+gain, at
		}
	}

	top, topAt := impossible, -1

	for j := 0; j < n; j++ {
		if best[m-1][j] > top {
			top, topAt = best[m-1][j], j
		}
	}

	if topAt < 0 {
		return 0, nil, false
	}

	positions := make([]int, m)
	for i, j := m-1, topAt; i >= 0; i-- {
		positions[i] = j
		j = from[i][j]
	}

	return top, positions, true
}
