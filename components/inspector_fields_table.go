package components

import "github.com/jorgerojas26/lazysql/internal/inspector"

// inspectorColumns is what is known of each column of the rows that are shown,
// by the index of the column.
func (table *ResultsTable) inspectorColumns() []inspectorColumn {
	records := table.state.records
	if len(records) == 0 {
		return nil
	}

	info := columnInfoFor(table.state.columnInfo, records[0])
	primary := map[string]bool{}

	for _, name := range table.state.primaryKeyColumnNames {
		primary[name] = true
	}

	// The metadata of a table: a row of it is a column, its name then its type.
	// The records tab shows the rows of the table; the other tabs show the
	// metadata itself, whose columns are not the columns of the table.
	declared := map[string]string{}

	if table.Menu == nil || table.Menu.GetSelectedOption() == 1 {
		for i, column := range table.state.columns {
			if i > 0 && len(column) >= 2 {
				declared[column[0]] = column[1]
			}
		}
	}

	useSchemas := table.DBDriver != nil && useQualifiedReferencingTables(table.DBDriver.UseSchemas(), table.DBDriver.GetProvider())
	referenced := referencedByColumn(buildReferencingEntries(table.state.referencingTables), useSchemas)

	columns := make([]inspectorColumn, len(records[0]))

	for i, name := range records[0] {
		column := inspectorColumn{index: i, name: name, declared: declared[name], primaryKey: primary[name], referencedBy: referenced[name]}

		if i < len(info) {
			column.driver = info[i]
		}

		if target, ok := table.state.foreignKeyJumpTargets[name]; ok {
			foreign := &inspector.ForeignKey{Table: target.ReferencedTable}

			for _, pair := range target.pairs(name) {
				foreign.Columns = append(foreign.Columns, pair.ReferencedColumn)
			}

			column.foreignKey = foreign
		}

		columns[i] = column
	}

	return columns
}

// inspectorRow is the fields of the row of the table (row 1 is the first row of
// data), made from the cells that are shown, so an edit that waits is part of
// the value. The columns are the ones asked for, or all of them for nil.
func (table *ResultsTable) inspectorRow(row int, only []int) []inspector.Field {
	return table.inspectorRowOf(table.inspectorColumns(), row, only)
}

// inspectorRowOf is inspectorRow for columns that were already worked out, for
// the callers that make many rows.
func (table *ResultsTable) inspectorRowOf(columns []inspectorColumn, row int, only []int) []inspector.Field {
	if len(columns) == 0 {
		return nil
	}

	if only == nil {
		only = make([]int, len(columns))
		for i := range only {
			only[i] = i
		}
	}

	fields := make([]inspector.Field, 0, len(only))

	for _, index := range only {
		if index < 0 || index >= len(columns) {
			continue
		}

		text, null := cellValue(table.GetCell(row, index))
		fields = append(fields, columns[index].field(text, null))
	}

	return fields
}

// tableInspectorSource is the rows of the table, for the Inspector. A row is
// read when it is asked for: nothing is copied for a result of any size.
type tableInspectorSource struct {
	table *ResultsTable
}

// Len is the rows of data that are loaded. The rows that are being inserted
// have no data yet and are not part of it.
func (s tableInspectorSource) Len() int {
	return max(len(s.table.state.records)-1, 0)
}

func (s tableInspectorSource) Row(index int) []inspector.Field {
	return s.table.inspectorRow(index+1, nil)
}

var _ inspector.Source = tableInspectorSource{}
