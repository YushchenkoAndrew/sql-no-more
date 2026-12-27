package components

import (
	"context"
	"errors"
	"time"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/params"
)

// refusedByReadOnly says that a query is not run, and says so on the screen,
// because the connection is read-only and the query could change something.
func (table *ResultsTable) refusedByReadOnly(query string) bool {
	// Validate before starting a load or recording history. A CTE such as
	// "WITH ... INSERT" starts with "with" and must still be rejected on
	// a read-only connection before it reaches the driver.
	if !table.ReadOnly {
		return false
	}

	if err := drivers.ValidateQueryForReadOnlyIn(table.dialect(), query); err != nil {
		table.Editor.NoteRunResult(true)
		App.QueueUpdateDraw(func() {
			table.SetError("Cannot execute mutation query: Connection is in read-only mode.\n"+err.Error(), nil)
			table.SetLoading(false)
		})

		return true
	}

	return false
}

// dispatchEditorQuery starts a query of the editor: the screen is cleared and a
// cancellable load begins, and the query runs on its own goroutine. bound is nil
// for a query with no parameters; otherwise it is what is sent to the driver in
// place of the text of the query, which stays what the history, the export and
// the plan work from. It must not be called on the goroutine of the screen.
func (table *ResultsTable) dispatchEditorQuery(query string, bound *params.Bound) {
	table.dispatchEditorRun(query, bound, nil)
}

// dispatchEditorRun is dispatchEditorQuery for a script too: lead are the
// statements that run first, each with its own values (a script whose statements
// have a [PARAMS] comment each), and bound is the last one, which gives the result.
func (table *ResultsTable) dispatchEditorRun(query string, bound *params.Bound, lead []params.Bound) {
	// What the result is depends on the statement that gives it.
	routing := query
	if len(lead) > 0 && bound != nil {
		routing = bound.SQL
	}

	isSelect := queryReturnsRows(routing, table.DBDriver.GetProvider())

	// The transaction it runs in is decided here, where it is known that it is
	// still open.
	tx, refused := table.transactionFor(query)
	if refused != "" {
		table.statementNotRun(refused)

		return
	}

	script, wrap := table.scriptSteps(query, bound, lead, tx != nil)

	// Clear existing records immediately for SQL editor queries and start
	// a cancellable loading cycle on the UI goroutine. The active query is
	// registered in the same update so Escape cannot observe a gap between
	// loading and query state.
	var ctx context.Context
	var generation uint64
	var run *editorQueryRun
	App.QueueUpdateDraw(func() {
		// The rows that are about to go may be kept first (an option).
		table.keepPreviousResult()

		ctx, generation = table.startLoad()
		table.state.lastEditorQuery = ""
		table.state.script = nil
		table.state.lastEditorQueryReplaySafe = false
		table.state.editorResultAvailable = false
		table.state.resultPartial = false
		table.state.shownSnapshot = time.Time{}
		if isSelect {
			table.state.lastEditorQuery = query
			table.state.lastEditorDatabase = table.GetDatabaseName()
			// The export runs a query again, and has no values to give it.
			table.state.lastEditorQueryReplaySafe = isReplaySafeQuery(query) && bound == nil
		}
		table.SetRecords([][]string{})
		table.Pagination.SetOffset(0)
		table.Pagination.ClearCount()
		table.Pagination.SetPageInfo(0, true)
		table.SetQueryStatus("Running query… [Esc cancel]")
		run = table.beginEditorQuery(generation)
		run.tx = tx
		if bound != nil {
			run.bound, run.sql, run.args = true, bound.SQL, bound.Args
			run.lead = lead
		}
	})

	if len(script) > 0 {
		run.script, run.wrap = script, wrap
		go table.runEditorScript(ctx, run, query)
	} else if isSelect {
		go table.runEditorStreamQuery(ctx, run, query)
	} else {
		go table.runEditorDMLQuery(ctx, run, query)
	}
}

type editorStreamFunc func(ctx context.Context, database, query string, maxRows int, onBatch func(drivers.QueryBatch) error) (drivers.QueryStreamResult, error)

// editorStreamer is what streams the rows of a run: the driver's streaming, or,
// for a query with parameters, its streaming with the arguments. The query it is
// given is ignored in the second case: what runs is the one with the
// placeholders of the driver.
func (table *ResultsTable) editorStreamer(run *editorQueryRun) (editorStreamFunc, bool) {
	if run != nil && run.tx != nil {
		return func(ctx context.Context, database, query string, maxRows int, onBatch func(drivers.QueryBatch) error) (drivers.QueryStreamResult, error) {
			if run.bound {
				if err := table.runLeadingStatements(ctx, run, database); err != nil {
					return drivers.QueryStreamResult{}, err
				}

				return run.tx.Stream(ctx, run.sql, run.args, maxRows, onBatch)
			}

			return run.tx.Stream(ctx, query, nil, maxRows, onBatch)
		}, true
	}

	if run != nil && run.bound {
		streamer, ok := table.DBDriver.(drivers.BoundQueryStreamer)
		if !ok {
			return nil, false
		}

		return func(ctx context.Context, database, _ string, maxRows int, onBatch func(drivers.QueryBatch) error) (drivers.QueryStreamResult, error) {
			if err := table.runLeadingStatements(ctx, run, database); err != nil {
				return drivers.QueryStreamResult{}, err
			}

			return streamer.StreamBoundQuery(ctx, database, run.sql, run.args, maxRows, onBatch)
		}, true
	}

	streamer, ok := table.DBDriver.(drivers.QueryStreamer)
	if !ok {
		return nil, false
	}

	return streamer.StreamQuery, true
}

var errNoValuesForDriver = errors.New("this database connection cannot run a query with values")

// executeEditorStatement runs a statement of the editor that changes data, with
// its arguments when it has parameters.
func (table *ResultsTable) executeEditorStatement(ctx context.Context, run *editorQueryRun, query string) (string, error) {
	if run != nil && run.tx != nil {
		if run.bound {
			if err := table.runLeadingStatements(ctx, run, run.database); err != nil {
				return "", err
			}

			return run.tx.Exec(ctx, run.sql, run.args)
		}

		return run.tx.Exec(ctx, query, nil)
	}

	if run != nil && run.bound {
		executor, ok := table.DBDriver.(drivers.BoundStatementExecutor)
		if !ok {
			return "", errNoValuesForDriver
		}

		if err := table.runLeadingStatements(ctx, run, run.database); err != nil {
			return "", err
		}

		return executor.ExecuteBoundDMLStatement(ctx, run.database, run.sql, run.args)
	}

	return table.DBDriver.ExecuteDMLStatement(ctx, run.database, query)
}
