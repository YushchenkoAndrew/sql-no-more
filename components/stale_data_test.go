package components

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jorgerojas26/lazysql/drivers"
)

// These tests are about the answers that come late. Work that runs on another
// goroutine (a query, a search, the columns of a table) can end after the
// person has gone on to something else, and what it brings must not be put on
// the screen then: an old answer would be taken for the answer to what is shown.
//
// Each test lets the old work run on purpose (the driver does not stop when it
// is canceled, as a driver that is slow to see its context does not) and checks
// that the screen stays with what is current.

// supersededStreamDriver streams two queries. The first one sends a row, waits
// to be let go, and then sends another row and ends, whatever happened to its
// context. The second one sends its row and ends.
type supersededStreamDriver struct {
	schemaProgrammingMock

	mu    sync.Mutex
	calls int

	firstRow     chan struct{}
	letGo        chan struct{}
	firstEnded   chan struct{}
	secondEnded  chan struct{}
	firstContext chan context.Context
}

func newSupersededStreamDriver() *supersededStreamDriver {
	return &supersededStreamDriver{
		firstRow:     make(chan struct{}),
		letGo:        make(chan struct{}),
		firstEnded:   make(chan struct{}),
		secondEnded:  make(chan struct{}),
		firstContext: make(chan context.Context, 1),
	}
}

func (driver *supersededStreamDriver) StreamQuery(ctx context.Context, _ string, _ string, _ int, onBatch func(drivers.QueryBatch) error) (drivers.QueryStreamResult, error) {
	driver.mu.Lock()
	driver.calls++
	call := driver.calls
	driver.mu.Unlock()

	columns := []string{"id"}

	if call == 1 {
		defer close(driver.firstEnded)

		driver.firstContext <- ctx

		_ = onBatch(drivers.QueryBatch{Columns: columns, Rows: [][]string{{"old"}}})

		close(driver.firstRow)
		<-driver.letGo

		// The late answer: sent after the second query is on the screen.
		_ = onBatch(drivers.QueryBatch{Columns: columns, Rows: [][]string{{"old, late"}}})

		return drivers.QueryStreamResult{Columns: columns, Rows: 2}, nil
	}

	defer close(driver.secondEnded)

	_ = onBatch(drivers.QueryBatch{Columns: columns, Rows: [][]string{{"new"}}})

	return drivers.QueryStreamResult{Columns: columns, Rows: 1}, nil
}

func TestTheLateRowsOfAnOldQueryAreNotShownWithTheNewOne(t *testing.T) {
	driver := newSupersededStreamDriver()
	table, editor, pages := newEditorPipelineTable(driver)
	appDone := startEditorPipeline(t, table, editor, pages)

	defer stopEditorPipeline(t, appDone, table)

	editor.Publish(eventSQLEditorQuery, "SELECT 'old'")
	waitForSignal(t, driver.firstRow, "the first query did not send its row")

	editor.Publish(eventSQLEditorQuery, "SELECT 'new'")
	waitForSignal(t, driver.secondEnded, "the second query did not end")

	// The first query goes on although the second one is on the screen.
	close(driver.letGo)
	waitForSignal(t, driver.firstEnded, "the first query did not end")

	// What the first one ended with is queued to the screen after it: wait for
	// the screen to be through with it.
	editorUIValue(func() int { return 0 })
	time.Sleep(50 * time.Millisecond)
	editorUIValue(func() int { return 0 })

	rows := editorUIValue(table.GetRecords)
	if len(rows) != 2 || rows[1][0] != "new" {
		t.Fatalf("records = %v, want only the header and the row of the new query", rows)
	}

	if status := editorUIValue(table.GetQueryStatus); containsEditorText(status, "canceled") || containsEditorText(status, "old") {
		t.Errorf("the end of the old query changed the status: %q", status)
	}
}

func waitForSignal(t *testing.T, signal <-chan struct{}, failure string) {
	t.Helper()

	select {
	case <-signal:
	case <-time.After(3 * time.Second):
		t.Fatal(failure)
	}
}

// A search that was typed over is not applied: the rows are the ones that the
// last letters ask for, and the count is not that of an earlier word.
func TestASearchThatWasTypedOverIsNotApplied(t *testing.T) {
	driver := &editorDMLNoRefreshDriver{dmlDone: make(chan struct{})}
	table, editor, pages := newEditorPipelineTable(driver)
	appDone := startEditorPipeline(t, table, editor, pages)

	defer stopEditorPipeline(t, appDone, table)

	all := [][]string{{"name"}, {"alpha"}, {"beta"}, {"gamma"}, {"alphabet"}}

	editorUIValue(func() int {
		table.SetRecords(all)
		table.state.searchFull = all

		return 0
	})

	var mu sync.Mutex
	var finished []string

	record := func(query string) func() {
		return func() {
			mu.Lock()
			finished = append(finished, query)
			mu.Unlock()
		}
	}

	editorUIValue(func() int {
		table.scheduleSearch("gam", record("gam"))
		table.scheduleSearch("alpha", record("alpha"))

		return 0
	})

	time.Sleep(searchDelay + 400*time.Millisecond)

	mu.Lock()
	got := append([]string(nil), finished...)
	mu.Unlock()

	if len(got) != 1 || got[0] != "alpha" {
		t.Errorf("the searches that were applied: %v, want only the last, alpha", got)
	}

	rows := editorUIValue(table.GetRecords)
	if len(rows) != 3 { // the header, alpha and alphabet
		t.Errorf("rows = %v, want what \"alpha\" finds", rows)
	}
}

// The columns that a table of an old schema had are not given to the editor
// after the schema was loaded again.
func TestColumnsOfAnOldSchemaAreNotGivenToTheEditor(t *testing.T) {
	table, editor, _ := newEditorPipelineTable(&editorDMLNoRefreshDriver{dmlDone: make(chan struct{})})

	old := editorSchemaTable{bareName: "orders", qualifiedName: "public.orders"}
	first := table.setEditorSchemaTables("shop", []editorSchemaTable{old})

	// The schema is loaded again, and orders is not there any more.
	second := table.setEditorSchemaTables("shop", []editorSchemaTable{{bareName: "items", qualifiedName: "public.items"}})

	if table.editorSchemaIsCurrent("shop", first) {
		t.Fatal("the first load is still current after the second")
	}

	table.applyEditorColumns("shop", first, old, []string{"id", "total"})

	if editor.completer.HasColumns("public.orders") {
		t.Error("the columns of a table of the old schema reached the editor")
	}

	items := editorSchemaTable{bareName: "items", qualifiedName: "public.items"}
	table.applyEditorColumns("shop", second, items, []string{"id", "sku"})

	if !editor.completer.HasColumns("public.items") {
		t.Error("the columns of the current schema did not reach the editor")
	}

	// Another database is not current either, whatever the generation.
	table.applyEditorColumns("other", second, items, []string{"id", "sku", "extra"})
}
