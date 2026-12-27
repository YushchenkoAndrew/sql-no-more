// Scripts whose statements are run one at a time, so that each has a result of
// its own. Sent in one piece, a server answers with a result for every statement
// and only the first one that has rows would be read.

package components

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/coltype"
	"github.com/jorgerojas26/lazysql/internal/params"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// noRowsNotice is said of a statement that was run the way that reads rows and
// had none, not even their columns: a procedure that only changes data.
const noRowsNotice = "Statement executed: it returned no rows"

// statementResult is what one statement of a script gave.
type statementResult struct {
	sql       string
	returns   bool
	records   [][]string
	info      []coltype.Column
	truncated bool
}

// scriptResults are the results of the script that was run last, and the one
// that is shown.
type scriptResults struct {
	results []statementResult
	// of is how many statements the script has; fewer results mean that it
	// stopped at one.
	of, shown int
	// note is said behind every result: that the script failed, for example.
	note string
}

// scriptSteps are the statements to run one at a time, or nil when the query is
// sent as it is. wrap says that they are to be one transaction, as the server
// makes of statements that are sent together.
func (table *ResultsTable) scriptSteps(query string, bound *params.Bound, lead []params.Bound, inTransaction bool) (steps []params.Bound, wrap bool) {
	if _, ok := table.DBDriver.(drivers.QueryStreamer); !ok {
		return nil, false
	}

	// A script whose statements have values each is already run step by step.
	if bound != nil {
		if len(lead) == 0 {
			return nil, false
		}

		return append(append([]params.Bound{}, lead...), *bound), false
	}

	provider := table.DBDriver.GetProvider()
	if provider != drivers.DriverPostgres && provider != drivers.DriverSqlite {
		return nil, false
	}

	dialect := sqlstmt.DialectOf(provider)
	// A script with its own BEGIN or COMMIT says itself what belongs together.
	if hasControl(sqlstmt.ClassifyAll(dialect, query)) {
		return nil, false
	}

	units := sqlstmt.Units(dialect, query)
	if len(units) < 2 {
		return nil, false
	}

	for _, statement := range units {
		steps = append(steps, params.Bound{SQL: statement})
	}

	_, canBegin := table.DBDriver.(drivers.TransactionBeginner)

	return steps, provider == drivers.DriverPostgres && !inTransaction && canBegin
}

// runStatement runs one statement of a script and returns its result.
func (table *ResultsTable) runStatement(ctx context.Context, run *editorQueryRun, tx *drivers.Transaction, step params.Bound) (statementResult, error) {
	result := statementResult{sql: step.SQL, returns: queryReturnsRows(step.SQL, table.DBDriver.GetProvider())}

	if !result.returns {
		var outcome string
		var err error

		switch {
		case tx != nil:
			outcome, err = tx.Exec(ctx, step.SQL, step.Args)
		case run.bound:
			executor, ok := table.DBDriver.(drivers.BoundStatementExecutor)
			if !ok {
				return result, errNoValuesForDriver
			}
			outcome, err = executor.ExecuteBoundDMLStatement(ctx, run.database, step.SQL, step.Args)
		default:
			outcome, err = table.DBDriver.ExecuteDMLStatement(ctx, run.database, step.SQL)
		}

		result.records = [][]string{{"result"}, {outcome}}

		return result, err
	}

	// The rows of this statement take the place of those of the one before.
	App.QueueUpdateDraw(func() {
		if table.isCurrentEditorQuery(run) {
			table.SetRecords([][]string{})
		}
	})
	run.columnsCounted = false

	// Past the memory budget the rows are read and dropped: stopping the
	// statement would cancel it on the server, with the script.
	onBatch := func(batch drivers.QueryBatch) error {
		err := table.renderEditorQueryBatch(ctx, run, batch)
		if errors.Is(err, errResultBudget) {
			result.truncated = true
			return nil
		}

		return err
	}

	var stream drivers.QueryStreamResult
	var err error
	limit := table.maxInteractiveQueryRows()

	switch {
	case tx != nil:
		stream, err = tx.Stream(ctx, step.SQL, step.Args, limit, onBatch)
	case run.bound:
		streamer, ok := table.DBDriver.(drivers.BoundQueryStreamer)
		if !ok {
			return result, errNoValuesForDriver
		}
		stream, err = streamer.StreamBoundQuery(ctx, run.database, step.SQL, step.Args, limit, onBatch)
	default:
		stream, err = table.DBDriver.(drivers.QueryStreamer).StreamQuery(ctx, run.database, step.SQL, limit, onBatch)
	}

	result.truncated = result.truncated || stream.Truncated

	App.QueueUpdateDraw(func() {
		if !table.isCurrentEditorQuery(run) {
			return
		}
		if len(table.GetRecords()) == 0 && len(stream.Columns) > 0 {
			table.appendEditorQueryBatch(drivers.QueryBatch{Columns: stream.Columns, ColumnInfo: stream.ColumnInfo})
		}
		result.records, result.info = table.GetRecords(), table.state.columnInfo
		if len(result.records) == 0 && err == nil {
			result.records = [][]string{{"result"}, {noRowsNotice}}
		}
	})

	return result, err
}

