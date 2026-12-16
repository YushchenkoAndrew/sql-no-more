package components

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/txn"
)

// A call is what a driver was asked to run: the text, the arguments, and whether the
// arguments were bound (the driver's own way of taking values) or not.
type inlineCall struct {
	kind  string // "stream", "exec", "plain-stream", "plain-exec"
	sql   string
	args  []any
	stamp int
}

// inlineDriver is a PostgreSQL-like driver that records what it is given.
type inlineDriver struct {
	schemaProgrammingMock

	mu    sync.Mutex
	calls []inlineCall
	// failOn makes the exec of a statement fail when its text holds this.
	failOn string
}

func (d *inlineDriver) GetProvider() string { return drivers.DriverPostgres }

func (d *inlineDriver) record(kind, sql string, args []any) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.calls = append(d.calls, inlineCall{kind: kind, sql: sql, args: args, stamp: len(d.calls)})
}

func (d *inlineDriver) seen() []inlineCall {
	d.mu.Lock()
	defer d.mu.Unlock()

	return append([]inlineCall(nil), d.calls...)
}

func (d *inlineDriver) StreamBoundQuery(_ context.Context, _, query string, args []any, _ int, onBatch func(drivers.QueryBatch) error) (drivers.QueryStreamResult, error) {
	d.record("stream", query, args)

	result := drivers.QueryStreamResult{Columns: []string{"id"}, Rows: 1}

	return result, onBatch(drivers.QueryBatch{Columns: result.Columns, Rows: [][]string{{"1"}}})
}

func (d *inlineDriver) StreamQuery(_ context.Context, _, query string, _ int, onBatch func(drivers.QueryBatch) error) (drivers.QueryStreamResult, error) {
	d.record("plain-stream", query, nil)

	result := drivers.QueryStreamResult{Columns: []string{"id"}, Rows: 1}

	return result, onBatch(drivers.QueryBatch{Columns: result.Columns, Rows: [][]string{{"1"}}})
}

func (d *inlineDriver) ExecuteBoundDMLStatement(_ context.Context, _, query string, args []any) (string, error) {
	d.record("exec", query, args)

	if d.failOn != "" && strings.Contains(query, d.failOn) {
		return "", errInlineFailed
	}

	return "1 rows affected", nil
}

func (d *inlineDriver) ExecuteDMLStatement(_ context.Context, _, query string) (string, error) {
	d.record("plain-exec", query, nil)

	return "1 rows affected", nil
}

type inlineFailure string

func (e inlineFailure) Error() string { return string(e) }

const errInlineFailed = inlineFailure("boom")

// runInline publishes a query to a table with the driver and waits until it is done.
func runInline(t *testing.T, driver *inlineDriver, query string) *ResultsTable {
	t.Helper()

	table, editor, pages := newEditorPipelineTable(driver)
	table.ResultsInfo = tview.NewTextView()
	table.SetDatabaseName("database")

	appDone := startEditorPipeline(t, table, editor, pages)

	defer stopEditorPipeline(t, appDone, table)

	editor.Publish(eventSQLEditorQuery, query)

	// The query is over when the driver has seen it, or when nothing arrives.
	time.Sleep(150 * time.Millisecond)
	waitFor(t, func() bool { return !table.IsQueryActive() })

	return table
}

func TestAnEditorQueryWithParamsRunsWithBoundArguments(t *testing.T) {
	driver := &inlineDriver{}

	query := "SELECT *\nFROM users\nWHERE id = $1 AND name = $2 AND ok = $3\n-- [PARAMS] [7, \"Bobby'; DROP TABLE users;--\", true]"
	runInline(t, driver, query)

	calls := driver.seen()
	if len(calls) != 1 || calls[0].kind != "stream" {
		t.Fatalf("calls = %#v, want one bound stream", calls)
	}

	if want := "SELECT *\nFROM users\nWHERE id = $1 AND name = $2 AND ok = $3\n"; calls[0].sql != want {
		t.Fatalf("SQL = %q, want %q", calls[0].sql, want)
	}

	if strings.Contains(calls[0].sql, "DROP") || strings.Contains(calls[0].sql, "PARAMS") {
		t.Fatalf("a value or the comment reached the SQL: %q", calls[0].sql)
	}

	args := calls[0].args
	if len(args) != 3 || args[0] != int64(7) || args[1] != "Bobby'; DROP TABLE users;--" || args[2] != true {
		t.Fatalf("args = %#v", args)
	}
}

