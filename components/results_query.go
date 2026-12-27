// Running a query of the editor and streaming its rows: the run that can be cancelled, the batches that arrive, the budget of memory and the history. Moved out of results_table.go unchanged.

package components

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/internal/coltype"
	"github.com/jorgerojas26/lazysql/internal/history"
	"github.com/jorgerojas26/lazysql/internal/params"
	"github.com/jorgerojas26/lazysql/internal/resultbudget"
	"github.com/jorgerojas26/lazysql/internal/telemetry"
	"github.com/jorgerojas26/lazysql/models"
)

type editorQueryRun struct {
	database              string
	generation            uint64
	cancel                context.CancelFunc
	cancelRequested       bool
	started               time.Time
	firstUsefulResultOnce sync.Once
	// budget bounds the memory that the result keeps; the stream is stopped when
	// it is used up (see internal/resultbudget and result_budget_layout.go).
	// columnsCounted is set when the header has been put in it.
	budget         *resultbudget.Budget
	columnsCounted bool

	// bound is a query with parameters: sql is what is sent, with the
	// placeholders of the driver, and args are the values for them (see
	// internal/params). The history and the export keep the text that was
	// written.
	bound bool
	sql   string
	args  []any
	// lead are the statements of a script that run before the one in sql, each
	// with its own values, in the same transaction when there is one.
	lead []params.Bound
	// script are the statements of a query that are run one at a time (see
	// results_script.go), and wrap that they are one transaction.
	script []params.Bound
	wrap   bool

	// tx is the transaction the query runs in, nil for one that runs on the pool
	// as it always did (see tx_table.go).
	tx *drivers.Transaction
}

// errResultBudget stops the stream of a query whose rows have used the memory
// that an interactive result may take. It is not a failure: the rows that fit
// are shown, and the status says why there are no more.
var errResultBudget = errors.New("result memory budget reached")

func (table *ResultsTable) subscribeToEditorChanges() {
	ch := table.Editor.Subscribe()

	for stateChange := range ch {
		switch stateChange.Key {
		case eventSQLEditorQuery:
			query := stateChange.Value.(string)
			if strings.TrimSpace(query) == "" {
				continue
			}
			usage.Feature(telemetry.QueryExecute)

			if table.refusedByReadOnly(query) {
				continue
			}

			// A [PARAMS] comment that is wrong stops the query here, before the write
			// guard asks about it or anything is run.
			if table.refusedByInlineParams(query) {
				continue
			}

			// BEGIN, COMMIT and ROLLBACK belong to the transaction workspace, and a
			// transaction that has failed refuses what it is given.
			if table.routeThroughTransaction(query) {
				continue
			}

			// A script that changes something may need to be confirmed first; the
			// question runs it when it is answered with yes.
			if table.guardEditorQuery(query) {
				continue
			}

			// A query with parameters waits for their values; the prompt runs it.
			table.startEditorQuery(query)

		case eventSQLEditorAnalyze:
			query := stateChange.Value.(string)
			App.QueueUpdateDraw(func() {
				table.openAnalyze(query)
			})

		case eventSQLEditorEscape:
			// The editor invokes CancelActiveQuery directly for an active query
			// and leaves through its leave callback, so this event is only a
			// fallback for editors without one.
			App.QueueUpdateDraw(table.leaveEditor)
		}
	}
}

// leaveEditor hands focus from the SQL editor to the results table. The editor
// calls it from inside the Escape key event, so the next key already goes to
// the table.
func (table *ResultsTable) leaveEditor() {
	table.SetIsFiltering(false)
	App.SetFocus(table)
	table.HighlightTable()
	table.Editor.SetBlur()
	table.SetInputCapture(table.tableInputCapture)
}

func leadingQueryVerb(query string) string {
	for _, token := range tokenize(query) {
		if token.Type == TokenComment || token.Type == TokenWhitespace {
			continue
		}
		if token.Type == TokenKeyword || token.Type == TokenIdentifier {
			return strings.ToUpper(query[token.Start:token.End])
		}
		// Do not look beyond other syntax.
		return ""
	}
	return ""
}

