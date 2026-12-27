// The changes that wait to be applied: edited cells, inserted, duplicated and deleted rows, and how they are drawn. Moved out of results_table.go unchanged.

package components

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/google/uuid"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/internal/telemetry"
	"github.com/jorgerojas26/lazysql/models"
)

func (table *ResultsTable) AddInsertedRows() {
	inserts := make([]models.DBDMLChange, 0)

	for _, change := range *table.state.listOfDBChanges {
		if change.Type == models.DMLInsertType && change.Database == table.GetDatabaseName() && change.Table == table.GetTableName() {
			inserts = append(inserts, change)
		}
	}

	rows := make([][]models.CellValue, len(inserts))
	for i, insert := range inserts {
		rows[i] = insert.Values
	}

	rowCount := table.GetRowCount()
	for i, row := range rows {
		rowIndex := rowCount + i

		for j, cell := range row {
			tableCell := tview.NewTableCell(escapeText(cell.Value.(string)))
			tableCell.SetMaxWidth(table.cellLimit(j))
			tableCell.SetReference(inserts[i].PrimaryKeyInfo[0].Value)

			tableCell.SetTextColor(app.Styles.PrimaryTextColor)
			tableCell.SetBackgroundColor(app.Styles.TableInsertColor)

			table.SetCell(rowIndex, j, tableCell)
		}
	}
}

func (table *ResultsTable) AppendNewRow(cells []models.CellValue, index int, UUID string) {
	for i, cell := range cells {
		tableCell := tview.NewTableCell(escapeText(cell.Value.(string)))
		tableCell.SetMaxWidth(table.cellLimit(i))
		// Appended rows have a reference to the row UUID so we can identify them later
		// Also, rows that have columns marked to be UPDATED will have a reference to the type of the new value (NULL, EMPTY, DEFAULT)
		// So, the cell reference will be used to determine if the row/column is an inserted row or if it's an UPDATED row
		// there might be a better way to do this, but it works for now
		tableCell.SetReference(UUID)
		tableCell.SetTextColor(app.Styles.PrimaryTextColor)
		tableCell.SetBackgroundColor(app.Styles.TableInsertColor)

		switch cell.Type {
		case models.Null, models.Empty, models.Default:
			tableCell.SetText(strings.Replace(cell.Value.(string), "&", "", 1))
			tableCell.SetStyle(table.GetItalicStyle())
			// tableCell.SetText("")

			tableCell.SetTextColor(app.Styles.InverseTextColor)
		}

		tableCell.SetBackgroundColor(app.Styles.TableInsertColor)
		table.SetCell(index, i, tableCell)
	}

	table.Select(index, 0)
	App.ForceDraw()
}

func (table *ResultsTable) StartEditingCell(row int, col int, callback func(newValue string, row, col int)) {
	table.SetIsEditing(true)
	table.SetInputCapture(nil)

	cell := table.GetCell(row, col)
	inputField := tview.NewInputField()
	inputField.SetText(cellText(cell))
	inputField.SetFieldBackgroundColor(app.Styles.PrimaryTextColor)
	inputField.SetFieldTextColor(app.Styles.PrimitiveBackgroundColor)
	inputField.SetBorder(true)

	initialText := cell.Text

	inputField.SetDoneFunc(func(key tcell.Key) {
		table.SetIsEditing(false)
		currentValue := cellText(cell)
		newValue := inputField.GetText()
		columnName := table.GetCell(0, col).Text

		// Remove the sorting icon from the column name
		columnName = strings.ReplaceAll(columnName, " ▼", "")
		columnName = strings.ReplaceAll(columnName, " ▲", "")

		var appendErr error

		if key != tcell.KeyEscape {
			cell.SetText(escapeText(newValue))

			if currentValue != newValue {
				appendErr = table.AppendNewChange(models.DMLUpdateType, row, col, models.CellValue{Type: models.String, Value: newValue, Column: columnName, TableColumnIndex: col, TableRowIndex: row})
			}

			switch key {
			case tcell.KeyTab:
				nextEditableColumnIndex := table.adjacentVisibleColumn(col, 1)

				if nextEditableColumnIndex >= 0 {
					table.Select(row, nextEditableColumnIndex)

					table.StartEditingCell(row, nextEditableColumnIndex, callback)

				}
			case tcell.KeyBacktab:
				nextEditableColumnIndex := table.adjacentVisibleColumn(col, -1)

				if nextEditableColumnIndex >= 0 {
					table.Select(row, nextEditableColumnIndex)

					table.StartEditingCell(row, nextEditableColumnIndex, callback)

				}
			}

		}

		if key == tcell.KeyEnter || key == tcell.KeyEscape {
			if appendErr != nil {
				cell.Text = initialText
			}

			table.SetInputCapture(table.tableInputCapture)
			table.Page.RemovePage(pageNameTableEditCell)

			if appendErr != nil {
				table.SetError(appendErr.Error(), nil)
			} else {
				App.SetFocus(table)
			}
		}

		if callback != nil {
			callback(newValue, row, col)
		}
	})

	x, y, width := table.cellPosition(cell)
	inputField.SetRect(x-1, y-1, width+3, 3)
	table.Page.AddPage(pageNameTableEditCell, inputField, false, true)
	App.SetFocus(inputField)
}

