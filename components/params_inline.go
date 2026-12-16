package components

import (
	"context"
	"fmt"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/params"
)

// The values of a query written in the query: a comment at the end of a statement,
//
//	SELECT * FROM users WHERE id = $1 AND status = $2
//	-- [PARAMS] [123, "active"]
//
// is read by internal/params (ReadInline) and run through the same Bind and the
// same drivers as the values typed in the box of parameters, so the values travel
// as arguments and are never written into the SQL. This file is the table's side:
// it asks for the plan, refuses what is wrong, and runs a script one statement at
// a time when each has values of its own.

// inlinePlan reads the [PARAMS] comments of a query and binds them. declared says
// that the query has such a comment, whether or not it is right: a query that
// declares values is never run without them. With the parameters turned off
// (query_parameters = false), or on a driver that cannot take arguments, a
// comment is only a comment and the query is run as it is.
func (table *ResultsTable) inlinePlan(query string) (steps []params.Bound, declared bool, err error) {
	if !table.parametersEnabled() {
		return nil, false, nil
	}

	script, err := params.ReadInline(table.dialect(), query)
	if err != nil {
		return nil, true, err
	}

	if !script.Declared {
		return nil, false, nil
	}

	steps, err = script.Bind(table.dialect(), table.DBDriver.FormatPlaceholder)

	return steps, true, err
}

// refusedByInlineParams says that a query is not run, and says so on the screen,
// because its [PARAMS] comment is wrong or does not fit the statement. It looks at
// the query before the write guard does, so nobody is asked to confirm a script
// that cannot run.
func (table *ResultsTable) refusedByInlineParams(query string) bool {
	_, declared, err := table.inlinePlan(query)
	if !declared || err == nil {
		return false
	}

	table.refuseInlineParams(err)

	return true
}

// refuseInlineParams puts the reason on the screen. The reason names the line,
// the statement and the parameter, and holds no value.
func (table *ResultsTable) refuseInlineParams(err error) {
	if table.Editor != nil {
		table.Editor.NoteRunResult(true)
	}

	App.QueueUpdateDraw(func() {
		table.SetError("Query not run: "+err.Error(), nil)
		table.SetLoading(false)
	})
}

// dispatchEditorScript runs the statements of a query that has [PARAMS] comments,
// each with its own values. The last one gives the result that is shown.
// It must not be called on the goroutine of the screen.
func (table *ResultsTable) dispatchEditorScript(query string, steps []params.Bound) {
	if len(steps) == 0 {
		table.dispatchEditorQuery(query, nil)

		return
	}

	last := steps[len(steps)-1]
	table.dispatchEditorRun(query, &last, steps[:len(steps)-1])
}

// runLeadingStatements runs the statements of a script that come before the last
// one, in the transaction of the run when it has one. A statement that fails stops
// the script and the error says which one it was.
func (table *ResultsTable) runLeadingStatements(ctx context.Context, run *editorQueryRun, database string) error {
	for i, step := range run.lead {
		if err := ctx.Err(); err != nil {
			return err
		}

		var err error

		if run.tx != nil {
			_, err = run.tx.Exec(ctx, step.SQL, step.Args)
		} else {
			executor, ok := table.DBDriver.(drivers.BoundStatementExecutor)
			if !ok {
				return errNoValuesForDriver
			}

			_, err = executor.ExecuteBoundDMLStatement(ctx, database, step.SQL, step.Args)
		}

		if err != nil {
			return fmt.Errorf("statement %d of %d: %w", i+1, len(run.lead)+1, err)
		}
	}

	return nil
}
