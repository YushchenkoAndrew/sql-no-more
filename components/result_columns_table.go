package components

import "github.com/jorgerojas26/lazysql/internal/coltype"

// setColumnInfo keeps what the driver said about the columns of the result
// that is about to be shown. It is called before the rows are put in the table.
func (table *ResultsTable) setColumnInfo(info []coltype.Column) {
	table.state.columnInfo = info
}

// resultColumnInfo is what is known about the columns of the rows that are
// shown, nil when nothing is, or when it is for other rows.
func (table *ResultsTable) resultColumnInfo() []coltype.Column {
	records := table.state.records
	if len(records) == 0 {
		return nil
	}

	return columnInfoFor(table.state.columnInfo, records[0])
}

// columnKind is the kind of the column at the index of the rows.
func (table *ResultsTable) columnKind(column int) coltype.Kind {
	return kindAt(table.resultColumnInfo(), column)
}