// isSchemaMutatingQuery identifies the leading DDL verb independently of
// whether the statement is eligible for automatic export replay.
func isSchemaMutatingQuery(query string) bool {
	switch leadingQueryVerb(query) {
	case "ALTER", "COMMENT", "CREATE", "DROP", "GRANT", "RENAME", "REVOKE", "TRUNCATE":
		return true
	default:
		return false
	}
}

func (table *ResultsTable) beginEditorQuery(generation uint64) *editorQueryRun {
	run := &editorQueryRun{generation: generation, started: time.Now(), database: table.GetDatabaseName()}
	run.budget = resultbudget.NewMeasured(table.resultMemoryBudget(), resultbudget.NewMeasure(resultLayout()))
	table.state.loadingMu.Lock()
	if table.state.loadGeneration == generation {
		run.cancel = table.state.loadingCancel
	}
	table.state.loadingMu.Unlock()

	table.queryMu.Lock()
	table.activeQuery = run
	table.queryMu.Unlock()
	return run
}

// editorQueryActive says whether a query of the editor is still running or
// still sending its rows.
//
// A query that was canceled (Esc) is not active: the load that it belonged to
// is over, even though its run is only dropped when the next one starts.
func (table *ResultsTable) editorQueryActive() bool {
	table.queryMu.Lock()
	run := table.activeQuery
	table.queryMu.Unlock()

	if run == nil {
		return false
	}

	table.state.loadingMu.Lock()
	defer table.state.loadingMu.Unlock()

	return table.state.loadGeneration == run.generation
}

func (table *ResultsTable) invalidateEditorQuery() {
	table.queryMu.Lock()
	table.activeQuery = nil
	table.queryMu.Unlock()
}

func (table *ResultsTable) isCurrentEditorQuery(run *editorQueryRun) bool {
	if run == nil {
		return false
	}
	table.queryMu.Lock()
	defer table.queryMu.Unlock()
	return table.activeQuery == run
}

func (table *ResultsTable) finishEditorQuery(run *editorQueryRun) bool {
	if run == nil {
		return false
	}
	table.queryMu.Lock()
	if table.activeQuery != run {
		table.queryMu.Unlock()
		return false
	}
	table.activeQuery = nil
	table.queryMu.Unlock()

	table.state.loadingMu.Lock()
	if table.state.loadGeneration == run.generation {
		table.state.loadingCancel = nil
	}
	table.state.loadingMu.Unlock()
	return true
}

// IsQueryActive reports whether an interactive SQL result query is currently
// running. It is intentionally separate from the generic table loading state.
func (table *ResultsTable) IsQueryActive() bool {
	table.queryMu.Lock()
	defer table.queryMu.Unlock()
	return table.activeQuery != nil
}

// CancelActiveQuery cancels only an active SQL-editor result query. It returns
// false when Escape should retain its normal editor/table behavior.
func (table *ResultsTable) CancelActiveQuery() bool {
	table.queryMu.Lock()
	run := table.activeQuery
	if run == nil {
		table.queryMu.Unlock()
		return false
	}
	if run.cancelRequested {
		table.queryMu.Unlock()
		return true
	}
	run.cancelRequested = true
	// Stop accepting batches immediately. The stream's context is still
	// canceled below, while already rendered rows remain in the table.
	table.activeQuery = nil
	table.queryMu.Unlock()

	table.CancelExactCount()
	table.state.loadingMu.Lock()
	var cancel context.CancelFunc
	if table.state.loadGeneration == run.generation {
		cancel = table.state.loadingCancel
		table.state.loadingCancel = nil
		table.state.loadGeneration++
	}
	table.state.loadingMu.Unlock()
	if cancel != nil {
		cancel()
	}
	// The captured cancel is idempotent and protects against a load transition
	// racing with this cancellation request.
	if run.cancel != nil {
		run.cancel()
	}
	table.SetLoading(false)
	count := table.editorQueryRowCount()
	if count == 0 {
		table.SetQueryStatus("Query canceled")
	} else {
		table.SetQueryStatus(fmt.Sprintf("%d rows — partial result: query canceled", count))
	}
	return true
}

// CancelQuery is an alias for callers that use the shorter command-oriented
// name.
func (table *ResultsTable) CancelQuery() bool {
	return table.CancelActiveQuery()
}

