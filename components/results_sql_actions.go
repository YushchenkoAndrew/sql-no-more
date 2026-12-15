// The UPDATE and DELETE queries that are opened in a new tab from the cells and rows that are selected. Moved out of results_table.go unchanged.

package components

import (
	"slices"
	"strings"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/cellmark"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
	"github.com/jorgerojas26/lazysql/models"
)

// queryTarget is the table that the rows on the screen come from, which is
// what an UPDATE or a DELETE of them has to name.
type queryTarget struct {
	database    string
	table       string
	primaryKeys []string
}

// withQueryTarget finds the table of the rows on the screen and calls use with
// it on the UI goroutine. The records of a table know their table. The result
// of a query is only known by its SELECT: of the tables it names, the one whose
// primary key is in the result and that holds the given columns is the table
// of the rows. That is asked of the database, off the UI goroutine.
func (table *ResultsTable) withQueryTarget(columns []string, use func(target queryTarget)) {
	if table.Home == nil {
		return
	}

	if table.Editor == nil {
		if table.Menu == nil || table.Menu.GetSelectedOption() != 1 || table.GetTableName() == "" {
			table.SetError("Open the records of a table to make this query", nil)
			return
		}

		use(queryTarget{database: table.GetDatabaseName(), table: table.GetTableName(), primaryKeys: table.GetPrimaryKeyColumnNames()})
		return
	}

	refs := sqlstmt.Tables(table.dialect(), table.state.lastEditorQuery)
	records := table.GetRecords()
	if len(refs) == 0 || len(records) == 0 {
		table.SetError("The rows are not from a SELECT on a table, so there is no table to make this query for", nil)
		return
	}

	database := table.state.lastEditorDatabase
	if database == "" {
		database = table.GetDatabaseName()
	}
	headers := records[0]

	go func() {
		ctx := app.App.Context()

		var found *queryTarget
		for _, ref := range refs[:min(len(refs), maxQueryTables)] {
			target, ok := table.queryTargetOf(ref, database)
			if !ok {
				continue
			}

			keys, err := table.DBDriver.GetPrimaryKeyColumnNames(ctx, target.database, target.table)
			if err != nil || len(keys) == 0 || !containsAll(headers, keys) {
				continue
			}

			if len(columns) > 0 {
				rows, err := table.DBDriver.GetTableColumns(ctx, target.database, target.table)
				if err != nil || !containsAll(editorColumnNames(rows), columns) {
					continue
				}
			}

			target.primaryKeys = keys
			found = &target
			break
		}

		// One table without its key in the result: the row itself is the key.
		if found == nil && len(refs) == 1 {
			if target, ok := table.queryTargetOf(refs[0], database); ok {
				found = &target
			}
		}

		App.QueueUpdateDraw(func() {
			if found == nil {
				table.SetError("None of the tables of this query has its primary key in the result: add the key column (id) to the SELECT", nil)
				return
			}

			use(*found)
		})
	}()
}

// maxQueryTables is how many tables of a query are looked at.
const maxQueryTables = 8

// queryTargetOf names a table of a query the way the driver wants it: with its
// schema for the databases that have them, or with the database for the ones
// that do not.
func (table *ResultsTable) queryTargetOf(ref sqlstmt.Ref, database string) (queryTarget, bool) {
	if !table.DBDriver.UseSchemas() {
		if ref.Schema != "" {
			database = ref.Schema
		}
		return queryTarget{database: database, table: ref.Name}, true
	}

	schema := ref.Schema
	if schema == "" {
		schema = defaultSchema(table.DBDriver.GetProvider())
	}
	if schema == "" {
		return queryTarget{}, false
	}

	return queryTarget{database: database, table: schema + "." + ref.Name}, true
}

// containsAll reports whether every one of wanted is in names.
func containsAll(names, wanted []string) bool {
	for _, name := range wanted {
		if !slices.Contains(names, name) {
			return false
		}
	}

	return true
}

// defaultSchema is the schema a table without one is in.
func defaultSchema(provider string) string {
	switch provider {
	case drivers.DriverPostgres:
		return "public"
	case drivers.DriverMSSQL:
		return "dbo"
	}

	return ""
}

