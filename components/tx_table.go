package components

import (
	"context"
	"fmt"
	"time"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
	"github.com/jorgerojas26/lazysql/internal/txn"
)

// The transaction workspace of an editor tab (see docs/adr/0005-transaction-workspace.md).
//
// The workspace itself (tx_workspace.go) knows nothing of the table. This file is
// the table's side: what to do with a statement that is typed in the editor, what
// to say on the screen, and what a statement that ran means to the transaction.
// The one thing the table holds is table.txw.

// transactionOffer says whether the tab can use transactions, and when it cannot,
// why not. The reason is empty for a tab that is not an editor: it has no place to
// be told.
func (table *ResultsTable) transactionOffer() (ok bool, reason string) {
	switch {
	case table.Editor == nil || table.DBDriver == nil:
		return false, ""
	case table.ReadOnly:
		return false, "Transactions are off: the connection is read-only"
	}

	if _, reason = drivers.TransactionSupport(table.DBDriver); reason != "" {
		return false, reason
	}

	return true, ""
}

// workspace is the workspace of the tab, made when it is first wanted; nil when
// the tab cannot have one.
func (table *ResultsTable) workspace() *txWorkspace {
	if w := table.txw.Load(); w != nil {
		return w
	}

	if ok, _ := table.transactionOffer(); !ok {
		return nil
	}

	beginner, ok := table.DBDriver.(drivers.TransactionBeginner)
	if !ok {
		return nil
	}

	caps := beginner.TransactionCaps()
	w := newTxWorkspace(
		txn.Caps{AbortsOnError: caps.AbortsOnError, ImplicitCommit: caps.ImplicitCommit},
		beginner.BeginTransaction,
		table.transactionChanged,
		transactionIdleLimit,
	)

	if table.txw.CompareAndSwap(nil, w) {
		return w
	}

	return table.txw.Load()
}

// transactionChanged redraws what shows the transaction. It is called by the
// workspace on any goroutine, and a redraw waits for the screen, so it is handed
// to one of its own.
func (table *ResultsTable) transactionChanged() {
	go App.QueueUpdateDraw(func() {})
}

// transactionIdleLimit is how long a transaction may idle before the bar warns.
func transactionIdleLimit() time.Duration {
	config := App.Config()
	if config == nil {
		return 0
	}

	return config.TransactionIdleWarning()
}

// openTransaction reports that the tab has a transaction open. It is cheap and
// takes no lock the screen holds, so it is used while drawing.
func (table *ResultsTable) openTransaction() bool {
	w := table.txw.Load()

	return w != nil && w.Open()
}

// transactionSummary is what the bar and the tab say of the transaction, and
// whether there is one to say anything of.
func (table *ResultsTable) transactionSummary() (txSummary, bool) {
	w := table.txw.Load()
	if w == nil {
		return txSummary{}, false
	}

	s := w.Summary()

	return s, s.State != txn.None || s.Busy
}

// routeThroughTransaction takes a statement of the editor that is the
// transaction's own (BEGIN, COMMIT, ROLLBACK) or that must not run now (the
// transaction has failed). It reports that the statement was dealt with, and it is
// not to be run. Statements that are not its concern, which is every statement of
// a tab with no transaction open, go on to run as before.
//
// It is called on the goroutine of the editor's events, where waiting for the
// database is allowed.
func (table *ResultsTable) routeThroughTransaction(query string) bool {
	if table.Editor == nil {
		return false
	}

	infos := sqlstmt.ClassifyAll(table.dialect(), query)

	w := table.txw.Load()
	if w == nil && !hasControl(infos) {
		return false
	}

	// A database that is not offered transactions runs BEGIN and COMMIT as it
	// always did: on SQLite, whose one connection is the transaction, that works.
	if w == nil {
		if w = table.workspace(); w == nil {
			return false
		}
	}

	route := planRoute(w, infos)

	switch route.Kind {
	case routeBegin:
		table.beginTransaction()
	case routeCommit:
		table.endTransaction(true)
	case routeRollback:
		table.endTransaction(false)
	case routeRefuse:
		table.statementNotRun(route.Why)
	default:
		return false
	}

	return true
}

// transactionFor is the transaction a statement runs in, decided again at the
// moment it is dispatched: the transaction can have ended between the decision
// and now. nil, "" is a statement that runs as it always did.
func (table *ResultsTable) transactionFor(query string) (*drivers.Transaction, string) {
	w := table.txw.Load()
	if w == nil {
		return nil, ""
	}

	return pickTransaction(w, sqlstmt.ClassifyAll(table.dialect(), query))
}

// statementNotRun says that a statement was not sent to the database, and why.
func (table *ResultsTable) statementNotRun(why string) {
	App.QueueUpdateDraw(func() {
		table.SetQueryStatus("Not run: " + why)
		table.SetLoading(false)
	})
}

