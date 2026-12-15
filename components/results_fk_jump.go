// The table side of the Foreign Key Jump: following a foreign key, the picker of the tables that point at the row, and the marks that say which cells can be followed. The pure parts are in fk_jump.go. Moved out of results_table.go unchanged.

package components

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/telemetry"
)

func (table *ResultsTable) shouldShowForeignKeyHeaderMarker(columnIndex int) bool {
	if table.Menu != nil && table.Menu.GetSelectedOption() != 1 {
		return false
	}

	if !table.IsForeignKeyJumpSupportedProvider() {
		return false
	}

	columnName := table.GetColumnNameByIndex(columnIndex)
	if columnName == "" || !table.isForeignKeyColumn(columnName) {
		return false
	}

	_, ok := table.getForeignKeyJumpTarget(columnName)
	return ok
}

// foreignKeyReference is the row that a cell of a foreign key points to: the
// table, and the columns of it and the values to find the row by.
type foreignKeyReference struct {
	table   string
	columns []string
	values  []string
}

// foreignKeyLookup is what looking at a cell for the row that it points to found.
type foreignKeyLookup int

const (
	// lookupNotForeignKey: the cell is not one that points anywhere.
	lookupNotForeignKey foreignKeyLookup = iota
	// lookupNoTarget: the column is a foreign key of which the target is not known.
	lookupNoTarget
	// lookupNoValue: the cell has no value to go on (NULL, empty).
	lookupNoValue
	// lookupProblem: the key cannot be followed, and the message says why.
	lookupProblem
	// lookupFound: the reference is set.
	lookupFound
)

// foreignKeyReferenceAt looks at the cell for the row it points to, for the jump
// and for the peek, which must agree on what a cell points to. A foreign key of
// several columns is followed by all of them: the values are the ones of the
// same row.
func (table *ResultsTable) foreignKeyReferenceAt(selectedRowIndex, selectedColumnIndex int) (foreignKeyReference, foreignKeyLookup, string) {
	none := foreignKeyReference{}

	if selectedRowIndex <= 0 {
		return none, lookupNotForeignKey, ""
	}

	if table.Menu != nil && table.Menu.GetSelectedOption() != 1 {
		return none, lookupNotForeignKey, ""
	}

	if !table.IsForeignKeyJumpSupportedProvider() {
		return none, lookupNotForeignKey, ""
	}

	columnName := table.GetColumnNameByIndex(selectedColumnIndex)
	if columnName == "" || !table.isForeignKeyColumn(columnName) {
		return none, lookupNotForeignKey, ""
	}

	target, ok := table.getForeignKeyJumpTarget(columnName)
	if !ok {
		return none, lookupNoTarget, ""
	}

	pairs := target.pairs(columnName)
	reference := foreignKeyReference{
		table:   target.ReferencedTable,
		columns: make([]string, 0, len(pairs)),
		values:  make([]string, 0, len(pairs)),
	}

	for _, pair := range pairs {
		index := selectedColumnIndex
		if len(pairs) > 1 {
			index = table.GetColumnIndexByName(pair.Column)
		}

		if index < 0 {
			return none, lookupProblem, fmt.Sprintf("The foreign key also uses the column %s, which is not in this result", pair.Column)
		}

		value, navigable := table.foreignKeyValueAt(selectedRowIndex, index)
		if !navigable {
			if len(pairs) > 1 {
				return none, lookupProblem, fmt.Sprintf("The foreign key has no value in column %s of this row", pair.Column)
			}

			return none, lookupNoValue, ""
		}

		reference.columns = append(reference.columns, pair.ReferencedColumn)
		reference.values = append(reference.values, value)
	}

	return reference, lookupFound, ""
}

func (table *ResultsTable) handleForeignKeyEnter(selectedRowIndex, selectedColumnIndex int) bool {
	reference, lookup, problem := table.foreignKeyReferenceAt(selectedRowIndex, selectedColumnIndex)

	switch lookup {
	case lookupNotForeignKey:
		return false
	case lookupNoTarget, lookupNoValue:
		return true
	}

	if table.Home == nil || table.Filter == nil {
		return true
	}

	if lookup == lookupProblem {
		table.SetError(problem, nil)

		return true
	}

	where := foreignKeyFilter(table.dialect(), reference.columns, reference.values)
	usage.Feature(telemetry.ForeignKeyJump)
	table.Home.ShowTableWithFilterFrom(table, table.GetDatabaseName(), reference.table, where)

	return true
}

