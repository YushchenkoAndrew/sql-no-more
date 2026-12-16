package components

import (
	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/txn"
	"github.com/jorgerojas26/lazysql/internal/writeguard"
)

// The write guard of the editor (see internal/writeguard): before a script that
// changes something is run, the connection's tag and level decide whether the
// person is asked, and about what. This file is the table's side: it asks, and runs
// the script when the answer is yes. A script that is not confirmed is not run and
// not put in the history.

// guardVerdict is what is to be done with a script before it is run.
func (table *ResultsTable) guardVerdict(query string) writeguard.Verdict {
	if table.Home == nil {
		return writeguard.Verdict{}
	}

	settings := table.Home.guard

	return writeguard.Decide(table.dialect(), query, writeguard.Context{
		Env:           settings.Env,
		Level:         settings.Level,
		Connection:    settings.Name,
		InTransaction: table.transactionActive(),
		CommitsDDL:    table.schemaChangesCommit(),
	})
}

// transactionActive says that the tab has a transaction open that can still be
// rolled back (not one that has failed: nothing is run in that).
func (table *ResultsTable) transactionActive() bool {
	s, open := table.transactionSummary()

	return open && s.State == txn.Active
}

// schemaChangesCommit says that the database commits a transaction by itself when
// a statement changes the schema (MySQL), so that a transaction is no protection
// from one.
func (table *ResultsTable) schemaChangesCommit() bool {
	beginner, ok := table.DBDriver.(drivers.TransactionBeginner)

	return ok && beginner.TransactionCaps().ImplicitCommit
}

// guardEditorQuery asks about a script of the editor when it needs to be asked about
// and reports that it did: the script is then not run now, and is run, with what
// comes after (the values of its parameters), when the person says yes. It is
// called on the goroutine of the editor's events.
func (table *ResultsTable) guardEditorQuery(query string) bool {
	verdict := table.guardVerdict(query)
	if verdict.Action == writeguard.Allow {
		return false
	}

	settings := table.Home.guard

	src := guardSource{
		verdict: verdict,
		env:     settings.Env,
		run:     func() { go table.startEditorQuery(query) },
		cancel: func() {
			table.Editor.NoteRunResult(false)
			table.statementNotRun("you did not confirm it [write guard]")
		},
	}

	if ask := table.Home.guardAsk; ask != nil {
		ask(src)

		return true
	}

	showGuardView(src)

	return true
}

// showGuardView puts the question on the main pages. Without them there is nowhere
// to ask, and a script that cannot be asked about is not run.
func showGuardView(src guardSource) {
	if mainPages == nil {
		if src.cancel != nil {
			src.cancel()
		}

		return
	}

	App.QueueUpdateDraw(func() {
		NewWriteGuardView(mainPages, src).Show(App.GetFocus())
	})
}

// startEditorQuery is what follows once a script may be run: the values of its
// parameters are asked for, and then it runs. It is on a goroutine that may wait.
func (table *ResultsTable) startEditorQuery(query string) {
	// The values may be in the query itself, in a -- [PARAMS] comment.
	if steps, declared, err := table.inlinePlan(query); declared {
		if err != nil {
			table.refuseInlineParams(err)

			return
		}

		table.dispatchEditorScript(query, steps)

		return
	}

	if table.askForParameters(query) {
		return
	}

	table.dispatchEditorQuery(query, nil)
}