// currentDatabase is the database of the tab, asked of the goroutine of the
// screen, which owns it.
func (table *ResultsTable) currentDatabase() string {
	var database string

	App.QueueUpdateDraw(func() { database = table.GetDatabaseName() })

	return database
}

// beginTransaction opens a transaction on a connection of its own. It waits for
// the database, so it is never on the goroutine of the screen.
func (table *ResultsTable) beginTransaction() {
	w := table.workspace()
	if w == nil {
		_, reason := table.transactionOffer()
		table.statementNotRun(reason)

		return
	}

	database := table.currentDatabase()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	err := w.Begin(ctx, database)
	table.noteConnection(err)

	if err != nil {
		table.say("Could not begin a transaction: " + err.Error())

		return
	}

	table.say(fmt.Sprintf("Transaction begun%s: the statements you run now are in it until you commit or roll back [F6]", inDatabase(database)))
}

// endTransaction commits or rolls back. The transaction is over when it returns,
// whatever the database answered.
func (table *ResultsTable) endTransaction(commit bool) {
	w := table.txw.Load()
	if w == nil {
		return
	}

	database := w.Summary().Database

	var (
		end txEnd
		err error
	)

	if commit {
		end, err = w.Commit()
	} else {
		end, err = w.Rollback()
	}

	table.noteConnection(err)

	if err == nil && commit && end.Schema {
		table.afterSchemaChange(database)
	}

	table.say(endedText(end, err, commit))
}

// say puts a line in the status of the tab, from any goroutine.
func (table *ResultsTable) say(text string) {
	App.QueueUpdateDraw(func() { table.SetQueryStatus(text) })
}

// afterSchemaChange is what is done when a statement that changes the schema has
// been committed: the tree and the caches are out of date.
func (table *ResultsTable) afterSchemaChange(database string) {
	if table.Home != nil {
		table.Home.refreshSchemaAfterDDL(database)

		return
	}

	// Standalone ResultsTable instances used by integrations still need their
	// connection-scoped metadata cache invalidated even though no visible
	// Home/tree is available to rebuild.
	table.metadataCacheForTable().invalidateAll()
}

// recordTransactionStatement adds a statement that ran in the transaction to its
// log, and gives back what that meant to the transaction. rows is -1 when not known.
func (table *ResultsTable) recordTransactionStatement(run *editorQueryRun, query string, err error, canceled bool, rows int, elapsed time.Duration) txOutcome {
	if run == nil || run.tx == nil {
		return txOutcome{}
	}

	w := table.txw.Load()
	if w == nil {
		return txOutcome{}
	}

	info := mergedInfo(sqlstmt.ClassifyAll(table.dialect(), query))

	return w.Record(query, info, err, canceled, int64(rows), elapsed)
}

// announceTransaction tells the person what a statement did to the transaction,
// when it did something they have to know: the transaction failed, was lost, or
// was committed by the database. It runs after the result of the statement has
// been shown, so that it is not overwritten by it.
func (table *ResultsTable) announceTransaction(out txOutcome) {
	var text string

	switch {
	case out.Lost:
		text = "The connection was lost: the transaction is gone, and the database rolls back what was not committed. Nothing you ran in it was kept"
	case out.ImplicitCommit:
		text = "The database committed the transaction because of this statement (it cannot be rolled back, and the transaction is over)"
	case out.TransactionFail:
		text = "The statement failed, so the transaction has failed: roll it back (ROLLBACK, or ROLLBACK TO SAVEPOINT) before running more [F6]"
	default:
		return
	}

	App.QueueUpdateDraw(func() { table.SetQueryStatus(text) })
}

// transactionNeedsConfirm is the question to ask the person before the tab or the
// program goes away, when a transaction is open in it; empty when there is none.
func (table *ResultsTable) transactionNeedsConfirm() string {
	s, open := table.transactionSummary()
	if !open || s.State == txn.None {
		return ""
	}

	text := "This tab has a transaction open (" + plural(s.Statements, "statement", "statements")
	if s.Writes > 0 {
		text += fmt.Sprintf(", %d that may change data", s.Writes)
	}

	return text + "). Closing rolls it back and loses what it did. Close anyway?"
}

// showTransactionPanel opens the panel of the tab. It is on the goroutine of the
// screen.
func (table *ResultsTable) showTransactionPanel() {
	if table.jsonViewer == nil || table.Editor == nil {
		return
	}

	ok, reason := table.transactionOffer()
	if !ok && reason == "" {
		reason = "Transactions are not available on this connection"
	}

	src := txSource{unavailable: reason}

	if w := table.workspace(); w != nil {
		src.summary = w.Summary
		src.entries = w.Entries
		src.text = w.Text
		src.begin = func() { go table.beginTransaction() }
		src.commit = func() { go table.endTransaction(true) }
		src.rollback = func() { go table.endTransaction(false) }
	} else {
		src.summary = func() txSummary { return txSummary{} }
	}

	NewTxView(table.jsonViewer.Pages, src).Show(App.GetFocus())
}
