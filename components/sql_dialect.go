package components

import "github.com/jorgerojas26/lazysql/internal/sqlstmt"

// dialect is the SQL dialect of the connection of the table, for everything
// that reads SQL text (the statement around the cursor, the highlighting, the
// tables of a query). A table without a driver reads standard SQL.
func (table *ResultsTable) dialect() sqlstmt.Dialect {
	if table == nil || table.DBDriver == nil {
		return sqlstmt.Generic
	}

	return sqlstmt.DialectOf(table.DBDriver.GetProvider())
}
