package components

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
	"github.com/jorgerojas26/lazysql/internal/txn"
)

type txViewHarness struct {
	t       *testing.T
	view    *TxView
	screen  tcell.SimulationScreen
	summary txSummary
	entries []txn.Entry
	dropped int
	calls   []string
	copied  []string
}

func newTxViewHarness(t *testing.T, unavailable string) *txViewHarness {
	t.Helper()

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}

	screen.SetSize(110, 30)
	t.Cleanup(screen.Fini)

	h := &txViewHarness{t: t, screen: screen}
	src := txSource{
		summary:     func() txSummary { return h.summary },
		entries:     func() ([]txn.Entry, int) { return h.entries, h.dropped },
		text:        func() string { return "the log" },
		begin:       func() { h.calls = append(h.calls, "begin") },
		commit:      func() { h.calls = append(h.calls, "commit") },
		rollback:    func() { h.calls = append(h.calls, "rollback") },
		unavailable: unavailable,
	}

	h.view = NewTxView(tview.NewPages(), src)
	h.view.write = func(text string) error {
		h.copied = append(h.copied, text)

		return nil
	}
	h.view.Show(tview.NewBox())

	return h
}

func (h *txViewHarness) draw() string {
	h.t.Helper()

	h.screen.Clear()
	h.view.SetRect(0, 0, 110, 30)
	h.view.Draw(h.screen)
	h.screen.Show()

	cells, width, height := h.screen.GetContents()

	var out strings.Builder

	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if runes := cells[y*width+x].Runes; len(runes) > 0 {
				out.WriteRune(runes[0])
			} else {
				out.WriteByte(' ')
			}
		}

		out.WriteByte('\n')
	}

	return out.String()
}

func (h *txViewHarness) press(keys ...any) {
	h.t.Helper()

	for _, key := range keys {
		switch k := key.(type) {
		case rune:
			h.view.InputHandler()(tcell.NewEventKey(tcell.KeyRune, k, tcell.ModNone), func(tview.Primitive) {})
		case tcell.Key:
			h.view.InputHandler()(tcell.NewEventKey(k, 0, tcell.ModNone), func(tview.Primitive) {})
		}
	}
}

func (h *txViewHarness) mustShow(wants ...string) string {
	h.t.Helper()

	screen := h.draw()

	for _, want := range wants {
		if !strings.Contains(screen, want) {
			h.t.Errorf("the screen lacks %q:\n%s", want, screen)
		}
	}

	return screen
}

func (h *txViewHarness) title() string { return h.view.GetTitle() }

var txClock = time.Date(2026, 12, 15, 10, 3, 22, 0, time.UTC)

func openSummary() txSummary {
	return txSummary{State: txn.Active, Database: "shop", Began: txClock, Statements: 2, Writes: 1}
}

func TestTxViewWithNothingOpen(t *testing.T) {
	h := newTxViewHarness(t, "")

	h.mustShow("No transaction is open", "b begins one")

	h.press('c')
	if got := h.title(); !strings.Contains(got, "no transaction is open") || len(h.calls) != 0 {
		t.Fatalf("commit with nothing open: %q %v", got, h.calls)
	}

	h.press('b')
	if len(h.calls) != 1 || h.calls[0] != "begin" {
		t.Fatalf("calls = %v", h.calls)
	}

	h.summary = txSummary{Busy: true}
	h.mustShow("Beginning a transaction")

	h.press('b')
	if !strings.Contains(h.title(), "wait") || len(h.calls) != 1 {
		t.Fatalf("busy: %q %v", h.title(), h.calls)
	}
}

