package components

import (
	"fmt"
	"strings"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/cellmark"
)

// The foreign key peek: K on a cell that points to another table shows the row
// it points to, in a small window, without opening a table. This file is what
// does not need the screen: the fields of the row and the lines that show them.

// peekField is a field of the row that is peeked at.
type peekField struct {
	Name string
	// Text is the value, on one line. It is empty for NULL.
	Text  string
	Null  bool
	Empty bool
}

// peekFields makes the fields of the row from the header and the row of a
// page of records. A row with fewer values than the header has a field with no
// value for each that is missing, and the values of a row with more are not shown.
func peekFields(header, row []string) []peekField {
	fields := make([]peekField, len(header))

	for i, name := range header {
		fields[i].Name = name

		if i >= len(row) {
			fields[i].Empty = true

			continue
		}

		text, kind := cellmark.Decode(row[i])

		switch {
		case kind == cellmark.IsNull:
			fields[i].Null = true
		case text == "":
			fields[i].Empty = true
		default:
			fields[i].Text = peekOneLine(text)
		}
	}

	return fields
}

var peekLineBreaks = strings.NewReplacer("\r\n", "⏎", "\n", "⏎", "\r", "⏎", "\t", "⇥")

// peekOneLine puts the text on one line, with a sign where a line broke.
func peekOneLine(text string) string {
	return peekLineBreaks.Replace(text)
}

// peekNameWidth is the width of the column of names: the longest, within a
// limit, so that a table with one very long name does not push the values away.
func peekNameWidth(fields []peekField, limit int) int {
	width := 0

	for _, field := range fields {
		width = max(width, tview.TaggedStringWidth(field.Name))
	}

	return min(width, max(limit, 4))
}

// peekLine is a line of the window: the name, and the value cut to the width.
// The marks (tags) use the colours that are given.
func peekLine(field peekField, nameWidth, width int, nameColor, dimColor string) string {
	name := ellipsize(field.Name, nameWidth)
	padding := strings.Repeat(" ", max(nameWidth-tview.TaggedStringWidth(name), 0))

	valueWidth := max(width-nameWidth-2, 1)

	var value string

	switch {
	case field.Null:
		value = dimColor + "[::i]NULL[::-][-]"
	case field.Empty:
		value = dimColor + "(empty)[-]"
	default:
		value = escapeText(ellipsize(field.Text, valueWidth))
	}

	return fmt.Sprintf("%s%s[-]%s  %s", nameColor, escapeText(name), padding, value)
}

// ellipsize cuts the text to the width of the screen it takes, with a … where
// something is left out.
func ellipsize(text string, width int) string {
	if width <= 0 {
		return ""
	}

	if tview.TaggedStringWidth(text) <= width {
		return text
	}

	var out strings.Builder

	used := 0

	for _, r := range text {
		w := runeWidth(r)
		if used+w > width-1 {
			break
		}

		out.WriteRune(r)

		used += w
	}

	return out.String() + "…"
}

// peekWhat says which row is peeked at, as the window is titled: the columns
// of the referenced table and the values that were looked for.
func peekWhat(table string, columns, values []string) string {
	pairs := make([]string, len(columns))

	for i, column := range columns {
		value := ""
		if i < len(values) {
			value = values[i]
		}

		pairs[i] = column + " = " + ellipsize(peekOneLine(value), 24)
	}

	return table + " · " + strings.Join(pairs, ", ")
}
