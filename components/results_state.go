// What the table knows about itself: the records, the metadata, the names and the flags, with their getters and setters. Moved out of results_table.go unchanged.

package components

import (
	"fmt"
)

func (table *ResultsTable) GetRecords() [][]string {
	return table.state.records
}

func (table *ResultsTable) GetIndexes() [][]string {
	return table.state.indexes
}

func (table *ResultsTable) GetColumns() [][]string {
	return table.state.columns
}

func (table *ResultsTable) GetConstraints() [][]string {
	return table.state.constraints
}

func (table *ResultsTable) GetForeignKeys() [][]string {
	return table.state.foreignKeys
}

func (table *ResultsTable) GetTableName() string {
	table.metadataIdentityMu.RLock()
	defer table.metadataIdentityMu.RUnlock()
	return table.state.tableName
}

func (table *ResultsTable) GetDatabaseName() string {
	table.metadataIdentityMu.RLock()
	defer table.metadataIdentityMu.RUnlock()
	return table.state.databaseName
}

func (table *ResultsTable) GetDatabaseAndTableName() string {
	return fmt.Sprintf("%s.%s", table.GetDatabaseName(), table.GetTableName())
}

func (table *ResultsTable) GetIsEditing() bool {
	return table.state.isEditing
}

func (table *ResultsTable) GetColumnNameByIndex(index int) string {
	columns := table.GetColumns()

	for i, col := range columns {
		if i > 0 && i == index+1 && len(col) > 0 {
			return col[0]
		}
	}

	records := table.GetRecords()
	if len(records) > 0 && index >= 0 && index < len(records[0]) {
		return records[0][index]
	}

	return ""
}

func (table *ResultsTable) GetColumnIndexByName(columnName string) int {
	cols := table.GetColumns()

	for i, col := range cols {
		if i > 0 && len(col) > 0 && col[0] == columnName {
			return i - 1 // Because the first column is the column names
		}
	}

	records := table.GetRecords()
	if len(records) > 0 {
		for i, name := range records[0] {
			if name == columnName {
				return i
			}
		}
	}

	return -1
}

func (table *ResultsTable) GetIsLoading() bool {
	return table.state.isLoading
}

func (table *ResultsTable) GetIsFiltering() bool {
	return table.state.isFiltering
}

func (table *ResultsTable) GetPrimaryKeyColumnNames() []string {
	return table.state.primaryKeyColumnNames
}

func (table *ResultsTable) SetRecords(rows [][]string) {
	// New rows are not the ones that were searched.
	table.state.searchFull = nil
	table.state.searchQuery = ""
	table.state.records = rows
	table.state.resultSerial++
	// These are a new result, whose columns get their widths again, unless
	// they are the rows that were shown, sorted.
	table.sizerStale = !table.sizerKeep
	table.sizerKeep = false
	if table.Editor != nil && len(rows) > 0 {
		table.state.editorResultAvailable = true
	}
	table.UpdateRows(rows)
	table.colorChangedCells()
	table.stylePlan()
}

func (table *ResultsTable) SetColumns(columns [][]string) {
	table.state.columns = columns
	table.applyColumnTypes()
}

func (table *ResultsTable) SetConstraints(constraints [][]string) {
	table.state.constraints = constraints
}

func (table *ResultsTable) SetForeignKeys(foreignKeys [][]string) {
	table.state.foreignKeys = foreignKeys
	table.rebuildForeignKeyJumpMetadata()
}

// SetReferencingTables stores the reverse foreign key lookup (see
// drivers.Driver.GetReferencingTables) for the currently loaded table.
func (table *ResultsTable) SetReferencingTables(referencingTables [][]string, err error) {
	table.state.referencingTables = referencingTables
	table.state.referencingTablesError = err
}

func (table *ResultsTable) SetIndexes(indexes [][]string) {
	table.state.indexes = indexes
}

func (table *ResultsTable) SetDatabaseName(databaseName string) {
	table.metadataApplyMu.Lock()
	table.metadataIdentityMu.Lock()
	if table.state.databaseName == databaseName {
		table.metadataIdentityMu.Unlock()
		table.metadataApplyMu.Unlock()
		return
	}
	table.state.databaseName = databaseName
	table.metadataIdentityGeneration++
	table.metadataIdentityMu.Unlock()
	table.cancelMetadataContextLocked()
	table.metadataApplyMu.Unlock()
	table.invalidateRowCount()
}

func (table *ResultsTable) SetTableName(tableName string) {
	table.metadataApplyMu.Lock()
	table.metadataIdentityMu.Lock()
	if table.state.tableName == tableName {
		table.metadataIdentityMu.Unlock()
		table.metadataApplyMu.Unlock()
		return
	}
	table.state.tableName = tableName
	table.metadataIdentityGeneration++
	table.metadataIdentityMu.Unlock()
	table.cancelMetadataContextLocked()
	table.metadataApplyMu.Unlock()
	table.invalidateRowCount()
}

func (table *ResultsTable) SetIsEditing(editing bool) {
	table.state.isEditing = editing
}

func (table *ResultsTable) SetIsFiltering(filtering bool) {
	table.state.isFiltering = filtering
}

func (table *ResultsTable) SetPrimaryKeyColumnNames(primaryKeyColumnNames []string) {
	table.state.primaryKeyColumnNames = primaryKeyColumnNames
}
