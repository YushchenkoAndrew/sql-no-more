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
func (table *ResultsTable) previewRowRange(end int) {
	if table.state.rangeAnchor == 0 || end <= 0 || end >= table.GetRowCount() {
		return
	}
	table.restoreRowRangeCells()
	table.state.rangeEnd = end
	table.state.rangeCells = map[int][]rowCellPresentation{}
	start := table.state.rangeAnchor
	if start > end {
		start, end = end, start
	}
	for row := start; row <= end; row++ {
		original := make([]rowCellPresentation, table.GetColumnCount())
		for col := range original {
			cell := table.GetCell(row, col)
			original[col] = rowCellPresentation{cell.Style, cell.BackgroundColor, cell.Transparent}
		}
		table.state.rangeCells[row] = original
		table.SetRowColor(row, app.Styles.TableMarkedColor)
	}
}

func (table *ResultsTable) restoreRowRangeCells() {
	for row, originals := range table.state.rangeCells {
		for col, original := range originals {
			if cell := table.GetCell(row, col); cell != nil {
				cell.Style = original.style
				cell.BackgroundColor = original.background
				cell.Transparent = original.transparent
			}
		}
	}
	table.state.rangeCells = nil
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

	for _, rowIndex := range table.GetMarkedRowIndexes() {
		if rowIndex <= 0 || rowIndex >= rowCount {
			continue
		}

		if wroteRow {
			_ = builder.WriteByte('\n')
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