func TestTxViewShowsAnOpenTransactionAndItsLog(t *testing.T) {
	h := newTxViewHarness(t, "")
	h.summary = openSummary()
	h.entries = []txn.Entry{
		{Seq: 1, At: txClock, SQL: "update orders set paid = true", OK: true, Rows: 2, Class: sqlstmt.ClassUpdate, Writes: true},
		{Seq: 2, At: txClock.Add(9 * time.Second), SQL: "select * from nope", Err: "relation does not exist", Rows: -1},
	}

	screen := h.mustShow("TX open · 2 statements (1 may change data) · in shop · begun 10:03:22",
		"update orders set paid = true", "2 rows", "select * from nope", "other tabs and the tables you open do not see", "does not exist")

	if !strings.Contains(screen, "ERR") || !strings.Contains(screen, "ok") {
		t.Fatalf("the status of each statement:\n%s", screen)
	}

	// The cursor follows the newest statement; k goes to the one before and stays.
	if h.view.log.at != 1 {
		t.Fatalf("cursor = %d", h.view.log.at)
	}

	h.press('k')
	h.mustShow("update orders set paid = true")

	if h.view.log.at != 0 || h.view.follow {
		t.Fatalf("after k: %d follow=%v", h.view.log.at, h.view.follow)
	}

	h.entries = append(h.entries, txn.Entry{Seq: 3, At: txClock, SQL: "select 3", OK: true, Rows: 1})
	h.draw()

	if h.view.log.at != 0 {
		t.Fatal("a cursor that was moved away does not jump to the new statement")
	}

	h.press('G')
	h.draw()

	if h.view.log.at != 2 || !h.view.follow {
		t.Fatalf("G: %d follow=%v", h.view.log.at, h.view.follow)
	}
}

func TestTxViewCommitAndRollbackAskForASecondPress(t *testing.T) {
	h := newTxViewHarness(t, "")
	h.summary = openSummary()

	h.press('c')

	if len(h.calls) != 0 || !strings.Contains(h.title(), "press c again to COMMIT") {
		t.Fatalf("first c: %v %q", h.calls, h.title())
	}

	h.press('j') // another key cancels the question
	h.press('c')

	if len(h.calls) != 0 {
		t.Fatalf("a key in between: %v", h.calls)
	}

	h.press('c')

	if len(h.calls) != 1 || h.calls[0] != "commit" {
		t.Fatalf("second c: %v", h.calls)
	}

	h.press('r')
	h.press('c') // the other key does not confirm it, it asks about its own

	if len(h.calls) != 1 {
		t.Fatalf("r then c: %v", h.calls)
	}

	h.press('j') // which a key in between cancels
	h.press('r')
	h.press('r')

	if len(h.calls) != 2 || h.calls[1] != "rollback" {
		t.Fatalf("calls = %v", h.calls)
	}

	h.press('b')

	if !strings.Contains(h.title(), "already open") || len(h.calls) != 2 {
		t.Fatalf("begin while open: %q", h.title())
	}
}

func TestTxViewSaysWhatNeedsALook(t *testing.T) {
	h := newTxViewHarness(t, "")
	h.summary = openSummary()
	h.summary.State = txn.Failed
	h.summary.Idle, h.summary.IdleFor = true, 7*time.Minute

	h.mustShow("TX FAILED", "refuses every statement until it is rolled back", "Nothing has run in it for 7m", "It is not rolled back for you")
}

func TestTxViewAfterATransactionEnded(t *testing.T) {
	h := newTxViewHarness(t, "")
	h.summary = txSummary{Last: txn.End{Reason: txn.RolledBack, At: txClock, Statements: 3, Writes: 2}}

	h.mustShow("the last one was rolled back at 10:03:22", "3 statements", "2 that may change data")
}

func TestTxViewWhereTransactionsAreNotOffered(t *testing.T) {
	h := newTxViewHarness(t, "Transactions are off: the connection is read-only")

	h.mustShow("not available here", "read-only")

	for _, key := range []rune{'b', 'c', 'r'} {
		h.press(key)
	}

	if len(h.calls) != 0 || !strings.Contains(h.title(), "read-only") {
		t.Fatalf("nothing is done where it is not offered: %v %q", h.calls, h.title())
	}
}

