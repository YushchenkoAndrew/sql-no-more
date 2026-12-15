package components

import (
	"github.com/jorgerojas26/lazysql/internal/coltype"
)

// What the table does with schema drift (internal/schemadrift): it notes the
// columns of every page of the table that arrives and the columns that were cached
// for the table, sets them against each other, and says on the bar and in the
// status line when they are not the same. Nothing is asked of the database for
// this: the header of a page of a table is the table as it is now, and the cache
// is already there. Only a table of the tree has a schema to be out of date: the
// results of the editor are not a table, and are never compared.

// noteLiveColumns is called on the goroutine of the screen when a page of a table
// has arrived.
func (table *ResultsTable) noteLiveColumns(database, name string, rows [][]string, info []coltype.Column) {
	if table.Editor != nil || len(rows) == 0 {
		return
	}

	id := tableIdentity(database, name)
	table.state.schema.setLive(id, rows[0], info)
	table.announceSchemaDrift(id)
}

// noteCachedColumns is called on the goroutine of the screen when the columns of
// a table were read, or read again.
func (table *ResultsTable) noteCachedColumns(database, name string, rows [][]string) {
	if table.Editor != nil {
		return
	}

	id := tableIdentity(database, name)
	table.state.schema.setCached(id, rows)
	table.announceSchemaDrift(id)
}

// announceSchemaDrift says what the table has that the cache does not, once, when
// it is new; the bar keeps saying it for as long as it is so.
func (table *ResultsTable) announceSchemaDrift(id string) {
	if !table.state.schema.evaluate(id) {
		return
	}

	if drift := table.state.schema.drift; !drift.Empty() {
		table.SetQueryStatus("The table has changed since its schema was loaded (" + drift.String() + ") — press R to read the schema again")
	}
}

// SchemaChanged says that the cached schema of the table is out of date, and
// how, in a few characters for the bar; empty when it is not.
func (table *ResultsTable) SchemaChanged() string {
	return table.state.schema.drift.Short()
}

// RefreshSchema reads everything cached of the table again (its columns, keys,
// constraints and indexes) and the page, which is what R does when the schema
// is known to be out of date. The old description stays until the new one has
// arrived, so a failed read loses nothing.
func (table *ResultsTable) RefreshSchema() {
	if table.Editor != nil || table.DBDriver == nil {
		return
	}

	database, name := table.GetDatabaseName(), table.GetTableName()
	if database == "" || name == "" {
		return
	}

	cache := table.metadataCacheForTable()

	for _, kind := range append([]MetadataKind{MetadataReferencingTables}, metadataKinds...) {
		cache.invalidate(newMetadataKey(database, name, kind))
	}

	table.invalidateRowCount()
	table.fetchRecords(table.GetCurrentSort(), nil, nil)
}
