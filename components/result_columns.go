package components

import (
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/coltype"
)

// What the table knows about the columns of the result it shows: their types
// and whether they can be NULL (internal/coltype). The driver says it with the
// rows; the table keeps it next to them, and the sorting, the width of a
// column, the alignment and the JSON view all read it from here, so none of
// them guesses a type again from the look of the values.
//
// It is only a statement about one header. A result that is shown again, sorted
// or replaced by another one has a header of its own, and information that was
// made for another header is not used: columnInfoFor compares the names of
// the columns, so stale information is never believed, whoever forgot to
// clear it.

// columnInfoFor is info when it describes the columns of header, in the same
// order, and nil otherwise.
func columnInfoFor(info []coltype.Column, header []string) []coltype.Column {
	if len(info) == 0 || len(info) != len(header) {
		return nil
	}

	for i := range info {
		if info[i].Name != header[i] {
			return nil
		}
	}

	return info
}

// kindAt is the kind of the column, KindUnknown when nothing is known of it.
func kindAt(info []coltype.Column, column int) coltype.Kind {
	if column < 0 || column >= len(info) {
		return coltype.KindUnknown
	}

	return info[column].Kind()
}

// alignOf is how the values of a column of this kind are placed in their
// column: numbers to the right, so that the digits are under each other,
// everything else to the left.
func alignOf(kind coltype.Kind) int {
	if kind.Numeric() {
		return tview.AlignRight
	}

	return tview.AlignLeft
}

// sizerTypesFor is the types that the sizer needs for the columns of a result,
// one for each column in order, and nil when none of them is known.
func sizerTypesFor(info []coltype.Column) []columnType {
	known := false
	types := make([]columnType, len(info))

	for i, column := range info {
		types[i] = columnTypeOf(column.Type)
		if column.Kind() != coltype.KindUnknown {
			known = true
		}
	}

	if !known {
		return nil
	}

	return types
}
