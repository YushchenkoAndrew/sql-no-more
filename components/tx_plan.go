package components

import (
	"fmt"
	"time"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
	"github.com/jorgerojas26/lazysql/internal/txn"
)

// What is decided about a statement that is typed in the editor while a
// transaction is, or may be, open. It is all here, apart from the table, so that
// it can be tested without one.

// routeKind is what is done with a statement that was typed in the editor.
type routeKind uint8

const (
	// routeRun: not the workspace's concern; it runs on, in the transaction when
	// one is open.
	routeRun routeKind = iota
	routeBegin
	routeCommit
	routeRollback
	routeRefuse
)

type route struct {
	Kind routeKind
	Why  string
}

func hasControl(infos []sqlstmt.Info) bool {
	for _, info := range infos {
		if info.Class.Control() {
			return true
		}
	}

	return false
}

// planRoute decides what to do with the statements of a script, given the state of
// the transaction. It touches nothing.
func planRoute(w *txWorkspace, infos []sqlstmt.Info) route {
	control := hasControl(infos)

	if control && len(infos) > 1 {
		return route{routeRefuse, "BEGIN, COMMIT, ROLLBACK and SAVEPOINT are run on their own, one at a time: this script mixes them with other statements"}
	}

	if control {
		decision := w.Decide(infos[0])

		switch decision.Action {
		case txn.DoBegin:
			return route{Kind: routeBegin}
		case txn.DoCommit:
			return route{Kind: routeCommit}
		case txn.DoRollback:
			return route{Kind: routeRollback}
		case txn.Refuse:
			return route{routeRefuse, decision.Why}
		}

		// ROLLBACK TO SAVEPOINT, SAVEPOINT, RELEASE: statements of the transaction.
		return route{Kind: routeRun}
	}

	for _, info := range infos {
		if decision := w.Decide(info); decision.Action == txn.Refuse {
			return route{routeRefuse, decision.Why}
		}
	}

	return route{Kind: routeRun}
}

func pickTransaction(w *txWorkspace, infos []sqlstmt.Info) (*drivers.Transaction, string) {
	if !w.Open() {
		return nil, ""
	}

	for _, info := range infos {
		if decision := w.Decide(info); decision.Action == txn.Refuse {
			return nil, decision.Why
		}
	}

	tx := w.Transaction()
	if tx == nil {
		return nil, "The transaction ended before the statement could run"
	}

	return tx, ""
}

func inDatabase(database string) string {
	if database == "" {
		return ""
	}

	return " in " + database
}

// endedText is what the status says when a transaction was ended by the person.
func endedText(end txEnd, err error, commit bool) string {
	switch {
	case err != nil && end.Reason == txn.Lost:
		return "The connection was lost: the database rolls back what was not committed (" + err.Error() + ")"
	case err != nil && commit:
		return "Commit failed, so nothing was kept: " + err.Error()
	case err != nil:
		return "Rollback failed: " + err.Error()
	case commit:
		return "Transaction committed: " + end.String()
	}

	return "Transaction rolled back: " + end.String()
}

// mergedInfo is what a script of several statements is, as one: it may change data
// if any of its statements may, and it changes the schema if any does.
func mergedInfo(infos []sqlstmt.Info) sqlstmt.Info {
	var out sqlstmt.Info

	for i, info := range infos {
		if i == 0 {
			out = info
		}

		out.Writes = out.Writes || info.Writes

		if info.Class == sqlstmt.ClassSchema {
			out.Class = sqlstmt.ClassSchema
		} else if info.Writes && !out.Class.Control() && out.Class == sqlstmt.ClassRead {
			out.Class = info.Class
		}
	}

	return out
}

// transactionText is the part of the bar and of the panel that says what state the
// transaction is in: prominent, because what it holds can be lost.
func transactionText(s txSummary) string {
	switch {
	case s.Busy && s.State == txn.None:
		return "TX…"
	case s.State == txn.None:
		return ""
	}

	state := "TX open"
	if s.State == txn.Failed {
		state = "TX FAILED"
	}

	text := fmt.Sprintf("%s · %s", state, plural(s.Statements, "statement", "statements"))
	if s.Writes > 0 {
		text += fmt.Sprintf(" (%d may change data)", s.Writes)
	}

	if s.Idle {
		text += " · idle " + idleText(s.IdleFor)
	}

	return text
}

// idleText is a duration as the bar says it: "5m", "1h20m".
func idleText(d time.Duration) string {
	d = d.Round(time.Minute)

	switch {
	case d < time.Minute:
		return "<1m"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}

	return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
}
