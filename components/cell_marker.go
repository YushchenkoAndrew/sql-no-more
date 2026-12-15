package components

import (
	"strings"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/cellmark"
)

// isMarkerReference says whether the reference of a cell is one of the markers
// for NULL, empty and DEFAULT (see internal/cellmark).
func isMarkerReference(reference any) bool {
	marker, ok := reference.(string)

	return ok && cellmark.Is(marker)
}

// cellParts says what a cell of the results holds: the text to show, or a
// marker for NULL, empty or DEFAULT. The header row holds the names of the
// columns, which are text whatever they look like.
func cellParts(cell string, header bool) (text string, marker bool) {
	if header {
		return cell, false
	}

	text, kind := cellmark.Decode(cell)

	return text, kind != cellmark.Value
}

// markerLabel is what a marker shows: NULL, EMPTY or DEFAULT.
func markerLabel(marker string) string {
	return strings.Replace(marker, "&", "", 1)
}

// cellValue is what a cell of the results holds as data: its text, or null for
// SQL NULL. An empty value is the empty string, and DEFAULT (only in a row that
// is being inserted) has no value yet.
func cellValue(cell *tview.TableCell) (text string, null bool) {
	if cell == nil {
		return "", false
	}

	if marker, ok := cell.GetReference().(string); ok && cellmark.Is(marker) {
		return "", marker == cellmark.Null
	}

	return cellText(cell), false
}