func (table *ResultsTable) CheckIfRowIsInserted(rowID string) bool {
	for _, dmlChange := range *table.state.listOfDBChanges {
		if dmlChange.Type == models.DMLInsertType && dmlChange.PrimaryKeyInfo[0].Value == rowID {
			return true
		}
	}

	return false
}

func (table *ResultsTable) MutateInsertedRowCell(rowID string, newValue models.CellValue) {
	for i, dmlChange := range *table.state.listOfDBChanges {
		if dmlChange.PrimaryKeyInfo[0].Value == rowID && dmlChange.Type == models.DMLInsertType {
			for j, v := range dmlChange.Values {
				if v.Column == newValue.Column {
					(*table.state.listOfDBChanges)[i].Values[j] = newValue
					break
				}
			}
		}
	}
}

// AppendNewChange records an edit of a cell or the deletion of a row. A row has
// at most one update, with a value for each edited column, or one delete. When
// the change is refused, the cell shows what it showed in the database.
func (table *ResultsTable) AppendNewChange(changeType models.DMLType, rowIndex int, colIndex int, value models.CellValue) error {
	value.TableRowIndex, value.TableColumnIndex = rowIndex, colIndex

	// The cells of a new row refer to the id of its insert.
	if inserted, _ := table.isAnInsertedRow(rowIndex); inserted {
		if changeType == models.DMLUpdateType {
			tableCell := table.GetCell(rowIndex, colIndex)
			switch value.Type {
			case models.Null, models.Empty, models.Default:
				tableCell.SetText(value.Value.(string))
				tableCell.SetStyle(tcell.StyleDefault.Italic(true))
			}
			table.MutateInsertedRowCell(table.GetCell(rowIndex, 0).GetReference().(string), value)
		}
		return nil
	}

	err := table.appendRowChange(changeType, rowIndex, colIndex, value)
	if err != nil && changeType == models.DMLUpdateType {
		table.restoreCell(rowIndex, colIndex)
	}

	return err
}

func (table *ResultsTable) appendRowChange(changeType models.DMLType, rowIndex, colIndex int, value models.CellValue) error {
	if table.DBDriver != nil && table.DBDriver.GetProvider() == drivers.DriverClickHouse {
		return errors.New("ClickHouse cannot confirm that only one row would change: write the ALTER TABLE statement in the SQL editor")
	}

	info := table.GetPrimaryKeyValue(rowIndex)
	if len(info) == 0 {
		return fmt.Errorf("primary key not found for row %d", rowIndex)
	}

	if len(table.rowsByKey()[rowKey(info)]) > 1 {
		return errors.New("this row is the same as another row, and the table has no key to tell them apart")
	}

	deleted := table.pendingChange(models.DMLDeleteType, info)
	updated := table.pendingChange(models.DMLUpdateType, info)

	change := models.DBDMLChange{
		Type:           changeType,
		Database:       table.GetDatabaseName(),
		Table:          table.GetTableName(),
		Values:         []models.CellValue{value},
		PrimaryKeyInfo: info,
	}

	if changeType == models.DMLDeleteType {
		if deleted >= 0 {
			table.removePendingChange(deleted)
			table.SetRowColor(rowIndex, app.Styles.PrimitiveBackgroundColor)
			return nil
		}
		// The row goes, so what waited to be written into it goes too.
		if updated >= 0 {
			for _, edit := range (*table.state.listOfDBChanges)[updated].Values {
				table.restoreCell(rowIndex, edit.TableColumnIndex)
			}
			table.removePendingChange(updated)
		}
		table.SetRowColor(rowIndex, app.Styles.TableDeleteColor)
		usage.Feature(telemetry.RowDelete)
		*table.state.listOfDBChanges = append(*table.state.listOfDBChanges, change)
		return nil
	}

	if deleted >= 0 {
		return errors.New("this row is marked to be deleted")
	}

	valueIndex := -1
	if updated >= 0 {
		valueIndex = slices.IndexFunc((*table.state.listOfDBChanges)[updated].Values, func(v models.CellValue) bool {
			return v.Column == value.Column
		})
	}

	records := table.GetRecords()
	if colIndex >= 0 && colIndex < len(records[rowIndex]) && sameAsRead(records[rowIndex][colIndex], value) {
		if valueIndex >= 0 {
			values := &(*table.state.listOfDBChanges)[updated].Values
			*values = slices.Delete(*values, valueIndex, valueIndex+1)
			if len(*values) == 0 {
				table.removePendingChange(updated)
			}
		}
		table.restoreCell(rowIndex, colIndex)
		return nil
	}

	tableCell := table.GetCell(rowIndex, colIndex)
	switch value.Type {
	case models.Null, models.Empty, models.Default:
		tableCell.SetText(value.Value.(string))
		tableCell.SetStyle(tcell.StyleDefault.Italic(true))
		tableCell.SetReference(value.Value.(string) + "&")
	default:
		tableCell.SetReference(nil)
		tableCell.SetStyle(tcell.StyleDefault.Background(app.Styles.TableChangeColor))
	}
	table.SetCellColor(rowIndex, colIndex, app.Styles.TableChangeColor)

	switch {
	case updated < 0:
		usage.Feature(telemetry.RowUpdate)
		*table.state.listOfDBChanges = append(*table.state.listOfDBChanges, change)
	case valueIndex < 0:
		(*table.state.listOfDBChanges)[updated].Values = append((*table.state.listOfDBChanges)[updated].Values, value)
	default:
		(*table.state.listOfDBChanges)[updated].Values[valueIndex] = value
	}

	return nil
}

