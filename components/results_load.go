// Loading the records of a table: the page, the loads that can be cancelled, and the metadata that follows in the background. Moved out of results_table.go unchanged.

package components

import (
	"context"
	"errors"
	"time"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/internal/history"
)

func (table *ResultsTable) SetError(err string, done func()) {
	table.state.error = err

	table.Error.SetText(err)
	table.Error.SetDoneFunc(func(_ int, _ string) {
		table.state.error = ""
		table.Page.HidePage(pageNameTableError)
		closeQuitConfirmation()
		if table.GetIsFiltering() {
			if table.Editor != nil {
				App.SetFocus(table.Editor)
			} else {
				App.SetFocus(table.Filter.Input)
			}
		} else {
			App.SetFocus(table)
		}
		if done != nil {
			done()
		}
	})
	table.Page.ShowPage(pageNameTableError)
	App.SetFocus(table.Error)
	App.ForceDraw()
}

func (table *ResultsTable) SetResultsInfo(text string) {
	table.ResultsInfo.SetText(text)
}

func (table *ResultsTable) SetLoading(show bool) {
	table.state.isLoading = show
	table.Pagination.SetLoading(show)

	if show {
		// The time belongs to the results that are going to be replaced.
		table.SetElapsed(0)
	}
}

func (table *ResultsTable) CancelLoading() bool {
	if table.CancelExport() {
		table.cancelMetadataContext()
		return true
	}

	table.CancelExactCount()

	table.state.loadingMu.Lock()
	cancel := table.state.loadingCancel
	table.state.loadingCancel = nil
	table.state.loadGeneration++
	table.state.loadingMu.Unlock()

	if cancel != nil {
		cancel()
		table.cancelMetadataContext()
		table.SetLoading(false)
		return true
	}
	return false
}

func (table *ResultsTable) startLoad() (context.Context, uint64) {
	// Any new operation supersedes an interactive result stream or export.
	// Clearing each consumer before canceling its context prevents late
	// batches from touching the new table state.
	table.invalidateCSVExport()
	table.invalidateEditorQuery()

	ctx, cancel := context.WithCancel(app.App.Context())

	table.state.loadingMu.Lock()
	previousCancel := table.state.loadingCancel
	table.state.loadingCancel = cancel
	table.state.loadGeneration++
	generation := table.state.loadGeneration
	table.state.loadingMu.Unlock()

	if previousCancel != nil {
		previousCancel()
	}

	table.SetLoading(true)
	table.SetQueryStatus("")
	return ctx, generation
}

func (table *ResultsTable) StartLoad() context.Context {
	ctx, _ := table.startLoad()
	return ctx
}

func (table *ResultsTable) isCurrentLoad(ctx context.Context, generation uint64) bool {
	if ctx == nil || ctx.Err() != nil {
		return false
	}

	table.state.loadingMu.Lock()
	defer table.state.loadingMu.Unlock()
	return table.state.loadGeneration == generation && table.state.loadingCancel != nil
}

func (table *ResultsTable) FetchRecords(onError func(), onSuccess func()) {
	table.fetchRecords(table.GetCurrentSort(), onError, onSuccess)
}

// FetchRecordsPage runs the production Records page orchestration without
// requiring a ResultsTable UI. It preserves the driver's lookahead contract
// while returning only the rows that belong on the visible page.
func FetchRecordsPage(
	ctx context.Context,
	driver drivers.Driver,
	database, table, where, sort string,
	offset, limit int,
) (drivers.PageResult, [][]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if driver == nil {
		return drivers.PageResult{}, nil, errors.New("database driver is nil")
	}

	page, err := driver.GetRecords(ctx, database, table, where, sort, offset, limit)
	if err != nil {
		return page, nil, err
	}
	return page, trimRecordsToPage(page.Rows, limit), nil
}