func (table *ResultsTable) editorQueryRowCount() int {
	records := table.GetRecords()
	if len(records) == 0 {
		return 0
	}
	return len(records) - 1
}

func (table *ResultsTable) SetQueryStatus(status string) {
	table.state.queryStatus = status
	if table.Pagination != nil {
		table.Pagination.SetResultStatus(status)
	}
}

func (table *ResultsTable) GetQueryStatus() string {
	return table.state.queryStatus
}

func (table *ResultsTable) appendEditorQueryBatch(batch drivers.QueryBatch) {
	records := table.GetRecords()

	// The batches that follow the first one only add rows. The rows that are
	// shown stay as they are: building every cell again for every batch made a
	// result of a thousand rows take seconds to arrive, and put the selection
	// back on the first row each time, so the view could not be scrolled while
	// the rows came in.
	if len(records) > 0 && table.state.searchFull == nil {
		if len(batch.Rows) == 0 {
			return
		}

		first := len(records)
		records = append(records, batch.Rows...)
		table.state.records = records
		if table.Editor != nil {
			table.state.editorResultAvailable = true
		}
		table.addRowsFrom(records, first)
		if first == 1 {
			// Only the header was there, so nothing could be selected yet.
			table.Select(1, 0)
		}
		table.stylePlan()

		return
	}

	if len(records) == 0 && len(batch.Columns) > 0 {
		columns := append([]string(nil), batch.Columns...)
		records = append(records, columns)
		table.state.resultSerial++
		// What the columns are comes with the first batch, before any row is
		// put in the table, so the first paint already has it.
		table.setColumnInfo(append([]coltype.Column(nil), batch.ColumnInfo...))
	}
	if len(batch.Rows) > 0 {
		records = append(records, batch.Rows...)
	}
	if len(records) > 0 {
		table.SetRecords(records)
	}
}

func (table *ResultsTable) showEditorQueryResults() {
	table.SetIsFiltering(false)
	closeQuitConfirmation()
	table.HighlightTable()
	if table.Editor != nil {
		table.Editor.SetBlur()
	}
	table.SetInputCapture(table.tableInputCapture)
	if table.EditorPages != nil {
		table.EditorPages.SwitchToPage(pageNameTableEditorTable)
	}
	App.SetFocus(table)
}

// resultMemoryBudget is the bytes that the rows of an interactive result may
// take. It does not depend on max_query_rows: with that at 0 (no limit) it is
// the only bound on the result.
func (table *ResultsTable) resultMemoryBudget() int64 {
	config := App.Config()
	if config == nil {
		return int64(models.DefaultMaxResultMemoryMB) << 20
	}

	return config.ResultMemoryBudget()
}

func (table *ResultsTable) maxInteractiveQueryRows() int {
	config := App.Config()
	if config == nil {
		return models.DefaultMaxQueryRows
	}
	if config.MaxQueryRows < 0 {
		return models.DefaultMaxQueryRows
	}
	return config.MaxQueryRows
}

func (table *ResultsTable) renderEditorQueryBatch(ctx context.Context, run *editorQueryRun, batch drivers.QueryBatch) error {
	if ctx == nil || ctx.Err() != nil || !table.isCurrentEditorQuery(run) {
		return context.Canceled
	}

	// Take the rows that fit in the memory of the result. The ones that do not
	// are dropped and the stream is told to stop once this batch is shown.
	budgetReached := false
	if run.budget != nil {
		// The columns come with the first batch, once; they are part of what the
		// result keeps, and are never refused.
		if len(batch.Columns) > 0 && !run.columnsCounted {
			run.columnsCounted = true
			run.budget.Account(batch.Columns)
		}

		admitted, exceeded := run.budget.Admit(batch.Rows)
		batch.Rows = batch.Rows[:admitted]
		budgetReached = exceeded
	}

	applied := false
	App.QueueUpdateDraw(func() {
		if ctx.Err() != nil || !table.isCurrentEditorQuery(run) {
			return
		}
		firstPaint := len(table.GetRecords()) == 0
		table.appendEditorQueryBatch(batch)
		if len(batch.Columns) > 0 || len(batch.Rows) > 0 {
			table.state.editorResultAvailable = true
		}
		table.Pagination.SetPageInfo(table.editorQueryRowCount(), true)
		if firstPaint {
			table.showEditorQueryResults()
			run.firstUsefulResultOnce.Do(func() {
				logFirstUsefulResult("query_editor", run.started, map[string]any{
					"connection":          table.connectionIdentifier,
					"rows_in_first_batch": len(batch.Rows),
				})
			})
		}
		applied = true
	})
	if !applied {
		return context.Canceled
	}
	if budgetReached {
		return errResultBudget
	}
	return nil
}