// runEditorScript runs the statements of run.script one after the other and
// stops at the first that fails.
func (table *ResultsTable) runEditorScript(ctx context.Context, run *editorQueryRun, query string) {
	if run.cancel != nil {
		defer run.cancel()
	}
	if ctx == nil || ctx.Err() != nil || !table.isCurrentEditorQuery(run) {
		return
	}

	table.addEditorQueryToHistory(query)

	script := &scriptResults{of: len(run.script)}
	tx := run.tx

	var own *drivers.Transaction
	var err error

	if run.wrap {
		own, err = table.DBDriver.(drivers.TransactionBeginner).BeginTransaction(ctx, run.database)
		if err == nil {
			tx = own
			defer func() { _ = own.Rollback() }() // nothing once committed
		}
	}

	failed := 0

	for i := 0; err == nil && i < len(run.script); i++ {
		if err = ctx.Err(); err != nil {
			break
		}

		var result statementResult
		result, err = table.runStatement(ctx, run, tx, run.script[i])
		if err != nil {
			failed = i + 1
			err = fmt.Errorf("statement %d of %d: %w", failed, len(run.script), err)
			break
		}

		script.results = append(script.results, result)
	}

	if err == nil && own != nil {
		if err = own.Commit(); err != nil {
			err = fmt.Errorf("commit: %w", err)
			script.results = nil
		}
	}

	if err != nil {
		stopped := fmt.Sprintf("the script stopped at statement %d of %d", max(1, failed), len(run.script))
		if failed == 0 {
			stopped = "the script failed"
		}

		switch {
		case run.wrap:
			script.note = stopped + ": nothing was applied"
		case tx != nil:
			script.note = stopped + ", in your transaction"
		case failed > 1:
			script.note = stopped + ": the statements before it were applied"
		default:
			script.note = stopped
		}
	}

	elapsed := time.Since(run.started)
	rows := 0
	script.shown = max(0, len(script.results)-1)
	for i, result := range script.results {
		if result.returns {
			script.shown, rows = i, max(0, len(result.records)-1)
		}
	}

	txOut := table.recordTransactionStatement(run, query, err, ctx.Err() != nil, rows, elapsed)
	defer table.announceTransaction(txOut)
	defer table.recordEditorOutcome(ctx.Err() != nil, query, err, rows, elapsed)

	// The tree is rebuilt for a change of the schema that others can see.
	if (err == nil || (!run.wrap && tx == nil)) && run.tx == nil {
		for i := range script.results {
			if isSchemaMutatingQuery(script.results[i].sql) {
				table.afterSchemaChange(run.database)
				break
			}
		}
	}

	App.QueueUpdateDraw(func() {
		if !table.isCurrentEditorQuery(run) {
			return
		}

		table.finishEditorQuery(run)
		table.SetElapsed(elapsed)
		table.SetLoading(false)
		table.state.script = script

		if len(script.results) > 0 {
			table.showStatementResult(script.shown)
			table.showEditorQueryResults()
		} else {
			table.SetRecords([][]string{})
		}

		if err != nil {
			if len(script.results) == 0 {
				table.SetQueryStatus("Query failed: " + err.Error())
			}
			table.SetError(err.Error()+"\n\n"+script.note, nil)
		}
	})
}

// showStatementResult puts the result of one statement of the script in the
// table. It runs on the event loop.
func (table *ResultsTable) showStatementResult(index int) {
	script := table.state.script
	if script == nil || index < 0 || index >= len(script.results) {
		return
	}

	script.shown = index
	result := script.results[index]

	// What works from the query of a result (EXPLAIN, the UPDATE and DELETE of a
	// row) works from the statement that is shown. An export does not run it
	// again, outside its script.
	table.state.lastEditorQuery = result.sql
	table.state.lastEditorDatabase = table.GetDatabaseName()
	table.state.lastEditorQueryReplaySafe = false
	table.state.editorResultAvailable = true
	table.state.resultPartial = result.truncated

	table.state.resultSerial++
	table.SetRecords([][]string{})
	table.setColumnInfo(result.info)
	table.SetRecords(result.records)

	count := max(0, len(result.records)-1)
	table.Pagination.SetLimit(count)
	table.Pagination.SetPageInfo(count, result.truncated)
	table.refreshResultsTitle()

	status := fmt.Sprintf("Statement %d of %d", index+1, script.of)
	if len(script.results) > 1 {
		status += " · ( ) other results"
	}
	if result.truncated {
		status += " · truncated"
	}
	if script.note != "" {
		status += " · " + script.note
	}
	table.SetQueryStatus(status)

	if count > 0 {
		table.Select(1, 0)
	}
}

// stepStatementResult shows the result before or after the one that is shown.
func (table *ResultsTable) stepStatementResult(step int) {
	if script := table.state.script; script != nil && table.Editor != nil {
		table.showStatementResult(script.shown + step)
	}
}

// skippedResultsNotice says that results were not shown; n is 0 when the server
// had more to send and it is not known what.
func skippedResultsNotice(n int) string {
	if n < 1 {
		return "Only the first result is shown: the server had more to send"
	}

	what := "1 result is"
	if n > 1 {
		what = fmt.Sprintf("%d results are", n)
	}

	return what + " not shown: run those statements one at a time (F8)"
}

// rowStatements counts the statements with rows in a script that was sent in one
// piece the way that gives no rows.
func rowStatements(run *editorQueryRun, query, provider string) int {
	if run.bound {
		return 0
	}

	statements := sqlstmt.Split(sqlstmt.DialectOf(provider), query)
	if len(statements) < 2 {
		return 0
	}

	n := 0
	for _, statement := range statements {
		if queryReturnsRows(query[statement.Start:statement.End], provider) {
			n++
		}
	}

	return n
}