func TestAnEditorStatementThatChangesDataRunsBound(t *testing.T) {
	driver := &inlineDriver{}

	runInline(t, driver, "UPDATE users SET name = $1 WHERE id = $2\n-- [PARAMS] [\"Ann\", 3]")

	calls := driver.seen()
	if len(calls) != 1 || calls[0].kind != "exec" {
		t.Fatalf("calls = %#v, want one bound exec", calls)
	}

	if len(calls[0].args) != 2 || calls[0].args[0] != "Ann" || calls[0].args[1] != int64(3) {
		t.Fatalf("args = %#v", calls[0].args)
	}
}

func TestAScriptRunsEachStatementWithItsOwnValues(t *testing.T) {
	driver := &inlineDriver{}

	runInline(t, driver, "UPDATE a SET x = $1 WHERE id = $2; -- [PARAMS] [\"one\", 1]\nDELETE FROM b WHERE id = $1; -- [PARAMS] [2]\nSELECT * FROM c WHERE k = $1 -- [PARAMS] [\"three\"]")

	calls := driver.seen()
	if len(calls) != 3 {
		t.Fatalf("calls = %#v", calls)
	}

	kinds := []string{calls[0].kind, calls[1].kind, calls[2].kind}
	if strings.Join(kinds, ",") != "exec,exec,stream" {
		t.Fatalf("the statements ran as %v", kinds)
	}

	if calls[0].args[0] != "one" || calls[0].args[1] != int64(1) || calls[1].args[0] != int64(2) || calls[2].args[0] != "three" {
		t.Fatalf("values went to the wrong statements: %#v", calls)
	}

	for _, c := range calls {
		if strings.Contains(c.sql, "PARAMS") || strings.Contains(c.sql, "three") {
			t.Fatalf("the comment or a value is in %q", c.sql)
		}
	}
}

func TestAScriptStopsAtTheFirstStatementThatFails(t *testing.T) {
	driver := &inlineDriver{failOn: "DELETE"}

	table := runInline(t, driver, "UPDATE a SET x = $1; -- [PARAMS] [1]\nDELETE FROM b WHERE id = $1; -- [PARAMS] [2]\nSELECT * FROM c WHERE k = $1 -- [PARAMS] [3]")

	calls := driver.seen()
	if len(calls) != 2 {
		t.Fatalf("the script went on after a failure: %#v", calls)
	}

	status := table.GetQueryStatus()
	if !strings.Contains(status, "statement 2 of 3") {
		t.Fatalf("the failure does not say which statement it was: %q", status)
	}
}

func TestAMalformedParamsCommentRunsNothing(t *testing.T) {
	for name, query := range map[string]string{
		"invalid JSON":     "SELECT $1, $2\n-- [PARAMS] [1,, 2]",
		"not closed":       "SELECT $1, $2\n-- [PARAMS] [1, 2",
		"too few values":   "SELECT $1, $2\n-- [PARAMS] [1]",
		"too many values":  "SELECT $1\n-- [PARAMS] [1, 2]",
		"not an array":     "SELECT $1\n-- [PARAMS] {\"a\": 1}",
		"second statement": "SELECT $1; -- [PARAMS] [1]\nSELECT $1, $2; -- [PARAMS] [1]",
	} {
		driver := &inlineDriver{}
		table := runInline(t, driver, query)

		if calls := driver.seen(); len(calls) != 0 {
			t.Errorf("%s: the driver was called: %#v", name, calls)
		}

		if got := table.state.error; !strings.Contains(got, "[PARAMS]") || !strings.Contains(got, "Query not run") {
			t.Errorf("%s: the error shown is %q", name, got)
		}
	}
}

func TestAMalformedCommentIsRefusedBeforeTheWriteGuardAsks(t *testing.T) {
	// A script that cannot run is not worth a question, so it is refused first.
	driver := &inlineDriver{}
	table := runInline(t, driver, "DELETE FROM users\n-- [PARAMS] [1")

	if len(driver.seen()) != 0 || !strings.Contains(table.state.error, "not closed") {
		t.Fatalf("calls %#v, error %q", driver.seen(), table.state.error)
	}
}

func TestAQueryWithoutParamsCommentRunsAsBefore(t *testing.T) {
	driver := &inlineDriver{}

	runInline(t, driver, "SELECT 1 -- just a note\n/* [PARAMS] [1] */")

	calls := driver.seen()
	if len(calls) != 1 || calls[0].kind != "plain-stream" {
		t.Fatalf("calls = %#v, want the plain stream", calls)
	}

	if calls[0].sql != "SELECT 1 -- just a note\n/* [PARAMS] [1] */" {
		t.Fatalf("the text was changed: %q", calls[0].sql)
	}
}

func TestAMarkerInsideAStringIsNotRead(t *testing.T) {
	driver := &inlineDriver{}

	runInline(t, driver, "SELECT '-- [PARAMS] [1,, 2' AS note")

	calls := driver.seen()
	if len(calls) != 1 || calls[0].kind != "plain-stream" || !strings.Contains(calls[0].sql, "[PARAMS] [1,, 2") {
		t.Fatalf("calls = %#v", calls)
	}
}