func (table *ResultsTable) fetchRecords(sort string, onError func(), onSuccess func(), metadataToLoad ...MetadataKind) {
	databaseName := table.GetDatabaseName()
	tableName := table.GetTableName()
	where := ""
	if table.Filter != nil {
		where = table.Filter.GetCurrentFilter()
	}
	countKey := rowCountKey{database: databaseName, table: tableName, where: where}
	table.prepareRowCountIdentity(countKey)
	offset := table.Pagination.GetOffset()
	pageSize := table.Pagination.GetLimit()
	ctx, generation := table.startLoad()
	started := time.Now()

	go func() {
		if !table.isCurrentLoad(ctx, generation) {
			return
		}

		page, visibleRows, err := FetchRecordsPage(ctx, table.DBDriver, databaseName, tableName, where, sort, offset, pageSize)
		elapsed := time.Since(started)
		// A load that is no longer wanted still tells whether the link works.
		table.noteConnection(err)
		logDatabaseOperation(ctx, "fetch_records", started, map[string]any{
			"database": databaseName,
			"table":    tableName,
			"offset":   offset,
			"limit":    pageSize,
			"rows":     max(len(page.Rows)-1, 0),
		}, err)
		if !table.isCurrentLoad(ctx, generation) {
			return
		}

		if err != nil {
			App.QueueUpdateDraw(func() {
				if !table.isCurrentLoad(ctx, generation) {
					return
				}
				table.SetError(err.Error(), onError)
				table.SetLoading(false)
			})
			return
		}

		App.QueueUpdateDraw(func() {
			if !table.isCurrentLoad(ctx, generation) {
				return
			}

			if where != "" && page.Query != "" {
				if err := history.AddQueryToHistory(table.connectionIdentifier, page.Query); err != nil {
					logger.Error("Failed to add filter query to history", map[string]any{"error": err, "query": page.Query, "connection": table.connectionIdentifier})
				}
			}

			table.setColumnInfo(page.Columns)
			table.SetRecords(visibleRows)
			table.Select(1, 0)
			table.Pagination.SetPageInfo(max(len(visibleRows)-1, 0), page.HasNextPage)
			table.SetLoading(false)
			table.SetElapsed(elapsed)
			table.noteLiveColumns(databaseName, tableName, visibleRows, page.Columns)
			logFirstUsefulResult("records", started, map[string]any{
				"database": databaseName,
				"table":    tableName,
				"rows":     max(len(visibleRows)-1, 0),
			})

			if onSuccess != nil {
				onSuccess()
			}
			if table.Menu != nil {
				table.startAutomaticRowCount(countKey)
			}
		})

		// QueueUpdateDraw returns only after the page has been rendered, so
		// structural metadata and row counts cannot delay the first useful
		// Records paint.
		go table.loadRecordsMetadata(ctx, generation, databaseName, tableName, metadataToLoad...)
	}()
}

func trimRecordsToPage(rows [][]string, pageSize int) [][]string {
	if pageSize <= 0 {
		pageSize = drivers.DefaultRowLimit
	}
	if len(rows) <= 1 || len(rows)-1 <= pageSize {
		return rows
	}

	visibleRows := make([][]string, 0, pageSize+1)
	visibleRows = append(visibleRows, rows[0])
	visibleRows = append(visibleRows, rows[1:pageSize+1]...)
	return visibleRows
}

func (table *ResultsTable) loadRecordsMetadata(ctx context.Context, generation uint64, databaseName, tableName string, kinds ...MetadataKind) {
	if !table.isCurrentLoad(ctx, generation) {
		return
	}
	if len(kinds) == 0 {
		kinds = metadataKinds
	}

	// Records refreshes pass only PrimaryKeys here. A valid local PK result is
	// already sufficient, while an unloaded/failed result may be retried.
	if len(kinds) == 1 && kinds[0] == MetadataPrimaryKeys && table.GetMetadataState(MetadataPrimaryKeys) == MetadataReady {
		return
	}

	// Each requested metadata kind has its own cache entry and worker. Starting
	// them without waiting preserves Records as the only operation on the
	// critical path and allows independent metadata calls to overlap.
	for _, kind := range kinds {
		table.loadMetadataKind(ctx, generation, databaseName, tableName, kind)
	}
}

func (table *ResultsTable) updateMetadataRows(menuOption int, rows [][]string) {
	if table.Menu != nil && table.Menu.GetSelectedOption() == menuOption {
		table.UpdateRows(rows)
	}
}