// handleReverseForeignKeyJump opens a picker with the tables that reference the
// selected row and, once one is chosen, opens it filtered to that row.
func (table *ResultsTable) handleReverseForeignKeyJump(selectedRowIndex int) {
	if selectedRowIndex <= 0 {
		return
	}

	// Query results from the editor have no table name and no menu.
	if table.Menu == nil || table.Menu.GetSelectedOption() != 1 || table.GetTableName() == "" {
		return
	}

	if !table.IsForeignKeyJumpSupportedProvider() {
		return
	}

	if table.Home == nil {
		return
	}

	// Reverse foreign-key discovery can be expensive on large MySQL catalogs.
	// Keep it off the Records path, and reuse its connection-scoped cache.
	if table.GetMetadataState(MetadataReferencingTables) != MetadataReady && table.state.referencingTables == nil {
		identity := table.metadataIdentityGenerationValue()
		database, name := table.GetDatabaseName(), table.GetTableName()
		table.metadataApplyMu.Lock()
		ctx := table.metadataContextForIdentityLocked(identity)
		key, done := table.requestMetadataWithContext(ctx, database, name, MetadataReferencingTables)
		table.metadataApplyMu.Unlock()
		go func() {
			if done != nil {
				<-done
			}
			table.queueMetadataUpdate(func() {
				if !table.isCurrentMetadataIdentity(identity, database, name) {
					return
				}
				status, value, err := table.metadataCacheForTable().result(key)
				if status != MetadataReady && status != MetadataFailed {
					return
				}
				table.applyMetadataResultForIdentity(identity, database, name, MetadataReferencingTables, status, value, err)
				if err != nil {
					table.SetError("Failed to load referencing tables: "+err.Error(), nil)
					return
				}
				// Use the current row, not an index captured before a refresh.
				row, _ := table.GetSelection()
				table.handleReverseForeignKeyJump(row)
			})
		}()
		return
	}
	entries, err := table.getReferencingEntries()
	if err != nil {
		table.SetError(err.Error(), nil)
		return
	}
	if len(entries) == 0 {
		table.SetError("No table references this table", nil)
		return
	}

	navigableEntries := make([]referencingTableEntry, 0, len(entries))
	navigableValues := make([][]string, 0, len(entries))

	for _, entry := range entries {
		pairs := entry.pairs()
		values := make([]string, 0, len(pairs))

		for _, pair := range pairs {
			columnIndex := table.GetColumnIndexByName(pair.ReferencedColumn)
			if columnIndex < 0 {
				break
			}

			value, navigable := table.foreignKeyValueAt(selectedRowIndex, columnIndex)
			if !navigable {
				break
			}

			values = append(values, value)
		}

		// Every column of the key needs a value to filter by.
		if len(values) != len(pairs) {
			continue
		}

		navigableEntries = append(navigableEntries, entry)
		navigableValues = append(navigableValues, values)
	}

	if len(navigableEntries) == 0 {
		table.SetError("The selected row has no key value that referencing tables can be filtered by", nil)
		return
	}

	// MSSQL does not expose schemas in the tree yet, but reverse lookups can
	// return referencing tables from any schema. Preserve that schema so a
	// same-named table in the default schema cannot be opened by mistake.
	useSchemas := useQualifiedReferencingTables(table.DBDriver.UseSchemas(), table.DBDriver.GetProvider())

	closePicker := func() {
		mainPages.RemovePage(pageNameReferencingTables)
		App.SetFocus(table)
	}

	picker := NewReferencingTablesList(navigableEntries, useSchemas, func(index int) {
		closePicker()

		entry := navigableEntries[index]
		pairs := entry.pairs()
		columns := make([]string, len(pairs))

		for i, pair := range pairs {
			columns[i] = pair.Column
		}

		where := foreignKeyFilter(table.dialect(), columns, navigableValues[index])

		usage.Feature(telemetry.ReverseForeignKeyJump)
		table.Home.ShowTableWithFilterFrom(table, table.GetDatabaseName(), entry.QualifiedTable(useSchemas), where)
	}, closePicker)

	mainPages.AddPage(pageNameReferencingTables, picker, true, true)
	App.SetFocus(picker.GetTable())
}