// GetPrimaryKeyValue is what identifies the row of the page: the values of its
// primary key, or of every column when there is no key (see primaryKeyInfo).
func (table *ResultsTable) GetPrimaryKeyValue(rowIndex int) []models.PrimaryKeyInfo {
	records := table.GetRecords()
	if rowIndex <= 0 || rowIndex >= len(records) {
		return []models.PrimaryKeyInfo{}
	}

	return primaryKeyInfo(records[0], records[rowIndex], table.GetPrimaryKeyColumnNames())
}

func (table *ResultsTable) SetRowColor(rowIndex int, color tcell.Color) {
	for i := 0; i < table.GetColumnCount(); i++ {
		table.GetCell(rowIndex, i).SetBackgroundColor(color)
	}
}

func (table *ResultsTable) SetCellColor(rowIndex int, colIndex int, color tcell.Color) {
	table.GetCell(rowIndex, colIndex).SetBackgroundColor(color)
}

func (table *ResultsTable) appendNewRow() {
	dbColumns := table.GetColumns()
	newRowTableIndex := table.GetRowCount()
	newRowUUID := uuid.New().String()
	newRow := make([]models.CellValue, len(dbColumns)-1)

	for i, column := range dbColumns {
		if i != 0 { // Skip the first row because they are the column names (e.x "Field", "Type", "Null", "Key", "Default", "Extra")
			newRow[i-1] = models.CellValue{Type: models.Default, Column: column[0], Value: "DEFAULT", TableRowIndex: newRowTableIndex, TableColumnIndex: i}
		}
	}

	newInsert := models.DBDMLChange{
		Type:           models.DMLInsertType,
		Database:       table.GetDatabaseName(),
		Table:          table.GetTableName(),
		Values:         newRow,
		PrimaryKeyInfo: []models.PrimaryKeyInfo{{Name: "", Value: newRowUUID}},
	}

	usage.Feature(telemetry.RowInsert)
	*table.state.listOfDBChanges = append(*table.state.listOfDBChanges, newInsert)

	table.AppendNewRow(newRow, newRowTableIndex, newRowUUID)

	_, firstVisibleColumn := table.GetSelection()
	table.StartEditingCell(newRowTableIndex, firstVisibleColumn, nil)
}

