package components

import (
	"fmt"

	"github.com/rivo/tview"
)

// tablePosition is where the cursor was in a table when a Foreign Key Jump left
// it: the row and column, the first row on the screen, the sideways scroll, and
// the result they were taken in (resultSerial), to know whether the same rows
// are still there.
type tablePosition struct {
	Row, Column int
	FirstRow    int
	ScrollX     int
	Serial      uint64
}

// applyTrailPosition puts the cursor of the table where position says, as far as
// the rows that are there allow, and says what is not the same: nothing for the
// exact place, the row for a place the result still has, and that the result was
// loaded again (or is still loading) when the rows may not be the ones that were
// left.
func applyTrailPosition(table *tview.Table, position tablePosition, serial uint64, loading bool) (message string, placed bool) {
	row, column, firstRow, exact := clampTrailPosition(position, table.GetRowCount(), table.GetColumnCount(), serial, loading)

	if row < 0 {
		// no rows to select: a load that was cancelled or has not arrived
		return "no rows loaded", false
	}

	table.SetOffset(firstRow, 0)
	table.Select(row, column)

	if exact {
		return fmt.Sprintf("row %d", row), true
	}

	if loading {
		return fmt.Sprintf("row %d, the rows are still loading", row), true
	}

	return fmt.Sprintf("row %d, the result was loaded again since", row), true
}

// clampTrailPosition is the cell a saved position is in a result of rows rows
// (the header is the first) and columns columns. row is -1 when there are no rows
// below the header. exact is true when it is the cell that was left: the same
// result, not loading, and the row still there.
func clampTrailPosition(position tablePosition, rows, columns int, serial uint64, loading bool) (row, column, firstRow int, exact bool) {
	if rows <= 1 || columns <= 0 {
		return -1, 0, 0, false
	}

	row = min(max(position.Row, 1), rows-1)
	column = min(max(position.Column, 0), columns-1)
	firstRow = min(max(position.FirstRow, 0), row)

	exact = !loading && position.Serial == serial && row == position.Row && column == position.Column

	return row, column, firstRow, exact
}

// trailEndMessage is what is said when there is no place to go to.
func trailEndMessage(back bool, skipped int) string {
	direction := "back"
	if !back {
		direction = "forward"
	}

	switch {
	case skipped == 1:
		return "The tab to go " + direction + " to was closed"
	case skipped > 1:
		return fmt.Sprintf("The %d tabs to go %s to were closed", skipped, direction)
	}

	if back {
		return "No earlier place: nothing was jumped from here"
	}

	return "No later place: Ctrl-O goes back first"
}

// trailStepMessage is what is said after a step: where the person is, how many
// closed tabs were passed over, and whether the position is the exact one.
func trailStepMessage(back bool, name string, skipped int, restored string) string {
	direction := "Back to"
	if !back {
		direction = "Forward to"
	}

	message := direction + " " + name

	if skipped > 0 {
		message += fmt.Sprintf(" (%d closed tabs skipped)", skipped)
	}

	if restored != "" {
		message += ": " + restored
	}

	return message
}
