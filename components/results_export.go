// The export of results to CSV: the modal, the runs that can be cancelled and the writing of the rows. Moved out of results_table.go unchanged.

package components

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/helpers"
)

type csvExportRun struct {
	ctx        context.Context
	cancel     context.CancelFunc
	generation uint64
	finalPath  string

	mu           sync.Mutex
	rowsWritten  int
	wasCancelled bool
}

func (run *csvExportRun) setRowsWritten(rows int) {
	run.mu.Lock()
	if rows > run.rowsWritten {
		run.rowsWritten = rows
	}
	run.mu.Unlock()
}

func (run *csvExportRun) rows() int {
	run.mu.Lock()
	defer run.mu.Unlock()
	return run.rowsWritten
}

func (run *csvExportRun) cancelAndGetRows() int {
	run.mu.Lock()
	run.wasCancelled = true
	rows := run.rowsWritten
	run.mu.Unlock()
	return rows
}

func (run *csvExportRun) canceled() bool {
	run.mu.Lock()
	defer run.mu.Unlock()
	return run.wasCancelled
}

func (table *ResultsTable) invalidateCSVExport() {
	table.exportMu.Lock()
	run := table.activeExport
	table.activeExport = nil
	table.exportMu.Unlock()

	if run != nil {
		run.cancelAndGetRows()
		if run.cancel != nil {
			run.cancel()
		}
	}
}

func (table *ResultsTable) beginCSVExport() *csvExportRun {
	// A full export has its own lifecycle; do not wait for or share an
	// interactive exact-count operation.
	table.CancelExactCount()
	ctx, generation := table.startLoad()
	run := &csvExportRun{ctx: ctx, cancel: func() {}, generation: generation}

	// startLoad owns the cancellation stored in ResultsTableState. Capture it
	// for a dedicated export cancellation path without exposing generic load
	// state to the CSV worker.
	table.state.loadingMu.Lock()
	if table.state.loadGeneration == generation && table.state.loadingCancel != nil {
		run.cancel = table.state.loadingCancel
	}
	table.state.loadingMu.Unlock()

	table.exportMu.Lock()
	table.activeExport = run
	table.exportMu.Unlock()
	if table.Pagination != nil {
		table.Pagination.ClearResultStatus()
	}
	return run
}

func (table *ResultsTable) isCurrentCSVExport(run *csvExportRun) bool {
	if run == nil || run.canceled() {
		return false
	}
	table.exportMu.Lock()
	defer table.exportMu.Unlock()
	return table.activeExport == run
}

func (table *ResultsTable) updateCSVExportProgress(run *csvExportRun, rows int) {
	if run == nil || !table.isCurrentCSVExport(run) {
		return
	}
	run.setRowsWritten(rows)
	App.QueueUpdateDraw(func() {
		if !table.isCurrentCSVExport(run) || table.Pagination == nil {
			return
		}
		table.Pagination.SetResultStatus(fmt.Sprintf("Exporting… %d rows written", run.rows()))
	})
}

// finishCSVExport applies the terminal state for an export. It must run on
// the UI goroutine so a canceled or superseded worker can never show a stale
// success modal.
func (table *ResultsTable) finishCSVExport(run *csvExportRun, exportErr error) bool {
	if run == nil {
		return false
	}

	table.exportMu.Lock()
	if table.activeExport != run {
		table.exportMu.Unlock()
		return false
	}
	table.activeExport = nil
	rows := run.rows()
	canceled := run.canceled() || run.ctx.Err() != nil || errors.Is(exportErr, context.Canceled)
	table.exportMu.Unlock()

	table.state.loadingMu.Lock()
	if table.state.loadGeneration == run.generation {
		table.state.loadingCancel = nil
	}
	table.state.loadingMu.Unlock()
	table.SetLoading(false)

	if canceled {
		if table.Pagination != nil {
			table.Pagination.SetResultStatus(fmt.Sprintf("Export canceled after %d rows written", rows))
		}
		return true
	}
	if exportErr != nil {
		if table.Pagination != nil {
			table.Pagination.ClearResultStatus()
		}
		table.SetError("Failed to export CSV: "+exportErr.Error(), nil)
		return true
	}

	if table.Pagination != nil {
		table.Pagination.ClearResultStatus()
	}
	table.showExportSuccessModal(run.finalPath, rows)
	return true
}

