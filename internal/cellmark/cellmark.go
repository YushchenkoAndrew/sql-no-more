// Package cellmark is the one place that knows how a result cell says that it
// is NULL (or, on a table page, empty or the DEFAULT of a column).
//
// A result is a table of strings, so the three states that a string cannot
// hold travel as the markers "NULL&", "EMPTY&" and "DEFAULT&". A value that
// is text and looks like a marker would be taken for one. It is therefore
// escaped by one more "&" when the driver reads it ("NULL&" is stored as
// "NULL&&", "NULL&&" as "NULL&&&"), and Decode takes the escape off again.
//
// Rules for the code that reads cells:
//
//   - A driver turns what the database returned into a cell with Text, and
//     NULL into Null. Nothing else writes markers into results.
//   - Whoever shows or writes a cell asks Decode what it is.
//   - Nobody compares a cell with the word "NULL" or with "NULL&".
//
// Marker strings are an encoding of the typed result of ADR roadmap item R8
// and go away when that has a real NULL flag; this package is the seam.
package cellmark

import "strings"

const (
	// Null is the cell of a SQL NULL.
	Null = "NULL&"
	// Empty is the cell of an empty string on a table page. It lets the user
	// tell an empty string from a NULL when editing.
	Empty = "EMPTY&"
	// Default is the cell of "the DEFAULT of the column", set by an edit.
	Default = "DEFAULT&"
)

// Kind is what a cell holds.
type Kind uint8

const (
	// Value is text.
	Value Kind = iota
	// IsNull is a SQL NULL.
	IsNull
	// IsEmpty is an empty string.
	IsEmpty
	// IsDefault is the DEFAULT of the column.
	IsDefault
)

// Text makes the cell of a value that the database returned as text. Text that
// looks like a marker gets one more "&".
func Text(value string) string {
	if looksLikeMarker(value) {
		return value + "&"
	}

	return value
}

// Decode tells what a cell holds. For a text it returns the text: an escaped
// marker comes back as the text it was. For a marker the text is empty.
func Decode(cell string) (text string, kind Kind) {
	switch cell {
	case Null:
		return "", IsNull
	case Empty:
		return "", IsEmpty
	case Default:
		return "", IsDefault
	}

	if looksLikeMarker(cell) {
		return cell[:len(cell)-1], Value
	}

	return cell, Value
}

// Is reports whether the cell is one of the three markers.
func Is(cell string) bool {
	return cell == Null || cell == Empty || cell == Default
}

// Plain returns the text that a cell stands for outside the table, in a file:
// a marker is nothing, an escaped marker is its text.
func Plain(cell string) string {
	text, _ := Decode(cell)

	return text
}

// looksLikeMarker reports whether s is NULL, EMPTY or DEFAULT followed by one
// or more ampersands, which a marker or an escaped marker is.
func looksLikeMarker(s string) bool {
	if len(s) < 5 || s[len(s)-1] != '&' {
		return false
	}

	word := strings.TrimRight(s, "&")
	if len(word) == len(s) {
		return false
	}

	switch word {
	case "NULL", "EMPTY", "DEFAULT":
		return true
	}

	return false
}
