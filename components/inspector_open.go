package components

import "github.com/jorgerojas26/lazysql/internal/inspector"

// openInspector opens the full-screen Inspector on the row of the table, with
// the cursor on the field of the column that is selected. The view reads the
// rows from the table as it moves, and closes itself when the rows that it was
// made from are replaced (a new result, a sort, a refresh): a view of rows that
// are gone would show data that is not there any more.
func (table *ResultsTable) openInspector(row, column int) {
	if row <= 0 || len(table.state.records) < 2 || table.jsonViewer == nil {
		return
	}

	// A row that is being inserted has no data yet.
	if inserted, _ := table.isAnInsertedRow(row); inserted {
		return
	}

	serial := table.state.resultSerial

	view := NewInspectorView(table.jsonViewer.Pages, tableInspectorSource{table: table}, row-1, table.dialect())
	view.stale = func() bool { return table.state.resultSerial != serial }
	view.jump = func(row int, field inspector.Field) bool {
		table.Select(row+1, field.Column)

		return table.handleForeignKeyEnter(row+1, field.Column)
	}
	view.model.SetCursor(column)
	view.syncValue()
	view.Show(table)
}