// openUpdateQuery opens a new SQL editor tab with an UPDATE statement for the
// row of the cursor. It sets the selected cells (the cursor's cell without a
// selection) to their current values, so only the values are left to change.
// The statement is made by the driver, like the ones of pending changes.
func (table *ResultsTable) openUpdateQuery(row, col int) {
	records := table.GetRecords()
	if row <= 0 || row >= len(records) {
		return
	}

	headers, rowValues := records[0], records[row]

	values := []models.CellValue{}
	for _, c := range table.selectedColumns(col) {
		value := models.CellValue{
			Type:             models.String,
			Value:            table.getRawCellValue(row, c),
			Column:           table.GetColumnNameByIndex(c),
			TableColumnIndex: c,
			TableRowIndex:    row,
		}

		if reference, ok := table.GetCell(row, c).GetReference().(string); ok {
			switch reference {
			case cellmark.Null:
				value.Type = models.Null
			case cellmark.Empty:
				value.Type = models.Empty
			case cellmark.Default:
				value.Type = models.Default
			}
		}

		values = append(values, value)
	}

	columns := make([]string, 0, len(values))
	for _, value := range values {
		columns = append(columns, value.Column)
	}

	table.withQueryTarget(columns, func(target queryTarget) {
		query, err := table.DBDriver.DMLChangeToQueryString(models.DBDMLChange{
			Type:           models.DMLUpdateType,
			Database:       target.database,
			Table:          target.table,
			Values:         values,
			PrimaryKeyInfo: primaryKeyInfo(headers, rowValues, target.primaryKeys),
		})
		if err != nil {
			table.SetError(err.Error(), nil)
			return
		}

		table.cancelColumnRange()
		table.Home.openQueryTab("UPDATE "+target.table, formatUpdateQuery(query))
	})
}

// openDeleteQuery opens a new SQL editor tab with a DELETE statement for the
// row of the cursor, or for the rows of the selection or the marked rows. The
// statement is only written; it is the person who runs it.
func (table *ResultsTable) openDeleteQuery(row int) {
	records := table.GetRecords()
	if row <= 0 || row >= len(records) {
		return
	}

	rows := []int{row}
	switch {
	case table.state.rangeAnchor != 0:
		start, end := table.state.rangeAnchor, table.state.rangeEnd
		if start > end {
			start, end = end, start
		}
		rows = rows[:0]
		for r := start; r <= end; r++ {
			rows = append(rows, r)
		}
	case len(table.state.markedRows) > 0:
		rows = rows[:0]
		for r := range table.state.markedRows {
			rows = append(rows, r)
		}
		slices.Sort(rows)
	}

	rows = slices.DeleteFunc(rows, func(r int) bool { return r <= 0 || r >= len(records) })
	if len(rows) == 0 {
		return
	}

	headers := records[0]
	picked := make([][]string, 0, len(rows))
	for _, r := range rows {
		picked = append(picked, records[r])
	}

	table.withQueryTarget(nil, func(target queryTarget) {
		queries := make([]string, 0, len(picked))
		for _, values := range picked {
			query, err := table.DBDriver.DMLChangeToQueryString(models.DBDMLChange{
				Type:           models.DMLDeleteType,
				Database:       target.database,
				Table:          target.table,
				PrimaryKeyInfo: primaryKeyInfo(headers, values, target.primaryKeys),
			})
			if err != nil {
				table.SetError(err.Error(), nil)
				return
			}

			queries = append(queries, formatDeleteQuery(query))
		}

		table.cancelRowRange()
		table.Home.openQueryTab("DELETE "+target.table, strings.Join(queries, "\n\n"))
	})
}

// formatUpdateQuery puts SET and WHERE of an UPDATE statement on their own
// lines and ends it with a semicolon.
func formatUpdateQuery(query string) string {
	query = strings.TrimSuffix(strings.TrimSpace(query), ";")

	setAt := strings.Index(query, " SET ")
	if setAt < 0 {
		return query + ";"
	}

	head, rest := query[:setAt], query[setAt+len(" SET "):]
	if whereAt := strings.LastIndex(rest, " WHERE "); whereAt >= 0 {
		return head + "\nSET " + rest[:whereAt] + "\nWHERE " + rest[whereAt+len(" WHERE "):] + ";"
	}

	return head + "\nSET " + rest + ";"
}