func (table *ResultsTable) streamEditorQuery(ctx context.Context, run *editorQueryRun, query string) (drivers.QueryStreamResult, error) {
	started := time.Now()
	onBatch := func(batch drivers.QueryBatch) error {
		return table.renderEditorQueryBatch(ctx, run, batch)
	}

	if streamer, ok := table.editorStreamer(run); ok {
		result, err := streamer(ctx, run.database, query, table.maxInteractiveQueryRows(), onBatch)
		// Reaching the memory budget is how the stream is meant to end then.
		logErr := err
		if errors.Is(err, errResultBudget) {
			logErr = nil
		}
		logDatabaseOperation(ctx, "stream_query", started, map[string]any{
			"connection":      table.connectionIdentifier,
			"rows":            result.Rows,
			"truncated":       result.Truncated,
			"memory_budgeted": errors.Is(err, errResultBudget),
			"streaming":       true,
		}, logErr)
		return result, err
	}

	// Drivers without the optional streaming capability still use the final
	// context-aware query contract as a cancellable fallback. It has no place for
	// the values of a query that has parameters.
	if run != nil && run.bound {
		return drivers.QueryStreamResult{}, errNoValuesForDriver
	}
	rows, count, err := table.DBDriver.ExecuteQuery(ctx, run.database, query)
	result := drivers.QueryStreamResult{Rows: count}
	if err != nil {
		logDatabaseOperation(ctx, "execute_query", started, map[string]any{
			"connection": table.connectionIdentifier,
			"rows":       result.Rows,
			"streaming":  false,
		}, err)
		return result, err
	}
	if len(rows) > 0 {
		result.Columns = append([]string(nil), rows[0]...)
		data := rows[1:]
		maxRows := table.maxInteractiveQueryRows()
		if maxRows > 0 && len(data) > maxRows {
			result.Truncated = true
			data = data[:maxRows]
		}
		result.Rows = len(data)
		if err := onBatch(drivers.QueryBatch{Columns: result.Columns, Rows: data}); err != nil {
			logDatabaseOperation(ctx, "execute_query", started, map[string]any{
				"connection": table.connectionIdentifier,
				"rows":       result.Rows,
				"truncated":  result.Truncated,
				"streaming":  false,
			}, err)
			return result, err
		}
	}
	logDatabaseOperation(ctx, "execute_query", started, map[string]any{
		"connection": table.connectionIdentifier,
		"rows":       result.Rows,
		"truncated":  result.Truncated,
		"streaming":  false,
	}, nil)
	return result, nil
}

func (table *ResultsTable) addEditorQueryToHistory(query string) {
	if err := history.AddQueryToHistory(table.connectionIdentifier, query); err != nil {
		logger.Error("Failed to add dispatched SQL-editor query to history", map[string]any{"error": err, "query": query, "connection": table.connectionIdentifier})
	}
}

// noteConnection tells the monitor of the connection how a use of the database
// ended, so that the bar can show a connection that is lost.
func (table *ResultsTable) noteConnection(err error) {
	if table.Home != nil {
		table.Home.connMonitor.Note(err)
	}
}

// tabBadge is what the tab of this table says about it: whether it has a place
// for a mark at all (only the tabs of editors do), and the mark. The mark is
// chosen by tabMark.
func (table *ResultsTable) tabBadge() (slot bool, mark string) {
	if table.Editor == nil || table.Editor.ed == nil {
		return false, ""
	}

	mark = tabMark(table.IsQueryActive(), table.Editor.RunFailed(), table.Editor.Modified())

	return true, transactionMark(table.openTransaction(), mark)
}

