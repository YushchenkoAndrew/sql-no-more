package inspector

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Line is a line of a long value as it is laid out for a width: the part of the
// text it shows, and the number of the line of the text that it is a part of. A
// line that is wrapped is several Lines with the same No, and only the first has
// Cont false. A Line holds offsets, not text, so laying out a value of many
// megabytes costs a few numbers for each line and no copy of it.
type Line struct {
	No         int
	Start, End int
	Cont       bool
}

// Layout cuts the text into lines: at the line ends, and when wrap is set also
// when a line is wider than width (at a space when there is one in the second
// half of the line, else where the width ends). runeWidth says how wide a
// character is (nil: every character is one wide). A width of 0 or less is no
// wrap.
func Layout(text string, width int, wrap bool, runeWidth func(rune) int) []Line {
	if runeWidth == nil {
		runeWidth = func(rune) int { return 1 }
	}

	lines := make([]Line, 0, strings.Count(text, "\n")+1)
	number := 0
	start := 0

	for start <= len(text) {
		end := strings.IndexByte(text[start:], '\n')
		next := len(text) + 1

		if end < 0 {
			end = len(text)
		} else {
			end += start
			next = end + 1
		}

		number++
		stop := end

		if stop > start && text[stop-1] == '\r' {
			stop--
		}

		if !wrap || width <= 0 {
			lines = append(lines, Line{No: number, Start: start, End: stop})
		} else {
			lines = wrapLine(lines, text, number, start, stop, width, runeWidth)
		}

		start = next
	}

	return lines
}

func wrapLine(lines []Line, text string, number, start, stop, width int, runeWidth func(rune) int) []Line {
	first := true

	for {
		pieceEnd, lastSpace, columns := start, -1, 0

		for pieceEnd < stop {
			r, size := utf8.DecodeRuneInString(text[pieceEnd:stop])

			w := runeWidth(r)
			if columns+w > width && pieceEnd > start {
				break
			}

			columns += w

			if unicode.IsSpace(r) {
				lastSpace = pieceEnd + size
			}

			pieceEnd += size
		}

		if pieceEnd < stop && lastSpace > start && columns > width/2 && lastSpace-start >= width/2 {
			pieceEnd = lastSpace
		}

		lines = append(lines, Line{No: number, Start: start, End: pieceEnd, Cont: !first})

		first = false
		start = pieceEnd

		if start >= stop {
			return lines
		}
	}
}

// LineAt is the index of the line that holds the byte offset: the last line
// that starts at or before it (an offset on a line end, where the line break is,
// belongs to the line that ends there). 0 for no lines.
func LineAt(lines []Line, offset int) int {
	after := sort.Search(len(lines), func(i int) bool { return lines[i].Start > offset })

	return max(after-1, 0)
}

// Match is a place where the search found its text, as the byte offset of it in
// the value and its length in bytes.
type Match struct {
	Offset, Len int
}

// MaxMatches bounds the matches that are kept, so that searching for "e" in a
// value of a hundred megabytes does not make a list as big as the value.
const MaxMatches = 10000

// Find is the places of query in text, in order and without overlap, at most
// MaxMatches of them (more is true when there were more). It does not change
// the text, so the offsets are the offsets of the value. foldCase ignores the
// case. An empty query finds nothing.
func Find(text, query string, foldCase bool) (matches []Match, more bool) {
	if query == "" {
		return nil, false
	}

	if !foldCase {
		for at := 0; at <= len(text)-len(query); {
			i := strings.Index(text[at:], query)
			if i < 0 {
				break
			}

			if len(matches) == MaxMatches {
				return matches, true
			}

			matches = append(matches, Match{Offset: at + i, Len: len(query)})
			at += i + len(query)
		}

		return matches, false
	}

	wanted := []rune(query)

	for at := 0; at < len(text); {
		length, ok := foldedPrefix(text[at:], wanted)
		if !ok {
			_, size := utf8.DecodeRuneInString(text[at:])
			at += size

			continue
		}

		if len(matches) == MaxMatches {
			return matches, true
		}

		matches = append(matches, Match{Offset: at, Len: length})
		at += length
	}

	return matches, false
}

// foldedPrefix says whether text starts with the runes, ignoring the case, and
// how many bytes of text that is.
func foldedPrefix(text string, wanted []rune) (int, bool) {
	at := 0

	for _, w := range wanted {
		if at >= len(text) {
			return 0, false
		}

		r, size := utf8.DecodeRuneInString(text[at:])
		if r != w && unicode.ToLower(r) != unicode.ToLower(w) && unicode.ToUpper(r) != unicode.ToUpper(w) {
			return 0, false
		}

		at += size
	}

	return at, true
}
