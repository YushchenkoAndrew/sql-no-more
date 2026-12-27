package components

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/drivers"
)

// echoDriver answers every query with one row that holds the query.
type echoDriver struct{ inlineDriver }

func (d *echoDriver) StreamQuery(_ context.Context, _, query string, _ int, onBatch func(drivers.QueryBatch) error) (drivers.QueryStreamResult, error) {
	d.record("plain-stream", query, nil)

	if d.failOn != "" && strings.Contains(query, d.failOn) {
		return drivers.QueryStreamResult{}, errInlineFailed
	}

	result := drivers.QueryStreamResult{Columns: []string{"query"}, Rows: 1}

	return result, onBatch(drivers.QueryBatch{Columns: result.Columns, Rows: [][]string{{query}}})
}

func runScript(t *testing.T, driver drivers.Driver, query string) *ResultsTable {
	t.Helper()

	return runScriptIn(t, driver, "database", query)
}

func runScriptIn(t *testing.T, driver drivers.Driver, database, query string) *ResultsTable {
	t.Helper()

	useThrowawayConfigDir(t)
	table, editor, pages := newEditorPipelineTable(driver)
	table.ResultsInfo = tview.NewTextView()
	table.SetDatabaseName(database)

	appDone := startEditorPipeline(t, table, editor, pages)
	t.Cleanup(func() { stopEditorPipeline(t, appDone, table) })

	editor.Publish(eventSQLEditorQuery, query)
	time.Sleep(150 * time.Millisecond)
	waitFor(t, func() bool { return !table.IsQueryActive() })

	return table
}

func shownCell(t *testing.T, table *ResultsTable) string {
	t.Helper()

	var cell string
	App.QueueUpdateDraw(func() {
		if records := table.GetRecords(); len(records) > 1 {
			cell = records[1][0]
		}
	})

	return cell
}

func TestEveryStatementOfAScriptKeepsItsResult(t *testing.T) {
	driver := &echoDriver{}
	table := runScript(t, driver, "SELECT 1; UPDATE a SET x = 1; SELECT 2")

	calls := driver.seen()
	if len(calls) != 3 || calls[0].kind != "plain-stream" || calls[1].kind != "plain-exec" || calls[2].kind != "plain-stream" {
		t.Fatalf("calls = %#v", calls)
	}

	if got := shownCell(t, table); got != "SELECT 2" {
		t.Fatalf("the last result is not the one shown: %q", got)
	}
	if status := table.GetQueryStatus(); !strings.Contains(status, "Statement 3 of 3") {
		t.Fatalf("status = %q", status)
	}

	for _, want := range []string{"1 rows affected", "SELECT 1;", "SELECT 1;"} {
		App.QueueUpdateDraw(func() { table.stepStatementResult(-1) })
		if got := shownCell(t, table); got != want {
			t.Fatalf("shown %q, want %q", got, want)
		}
	}

	App.QueueUpdateDraw(func() { table.stepStatementResult(1) })
	if got := shownCell(t, table); got != "1 rows affected" {
		t.Fatalf("next shows %q", got)
	}
}

// A script that starts with a change used to lose the rows of what followed.
func TestAScriptThatStartsWithAChangeShowsTheRowsThatFollow(t *testing.T) {
	table := runScript(t, &echoDriver{}, "UPDATE a SET x = 1; SELECT 2")

	if got := shownCell(t, table); got != "SELECT 2" {
		t.Fatalf("shown %q", got)
	}
}

func TestAFailingScriptKeepsTheResultsBeforeTheFailure(t *testing.T) {
	driver := &echoDriver{}
	driver.failOn = "boom"
	table := runScript(t, driver, "SELECT 1; SELECT boom; SELECT 3")

	if calls := driver.seen(); len(calls) != 2 {
		t.Fatalf("the script went on: %#v", calls)
	}
	if got := shownCell(t, table); got != "SELECT 1;" {
		t.Fatalf("shown %q", got)
	}
	if status := table.GetQueryStatus(); !strings.Contains(status, "statement 2 of 3") {
		t.Fatalf("status = %q", status)
	}
	if got := table.state.error; !strings.Contains(got, "statement 2 of 3") || !strings.Contains(got, "boom") {
		t.Fatalf("error = %q", got)
	}
}