func TestTxViewCopiesTheLogAndClosesWithEscapeOrItsKey(t *testing.T) {
	h := newTxViewHarness(t, "")

	h.press('y')

	if len(h.copied) != 1 || h.copied[0] != "the log" {
		t.Fatalf("copied %v", h.copied)
	}

	h.view.write = func(string) error { return errors.New("no clipboard") }
	h.press('y')

	if !strings.Contains(h.title(), "copy failed") {
		t.Fatal(h.title())
	}

	if !h.view.pages.HasPage(h.view.pageName) {
		t.Fatal("it is open")
	}

	h.press(tcell.KeyEscape)

	if h.view.pages.HasPage(h.view.pageName) {
		t.Fatal("Esc closes it")
	}

	h.view.Show(tview.NewBox())
	h.press(tcell.KeyF6)

	if h.view.pages.HasPage(h.view.pageName) {
		t.Fatal("F6 closes it too")
	}
}

func TestTxViewDoesNotDrawInATinyWindow(t *testing.T) {
	h := newTxViewHarness(t, "")
	h.screen.SetSize(20, 5)
	h.view.SetRect(0, 0, 20, 5)
	h.view.Draw(h.screen) // must not panic
}

func TestTxViewLogOfManyStatementsScrolls(t *testing.T) {
	h := newTxViewHarness(t, "")
	h.summary = openSummary()

	for i := 1; i <= 100; i++ {
		h.entries = append(h.entries, txn.Entry{Seq: i, At: txClock, SQL: "select " + strings.Repeat("x", i%7), OK: true, Rows: 1})
	}

	h.dropped = 40

	h.mustShow("100", "40 statements older are not in the log")

	h.press('g')
	h.mustShow("  1  10:03:22")
}

func TestPlanRoute(t *testing.T) {
	w := newTxWorkspace(txn.Caps{AbortsOnError: true}, nil, nil, nil)
	pg := func(text string) []sqlstmt.Info { return sqlstmt.ClassifyAll(sqlstmt.Postgres, text) }

	check := func(text string, kind routeKind, why string) {
		t.Helper()

		got := planRoute(w, pg(text))
		if got.Kind != kind || (why != "" && !strings.Contains(got.Why, why)) {
			t.Errorf("%q: %+v, want kind %d %q", text, got, kind, why)
		}
	}

	// Nothing open.
	check("select 1", routeRun, "")
	check("update t set a = 1", routeRun, "")
	check("BEGIN", routeBegin, "")
	check("start transaction", routeBegin, "")
	check("begin isolation level serializable", routeRefuse, "options")
	check("commit", routeRefuse, "no open transaction")
	check("rollback", routeRefuse, "no open transaction")
	check("savepoint a", routeRefuse, "no open transaction")
	check("begin; update t set a = 1", routeRefuse, "on their own")
	check("update t set a = 1; commit;", routeRefuse, "on their own")

	// Open.
	w.session.Begin(txClock, "d")
	check("select 1", routeRun, "")
	check("begin", routeRefuse, "already open")
	check("commit", routeCommit, "")
	check("end", routeCommit, "")
	check("rollback", routeRollback, "")
	check("savepoint a", routeRun, "")
	check("rollback to savepoint a", routeRun, "")
	check("update t set a = 1; select 1", routeRun, "")

	// Failed.
	w.session.Record(txClock, txn.Entry{SQL: "bad", OK: false, Err: "x"})
	check("select 1", routeRefuse, "has failed")
	check("update t set a = 1; select 1", routeRefuse, "has failed")
	check("rollback", routeRollback, "")
	check("rollback to savepoint a", routeRun, "")
	check("commit", routeRefuse, "has failed")
}

