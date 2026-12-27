// Which row a pending change is for. A change is tied to the values that
// identify its row as they were read, not to the place of the row on the screen:
// another page, sort or filter puts another row in the same place.

package components

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/internal/cellmark"
	"github.com/jorgerojas26/lazysql/models"
)

// rowKey is the text of the values that identify a row. NULL and the text
// "NULL" are different keys.
func rowKey(info []models.PrimaryKeyInfo) string {
	var key strings.Builder

	for _, column := range info {
		key.WriteString(strconv.Quote(column.Name))

		if column.Value == nil {
			key.WriteString("=NULL,")
		} else {
			key.WriteString("=" + strconv.Quote(fmt.Sprint(column.Value)) + ",")
		}
	}

	return key.String()
}

// rowsByKey are the rows of the page under the values that identify them. Two
// rows under one key cannot be told apart.
func (table *ResultsTable) rowsByKey() map[string][]int {
	rows := map[string][]int{}

	for row := 1; row < len(table.GetRecords()); row++ {
		key := rowKey(table.GetPrimaryKeyValue(row))
		rows[key] = append(rows[key], row)
	}

	return rows
}

// pendingChange is the place in the list of the waiting change of that type for
// the row of that identity in the table that is shown, or -1.
func (table *ResultsTable) pendingChange(changeType models.DMLType, info []models.PrimaryKeyInfo) int {
	database, name, key := table.GetDatabaseName(), table.GetTableName(), rowKey(info)

	return slices.IndexFunc(*table.state.listOfDBChanges, func(change models.DBDMLChange) bool {
		return change.Type == changeType && change.Database == database && change.Table == name &&
			rowKey(change.PrimaryKeyInfo) == key
	})
}

func (table *ResultsTable) removePendingChange(index int) {
	*table.state.listOfDBChanges = slices.Delete(*table.state.listOfDBChanges, index, index+1)
}

// restoreCell draws a cell as the database returned it.
func (table *ResultsTable) restoreCell(row, col int) {
	records := table.GetRecords()
	if row <= 0 || row >= len(records) || col < 0 || col >= len(records[row]) {
		return
	}

	old := table.GetCell(row, col)
	face := faceOf(records[row][col], false)

	cell := tview.NewTableCell(face.text)
	cell.SetTextColor(app.Styles.PrimaryTextColor)

	if face.reference != "" {
		cell.SetReference(face.reference)
		styleCell(cell, face.kind, table.state.selectionQuiet)
	}

	cell.SetMaxWidth(old.MaxWidth)
	cell.SetAlign(old.Align)
	table.SetCell(row, col, cell)
}

// sameAsRead says that the new value of a cell is what the database returned.
func sameAsRead(stored string, value models.CellValue) bool {
	text, kind := cellmark.Decode(stored)

	switch value.Type {
	case models.String:
		return (kind == cellmark.Value || kind == cellmark.IsEmpty) && value.Value == text
	case models.Null:
		return kind == cellmark.IsNull
	case models.Empty:
		return kind == cellmark.IsEmpty
	}

	return false
}

// valuesToDuplicate are the values of a row for a copy of it: NULL stays NULL,
// whether it was read, is waiting to be written or belongs to a new row.
func (table *ResultsTable) valuesToDuplicate(row int) map[string]models.CellValue {
	values := map[string]models.CellValue{}

	if inserted, index := table.isAnInsertedRow(row); inserted {
		for _, value := range (*table.state.listOfDBChanges)[index].Values {
			values[value.Column] = value
		}

		return values
	}

	records := table.GetRecords()
	if row <= 0 || row >= len(records) {
		return values
	}

	for col, column := range records[0] {
		if col >= len(records[row]) {
			break
		}

		text, kind := cellmark.Decode(records[row][col])
		value := models.CellValue{Type: models.String, Column: column, Value: text}

		switch kind {
		case cellmark.IsNull:
			value.Type, value.Value = models.Null, "NULL"
		case cellmark.IsEmpty:
			value.Type, value.Value = models.Empty, ""
		}

		values[column] = value
	}

	for _, value := range table.pendingEditsOfRow(row) {
		values[value.Column] = value
	}

	return values
}