func (table *ResultsTable) duplicateRow() {
	row, _ := table.GetSelection()
	if row <= 0 { // ignorer l'en-tête
		return
	}

	dbColumns := table.GetColumns()
	// At the end, like any new row: a row in between would move the rows below
	// it away from their records.
	newRowTableIndex := table.GetRowCount()
	newRowUUID := uuid.New().String()
	newRow := make([]models.CellValue, len(dbColumns)-1)
	source := table.valuesToDuplicate(row)

	for i, column := range dbColumns {
		if i != 0 { // Skip the first row because they are the column names (e.x "Field", "Type", "Null", "Key", "Default", "Extra")
			value, found := source[column[0]]
			if !found {
				value = models.CellValue{Type: models.String, Value: cellText(table.GetCell(row, i-1))}
			}
			value.Column, value.TableRowIndex, value.TableColumnIndex = column[0], newRowTableIndex, i
			newRow[i-1] = value
		}
	}

	newInsert := models.DBDMLChange{
		Type:           models.DMLInsertType,
		Database:       table.GetDatabaseName(),
		Table:          table.GetTableName(),
		Values:         newRow,
		PrimaryKeyInfo: []models.PrimaryKeyInfo{{Name: "", Value: newRowUUID}},
	}

	usage.Feature(telemetry.RowInsert)
	*table.state.listOfDBChanges = append(*table.state.listOfDBChanges, newInsert)

	table.AppendNewRow(newRow, newRowTableIndex, newRowUUID)

	_, firstVisibleColumn := table.GetSelection()
	table.StartEditingCell(newRowTableIndex, firstVisibleColumn, nil)
}

func (table *ResultsTable) FinishSettingValue() {
	table.SetIsEditing(false)
	table.SetInputCapture(table.tableInputCapture)
	App.SetFocus(table)
}

// pendingEditsOfRow is the values of the updates that wait for the row.
func (table *ResultsTable) pendingEditsOfRow(row int) []models.CellValue {
	info := table.GetPrimaryKeyValue(row)
	if len(info) == 0 {
		return nil
	}

	index := table.pendingChange(models.DMLUpdateType, info)
	if index < 0 {
		return nil
	}

	return (*table.state.listOfDBChanges)[index].Values
}

func (table *ResultsTable) isAnInsertedRow(rowIndex int) (isAnInsertedRow bool, DBChangeIndex int) {
	reference, ok := table.GetCell(rowIndex, 0).GetReference().(string)
	if !ok || isMarkerReference(reference) {
		return false, -1
	}

	for i, change := range *table.state.listOfDBChanges {
		if change.Type == models.DMLInsertType && change.PrimaryKeyInfo[0].Value == reference {
			return true, i
		}
	}

	return false, -1
}

func (table *ResultsTable) colorChangedCells() {
	tableName := table.GetTableName()
	databaseName := table.GetDatabaseName()
	rows := table.rowsByKey()

	for _, dmlChange := range *table.state.listOfDBChanges {
		if dmlChange.Table != tableName || dmlChange.Database != databaseName || dmlChange.Type == models.DMLInsertType {
			continue
		}

		for _, row := range rows[rowKey(dmlChange.PrimaryKeyInfo)] {
			if dmlChange.Type == models.DMLDeleteType {
				table.SetRowColor(row, app.Styles.TableDeleteColor)
				continue
			}
			for _, value := range dmlChange.Values {
				table.SetCellColor(row, value.TableColumnIndex, app.Styles.TableChangeColor)
			}
		}
	}
}

// openCellInExternalEditor opens the user's preferred editor to edit a cell value.
// It should be called within app.Suspend() to ensure the TUI is properly restored.
func openCellInExternalEditor(currentText string) string {
	usage.Feature(telemetry.ExternalEditor)
	tmpFile, err := os.CreateTemp("", "lazysql-cell-*.txt")
	if err != nil {
		logger.Error("Failed to create temporary file", map[string]any{"error": err.Error()})
		return currentText
	}
	defer os.Remove(tmpFile.Name())

	if _, err := tmpFile.WriteString(currentText); err != nil {
		logger.Error("Failed to write to temporary file", map[string]any{"error": err.Error()})
		if closeErr := tmpFile.Close(); closeErr != nil {
			logger.Error("Failed to close temporary file", map[string]any{"error": closeErr.Error()})
		}
		return currentText
	}

	if err := tmpFile.Close(); err != nil {
		logger.Error("Failed to close temporary file", map[string]any{"error": err.Error()})
		return currentText
	}

	editorParts := getCellEditorParts()
	editorArgs := append(editorParts[1:], tmpFile.Name())

	cmd := exec.Command(editorParts[0], editorArgs...) //nolint:gosec // editor comes from trusted $EDITOR env var
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		logger.Error("Error executing editor", map[string]any{"error": err.Error(), "command": cmd.String()})
		return currentText
	}

	updatedContent, err := os.ReadFile(tmpFile.Name())
	if err != nil {
		logger.Error("Failed to read from temporary file", map[string]any{"error": err.Error()})
		return currentText
	}

	return string(updatedContent)
}

// getCellEditorParts returns the editor command and its arguments for cell editing.
// Supports editor strings with flags like "code --wait" or "vim -u NONE".
func getCellEditorParts() []string {
	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = os.Getenv("VISUAL")
	}
	if editor == "" {
		editor = "vi"
	}
	return strings.Fields(editor)
}
