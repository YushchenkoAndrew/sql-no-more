package drivers

import (
	"database/sql"

	"github.com/jorgerojas26/lazysql/internal/coltype"
)

// resultColumns says what the columns of a result are. A driver that cannot say
// what the types are (ColumnTypes failed) still has the names, and the readers
// then look at the values, as they did before there was a type.
func resultColumns(rows *sql.Rows, names []string) []coltype.Column {
	types, err := rows.ColumnTypes()
	if err != nil {
		return coltype.NamedAll(names)
	}

	return coltype.FromSQLAll(names, types)
}