// CancelExport cancels the active CSV export, including the database context
// used by a full table or query export. It returns false when no export is
// running.
func (table *ResultsTable) CancelExport() bool {
	table.exportMu.Lock()
	run := table.activeExport
	if run == nil {
		table.exportMu.Unlock()
		return false
	}
	table.activeExport = nil
	rows := run.cancelAndGetRows()
	table.exportMu.Unlock()

	if run.cancel != nil {
		run.cancel()
	}
	table.state.loadingMu.Lock()
	if table.state.loadGeneration == run.generation {
		table.state.loadingCancel = nil
		table.state.loadGeneration++
	}
	table.state.loadingMu.Unlock()
	table.SetLoading(false)
	if table.Pagination != nil {
		table.Pagination.SetResultStatus(fmt.Sprintf("Export canceled after %d rows written", rows))
	}
	return true
}

// CancelActiveExport is the explicit alias used by callers that distinguish
// an export operation from ordinary table loading.
func (table *ResultsTable) CancelActiveExport() bool {
	return table.CancelExport()
}

func (table *ResultsTable) showCSVExportModal() {
	table.showCSVExportModalAt("")
}

// showCSVExportModalAt is the export window with a path already in it, as the
// command :export asks. The export itself still waits for the person to confirm.
func (table *ResultsTable) showCSVExportModalAt(initialPath string) {
	databaseName := table.GetDatabaseName()
	tableName := table.GetTableName()
	isQueryResult := table.Editor != nil
	// Editor tabs are the only non-paginated ResultsTable instances. A table
	// view keeps both scopes even while its identity is still being populated.
	hasPagination := !isQueryResult

	rowCount := max(len(table.GetRecords())-1, 0)
	canExportAll := isQueryResult && table.canExportAllQueryResults()
	unavailableReason := ""
	if isQueryResult && !canExportAll {
		unavailableReason = table.queryExportAllUnavailableReason()
	}
	opts := CSVExportOptions{
		DatabaseName:               cmp.Or(databaseName, "database"),
		TableName:                  cmp.Or(tableName, "query_result"),
		HasPagination:              hasPagination,
		RowCount:                   rowCount,
		IsQueryResult:              isQueryResult,
		CanExportAll:               canExportAll,
		ExportAllUnavailableReason: unavailableReason,
		InitialPath:                initialPath,
	}

	modal := NewCSVExportModal(opts, func(filePath string, scope CSVExportScope, batchSize int) {
		query := table.lastEditorQuery()
		queryDatabase := table.state.lastEditorDatabase
		where := ""
		sort := ""
		if !isQueryResult {
			if table.Filter != nil {
				where = table.Filter.GetCurrentFilter()
			}
			sort = cmp.Or(table.GetCurrentSort(), table.GetPrimaryKeySort())
			if sort == "" {
				if records := table.GetRecords(); len(records) > 0 && len(records[0]) > 0 {
					sort = keyOrderBy(table.dialect(), []string{records[0][0]})
				}
			}
		}

		run := table.beginCSVExport()
		run.finalPath = filePath
		App.SetFocus(table)
		App.ForceDraw()

		// Snapshot visible data on the UI loop. Edits/new queries can replace
		// or mutate the live Records slice while a file write is in progress.
		var visibleRecords [][]string
		if scope == ExportCurrentPage || scope == ExportVisibleResults || (isQueryResult && scope == ExportAllRecords) {
			for _, row := range table.GetRecords() {
				visibleRecords = append(visibleRecords, append([]string(nil), row...))
			}
		}
		go func() {
			if run.ctx.Err() != nil {
				return
			}

			progress := func(rows int) {
				table.updateCSVExportProgress(run, rows)
			}
			var exportErr error

			switch {
			case scope == ExportCurrentPage || scope == ExportVisibleResults || (isQueryResult && scope == ExportAllRecords):
				_, exportErr = table.exportRecordsWithContext(run.ctx, filePath, visibleRecords, isQueryResult, progress)
			case isQueryResult && scope == ExportAllResults:
				_, exportErr = table.exportAllQueryResults(run.ctx, filePath, queryDatabase, query, progress)
			case !isQueryResult && scope == ExportAllRecords:
				_, exportErr = table.exportAllRecordsInBatchesWithProgress(
					run.ctx, filePath, databaseName, tableName, where, sort, batchSize, progress,
				)
			default:
				exportErr = errors.New("unsupported CSV export scope")
			}

			if run.ctx.Err() != nil && exportErr == nil {
				exportErr = run.ctx.Err()
			}

			App.QueueUpdateDraw(func() {
				table.finishCSVExport(run, exportErr)
				App.ForceDraw()
			})
		}()
	})

	mainPages.AddPage(pageNameCSVExport, modal, true, true)
}

