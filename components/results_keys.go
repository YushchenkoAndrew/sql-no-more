// The keys of the results: what each command of the table group does, and the previews it opens (data preview, JSON viewer). Moved out of results_table.go unchanged.

package components

import (
	"runtime"
	"slices"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/helpers"
	"github.com/jorgerojas26/lazysql/lib"
	"github.com/jorgerojas26/lazysql/models"
)

func (table *ResultsTable) tableInputCapture(event *tcell.EventKey) *tcell.EventKey {
	// The menu of formats is modal: a key that reaches the table while it is open
	// is for the menu.
	if table.copyMenuKey(event) {
		return nil
	}

	// After y, the next key says what to copy.
	if table.state.yankPending {
		table.finishYank(event)

		return nil
	}

	if event.Key() == tcell.KeyEscape && table.state.rangeAnchor != 0 {
		table.cancelRowRange()
		return nil
	}
	if event.Key() == tcell.KeyEscape && table.state.colRangeActive {
		table.cancelColumnRange()
		return nil
	}
	if event.Key() == tcell.KeyEscape && table.state.searchFull != nil {
		table.clearSearch()
		return nil
	}
	if event.Key() == tcell.KeyEscape && (table.CancelActiveQuery() || table.CancelExport()) {
		return nil
	}

	selectedRowIndex, selectedColumnIndex := table.GetSelection()
	colCount := table.GetColumnCount()
	rowCount := table.GetRowCount()

	eventKey := event.Rune()

	command := app.Keymaps.Group(app.TableGroup).Resolve(event)
	if command == commands.CancelQuery && (table.CancelActiveQuery() || table.CancelExport()) {
		return nil
	}

	if command == commands.ColumnVisibility {
		table.showColumnVisibility()
		return nil
	}

	menuCommands := []commands.Command{commands.RecordsMenu, commands.ColumnsMenu, commands.ConstraintsMenu, commands.ForeignKeysMenu, commands.IndexesMenu}

	if helpers.ContainsCommand(menuCommands, command) {
		table.Select(1, 0)
	}

	if table.Menu != nil {
		switch command {
		case commands.RecordsMenu:
			table.Menu.SetSelectedOption(1)
			table.UpdateRows(table.GetRecords())
			table.colorChangedCells()
			table.AddInsertedRows()
			table.UpdateRowsColor(app.Styles.PrimaryTextColor, tview.Styles.PrimaryTextColor)
		case commands.ColumnsMenu:
			table.Menu.SetSelectedOption(2)
			table.showMetadataSurface(MetadataColumns)
		case commands.ConstraintsMenu:
			table.Menu.SetSelectedOption(3)
			table.showMetadataSurface(MetadataConstraints)
		case commands.ForeignKeysMenu:
			table.Menu.SetSelectedOption(4)
			table.showMetadataSurface(MetadataForeignKeys)
		case commands.IndexesMenu:
			table.Menu.SetSelectedOption(5)
			table.showMetadataSurface(MetadataIndexes)
		case commands.Refresh:
			table.RefreshActiveSurface()
		}
	}

	if command == commands.ExactCount {
		if table.Menu != nil && table.Menu.GetSelectedOption() == 1 {
			table.ToggleExactCount()
			return nil
		}
	}

	switch command {
	case commands.AppendNewRow:
		if table.ReadOnly {
			table.SetError("Cannot modify data: Connection is in read-only mode", nil)
			return nil
		}
		if table.Menu != nil && table.Menu.GetSelectedOption() == 1 {
			table.appendNewRow()
		}
	case commands.DuplicateRow:
		if table.ReadOnly {
			table.SetError("Cannot modify data: Connection is in read-only mode", nil)
			return nil
		}
		if table.Menu != nil && table.Menu.GetSelectedOption() == 1 {
			table.duplicateRow()
		}
	case commands.ResultPrev:
		table.stepStatementResult(-1)
		return nil
	case commands.ResultNext:
		table.stepStatementResult(1)
		return nil
	case commands.Search:
		table.search()
	case commands.NextFoundNode:
		table.searchStep(1)
	case commands.PreviousFoundNode:
		table.searchStep(-1)
	}

	if rowCount == 1 || colCount == 0 {
		return nil
	}

	if command == commands.Edit {
		if table.ReadOnly {
			table.SetError("Cannot modify data: Connection is in read-only mode", nil)
			return nil
		}
		if table.Editor == nil {
			table.StartEditingCell(selectedRowIndex, selectedColumnIndex, func(_ string, _, _ int) {
				if table.GetShowSidebar() {
					table.UpdateSidebar()
				}
			})
		}
	} else if command == commands.GotoNext {
		if next := table.adjacentVisibleColumn(selectedColumnIndex, 1); next >= 0 {
			table.Select(selectedRowIndex, next)
		}
	} else if command == commands.GotoPrev {
		if previous := table.adjacentVisibleColumn(selectedColumnIndex, -1); previous >= 0 {
			table.Select(selectedRowIndex, previous)
		}
	} else if command == commands.GotoEnd {
		table.Select(selectedRowIndex, colCount-1)
	} else if command == commands.GotoStart {
		table.Select(selectedRowIndex, 0)
	} else if command == commands.GotoBottom {
		go table.Select(1, selectedColumnIndex)
	} else if command == commands.GotoTop {
		go table.Select(rowCount-1, selectedColumnIndex)
	} else if eventKey == 4 { // Ctrl + D
		if selectedRowIndex+7 > rowCount-1 {
			go table.Select(rowCount-1, selectedColumnIndex)
		} else {
			go table.Select(selectedRowIndex+7, selectedColumnIndex)
		}
	} else if eventKey == 21 { // Ctrl + U
		if selectedRowIndex-7 < 1 {
			go table.Select(1, selectedColumnIndex)
		} else {
			go table.Select(selectedRowIndex-7, selectedColumnIndex)
		}
	} else if command == commands.Delete {
		if table.ReadOnly {
			table.SetError("Cannot modify data: Connection is in read-only mode", nil)
			return nil
		}
		if table.Menu != nil && table.Menu.GetSelectedOption() == 1 && table.Editor == nil {

			isAnInsertedRow, indexOfInsertedRow := table.isAnInsertedRow(selectedRowIndex)

			if isAnInsertedRow {
				*table.state.listOfDBChanges = append((*table.state.listOfDBChanges)[:indexOfInsertedRow], (*table.state.listOfDBChanges)[indexOfInsertedRow+1:]...)
				table.RemoveRow(selectedRowIndex)
				if selectedRowIndex-1 != 0 {
					table.Select(selectedRowIndex-1, 0)
				} else {
					if selectedRowIndex+1 < rowCount {
						table.Select(selectedRowIndex+1, 0)
					}
				}
			} else {
				err := table.AppendNewChange(models.DMLDeleteType, selectedRowIndex, -1, models.CellValue{TableColumnIndex: -1, TableRowIndex: selectedRowIndex, Column: table.GetColumnNameByIndex(selectedColumnIndex)})
				if err != nil {
					table.SetError(err.Error(), nil)
				}
			}

		}
	} else if command == commands.SetValue {
		if table.ReadOnly {
			table.SetError("Cannot modify data: Connection is in read-only mode", nil)
			return nil
		}
		if table.Editor == nil {
			table.SetIsEditing(true)
			table.SetInputCapture(nil)

			cell := table.GetCell(selectedRowIndex, selectedColumnIndex)
			x, y, _ := table.cellPosition(cell)

			list := NewSetValueList(table.DBDriver.GetProvider())

			list.OnFinish(func(selection models.CellValueType, value string) {
				table.FinishSettingValue()

				if selection >= 0 {
					err := table.AppendNewChange(models.DMLUpdateType, selectedRowIndex, selectedColumnIndex, models.CellValue{Type: selection, Value: value, Column: table.GetColumnNameByIndex(selectedColumnIndex)})
					if err != nil {
						table.SetError(err.Error(), nil)
					}
				}
			})

			list.Show(x, y, 30)
		}
	} else if command == commands.ToggleSidebar {
		if table.Editor == nil {
			table.ShowSidebar(!table.GetShowSidebar())
		}
	} else if command == commands.FocusSidebar {
		if table.GetShowSidebar() {
			App.SetFocus(table.Sidebar)
		}
	} else if command == commands.OpenInspector {
		table.openInspector(selectedRowIndex, selectedColumnIndex)
		return nil
	} else if command == commands.OpenProfile {
		if table.Menu == nil || table.Menu.GetSelectedOption() == 1 {
			table.openColumnProfile(selectedColumnIndex)
		}

		return nil
	} else if command == commands.OpenPlan {
		table.openPlanTree()
		return nil
	} else if command == commands.SnapshotTake {
		table.takeSnapshot()
		return nil
	} else if command == commands.SnapshotCompare {
		table.openComparison()
		return nil
	} else if command == commands.ShowRowJSONViewer {
		table.handleShowJSONViewer(commands.ShowRowJSONViewer)
		return nil
	} else if command == commands.ShowCellJSONViewer {
		table.handleShowJSONViewer(commands.ShowCellJSONViewer)
		return nil
	} else if command == commands.ForeignKeyJump || event.Key() == tcell.KeyEnter {
		if table.handleForeignKeyEnter(selectedRowIndex, selectedColumnIndex) {
			return nil
		}
		if event.Key() == tcell.KeyEnter && app.App.Config().EnterOpensJSONViewer {
			table.handleShowJSONViewer(commands.ShowCellJSONViewer)
			return nil
		}
	} else if command == commands.ReverseForeignKeyJump {
		table.handleReverseForeignKeyJump(selectedRowIndex)
		return nil
	} else if command == commands.ColumnRange {
		if table.state.colRangeActive {
			table.cancelColumnRange()
		} else if selectedRowIndex > 0 {
			table.startColumnRange(selectedRowIndex, selectedColumnIndex)
		}
		return nil
	} else if command == commands.Analyze {
		table.openAnalyze(table.analyzedQuery())
		return nil
	} else if command == commands.PreviewData {
		table.handlePreviewData()
		return nil
	} else if command == commands.UpdateQuery {
		table.openUpdateQuery(selectedRowIndex, selectedColumnIndex)
		return nil
	} else if command == commands.DeleteQuery {
		table.openDeleteQuery(selectedRowIndex)
		return nil
	} else if command == commands.RowRange {
		if table.state.rangeAnchor != 0 {
			table.cancelRowRange()
		} else if selectedRowIndex > 0 {
			table.state.rangeAnchor = selectedRowIndex
			table.previewRowRange(selectedRowIndex)
		}
		return nil
	} else if command == commands.RowSelect {
		if table.state.rangeAnchor != 0 {
			start, end := table.state.rangeAnchor, table.state.rangeEnd
			table.cancelRowRange()
			table.markRowRange(start, end)
		} else {
			table.toggleRowMark(selectedRowIndex)
		}
		return nil
	} else if command == commands.CopyRowsAs {
		table.showCopyRowsAs(selectedRowIndex, selectedColumnIndex, false)
		return nil
	} else if command == commands.Copy {
		clipboard := lib.NewClipboard()

		if table.state.colRangeActive {
			if err := clipboard.Write(table.columnRangeToText(selectedRowIndex, selectedColumnIndex)); err != nil {
				table.SetError(err.Error(), nil)
			}
			table.cancelColumnRange()
		} else if table.Page != nil && selectedRowIndex > 0 {
			// y waits for the key that says what to copy: w the cell, y the rows.
			table.beginYank()
			return nil
		} else {
			selectedCell := table.GetCell(selectedRowIndex, selectedColumnIndex)
			if selectedCell != nil {
				if err := clipboard.Write(cellText(selectedCell)); err != nil {
					table.SetError(err.Error(), nil)
				}
			}
		}
	} else if command == commands.OpenCellInExternalEditor {
		if table.ReadOnly {
			table.SetError("Cannot modify data: Connection is in read-only mode", nil)
			return nil
		}
		if table.Editor == nil && (runtime.GOOS == "linux" || runtime.GOOS == "darwin") {
			selectedCell := table.GetCell(selectedRowIndex, selectedColumnIndex)
			if selectedCell != nil {
				originalText := cellText(selectedCell)
				var newText string
				app.App.Suspend(func() {
					newText = openCellInExternalEditor(originalText)
				})
				// Strip trailing newline that editors typically add
				newText = strings.TrimSuffix(newText, "\n")
				if newText != originalText {
					selectedCell.SetText(escapeText(newText))
					columnName := table.GetColumnNameByIndex(selectedColumnIndex)
					err := table.AppendNewChange(models.DMLUpdateType, selectedRowIndex, selectedColumnIndex, models.CellValue{
						Type:             models.String,
						Value:            newText,
						Column:           columnName,
						TableColumnIndex: selectedColumnIndex,
						TableRowIndex:    selectedRowIndex,
					})
					if err != nil {
						table.SetError(err.Error(), nil)
					}
					if table.GetShowSidebar() {
						table.UpdateSidebar()
					}
				}
			}
		}
		return nil
	} else if command == commands.ExportCSV {
		table.showCSVExportModal()
		return nil
	}

	// K sorts ascending, except on a foreign key that has a value, where it
	// shows the row that the key points to (the other keys that sort stay).
	if command == commands.SortAsc && event.Key() == tcell.KeyRune && event.Rune() == 'K' &&
		table.peekForeignKeyAt(selectedRowIndex, selectedColumnIndex) {
		return nil
	}

	if len(table.GetRecords()) > 0 && (command == commands.SortDesc || command == commands.SortAsc) {
		direction := sortAscending
		if command == commands.SortDesc {
			direction = sortDescending
		}

		switch {
		case table.Editor != nil:
			// The rows of a result that is still coming are not all there:
			// sorting them would put the rows that follow out of order.
			if table.editorQueryActive() {
				table.SetQueryStatus("Sorting waits until the query has finished")

				return event
			}

			// The result of a query has no table to ask for a sorted page.
			table.sortResults(selectedColumnIndex, direction)
		case table.GetTableName() != "" && (table.Menu == nil || table.Menu.GetSelectedOption() == 1):
			table.Pagination.SetOffset(0)
			table.SetSortedBy(table.GetColumnNameByIndex(selectedColumnIndex), direction)
		}
	}

	return event
}

