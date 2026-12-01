package vimedit

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Character classes used by word motions.
const (
	classBlank = iota
	classWord
	classPunct
)

// nextCol returns the byte offset of the rune after the one at i.
func nextCol(s string, i int) int {
	if i >= len(s) {
		return len(s)
	}
	_, size := utf8.DecodeRuneInString(s[i:])
	return i + size
}

// prevCol returns the byte offset of the rune before the boundary i.
func prevCol(s string, i int) int {
	if i <= 0 {
		return 0
	}
	if i > len(s) {
		i = len(s)
	}
	_, size := utf8.DecodeLastRuneInString(s[:i])
	return i - size
}

// runeAt returns the rune starting at byte offset i, or 0 past the end.
func runeAt(s string, i int) rune {
	if i < 0 || i >= len(s) {
		return 0
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	return r
}

// lastRuneCol returns the offset of the last rune of s (0 for an empty line).
func lastRuneCol(s string) int {
	if s == "" {
		return 0
	}
	return prevCol(s, len(s))
}

// runeIndex returns how many runes precede the byte offset col.
func runeIndex(s string, col int) int {
	if col > len(s) {
		col = len(s)
	}
	return utf8.RuneCountInString(s[:col])
}

// colOfRune returns the byte offset of the n-th rune, clamped to len(s).
func colOfRune(s string, n int) int {
	col := 0
	for i := 0; i < n && col < len(s); i++ {
		col = nextCol(s, col)
	}
	return col
}

// advance moves n runes to the right from col, clamped to len(s).
func advance(s string, col, n int) int {
	for i := 0; i < n && col < len(s); i++ {
		col = nextCol(s, col)
	}
	return col
}

// retreat moves n runes to the left from col, clamped to 0.
func retreat(s string, col, n int) int {
	for i := 0; i < n && col > 0; i++ {
		col = prevCol(s, col)
	}
	return col
}

// firstNonBlank returns the offset of the first non-blank rune, or len(s)
// when the line is blank.
func firstNonBlank(s string) int {
	for i, r := range s {
		if r != ' ' && r != '\t' {
			return i
		}
	}
	return len(s)
}

// leadingWhitespace returns the indentation of s.
func leadingWhitespace(s string) string {
	return s[:leadingBlankLen(s)]
}

func leadingBlankLen(s string) int {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

// isBlankLine reports whether s is empty or only whitespace.
func isBlankLine(s string) bool {
	return strings.TrimSpace(s) == ""
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// classOf returns the word class of r. With big set (WORD motions) every
// non-blank rune is the same class.
func classOf(r rune, big bool) int {
	switch {
	case r == 0 || r == ' ' || r == '\t' || r == '\n' || r == '\r':
		return classBlank
	case big:
		return classWord
	case isWordRune(r):
		return classWord
	default:
		return classPunct
	}
}

// classAt returns the class of the rune at col; the end of the line is blank.
func classAt(s string, col int, big bool) int {
	if col >= len(s) {
		return classBlank
	}
	return classOf(runeAt(s, col), big)
}

// splitLines splits text into lines, always returning at least one line.
func splitLines(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return strings.Split(text, "\n")
}

func copyLines(src []string) []string {
	dst := make([]string, len(src))
	copy(dst, src)
	return dst
}

// toggleCase swaps the case of every letter in s.
func toggleCase(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case unicode.IsUpper(r):
			b.WriteRune(unicode.ToLower(r))
		case unicode.IsLower(r):
			b.WriteRune(unicode.ToUpper(r))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