func (table *ResultsTable) getReferencingEntries() ([]referencingTableEntry, error) {
	if table.state.referencingTablesError != nil {
		return nil, fmt.Errorf("failed to load referencing tables: %w", table.state.referencingTablesError)
	}

	return buildReferencingEntries(table.state.referencingTables), nil
}

func (table *ResultsTable) foreignKeyCellMapKey(rowIndex, columnIndex int) string {
	return strconv.Itoa(rowIndex) + ":" + strconv.Itoa(columnIndex)
}

func (table *ResultsTable) shouldShowForeignKeyMarker(rowIndex, columnIndex int) bool {
	return table.foreignKeyColumnMarked(columnIndex) && table.foreignKeyCellMarked(rowIndex, columnIndex, foreignKeyCellNavigable(table.GetCell(rowIndex, columnIndex)))
}

// foreignKeyColumnMarked tells whether the values of a column are marked as
// links to another table. It does not depend on the row, so a loop over the
// cells asks it once for each column (see foreignKeyMarkedColumns).
func (table *ResultsTable) foreignKeyColumnMarked(columnIndex int) bool {
	if table.Menu != nil && table.Menu.GetSelectedOption() != 1 {
		return false
	}

	if !table.IsForeignKeyJumpSupportedProvider() {
		return false
	}

	columnName := table.GetColumnNameByIndex(columnIndex)
	if columnName == "" || !table.isForeignKeyColumn(columnName) {
		return false
	}

	_, ok := table.getForeignKeyJumpTarget(columnName)

	return ok
}

// foreignKeyMarkedColumns is foreignKeyColumnMarked for every column of the
// table. Finding the name of a column looks through the columns, so asking
// for every cell of a page of rows made loading it quadratic in the columns.
func (table *ResultsTable) foreignKeyMarkedColumns(count int) []bool {
	marked := make([]bool, count)

	if table.Menu != nil && table.Menu.GetSelectedOption() != 1 {
		return marked
	}

	if !table.IsForeignKeyJumpSupportedProvider() || len(table.state.foreignKeyColumns) == 0 {
		return marked
	}

	for column := range marked {
		marked[column] = table.foreignKeyColumnMarked(column)
	}

	return marked
}

// foreignKeyCellMarked is the part of the check that is about the cell: it has
// to hold a value to go to, and not be a row or a value that was changed.
func (table *ResultsTable) foreignKeyCellMarked(rowIndex, columnIndex int, navigable bool) bool {
	if !navigable {
		return false
	}

	if isInsertedRow, _ := table.isAnInsertedRow(rowIndex); isInsertedRow {
		return false
	}

	cell := table.GetCell(rowIndex, columnIndex)
	if cell != nil {
		switch cell.BackgroundColor {
		case app.Styles.TableDeleteColor, app.Styles.TableChangeColor, app.Styles.TableInsertColor:
			return false
		}
	}

	return true
}

func (table *ResultsTable) getRawCellValue(rowIndex, columnIndex int) string {
	// Only a few cells have a value kept apart from their text; most tables
	// have none, and then there is no key to make.
	if len(table.state.fkRawCellValues) > 0 {
		key := table.foreignKeyCellMapKey(rowIndex, columnIndex)
		if value, ok := table.state.fkRawCellValues[key]; ok {
			return value
		}
	}

	cell := table.GetCell(rowIndex, columnIndex)
	if cell == nil {
		return ""
	}

	return cellText(cell)
}

// foreignKeyValueAt is the value of a cell to jump on, and whether there is one:
// a cell that is NULL, or blank, has none. NULL is known by the marker of the
// cell, so the text NULL is a value like any other.
func (table *ResultsTable) foreignKeyValueAt(rowIndex, columnIndex int) (string, bool) {
	cell := table.GetCell(rowIndex, columnIndex)
	if cell == nil {
		return "", false
	}

	// NULL, empty and DEFAULT are markers: there is nothing to go to.
	text := table.getRawCellValue(rowIndex, columnIndex)

	return text, foreignKeyValueNavigable(text, isMarkerReference(cell.GetReference()))
}

