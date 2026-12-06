package components

import "strings"

// tview escapes and unescapes text with a regular expression, which is slow
// when it runs over every cell of a page of rows. Both expressions need a
// bracket in the text to match anything, and almost no cell of a database has
// one, so those are let through untouched.

// escapeText is tview.Escape, for text that rarely has a bracket in it.
func escapeText(text string) string {
	if strings.IndexByte(text, '[') < 0 || strings.IndexByte(text, ']') < 0 {
		return text
	}

	return tviewEscape(text)
}

// unescapeText is tview.Unescape, for text that rarely has a bracket in it.
func unescapeText(text string) string {
	if !strings.Contains(text, "[]") {
		return text
	}

	return tviewUnescape(text)
}