func TestPickTransactionDoesNotRunOutsideATransactionThatEnded(t *testing.T) {
	w := newTxWorkspace(txn.Caps{}, nil, nil, nil)

	if tx, why := pickTransaction(w, sqlstmt.ClassifyAll(sqlstmt.Postgres, "select 1")); tx != nil || why != "" {
		t.Fatal("with none open a statement runs as it always did")
	}

	// The session says it is open, but the pinned connection is gone: the
	// statement must not quietly run on the pool.
	w.session.Begin(txClock, "d")

	if tx, why := pickTransaction(w, sqlstmt.ClassifyAll(sqlstmt.Postgres, "select 1")); tx != nil || !strings.Contains(why, "ended") {
		t.Fatalf("%v %q", tx, why)
	}
}

func TestTransactionText(t *testing.T) {
	cases := []struct {
		s    txSummary
		want string
	}{
		{txSummary{}, ""},
		{txSummary{Busy: true}, "TX…"},
		{txSummary{State: txn.Active}, "TX open · 0 statements"},
		{txSummary{State: txn.Active, Statements: 1}, "TX open · 1 statement"},
		{txSummary{State: txn.Active, Statements: 4, Writes: 2}, "TX open · 4 statements (2 may change data)"},
		{txSummary{State: txn.Failed, Statements: 4}, "TX FAILED · 4 statements"},
		{txSummary{State: txn.Active, Statements: 2, Idle: true, IdleFor: 90 * time.Minute}, "TX open · 2 statements · idle 1h30m"},
	}

	for _, c := range cases {
		if got := transactionText(c.s); got != c.want {
			t.Errorf("%+v: %q, want %q", c.s, got, c.want)
		}
	}

	for d, want := range map[time.Duration]string{20 * time.Second: "<1m", 5 * time.Minute: "5m", 59 * time.Minute: "59m", 61 * time.Minute: "1h01m"} {
		if got := idleText(d); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
}

func TestTheMarkOfATabWithATransaction(t *testing.T) {
	cases := []struct {
		open bool
		mark string
		want string
	}{
		{false, "", ""},
		{false, markFailed, markFailed},
		{true, "", markTransaction},
		{true, markModified, markTransaction},
		{true, markFailed, markTransaction},
		{true, markRunning, markRunning},
	}

	for _, c := range cases {
		if got := transactionMark(c.open, c.mark); got != c.want {
			t.Errorf("%v %q: %q, want %q", c.open, c.mark, got, c.want)
		}
	}
}

func TestEndedText(t *testing.T) {
	end := txEnd{Reason: txn.Committed, Statements: 2, Writes: 1}

	if got := endedText(end, nil, true); got != "Transaction committed: committed (2 statements, 1 that may change data)" {
		t.Fatal(got)
	}

	if got := endedText(txEnd{Reason: txn.RolledBack}, errors.New("deferred constraint"), true); !strings.Contains(got, "Commit failed, so nothing was kept") {
		t.Fatal(got)
	}

	if got := endedText(txEnd{Reason: txn.Lost}, errors.New("bad connection"), false); !strings.Contains(got, "connection was lost") {
		t.Fatal(got)
	}
}

func TestMergedInfo(t *testing.T) {
	pg := func(text string) sqlstmt.Info { return mergedInfo(sqlstmt.ClassifyAll(sqlstmt.Postgres, text)) }

	if got := pg("select 1; select 2"); got.Writes || got.Class != sqlstmt.ClassRead {
		t.Fatalf("%+v", got)
	}

	if got := pg("select 1; update t set a = 1"); !got.Writes || got.Class != sqlstmt.ClassUpdate {
		t.Fatalf("%+v", got)
	}

	if got := pg("update t set a = 1; alter table t add b int"); got.Class != sqlstmt.ClassSchema || !got.Writes {
		t.Fatalf("%+v", got)
	}

	if got := mergedInfo(nil); got != (sqlstmt.Info{}) {
		t.Fatalf("%+v", got)
	}
}