// recordEditorOutcome tells the history how a query from the editor ended: the
// status, how long it took, and the rows it gave (a negative count is "not
// known", as for a statement that changes data).
func (table *ResultsTable) recordEditorOutcome(canceled bool, query string, err error, rows int, elapsed time.Duration) {
	outcome := models.QueryOutcome{Status: models.QueryStatusOK, Duration: elapsed}

	switch {
	case canceled || errors.Is(err, context.Canceled):
		outcome.Status = models.QueryStatusCanceled
	case err != nil:
		outcome.Status = models.QueryStatusError
		outcome.Error = err.Error()
	}

	// A failed or canceled query may still have shown some rows; a count of
	// zero says nothing there.
	if rows > 0 || (rows == 0 && outcome.Status == models.QueryStatusOK) {
		outcome.Rows = &rows
	}

	if table.Editor != nil {
		table.Editor.NoteRunResult(outcome.Status == models.QueryStatusError)
	}

	// A canceled query says nothing about the link.
	if outcome.Status != models.QueryStatusCanceled {
		table.noteConnection(err)
	}

	if recordErr := history.RecordQueryOutcome(table.connectionIdentifier, query, outcome); recordErr != nil {
		logger.Error("Failed to record the outcome of a SQL-editor query", map[string]any{"error": recordErr, "query": query, "connection": table.connectionIdentifier})
	}
}

func (table *ResultsTable) runEditorStreamQuery(ctx context.Context, run *editorQueryRun, query string) {
	if run != nil && run.cancel != nil {
		defer run.cancel()
	}
	if ctx == nil || ctx.Err() != nil || !table.isCurrentEditorQuery(run) {
		return
	}

	// The invocation below is the dispatch boundary. Recording immediately
	// before it captures completed, truncated, canceled, and post-dispatch
	// failed queries while validation failures never reach history.
	table.addEditorQueryToHistory(query)
	result, err := table.streamEditorQuery(ctx, run, query)
	elapsed := time.Since(run.started)
	txOut := table.recordTransactionStatement(run, query, err, ctx.Err() != nil, result.Rows, elapsed)
	defer table.announceTransaction(txOut)
	// A result that was cut at its memory budget is a result, not a failure.
	budgetReached := errors.Is(err, errResultBudget)
	outcomeErr := err
	if budgetReached {
		outcomeErr = nil
	}
	// It runs when the function ends, after the result has been handed to the
	// UI, so that writing the history file never delays the first rows.
	// The context is asked now: it is canceled again when the function ends.
	defer table.recordEditorOutcome(ctx.Err() != nil, query, outcomeErr, result.Rows, elapsed)
	if !table.isCurrentEditorQuery(run) {
		return
	}
	App.QueueUpdateDraw(func() {
		if !table.isCurrentEditorQuery(run) {
			return
		}

		table.finishEditorQuery(run)
		table.SetElapsed(elapsed)
		// Every way out below may change what the title counts.
		defer table.refreshResultsTitle()
		if len(table.GetRecords()) == 0 && len(result.Columns) > 0 {
			table.appendEditorQueryBatch(drivers.QueryBatch{Columns: result.Columns, ColumnInfo: result.ColumnInfo})
			table.state.editorResultAvailable = true
			run.firstUsefulResultOnce.Do(func() {
				logFirstUsefulResult("query_editor", run.started, map[string]any{
					"connection":          table.connectionIdentifier,
					"rows_in_first_batch": 0,
				})
			})
		}

		rowCount := table.editorQueryRowCount()
		canceled := (errors.Is(err, context.Canceled) || ctx.Err() != nil) && !budgetReached
		if canceled {
			table.Pagination.SetPageInfo(rowCount, true)
			table.SetLoading(false)
			if rowCount == 0 {
				table.SetQueryStatus("Query canceled")
			} else {
				table.SetQueryStatus(fmt.Sprintf("%d rows — partial result: query canceled", rowCount))
			}
			if rowCount > 0 || len(result.Columns) > 0 {
				table.showEditorQueryResults()
			}
			return
		}

		if budgetReached {
			table.Pagination.SetLimit(rowCount)
			table.Pagination.SetPageInfo(rowCount, true)
			table.SetQueryStatus(resultBudgetStatus(rowCount, table.resultMemoryBudget()))
			table.SetLoading(false)
			table.showEditorQueryResults()
			return
		}

		if err != nil {
			table.SetLoading(false)
			if rowCount == 0 {
				table.SetQueryStatus(fmt.Sprintf("Query failed: %s", err.Error()))
				table.SetError(err.Error(), nil)
				return
			}
			table.Pagination.SetPageInfo(rowCount, true)
			table.SetQueryStatus(fmt.Sprintf("%d rows — partial result: %s", rowCount, err.Error()))
			table.showEditorQueryResults()
			return
		}

		table.Pagination.SetLimit(rowCount)
		table.state.resultPartial = result.Truncated
		if result.Truncated {
			table.Pagination.SetPageInfo(rowCount, true)
			table.SetQueryStatus(fmt.Sprintf("%d rows shown — result truncated (maximum %d)", rowCount, table.maxInteractiveQueryRows()))
		} else {
			table.Pagination.SetPageInfo(rowCount, false)
			table.SetQueryStatus("")
			if len(result.Columns) == 0 {
				table.SetQueryStatus(noRowsNotice)
			}
		}
		if result.MoreResults {
			provider := table.DBDriver.GetProvider()
			n := max(result.SkippedResultSets, rowStatements(run, query, provider)-1)
			notice := skippedResultsNotice(n)
			if n < 1 && runsProcedure(query, provider) {
				notice = "A procedure can give several results: only the first is shown"
			}
			table.SetQueryStatus(notice)
		}
		table.SetLoading(false)
		table.showEditorQueryResults()
		table.maybeOpenPlan()
	})
}