// Needs a disposable database: the test makes and drops a table.
func TestIntegrationPostgresScripts(t *testing.T) {
	url := os.Getenv("LAZYSQL_TEST_POSTGRES_URL")
	if url == "" {
		t.Skip("disposable database URL not set")
	}

	db := &drivers.Postgres{}
	if err := db.Connect(context.Background(), url); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Connection.Close() }()

	exec := func(query string) {
		if _, err := db.ExecuteDMLStatement(context.Background(), "", query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	exec("DROP TABLE IF EXISTS script_it")
	exec("CREATE TABLE script_it (id int primary key)")
	defer exec("DROP TABLE script_it")

	count := func() string {
		rows, _, err := db.ExecuteQuery(context.Background(), "", "SELECT count(*) FROM script_it")
		if err != nil {
			t.Fatal(err)
		}
		return rows[1][0]
	}

	t.Run("every result is kept", func(t *testing.T) {
		table := runScriptIn(t, db, "", "SELECT 'a;b' AS first; INSERT INTO script_it VALUES (1), (2); SELECT id FROM script_it ORDER BY id; SELECT id FROM script_it WHERE false")

		var records [][][]string
		App.QueueUpdateDraw(func() {
			if table.state.script != nil {
				for _, result := range table.state.script.results {
					records = append(records, result.records)
				}
			}
		})

		if len(records) != 4 {
			t.Fatalf("%d results, error %q", len(records), table.state.error)
		}
		if records[0][1][0] != "a;b" || records[1][1][0] != "2 rows affected" || len(records[2]) != 3 || records[2][2][0] != "2" {
			t.Fatalf("results = %v", records)
		}
		if len(records[3]) != 1 || records[3][0][0] != "id" {
			t.Fatalf("a result with no rows lost its header: %v", records[3])
		}
	})

	// Sent in one piece, PostgreSQL applies all of a script or nothing.
	t.Run("a failure applies nothing", func(t *testing.T) {
		before := count()
		table := runScriptIn(t, db, "", "INSERT INTO script_it VALUES (10); INSERT INTO script_it VALUES (10); SELECT 1")

		if !strings.Contains(table.state.error, "statement 2 of 3") || !strings.Contains(table.state.error, "nothing was applied") {
			t.Fatalf("error = %q", table.state.error)
		}
		if after := count(); after != before {
			t.Fatalf("%s rows before, %s after", before, after)
		}
	})

	t.Run("TABLE and CALL give rows", func(t *testing.T) {
		exec("CREATE OR REPLACE PROCEDURE script_it_proc(INOUT total int) LANGUAGE sql AS $$ SELECT 42 $$")
		defer exec("DROP PROCEDURE script_it_proc(int)")

		// One pipeline runs at a time, so each query has a subtest of its own.
		for query, want := range map[string]string{
			"TABLE script_it ORDER BY id LIMIT 1": "1",
			"CALL script_it_proc(NULL)":           "42",
		} {
			t.Run(query, func(t *testing.T) {
				table := runScriptIn(t, db, "", query)
				if got := shownCell(t, table); got != want {
					t.Fatalf("shows %q, error %q", got, table.state.error)
				}
			})
		}
	})

	t.Run("a script with its own transaction is sent whole", func(t *testing.T) {
		query := "BEGIN; SELECT 1; ROLLBACK"
		table := &ResultsTable{DBDriver: db}
		if steps, _ := table.scriptSteps(query, nil, nil, false); steps != nil {
			t.Fatalf("steps = %v", steps)
		}
	})
}

func TestRowStatementsOfAScriptSentWholeAreAnnounced(t *testing.T) {
	run := &editorQueryRun{}
	if n := rowStatements(run, "UPDATE a SET x = 1; SELECT 1; SELECT ';'", drivers.DriverMySQL); n != 2 {
		t.Fatalf("n = %d", n)
	}
	if n := rowStatements(run, "UPDATE a SET x = 1", drivers.DriverMySQL); n != 0 {
		t.Fatalf("one statement: n = %d", n)
	}
}

// silentDriver runs a statement that gives no rows and no columns.
type silentDriver struct{ inlineDriver }

func (d *silentDriver) GetProvider() string { return drivers.DriverMSSQL }

func (d *silentDriver) StreamQuery(_ context.Context, _, query string, _ int, _ func(drivers.QueryBatch) error) (drivers.QueryStreamResult, error) {
	d.record("plain-stream", query, nil)

	return drivers.QueryStreamResult{}, nil
}

func TestAProcedureWithoutRowsSaysThatItRan(t *testing.T) {
	driver := &silentDriver{}
	table := runScript(t, driver, "EXEC dbo.tidy")

	if calls := driver.seen(); len(calls) != 1 || calls[0].kind != "plain-stream" {
		t.Fatalf("calls = %#v", calls)
	}
	if status := table.GetQueryStatus(); status != noRowsNotice {
		t.Fatalf("status = %q", status)
	}
}

// useThrowawayConfigDir keeps the history of a test out of the real
// configuration. The history is written after the result is shown, so the
// directory is removed with no complaint about a file that arrives meanwhile,
// which t.TempDir would make.
func useThrowawayConfigDir(t *testing.T) {
	t.Helper()

	dir, err := os.MkdirTemp("", "lazysql-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("XDG_CONFIG_HOME", dir)
}

func TestASQLiteScriptKeepsEveryResult(t *testing.T) {
	db := &drivers.SQLite{}
	if err := db.Connect(context.Background(), ":memory:"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Connection.Close() })

	table := runScriptIn(t, db, "", "CREATE TABLE a (id int); INSERT INTO a VALUES (7); SELECT id FROM a; SELECT missing FROM a")

	var results []statementResult
	App.QueueUpdateDraw(func() {
		if table.state.script != nil {
			results = table.state.script.results
		}
	})

	if len(results) != 3 || results[2].records[1][0] != "7" {
		t.Fatalf("results = %v, error %q", results, table.state.error)
	}
	// SQLite keeps what ran before the failure, as when it was sent whole.
	if !strings.Contains(table.state.error, "statement 4 of 4") || !strings.Contains(table.state.error, "were applied") {
		t.Fatalf("error = %q", table.state.error)
	}
}

func TestTheTitleCountsTheRowsNextToTheTime(t *testing.T) {
	table := runScript(t, &echoDriver{}, "SELECT 1; UPDATE a SET x = 1; SELECT 2")

	read := func() (title, rows string) {
		App.QueueUpdateDraw(func() { title, rows = table.GetTitle(), table.rowTotalText() })
		return title, rows
	}

	title, rows := read()
	if rows != "1 row" {
		t.Fatalf("rows = %q", rows)
	}
	if want := formatElapsed(table.lastElapsed) + " · 1 row "; !strings.HasSuffix(title, want) {
		t.Fatalf("title = %q, want it to end with %q", title, want)
	}

	// The change in the middle has no rows to count.
	App.QueueUpdateDraw(func() { table.stepStatementResult(-1) })
	if title, rows = read(); rows != "" || strings.Contains(title, "row") {
		t.Fatalf("after a change: rows = %q, title = %q", rows, title)
	}

	App.QueueUpdateDraw(func() {
		table.stepStatementResult(1)
		table.SetRecords([][]string{{"a"}, {"1"}, {"2"}, {"3"}})
		table.Pagination.ClearCount()
		table.Pagination.SetPageInfo(3, true)
		table.refreshResultsTitle()
	})
	if title, rows = read(); rows != "3+ rows" || !strings.HasSuffix(title, "3+ rows ") {
		t.Fatalf("cut result: rows = %q, title = %q", rows, title)
	}
}
