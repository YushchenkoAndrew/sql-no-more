package components

import (
	"context"
	"errors"
	"fmt"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// peekResult is what asking for the row that a foreign key points to found.
type peekResult struct {
	header []string
	row    []string
	// more is true when another row matches too.
	more bool
}

// fetchPeekRow reads the row that the reference points to: one page of one row
// of the table, found by the same filter that the jump uses (quoted names, the
// values as literals of the dialect). It stops with its context. A table
// with no such row is not an error: the result has no row.
func fetchPeekRow(ctx context.Context, driver drivers.Driver, dialect sqlstmt.Dialect, database string, reference foreignKeyReference) (peekResult, error) {
	where := foreignKeyFilter(dialect, reference.columns, reference.values)

	page, err := driver.GetRecords(ctx, database, reference.table, where, "", 0, 1)
	if err != nil {
		return peekResult{}, err
	}

	if len(page.Rows) < 2 {
		return peekResult{}, nil
	}

	return peekResult{header: page.Rows[0], row: page.Rows[1], more: page.HasNextPage || len(page.Rows) > 2}, nil
}

// peekMissingText says what a foreign key that points to nothing points to.
func peekMissingText(reference foreignKeyReference) string {
	text := fmt.Sprintf("%s has no row with ", reference.table)

	for i, column := range reference.columns {
		if i > 0 {
			text += " and "
		}

		text += fmt.Sprintf("%s = %s", column, ellipsize(peekOneLine(reference.values[i]), 40))
	}

	return text + "."
}

// peekForeignKeyAt opens the peek for the cell, when it is a foreign key that has a
// value, and says that it did (or that it said why it cannot). When it says no,
// the key does what it did before: this is K, which sorts ascending in a column
// that is not a foreign key, or a cell that has no value.
func (table *ResultsTable) peekForeignKeyAt(selectedRow, selectedColumn int) bool {
	reference, lookup, problem := table.foreignKeyReferenceAt(selectedRow, selectedColumn)

	switch lookup {
	case lookupProblem:
		table.SetError(problem, nil)

		return true
	case lookupFound:
	default:
		return false
	}

	if table.Page == nil || table.DBDriver == nil {
		return false
	}

	ctx, cancel := context.WithCancel(app.App.Context())

	view := NewForeignKeyPeekView(table.Page, peekSource{
		title: peekWhat(reference.table, reference.columns, reference.values),
		goTo: func() {
			if table.Home == nil || table.Filter == nil {
				return
			}

			where := foreignKeyFilter(table.dialect(), reference.columns, reference.values)
			table.Home.ShowTableWithFilterFrom(table, table.GetDatabaseName(), reference.table, where)
		},
		closed: cancel,
	})

	view.Show(table)

	if table.Home != nil && table.Home.peekOpened != nil {
		table.Home.peekOpened(view)
	}

	driver, dialect, database := table.DBDriver, table.dialect(), table.GetDatabaseName()

	// The row comes from another goroutine, so that the window opens at once
	// and a slow database does not hold the keyboard. What comes after the
	// window was closed (Esc) is dropped.
	go func() {
		result, err := fetchPeekRow(ctx, driver, dialect, database, reference)

		App.QueueUpdateDraw(func() {
			if view.Closed() || ctx.Err() != nil {
				return
			}

			switch {
			case errors.Is(err, context.Canceled):
				view.Close()
			case err != nil:
				view.SetFailed(err.Error())
			case result.row == nil:
				view.SetMissing(peekMissingText(reference))
			default:
				view.SetRow(result.header, result.row, result.more)
			}
		})
	}()

	return true
}
