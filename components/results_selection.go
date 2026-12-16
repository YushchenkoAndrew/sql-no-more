// Selecting in the results: the cells selected sideways in a row and the rows that are marked. Moved out of results_table.go unchanged.

package components

import (
	"slices"
	"strings"

	"github.com/jorgerojas26/lazysql/app"
)

// startColumnRange begins selecting cells sideways in a row.
func (table *ResultsTable) startColumnRange(row, col int) {
	table.state.colRangeActive = true
	table.state.colRangeAnchor = col
	table.state.colRangeRow = row
	table.previewColumnRange(row, col)
}

// previewColumnRange paints the cells between the anchor and the cursor. The
// selection belongs to one row: leaving the row ends it.
func (table *ResultsTable) previewColumnRange(row, col int) {
	if !table.state.colRangeActive {
		return
	}

	if row != table.state.colRangeRow {
		table.cancelColumnRange()
		return
	}

	table.restoreColumnRangeCells()
	table.state.colRangeCells = map[int]rowCellPresentation{}

	start, end := table.state.colRangeAnchor, col
	if start > end {
		start, end = end, start
	}

	for c := start; c <= end && c < table.GetColumnCount(); c++ {
		cell := table.GetCell(row, c)
		if cell == nil {
			continue
		}

		table.state.colRangeCells[c] = rowCellPresentation{cell.Style, cell.BackgroundColor, cell.Transparent}
		cell.SetBackgroundColor(app.Styles.TableMarkedColor)
	}
}

func (table *ResultsTable) restoreColumnRangeCells() {
	for col, original := range table.state.colRangeCells {
		if cell := table.GetCell(table.state.colRangeRow, col); cell != nil {
			cell.Style = original.style
			cell.BackgroundColor = original.background
			cell.Transparent = original.transparent
		}
	}
	table.state.colRangeCells = nil
}

func (table *ResultsTable) cancelColumnRange() {
	table.restoreColumnRangeCells()
	table.state.colRangeActive = false
}

// selectedColumns is the columns that commands act on in the cursor's row:
// the sideways selection when there is one, otherwise the cursor's column.
func (table *ResultsTable) selectedColumns(col int) []int {
	if !table.state.colRangeActive {
		return []int{col}
	}

	start, end := table.state.colRangeAnchor, col
	if start > end {
		start, end = end, start
	}

	columns := make([]int, 0, end-start+1)
	for c := start; c <= end && c < table.GetColumnCount(); c++ {
		columns = append(columns, c)
	}

	return columns
}

// columnRangeToText renders the sideways selection as tab separated values.
func (table *ResultsTable) columnRangeToText(row, col int) string {
	values := []string{}
	for _, c := range table.selectedColumns(col) {
		values = append(values, table.getRawCellValue(row, c))
	}

	return strings.Join(values, "\t")
}

// toggleRowMark adds or removes a row from the selection used by Copy.
// The header row (index 0) can never be marked.
func (table *ResultsTable) toggleRowMark(rowIndex int) {
	if rowIndex <= 0 || rowIndex >= table.GetRowCount() {
		return
	}

	if table.state.markedRows == nil {
		table.state.markedRows = map[int]bool{}
	}

	if table.state.markedRows[rowIndex] {
		delete(table.state.markedRows, rowIndex)
		table.SetRowColor(rowIndex, app.Styles.PrimitiveBackgroundColor)
		// Restore any change/delete highlighting the row had before it was marked.
		table.colorChangedCells()
	} else {
		table.state.markedRows[rowIndex] = true
		table.SetRowColor(rowIndex, app.Styles.TableMarkedColor)
	}
}

// markRowRange adds both endpoints and every row between them without removing
// marks outside the range.
func (table *ResultsTable) markRowRange(start, end int) {
	if start > end {
		start, end = end, start
	}
	for row := max(start, 1); row <= end && row < table.GetRowCount(); row++ {
		if !table.state.markedRows[row] {
			table.toggleRowMark(row)
		}
	}
}

