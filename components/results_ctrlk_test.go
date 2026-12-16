package components

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/internal/cellmark"
)

// cellBackground is the background a cell is drawn on: tview keeps it in the style
// when the cell has one.
func cellBackground(cell *tview.TableCell) tcell.Color {
	if cell.Style != tcell.StyleDefault {
		_, background, _ := cell.Style.Decompose()

		return background
	}

	return cell.BackgroundColor
}

// Ctrl-K with a lot of rows marked does what it did: the editor gets the keyboard,
// the marks and the selection stay, the table is quiet, and when the results get the
// keyboard back they are loud again, in the part that is shown and in the rest
// when it is shown.
func TestCtrlKKeepsTheMarksAndTheSelectionAndSwitchesTheStyleOfTheRows(t *testing.T) {
	const rows = 3000

	home, table := realEditorWithResult(t, rows)

	var nullRow, nullColumn int

	for row := 1; row < rows && nullRow == 0; row++ {
		for column := 0; column < selColumns; column++ {
			if table.GetCell(row, column).GetReference() == cellmark.Null {
				nullRow, nullColumn = row, column

				break
			}
		}
	}

	if nullRow == 0 {
		// The fake rows have no NULL: make one at the far end, and one in view.
		nullRow, nullColumn = 2405, 3
	}

	onLoop(t, home, func() {
		for _, row := range []int{2, 2405} {
			cell := table.GetCell(row, nullColumn)
			cell.SetText("NULL").SetReference(cellmark.Null)
			styleCell(cell, cellmark.IsNull, false)
		}

		table.markRowRange(5, 2000)
		table.Select(2400, 2)
	})

	onResults(t, home)
	press(t, home, ctrl(tcell.KeyCtrlK))

	onLoop(t, home, func() {
		if !table.GetIsFiltering() {
			t.Error("Ctrl-K did not put the tab in the editor")
		}

		if !table.state.selectionQuiet {
			t.Error("the table is not quiet after the keyboard went to the editor")
		}

		if got := len(table.GetMarkedRowIndexes()); got != 1996 {
			t.Errorf("%d rows are marked after Ctrl-K, want 1996", got)
		}

		if row, column := table.GetSelection(); row != 2400 || column != 2 {
			t.Errorf("the selection moved to %d,%d", row, column)
		}

		if got := cellBackground(table.GetCell(1500, 0)); got != app.Styles.TableMarkedColor {
			t.Errorf("a marked row lost its colour: %v, want %v", got, app.Styles.TableMarkedColor)
		}

		// The NULL in the window around the cursor is in its quiet style now; the one
		// that is far away still is when it comes into view.
		want := semanticStyle(cellmark.IsNull)
		if table.GetCell(2405, nullColumn).Style != want {
			t.Error("a NULL in the style of a table in focus")
		}

		quiet := table.GetCell(2405, nullColumn).SelectedStyle
		if quiet != selectedSemanticStyle(cellmark.IsNull, true) {
			t.Error("the NULL near the cursor does not have the quiet selected style")
		}

		table.Select(2, 0)
		table.Draw(drawnScreen(200, 40))

		if table.GetCell(2, nullColumn).SelectedStyle != selectedSemanticStyle(cellmark.IsNull, true) {
			t.Error("the NULL that came into view is not quiet")
		}
	})

	// And back: the results have the keyboard, and the table is loud again.
	onLoop(t, home, func() { home.focusResults() })

	onLoop(t, home, func() {
		if table.state.selectionQuiet {
			t.Error("the table is still quiet when the results have the keyboard")
		}

		table.Select(2405, 0)
		table.Draw(drawnScreen(200, 40))

		if table.GetCell(2405, nullColumn).SelectedStyle != selectedSemanticStyle(cellmark.IsNull, false) {
			t.Error("the NULL is not loud again after the focus came back")
		}

		if got := len(table.GetMarkedRowIndexes()); got != 1996 {
			t.Errorf("%d rows are marked after the way back, want 1996", got)
		}
	})
}
