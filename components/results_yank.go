package components

import (
	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/lib"
)

// The copy of the results is a y and a second key, as in vim:
//
//	y w      the value of the cell
//	y y      the row as text, tab separated (the marked rows, or the selected ones)
//	y s      the rows as SQL INSERT
//	y m      the rows as a Markdown table
//	y j      the rows as JSON
//	y c      the rows as CSV
//	y Enter  the menu of all of them
//	y Esc    nothing
//
// Y still opens the menu of formats for the rows. Any other key after y cancels
// the copy and is not used for anything else. The keys are in the yank group of
// the keymap, and the bar at the bottom shows them while y waits.

// beginYank waits for the second key of a copy.
func (table *ResultsTable) beginYank() {
	table.state.yankPending = true

	if table.Home != nil {
		table.Home.HelpStatus.SetStatusOnYank()
	}
}

// endYank stops waiting and gives the bar its keys back.
func (table *ResultsTable) endYank() {
	table.state.yankPending = false

	if table.Home != nil {
		table.Home.HelpStatus.SetStatusOnTableView()
	}
}

// finishYank carries out the second key of a copy.
func (table *ResultsTable) finishYank(event *tcell.EventKey) {
	table.endYank()

	row, column := table.GetSelection()
	if row <= 0 {
		return
	}

	switch app.Keymaps.Group(app.YankGroup).Resolve(event) {
	case commands.YankCell:
		table.copyCellValue(row, column)
	case commands.YankRows:
		table.copyRowsText(row)
	case commands.YankSQL:
		table.copyRowsAs(row, "SQL")
	case commands.YankMarkdown:
		table.copyRowsAs(row, "Markdown")
	case commands.YankJSON:
		table.copyRowsAs(row, "JSON")
	case commands.YankCSV:
		table.copyRowsAs(row, "CSV")
	case commands.YankChoose:
		table.showCopyRowsAs(row, column, true)
	}
}

// copyRowsAs puts the rows (the selected ones, the marked ones, or the row of the
// cursor) on the clipboard in one of the formats of the menu.
func (table *ResultsTable) copyRowsAs(row int, format string) {
	text, err := table.formatCopyRows(row, format)
	if err != nil {
		table.SetError(err.Error(), nil)

		return
	}

	if table.writeClipboard(text) {
		table.cancelRowRange()
	}
}

// copyCellValue puts the value of the cell on the clipboard: the value, not
// how it is drawn (an empty string is copied as nothing, not as the mark).
func (table *ResultsTable) copyCellValue(row, column int) {
	cell := table.GetCell(row, column)
	if cell == nil {
		return
	}

	table.writeClipboard(cellText(cell))
}

// copyRowsText puts the row on the clipboard as text, the cells tab separated
// and the rows one to a line. With rows marked or selected it is those rows.
func (table *ResultsTable) copyRowsText(row int) {
	table.copyRowsAs(row, "Text")
}

// writeClipboard says whether the text was written.
func (table *ResultsTable) writeClipboard(text string) bool {
	if err := lib.NewClipboard().Write(text); err != nil {
		table.SetError(err.Error(), nil)

		return false
	}

	return true
}