// foreignKeyCellNavigable says whether the value of a cell of the table can be
// jumped on.
func foreignKeyCellNavigable(cell *tview.TableCell) bool {
	if cell == nil {
		return false
	}

	return foreignKeyValueNavigable(cellText(cell), isMarkerReference(cell.GetReference()))
}

func (table *ResultsTable) isForeignKeyColumn(columnName string) bool {
	return table.state.foreignKeyColumns[columnName]
}

func (table *ResultsTable) getForeignKeyJumpTarget(columnName string) (foreignKeyJumpTarget, bool) {
	target, ok := table.state.foreignKeyJumpTargets[columnName]
	return target, ok
}

func (table *ResultsTable) rebuildForeignKeyJumpMetadata() {
	table.state.foreignKeyColumns = map[string]bool{}
	table.state.foreignKeyJumpTargets = map[string]foreignKeyJumpTarget{}

	if !table.IsForeignKeyJumpSupportedProvider() {
		return
	}

	if len(table.GetForeignKeys()) <= 1 {
		return
	}

	provider := table.DBDriver.GetProvider()
	headers := table.GetForeignKeys()[0]
	columnNameIndex, okColumn := foreignKeyHeaderIndex(headers, provider, "column_name", "from")
	foreignTableSchemaIndex, _ := foreignKeyHeaderIndex(headers, provider, "foreign_table_schema")
	referencedTableIndex, okTable := foreignKeyHeaderIndex(headers, provider, "foreign_table_name", "table", "referenced_table")
	referencedColumnIndex, okReferencedColumn := foreignKeyHeaderIndex(headers, provider, "foreign_column_name", "to", "referenced_column")
	constraintIndex, okConstraint := foreignKeyHeaderIndex(headers, provider, "constraint_name", "id")
	if !okColumn || !okTable || !okReferencedColumn || !okConstraint {
		return
	}

	targets := buildForeignKeyTargets(table.GetForeignKeys()[1:], foreignKeyColumnIndexes{
		column:     columnNameIndex,
		schema:     foreignTableSchemaIndex,
		table:      referencedTableIndex,
		referenced: referencedColumnIndex,
		constraint: constraintIndex,
	}, table.normalizeForeignKeyReferencedTable)

	for column, target := range targets {
		table.state.foreignKeyColumns[column] = true
		table.state.foreignKeyJumpTargets[column] = target
	}
}

func (table *ResultsTable) normalizeForeignKeyReferencedTable(referencedTable string, foreignTableSchema string) string {
	provider := table.DBDriver.GetProvider()
	if provider == drivers.DriverPostgres {
		if strings.Contains(referencedTable, ".") {
			return referencedTable
		}

		if foreignTableSchema != "" {
			return foreignTableSchema + "." + referencedTable
		}

		currentTable := table.GetTableName()
		if strings.Contains(currentTable, ".") {
			schema := strings.SplitN(currentTable, ".", 2)[0]
			if schema != "" {
				return schema + "." + referencedTable
			}
		}
	}

	return referencedTable
}

func (table *ResultsTable) IsForeignKeyJumpSupportedProvider() bool {
	if table.DBDriver == nil {
		return false
	}

	provider := table.DBDriver.GetProvider()
	return provider == drivers.DriverPostgres || provider == drivers.DriverSqlite || provider == drivers.DriverMSSQL
}

func foreignKeyHeaderIndex(headers []string, provider string, keys ...string) (int, bool) {
	for i, header := range headers {
		normalized := strings.ToLower(strings.TrimSpace(header))
		for _, key := range keys {
			if normalized == key {
				return i, true
			}
		}
	}

	if provider == drivers.DriverPostgres {
		for i, header := range headers {
			normalized := strings.ToLower(strings.TrimSpace(header))
			for _, key := range keys {
				if strings.Contains(normalized, key) {
					return i, true
				}
			}
		}
	}

	return -1, false
}
