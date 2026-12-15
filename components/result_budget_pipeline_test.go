package components

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jorgerojas26/lazysql/drivers"
)

// budgetStreamDriver sends one row of a size in every batch for as long as the
// consumer takes them, and says how many it was able to send.
type budgetStreamDriver struct {
	schemaProgrammingMock
	rowBytes int
	sent     chan int
	maxRows  chan int
}

func (driver *budgetStreamDriver) StreamQuery(_ context.Context, _ string, _ string, maxRows int, onBatch func(drivers.QueryBatch) error) (drivers.QueryStreamResult, error) {
	driver.maxRows <- maxRows

	result := drivers.QueryStreamResult{Columns: []string{"v"}}
	cell := strings.Repeat("x", driver.rowBytes)

	// The stream would go on for ever: only the consumer can stop it.
	for sent := 1; sent <= 100000; sent++ {
		result.Rows = sent

		if err := onBatch(drivers.QueryBatch{Columns: result.Columns, Rows: [][]string{{cell}}}); err != nil {
			driver.sent <- sent

			return result, err
		}
	}

	driver.sent <- result.Rows

	return result, nil
}

func TestEditorStreamStopsAtTheMemoryBudget(t *testing.T) {
	config := App.Config()
	oldRows, oldBudget := config.MaxQueryRows, config.MaxResultMemoryMB
	config.MaxQueryRows = 0 // no row limit: the budget is the only one
	config.MaxResultMemoryMB = 1

	t.Cleanup(func() { config.MaxQueryRows, config.MaxResultMemoryMB = oldRows, oldBudget })

	driver := &budgetStreamDriver{rowBytes: 300 << 10, sent: make(chan int, 1), maxRows: make(chan int, 1)}
	table, editor, pages := newEditorPipelineTable(driver)
	appDone := startEditorPipeline(t, table, editor, pages)
	defer stopEditorPipeline(t, appDone, table)

	editor.Publish(eventSQLEditorQuery, "SELECT v")

	var sent int
	select {
	case sent = <-driver.sent:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream was not stopped by the memory budget")
	}

	if maxRows := <-driver.maxRows; maxRows != 0 {
		t.Fatalf("stream max rows = %d, want 0 (unlimited): the budget has to work with no row limit", maxRows)
	}

	// 300 KB rows in 1 MB: three fit, the fourth is the one that is refused.
	if sent != 4 {
		t.Errorf("the stream sent %d rows before it was stopped, want 4", sent)
	}

	want := resultBudgetStatus(3, 1<<20)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && editorUIValue(table.GetQueryStatus) != want {
		time.Sleep(time.Millisecond)
	}

	if got := editorUIValue(table.GetQueryStatus); got != want {
		t.Fatalf("query status = %q, want %q", got, want)
	}

	if rows := editorUIValue(table.GetRecords); len(rows) != 4 {
		t.Fatalf("records = %d rows, want the header and 3 rows", len(rows))
	}
}