// isPlanResult tells whether the results on the screen are the plan of a query.
func (table *ResultsTable) isPlanResult() bool {
	return table.Editor != nil && leadingQueryVerb(table.state.lastEditorQuery) == "EXPLAIN"
}

// handlePreviewData shows the data as something to read. The plan of a query is
// drawn as a tree. Rows (the one of the cursor, the selected, the marked) become
// Markdown. y copies what is shown.
func (table *ResultsTable) handlePreviewData() {
	records := table.GetRecords()

	// The plan of PostgreSQL as JSON is a tree to look at, not text to preview.
	if parsed, raw, ok := planFromRecords(records); ok {
		table.showPlan(parsed, raw)

		return
	}

	if table.isPlanResult() {
		style := previewPlanStyle()

		if colored, ok := planPreview(records, style); ok {
			plain, _ := planPreview(records, plainPlanStyle)
			table.previewViewer.Show("plan", strings.TrimRight(plain, "\n"), colored, false, table)

			return
		}
	}

	selectedRow, selectedCol := table.GetSelection()
	if selectedRow <= 0 || len(records) == 0 {
		return
	}

	rows := table.selectedRowsForJSON(selectedRow)

	// The cells that were selected sideways (v) are the ones to show.
	columns := make([]int, 0, table.GetColumnCount())

	if table.state.colRangeActive {
		columns = table.selectedColumns(selectedCol)
		rows = []int{selectedRow}
	} else {
		for i := 0; i < table.GetColumnCount(); i++ {
			columns = append(columns, i)
		}
	}

	headers := make([]string, 0, len(columns))
	for _, column := range columns {
		headers = append(headers, table.GetColumnNameByIndex(column))
	}

	values := make([][]string, 0, len(rows))

	for _, row := range rows {
		cells := make([]string, 0, len(columns))
		for _, column := range columns {
			cells = append(cells, table.getRawCellValue(row, column))
		}

		values = append(values, cells)
	}

	markdown := rowsMarkdown(table.GetTableName(), headers, values, rows)
	title := table.GetTableName()
	table.previewViewer.ShowFitted("rows", strings.TrimRight(markdown, "\n"), func(width int) string {
		return rowsView(title, headers, values, rows, width)
	}, true, table)
}

