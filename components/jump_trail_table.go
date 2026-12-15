package components

// trailPosition is where the cursor is, for the Jump Trail.
func (table *ResultsTable) trailPosition() tablePosition {
	row, column := table.GetSelection()
	firstRow, _ := table.GetOffset()

	return tablePosition{Row: row, Column: column, FirstRow: firstRow, ScrollX: table.scrollX, Serial: table.state.resultSerial}
}

// restoreTrailPosition puts the cursor where it was left and says, when that is
// not the same place, what is different (see applyTrailPosition).
func (table *ResultsTable) restoreTrailPosition(position tablePosition) string {
	message, placed := applyTrailPosition(table.Table, position, table.state.resultSerial, table.GetIsLoading())

	if placed {
		table.scrollX = max(position.ScrollX, 0)
	}

	return message
}