func (table *ResultsTable) canExportAllQueryResults() bool {
	query := table.lastEditorQuery()
	resultAvailable := table.state.editorResultAvailable || len(table.state.records) > 0
	if query == "" || !table.state.lastEditorQueryReplaySafe || !isReplaySafeQuery(query) || !resultAvailable {
		return false
	}
	_, streamingSupported := table.DBDriver.(drivers.QueryStreamer)
	return streamingSupported
}

func (table *ResultsTable) queryExportAllUnavailableReason() string {
	query := table.lastEditorQuery()
	if table.queryHasParameters(query) {
		return "the query has parameters: Export All would run it again without their values"
	}
	if query == "" || !table.state.lastEditorQueryReplaySafe || !isReplaySafeQuery(query) {
		return "query is not classified as replay-safe"
	}
	if !table.state.editorResultAvailable && len(table.state.records) == 0 {
		return "no query result has been shown"
	}
	if table.DBDriver == nil {
		return "no streaming database driver is available"
	}
	if _, ok := table.DBDriver.(drivers.QueryStreamer); !ok {
		return "the database driver does not support streaming"
	}
	return "Export All is unavailable"
}

func (table *ResultsTable) lastEditorQuery() string {
	return table.state.lastEditorQuery
}

// exportCurrentPage exports the current page records (already in memory) to CSV.
// Returns the number of rows written (excluding header) and any error.
func (table *ResultsTable) exportCurrentPage(filePath string) (int, error) {
	return table.exportCurrentPageWithContext(context.Background(), filePath, nil)
}

func (table *ResultsTable) exportCurrentPageWithContext(ctx context.Context, filePath string, onProgress func(int)) (int, error) {
	return table.exportRecordsWithContext(ctx, filePath, table.GetRecords(), table.Editor != nil, onProgress)
}

func (table *ResultsTable) exportRecordsWithContext(ctx context.Context, filePath string, records [][]string, raw bool, onProgress func(int)) (rows int, err error) {
	started := time.Now()
	defer func() {
		logDatabaseOperation(ctx, "export_visible_results", started, map[string]any{
			"connection": table.connectionIdentifier,
			"rows":       rows,
		}, err)
	}()

	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}

	writer, err := helpers.NewCSVWriter(filePath)
	if err != nil {
		return 0, err
	}
	defer writer.Abort()

	if raw && len(records) > 0 {
		err = writer.WriteBatch(records[0], records[1:], true)
	} else {
		err = writer.WriteRecords(records, true)
	}
	if err != nil {
		return 0, err
	}
	if onProgress != nil {
		onProgress(writer.RowCount())
	}
	if err := ctx.Err(); err != nil {
		return writer.RowCount(), err
	}
	if err := writer.Commit(); err != nil {
		return writer.RowCount(), err
	}
	return writer.RowCount(), nil
}

// exportAllRecordsInBatches exports all records using bounded page fetching.
// It stops only when a returned page proves the end, never asking for an exact
// count and never consulting the interactive max_query_rows cap.
func (table *ResultsTable) exportAllRecordsInBatchesWithProgress(
	ctx context.Context,
	filePath, databaseName, tableName, where, sort string,
	batchSize int,
	onProgress func(int),
) (rows int, err error) {
	started := time.Now()
	defer func() {
		logDatabaseOperation(ctx, "export_all_records", started, map[string]any{
			"database": databaseName,
			"table":    tableName,
			"rows":     rows,
		}, err)
	}()

	if ctx == nil {
		ctx = context.Background()
	}
	if batchSize <= 0 {
		batchSize = defaultBatchSize
	}

	writer, err := helpers.NewCSVWriter(filePath)
	if err != nil {
		return 0, err
	}
	defer writer.Abort()

	for offset := 0; ; offset += batchSize {
		if err := ctx.Err(); err != nil {
			return writer.RowCount(), err
		}
		page, err := table.DBDriver.GetRecords(
			ctx, databaseName, tableName, where, sort, offset, batchSize,
		)
		if err != nil {
			return writer.RowCount(), err
		}
		if err := ctx.Err(); err != nil {
			return writer.RowCount(), err
		}

		if len(page.Rows) == 0 {
			break
		}
		if err := writer.WriteRecords(page.Rows, offset == 0); err != nil {
			return writer.RowCount(), err
		}
		if onProgress != nil {
			onProgress(writer.RowCount())
		}

		// A header-only batch is definitive even if a faulty driver reports a
		// stale HasNextPage flag.
		if len(page.Rows) <= 1 || !page.HasNextPage {
			break
		}
	}

	if err := ctx.Err(); err != nil {
		return writer.RowCount(), err
	}
	if err := writer.Commit(); err != nil {
		return writer.RowCount(), err
	}
	return writer.RowCount(), nil
}