func (table *ResultsTable) handleShowJSONViewer(command commands.Command) {
	selectedRow, selectedCol := table.GetSelection()
	if selectedRow == 0 { // It's the header
		return
	}

	// is an inserted row, do not show json viewer
	isAnInsertedRow, _ := table.isAnInsertedRow(selectedRow)
	if isAnInsertedRow {
		return
	}

	rows := table.selectedRowsForJSON(selectedRow)

	// The cells that were selected sideways (v) are the ones to show.
	var columns []int

	switch {
	case table.state.colRangeActive:
		columns = table.selectedColumns(selectedCol)
		rows = []int{selectedRow}
	case command == commands.ShowCellJSONViewer:
		columns = []int{selectedCol}
	default:
		for i := 0; i < table.GetColumnCount(); i++ {
			columns = append(columns, i)
		}
	}

	data := make([]jsonRecord, 0, len(rows))
	known := table.inspectorColumns()

	for _, row := range rows {
		data = append(data, jsonRecordOf(table.inspectorRowOf(known, row, columns)))
	}

	table.jsonViewer.ShowRecords(data, table)
}

// selectedRowsForJSON is the rows that the JSON viewer shows: the rows of the
// selection (V), the marked rows, or else the row of the cursor. The inserted
// rows have no data yet and are left out.
func (table *ResultsTable) selectedRowsForJSON(cursor int) []int {
	picked := map[int]bool{}

	if table.state.rangeAnchor != 0 {
		start, end := table.state.rangeAnchor, table.state.rangeEnd
		if start > end {
			start, end = end, start
		}

		for row := start; row <= end; row++ {
			picked[row] = true
		}
	}

	for row := range table.state.markedRows {
		picked[row] = true
	}

	if len(picked) == 0 {
		picked[cursor] = true
	}

	rows := make([]int, 0, len(picked))

	for row := range picked {
		if row <= 0 || row >= table.GetRowCount() {
			continue
		}

		if inserted, _ := table.isAnInsertedRow(row); inserted {
			continue
		}

		rows = append(rows, row)
	}

	slices.Sort(rows)

	if len(rows) == 0 {
		return []int{cursor}
	}

	return rows
}