func (table *ResultsTable) runEditorDMLQuery(ctx context.Context, run *editorQueryRun, query string) {
	generation := run.generation
	if run.cancel != nil {
		defer run.cancel()
	}
	if ctx == nil || ctx.Err() != nil || !table.isCurrentLoad(ctx, generation) {
		return
	}

	table.addEditorQueryToHistory(query)
	result, err := table.executeEditorStatement(ctx, run, query)
	elapsed := time.Since(run.started)
	// What the statement said it changed, for the history and the log of the
	// transaction (-1 when it did not say).
	affected := affectedRows(result)
	defer table.recordEditorOutcome(ctx.Err() != nil, query, err, affected, elapsed)
	txOut := table.recordTransactionStatement(run, query, err, ctx.Err() != nil, affected, elapsed)
	defer table.announceTransaction(txOut)
	ddl := isSchemaMutatingQuery(query)
	// Inside a transaction a change of the schema is not there for anyone else
	// until the commit, which is when the tree is rebuilt (unless the database has
	// committed it by itself, as MySQL does).
	if err == nil && ddl && (run.tx == nil || txOut.ImplicitCommit) {
		table.afterSchemaChange(run.database)
	}
	if ctx.Err() != nil {
		return
	}

	App.QueueUpdateDraw(func() {
		if !table.isCurrentLoad(ctx, generation) {
			return
		}

		table.finishEditorQuery(run)
		if err != nil {
			table.SetLoading(false)
			table.SetQueryStatus(fmt.Sprintf("Query failed: %s", err.Error()))
			table.SetError(err.Error(), nil)
			return
		}

		table.SetResultsInfo(result)
		table.SetQueryStatus("")
		if n := rowStatements(run, query, table.DBDriver.GetProvider()); n > 0 {
			table.SetQueryStatus(skippedResultsNotice(n))
		}
		table.SetLoading(false)
		table.SetElapsed(elapsed)
		// Clear filtering state before closing the quit confirmation: closing it
		// can synchronously trigger Home.focusTab, which re-focuses the editor
		// while filtering is still active.
		table.SetIsFiltering(false)
		closeQuitConfirmation()
		table.HighlightTable()
		table.Editor.SetBlur()
		table.SetInputCapture(table.tableInputCapture)
		table.EditorPages.SwitchToPage(pageNameTableEditorTable)
		App.SetFocus(table)

		// Arbitrary editor DML has no reliable table identity, so it must not
		// refresh whichever Records table happens to be open. Successful DDL
		// already started its cache invalidation/tree rebuild immediately after
		// the driver committed it, independent of this load generation.
	})
}