// ExportAllQueryResults reexecutes one replay-safe editor statement and writes
// every streamed row. maxRows is deliberately zero: interactive result caps
// must never limit a full export. It is also the production-neutral seam used
// by the credential-free performance harness.
func ExportAllQueryResults(
	ctx context.Context,
	driver drivers.Driver,
	filePath, database, query string,
	onProgress func(int),
) (rows int, err error) {
	if !isReplaySafeQuery(query) {
		return 0, errors.New("query is not classified as replay-safe for Export All Results")
	}
	streamer, ok := driver.(drivers.QueryStreamer)
	if !ok {
		return 0, errors.New("driver does not support streaming Export All Results")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}

	writer, err := helpers.NewCSVWriter(filePath)
	if err != nil {
		return 0, err
	}
	defer writer.Abort()

	headerWritten := false
	var columns []string
	onBatch := func(batch drivers.QueryBatch) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		batchColumns := batch.Columns
		if len(batchColumns) == 0 {
			batchColumns = columns
		} else {
			columns = append(columns[:0], batchColumns...)
		}
		if len(batch.Rows) > 0 && len(batchColumns) == 0 {
			return errors.New("query stream returned rows without columns")
		}
		if err := writer.WriteBatch(batchColumns, batch.Rows, !headerWritten); err != nil {
			return err
		}
		if len(batchColumns) > 0 {
			headerWritten = true
		}
		if onProgress != nil {
			onProgress(writer.RowCount())
		}
		return ctx.Err()
	}

	result, err := streamer.StreamQuery(ctx, database, query, 0, onBatch)
	if err != nil {
		return writer.RowCount(), err
	}
	if err := ctx.Err(); err != nil {
		return writer.RowCount(), err
	}
	if !headerWritten && len(result.Columns) > 0 {
		if err := writer.WriteBatch(result.Columns, nil, true); err != nil {
			return writer.RowCount(), err
		}
		headerWritten = true
		if onProgress != nil {
			onProgress(writer.RowCount())
		}
	}
	if err := writer.Commit(); err != nil {
		return writer.RowCount(), err
	}
	return writer.RowCount(), nil
}

// exportAllQueryResults is the UI/logging wrapper around the production export
// seam above.
func (table *ResultsTable) exportAllQueryResults(
	ctx context.Context,
	filePath, database, query string,
	onProgress func(int),
) (rows int, err error) {
	started := time.Now()
	defer func() {
		logDatabaseOperation(ctx, "export_all_query_results", started, map[string]any{
			"connection": table.connectionIdentifier,
			"rows":       rows,
		}, err)
	}()

	return ExportAllQueryResults(ctx, table.DBDriver, filePath, database, query, onProgress)
}

func (table *ResultsTable) showExportSuccessModal(filePath string, rowCount int) {
	modal := tview.NewModal()
	modal.SetText(fmt.Sprintf("Successfully exported %d rows to:\n%s", rowCount, filePath))
	modal.AddButtons([]string{"OK"})
	modal.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	modal.SetBorderStyle(tcell.StyleDefault.Background(app.Styles.PrimitiveBackgroundColor))
	modal.SetTextColor(app.Styles.PrimaryTextColor)
	modal.SetButtonActivatedStyle(
		tcell.StyleDefault.
			Background(app.Styles.InverseTextColor).
			Foreground(app.Styles.ContrastSecondaryTextColor),
	)
	modal.SetDoneFunc(func(_ int, _ string) {
		mainPages.RemovePage(pageNameCSVExportSuccess)
	})

	mainPages.AddPage(pageNameCSVExportSuccess, modal, true, true)
	App.SetFocus(modal)
}