// inlineGuarded is an editor tab on an inlineDriver whose write guard asks, with a
// double for the question.
func inlineGuarded(t *testing.T, driver *inlineDriver) (*ResultsTable, *SQLEditor, chan guardSource, func()) {
	t.Helper()

	table, editor, pages := newEditorPipelineTable(driver)
	table.SetDatabaseName("database")
	table.SetTableName("orders")
	table.ResultsInfo = tview.NewTextView()

	asked := make(chan guardSource, 4)
	table.Home = &Home{guardAsk: func(src guardSource) { asked <- src }}

	appDone := startEditorPipeline(t, table, editor, pages)

	return table, editor, asked, func() { stopEditorPipeline(t, appDone, table) }
}

func TestAQueryWithParamsIsStillAskedAboutByTheWriteGuard(t *testing.T) {
	driver := &inlineDriver{}
	_, editor, asked, stop := inlineGuarded(t, driver)

	defer stop()

	// No WHERE: the guard asks, and nothing runs until the answer is yes.
	editor.Publish(eventSQLEditorQuery, "DELETE FROM orders -- [PARAMS] []")

	var src guardSource

	select {
	case src = <-asked:
	case <-time.After(3 * time.Second):
		t.Fatal("the guard did not ask about a query with a [PARAMS] comment")
	}

	time.Sleep(150 * time.Millisecond)

	if calls := driver.seen(); len(calls) != 0 {
		t.Fatalf("it ran before the answer: %#v", calls)
	}

	src.run()

	waitFor(t, func() bool { return len(driver.seen()) == 1 })

	if calls := driver.seen(); calls[0].kind != "exec" || strings.Contains(calls[0].sql, "PARAMS") {
		t.Fatalf("calls = %#v", calls)
	}
}

func TestAMalformedCommentIsRefusedWithoutAskingTheWriteGuard(t *testing.T) {
	driver := &inlineDriver{}
	table, editor, asked, stop := inlineGuarded(t, driver)

	defer stop()

	editor.Publish(eventSQLEditorQuery, "DELETE FROM orders -- [PARAMS] [1")

	select {
	case <-asked:
		t.Fatal("the guard asked about a script that cannot run")
	case <-time.After(400 * time.Millisecond):
	}

	if calls := driver.seen(); len(calls) != 0 {
		t.Fatalf("the driver was called: %#v", calls)
	}

	if got := editorUIValue(func() string { return table.state.error }); !strings.Contains(got, "not closed") {
		t.Fatalf("error shown = %q", got)
	}
}

func TestAScriptWithParamsRunsInsideTheOpenTransaction(t *testing.T) {
	h := newWsHarness(t, txn.Caps{AbortsOnError: true})
	if err := h.w.Begin(context.Background(), "database"); err != nil {
		t.Fatal(err)
	}

	driver := &inlineDriver{}
	table, editor, pages := newEditorPipelineTable(driver)
	table.ResultsInfo = tview.NewTextView()
	table.SetDatabaseName("database")
	table.txw.Store(h.w)

	appDone := startEditorPipeline(t, table, editor, pages)

	defer stopEditorPipeline(t, appDone, table)

	editor.Publish(eventSQLEditorQuery, "UPDATE t SET a = $1 WHERE id = $2; -- [PARAMS] [\"x'; DROP TABLE t;--\", 5]\nSELECT * FROM t WHERE id = $1 -- [PARAMS] [5]")

	waitFor(t, func() bool {
		h.d.mu.Lock()
		defer h.d.mu.Unlock()

		return len(h.d.conns) > 0 && len(h.d.conns[0].argsSnapshot()) >= 2
	})

	if calls := driver.seen(); len(calls) != 0 {
		t.Fatalf("the pool was used inside a transaction: %#v", calls)
	}

	conn := h.d.conns[0]
	events := conn.eventsSnapshot()

	if len(events) != 3 || events[0] != "begin" || !strings.HasPrefix(events[1], "exec UPDATE t SET a = $1 WHERE id = $2;") || !strings.HasPrefix(events[2], "query SELECT * FROM t WHERE id = $1") {
		t.Fatalf("events = %q", events)
	}

	for _, e := range events {
		if strings.Contains(e, "DROP") || strings.Contains(e, "PARAMS") {
			t.Fatalf("a value or the comment reached the SQL: %q", e)
		}
	}

	args := conn.argsSnapshot()
	if len(args[0]) != 2 || args[0][0].Value != "x'; DROP TABLE t;--" || args[0][1].Value != int64(5) || len(args[1]) != 1 || args[1][0].Value != int64(5) {
		t.Fatalf("args = %#v", args)
	}
}
