package components

import (
	"strings"

	"github.com/rivo/tview"
)

// sizeColumns gives the columns of rows their widths, before the cells of
// rows[first:] are made. The first rows of a result start the sizing; the rows
// that follow (first > 0) can only make a column wider, and then the cells of
// the rows that are shown are told the new width.
//
// The same rows shown again (sorted, searched, or seen after a visit to the
// metadata) keep the widths they had; a new result (see SetRecords) or one
// with another header begins again.
func (table *ResultsTable) sizeColumns(rows [][]string, first int) {
	if !autoColumnWidth() {
		table.sizer = nil

		return
	}

	if len(rows) == 0 || len(rows[0]) == 0 {
		return
	}

	if first == 0 {
		limit := cellMaxWidth()
		reserve := 0

		if table.Editor == nil {
			reserve = sortArrowWidth
		}

		if table.sizerStale || !table.sizer.matches(rows[0], limit, reserve) {
			table.sizer = newColumnSizer(rows[0], limit, reserve)
			table.applyColumnTypes()
			table.sizer.observe(rows, 1, measureCell)
		}

		table.sizerStale = false

		return
	}

	if table.sizer == nil {
		return
	}

	if grown := table.sizer.observe(rows, first, measureCell); len(grown) > 0 {
		table.widenColumns(grown, first)
	}
}

// widenColumns tells the cells of the first rows of the columns their new
// width.
func (table *ResultsTable) widenColumns(columns []int, rows int) {
	for _, column := range columns {
		width := table.sizer.width(column)

		for row := 0; row < rows; row++ {
			if cell := table.GetCell(row, column); cell != nil {
				cell.SetMaxWidth(width)
			}
		}
	}
}

// applyColumnTypes tells the sizer the types of the columns of the table, when
// the table has them (the metadata of a table, not the result of a query).
// They come after the rows when the metadata is slower, and then they can only
// make a column wider.
func (table *ResultsTable) applyColumnTypes() {
	if table.sizer == nil || table.state == nil {
		return
	}

	// What the driver said about the columns of this result is better than
	// what the metadata of a table says by name: it is about these columns, a
	// query that joins two tables included.
	if types := sizerTypesFor(columnInfoFor(table.state.columnInfo, table.sizer.names)); types != nil {
		if grown := table.sizer.setTypesByPosition(types); len(grown) > 0 {
			table.widenColumns(grown, table.GetRowCount())
		}

		return
	}

	if table.Editor != nil {
		return
	}

	if table.Menu != nil && table.Menu.GetSelectedOption() != 1 {
		return
	}

	// The first row holds the names of the fields; a row is a column of the
	// table: its name, then its type.
	var byName map[string]columnType

	for i, column := range table.state.columns {
		if i == 0 || len(column) < 2 {
			continue
		}

		if byName == nil {
			byName = make(map[string]columnType, len(table.state.columns))
		}

		byName[column[0]] = parseColumnType(column[1])
	}

	if byName == nil {
		return
	}

	if grown := table.sizer.setTypes(byName); len(grown) > 0 {
		table.widenColumns(grown, table.GetRowCount())
	}
}

// paddedHeader is the header cell as it is drawn: as wide as its column, so
// that the column is that wide whichever rows are on the screen (tview takes the
// width of a column from the widest cell that it draws, and the header is
// always one of them). It is a copy, kept for the frame like the other copies
// of the cells, so the header cell itself keeps its text.
func (content *visibleColumnContent) paddedHeader(cell *tview.TableCell, column int) *tview.TableCell {
	if cell == nil || content.widthOf == nil {
		return cell
	}

	width := content.widthOf(column)
	if width <= 0 {
		return cell
	}

	if padded, ok := content.padded[cell]; ok {
		return padded
	}

	missing := width - displayWidth(cell.Text)
	if missing <= 0 {
		return cell
	}

	if content.padded == nil {
		content.padded = map[*tview.TableCell]*tview.TableCell{}
	}

	padded := *cell
	padded.Text += strings.Repeat(" ", missing)
	content.padded[cell] = &padded

	return &padded
}