// previewRowRange highlights the inclusive visual range without changing the
// individually marked rows. Remember original styles and transparency so Esc
// restores normal, updated, deleted and inserted cells exactly.
//
// It is called for every move of the cursor while a range is on, so it only does
// the rows that enter the range and the rows that leave it: the ones that stay
// are already highlighted, and with a range of thousands of rows doing all of
// them again for each key made the keys slower the longer the range was.
func (table *ResultsTable) previewRowRange(end int) {
	if table.state.rangeAnchor == 0 || end <= 0 || end >= table.GetRowCount() {
		return
	}

	table.state.rangeEnd = end

	start := table.state.rangeAnchor
	if start > end {
		start, end = end, start
	}

	covered := table.state.rangeCells != nil
	coveredFrom, coveredTo := table.state.rangeFrom, table.state.rangeTo

	if !covered {
		table.state.rangeCells = map[int][]rowCellPresentation{}
		coveredFrom, coveredTo = 1, 0
	}

	// The rows that were highlighted and are not in the range any more.
	for row := coveredFrom; row <= min(coveredTo, start-1); row++ {
		table.restoreRangeRow(row)
	}

	for row := max(coveredFrom, end+1); row <= coveredTo; row++ {
		table.restoreRangeRow(row)
	}

	// The rows that were not highlighted and are in the range now.
	for row := start; row <= end; row++ {
		if row >= coveredFrom && row <= coveredTo {
			// Already highlighted: go to the rows after them.
			row = coveredTo

			continue
		}

		original := make([]rowCellPresentation, table.GetColumnCount())
		for col := range original {
			cell := table.GetCell(row, col)
			original[col] = rowCellPresentation{cell.Style, cell.BackgroundColor, cell.Transparent}
		}

		table.state.rangeCells[row] = original
		table.SetRowColor(row, app.Styles.TableMarkedColor)
	}

	table.state.rangeFrom, table.state.rangeTo = start, end
}

// restoreRangeRow puts the cells of a row of the range back as they were.
func (table *ResultsTable) restoreRangeRow(row int) {
	for col, original := range table.state.rangeCells[row] {
		if cell := table.GetCell(row, col); cell != nil {
			cell.Style = original.style
			cell.BackgroundColor = original.background
			cell.Transparent = original.transparent
		}
	}

	delete(table.state.rangeCells, row)
}

func (table *ResultsTable) restoreRowRangeCells() {
	for row := range table.state.rangeCells {
		table.restoreRangeRow(row)
	}

	table.state.rangeCells = nil
	table.state.rangeFrom, table.state.rangeTo = 0, 0
}

func (table *ResultsTable) cancelRowRange() {
	table.restoreRowRangeCells()
	table.state.rangeAnchor = 0
	table.state.rangeEnd = 0
}

// clearRowMarks drops every marked row and visual range on rebuild.
func (table *ResultsTable) clearRowMarks() {
	table.cancelRowRange()
	table.cancelColumnRange()
	table.state.markedRows = map[int]bool{}
}

// GetMarkedRowIndexes returns the marked row indexes ordered from top to bottom.
func (table *ResultsTable) GetMarkedRowIndexes() []int {
	indexes := make([]int, 0, len(table.state.markedRows))
	for rowIndex := range table.state.markedRows {
		indexes = append(indexes, rowIndex)
	}
	slices.Sort(indexes)
	return indexes
}

// markedRowsToText renders the marked rows as tab separated values, one row
// per line, ordered from top to bottom. Out of range indexes are skipped so a
// stale mark can never cause a panic.
func (table *ResultsTable) markedRowsToText() string {
	columnCount := table.GetColumnCount()
	rowCount := table.GetRowCount()

	var builder strings.Builder
	wroteRow := false

	indexes := table.GetMarkedRowIndexes()

	for _, rowIndex := range indexes {
		if rowIndex <= 0 || rowIndex >= rowCount {
			continue
		}

		if wroteRow {
			_ = builder.WriteByte('\n')
		} else if len(indexes) > 1 {
			// Making room for what the text is likely to be, once, costs less than
			// growing it again and again as the rows are written.
			builder.Grow(columnCount * 16 * len(indexes))
		}

		for columnIndex := 0; columnIndex < columnCount; columnIndex++ {
			if columnIndex > 0 {
				_ = builder.WriteByte('\t')
			}
			_, _ = builder.WriteString(table.getRawCellValue(rowIndex, columnIndex))
		}

		wroteRow = true
	}

	return builder.String()
}
