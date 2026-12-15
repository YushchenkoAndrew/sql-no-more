// The schema that the editor completes from: the tables and columns it knows and when they are current. Moved out of results_table.go unchanged.

package components

import (
	"strings"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/helpers/logger"
)

// loadEditorSchema publishes visible table names first, then lets the shared
// schema loader progressively enrich autocomplete with columns.
func (table *ResultsTable) loadEditorSchema() {
	ctx := app.App.Context()
	dbName := table.GetDatabaseName()
	if dbName == "" || table.DBDriver == nil {
		return
	}

	loader := table.schemaMetadataLoader()
	tablesMap, err := loader.loadTables(ctx, dbName)
	if err != nil {
		logger.Error("Failed to load tables for editor autocomplete", map[string]any{"error": err.Error()})
		return
	}

	schemas := []string(nil)
	if table.Tree != nil {
		schemas = table.Tree.Schemas
	}
	tableList := loader.visibleTables(dbName, tablesMap, schemas)
	generation := table.setEditorSchemaTables(dbName, tableList)
	allTables := editorTableNames(tableList)

	// This update is intentionally queued before any column work. The editor is
	// useful as soon as the table catalog is available, even for a large schema.
	app.App.QueueUpdateDraw(func() {
		if table.editorSchemaIsCurrent(dbName, generation) && table.Editor != nil {
			table.Editor.SetTables(allTables)
		}
	})

	go loader.preloadEditorColumns(ctx, dbName, tableList, schemaBulkLoadThreshold(), func(schemaTable editorSchemaTable, columnNames []string) {
		table.publishEditorColumns(dbName, generation, schemaTable, columnNames)
	})
}

func (table *ResultsTable) schemaMetadataLoader() *schemaLoader {
	if table.Home != nil && table.Home.schemaLoader != nil {
		return table.Home.schemaLoader
	}
	if table.Tree != nil && table.Tree.schemaLoader != nil {
		return table.Tree.schemaLoader
	}

	table.schemaLoaderMu.Lock()
	defer table.schemaLoaderMu.Unlock()
	if table.schemaLoader == nil {
		table.schemaLoader = newSchemaLoader(table.DBDriver, table.metadataCacheForTable())
	}
	return table.schemaLoader
}

func (table *ResultsTable) setEditorSchemaTables(database string, tables []editorSchemaTable) uint64 {
	table.editorSchemaMu.Lock()
	defer table.editorSchemaMu.Unlock()

	table.editorSchemaGeneration++
	table.editorSchemaDatabase = database
	table.editorSchemaTables = make(map[string]editorSchemaTable, len(tables)*2)
	bareCounts := make(map[string]int, len(tables))
	for _, schemaTable := range tables {
		bareCounts[strings.ToLower(schemaTable.bareName)]++
	}
	for _, schemaTable := range tables {
		table.editorSchemaTables[strings.ToLower(schemaTable.qualifiedName)] = schemaTable
		if bareCounts[strings.ToLower(schemaTable.bareName)] == 1 {
			table.editorSchemaTables[strings.ToLower(schemaTable.bareName)] = schemaTable
		}
	}
	return table.editorSchemaGeneration
}

func (table *ResultsTable) editorSchemaTableForHint(hint string) (editorSchemaTable, string, uint64, bool) {
	table.editorSchemaMu.RLock()
	defer table.editorSchemaMu.RUnlock()

	schemaTable, ok := table.editorSchemaTables[strings.ToLower(strings.TrimSpace(hint))]
	currentDatabase := ""
	if table.state != nil {
		currentDatabase = table.GetDatabaseName()
	}
	if !ok || (currentDatabase != "" && currentDatabase != table.editorSchemaDatabase) {
		return editorSchemaTable{}, "", table.editorSchemaGeneration, false
	}
	return schemaTable, table.editorSchemaDatabase, table.editorSchemaGeneration, true
}

func (table *ResultsTable) editorSchemaIsCurrent(database string, generation uint64) bool {
	table.editorSchemaMu.RLock()
	defer table.editorSchemaMu.RUnlock()
	if table.editorSchemaDatabase != database || table.editorSchemaGeneration != generation {
		return false
	}
	if table.state == nil {
		return true
	}
	currentDatabase := table.GetDatabaseName()
	return currentDatabase == "" || currentDatabase == database
}

func (table *ResultsTable) requestEditorColumns(hint string) {
	schemaTable, database, generation, ok := table.editorSchemaTableForHint(hint)
	if !ok || database == "" || table.DBDriver == nil {
		return
	}

	loader := table.schemaMetadataLoader()
	key, done := loader.requestColumns(app.App.Context(), database, schemaTable.qualifiedName)
	if done == nil {
		status, value, err := loader.cache.result(key)
		if err == nil && status == MetadataReady {
			// The completion callback runs on the editor's UI event loop. Apply
			// a ready cache hit directly rather than queueing onto that same loop.
			table.applyEditorColumns(database, generation, schemaTable, editorColumnNames(value))
		}
		return
	}

	go func() {
		<-done
		status, value, err := loader.cache.result(key)
		if err == nil && status == MetadataReady {
			table.publishEditorColumns(database, generation, schemaTable, editorColumnNames(value))
		}
	}()
}

func (table *ResultsTable) publishEditorColumns(database string, generation uint64, schemaTable editorSchemaTable, columnNames []string) {
	app.App.QueueUpdateDraw(func() {
		table.applyEditorColumns(database, generation, schemaTable, columnNames)
	})
}

func (table *ResultsTable) applyEditorColumns(database string, generation uint64, schemaTable editorSchemaTable, columnNames []string) {
	if !table.editorSchemaIsCurrent(database, generation) || table.Editor == nil {
		return
	}
	table.Editor.SetColumns(schemaTable.qualifiedName, columnNames)
	if schemaTable.qualifiedName == schemaTable.bareName || table.editorBareTableIsUnique(schemaTable) {
		table.Editor.SetColumns(schemaTable.bareName, columnNames)
	}
}

func (table *ResultsTable) editorBareTableIsUnique(schemaTable editorSchemaTable) bool {
	table.editorSchemaMu.RLock()
	defer table.editorSchemaMu.RUnlock()
	mapped, ok := table.editorSchemaTables[strings.ToLower(schemaTable.bareName)]
	return ok && mapped.qualifiedName == schemaTable.qualifiedName
}

func schemaBulkLoadThreshold() int {
	if App == nil || App.Config() == nil {
		return 0
	}
	return App.Config().SchemaBulkLoadThreshold
}
