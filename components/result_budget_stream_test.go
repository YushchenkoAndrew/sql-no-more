package components

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/resultbudget"
)

// shapeStreamDriver streams the rows of a shape in batches of 100, as the drivers
// do (the columns come with the first batch only), for as long as the consumer takes
// them. With pauseAt it waits, after that many rows, until its context is canceled.
type shapeStreamDriver struct {
	schemaProgrammingMock
	shape   shape
	pauseAt int
	reached chan struct{}
	done    chan drivers.QueryStreamResult
}

func newShapeStreamDriver(s shape) *shapeStreamDriver {
	return &shapeStreamDriver{shape: s, reached: make(chan struct{}), done: make(chan drivers.QueryStreamResult, 1)}
}

func (driver *shapeStreamDriver) StreamQuery(ctx context.Context, _ string, _ string, maxRows int, onBatch func(drivers.QueryBatch) error) (drivers.QueryStreamResult, error) {
	s := driver.shape
	result := drivers.QueryStreamResult{Columns: s.first(0)[0]}

	finish := func(err error) (drivers.QueryStreamResult, error) {
		driver.done <- result

		return result, err
	}

	for row := 1; row <= s.rows; {
		count := min(100, s.rows-row+1)
		if maxRows > 0 && result.Rows+count > maxRows {
			count = maxRows - result.Rows
			result.Truncated = true
		}

		batch := drivers.QueryBatch{Rows: make([][]string, count)}
		if result.Rows == 0 {
			batch.Columns = result.Columns
		}

		for i := range batch.Rows {
			line := make([]string, s.cols)
			for column := range line {
				line[column] = s.cell(row+i, column)
			}

			batch.Rows[i] = line
		}

		row += count
		result.Rows += count

		if err := onBatch(batch); err != nil {
			return finish(err)
		}

		if result.Truncated {
			return finish(nil)
		}

		if driver.pauseAt > 0 && result.Rows >= driver.pauseAt {
			close(driver.reached)
			<-ctx.Done()

			return finish(ctx.Err())
		}
	}

	return finish(nil)
}

func heapInUse() uint64 {
	var stats runtime.MemStats

	runtime.GC()
	runtime.GC()
	runtime.ReadMemStats(&stats)

	return stats.HeapAlloc
}

// streamWith runs the query of the driver through the editor, under a budget of
// megabytes and a limit of rows (0 for none), and waits for it to be over.
func streamWith(t *testing.T, driver *shapeStreamDriver, megabytes, maxRows int, during func(table *ResultsTable)) (*ResultsTable, drivers.QueryStreamResult, func()) {
	t.Helper()

	config := App.Config()
	oldRows, oldBudget := config.MaxQueryRows, config.MaxResultMemoryMB
	config.MaxQueryRows, config.MaxResultMemoryMB = maxRows, megabytes

	t.Cleanup(func() { config.MaxQueryRows, config.MaxResultMemoryMB = oldRows, oldBudget })

	table, editor, pages := newEditorPipelineTable(driver)
	appDone := startEditorPipeline(t, table, editor, pages)

	editor.Publish(eventSQLEditorQuery, "SELECT v")

	if during != nil {
		during(table)
	}

	var result drivers.QueryStreamResult

	select {
	case result = <-driver.done:
	case <-time.After(30 * time.Second):
		t.Fatal("the stream did not end")
	}

	return table, result, func() { stopEditorPipeline(t, appDone, table) }
}

func statusOf(t *testing.T, table *ResultsTable, want string) string {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(editorUIValue(table.GetQueryStatus), want) {
		time.Sleep(time.Millisecond)
	}

	return editorUIValue(table.GetQueryStatus)
}

// A result that is more than the budget is stopped by it, over many batches, at the
// rows that the estimate says fit, and what it keeps is the size of the budget on the
// heap of the program. This is the whole path: driver, batches, budget, table.
func TestAStreamOfManyBatchesIsKeptWithinTheBudget(t *testing.T) {
	const megabytes = 8

	s := shape{"mixed", 20_000, 10, func(r, c int) string { return fakeCell(r, c) }}
	limit := int64(megabytes) << 20

	// The rows that fit, by the estimate alone, on the same data.
	fit := admittedBy(s.records(), limit)
	if fit < 500 || fit > 10_000 {
		t.Fatalf("the test is not set up: %d rows fit", fit)
	}

	driver := newShapeStreamDriver(s)
	before := heapInUse()

	table, result, stop := streamWith(t, driver, megabytes, 0, nil)
	defer stop()

	want := resultBudgetStatus(fit, limit)
	if got := statusOf(t, table, want); got != want {
		t.Fatalf("status = %q, want %q", got, want)
	}

	if rows := len(editorUIValue(table.GetRecords)) - 1; rows != fit {
		t.Fatalf("the table keeps %d rows, the estimate says %d fit", rows, fit)
	}

	// The stream was stopped by the budget, not by running out: it stopped within a batch of it.
	if result.Rows < fit || result.Rows > fit+100 {
		t.Errorf("the driver sent %d rows for %d that were taken: it was not stopped at the budget", result.Rows, fit)
	}

	kept := int64(heapInUse() - before)
	t.Logf("%d rows kept, %.2f MB on the heap, a budget of %.2f MB", fit, float64(kept)/1e6, float64(limit)/1e6)

	// The heap also holds the application of the test, the editor and the rest of what a result is
	// shown in; a fifth of the budget is a tolerance that a result twice the budget (the old count) or half of it
	// (a count that is too high) would not meet.
	if float64(kept) < 0.85*float64(limit) || float64(kept) > 1.15*float64(limit) {
		t.Errorf("the result keeps %.1f %% of the budget", 100*float64(kept)/float64(limit))
	}
}

// The three ways in which a result stops are told apart, by the status and by what
// they leave.
func TestTheWaysAResultStopsAreToldApart(t *testing.T) {
	s := shape{"mixed", 3000, 10, func(r, c int) string { return fakeCell(r, c) }}

	t.Run("completed", func(t *testing.T) {
		small := s
		small.rows = 500

		table, result, stop := streamWith(t, newShapeStreamDriver(small), 128, 0, nil)
		defer stop()

		waitFor(t, func() bool { return !table.IsQueryActive() })

		if got := editorUIValue(table.GetQueryStatus); got != "" || result.Truncated {
			t.Errorf("a complete result has the status %q (truncated %v)", got, result.Truncated)
		}

		if rows := len(editorUIValue(table.GetRecords)) - 1; rows != 500 {
			t.Errorf("%d rows, want 500", rows)
		}
	})

	t.Run("row limit", func(t *testing.T) {
		table, result, stop := streamWith(t, newShapeStreamDriver(s), 128, 250, nil)
		defer stop()

		want := "250 rows shown — result truncated (maximum 250)"
		if got := statusOf(t, table, want); got != want || !result.Truncated {
			t.Errorf("status %q (truncated %v), want %q", got, result.Truncated, want)
		}
	})

	t.Run("memory budget", func(t *testing.T) {
		table, _, stop := streamWith(t, newShapeStreamDriver(s), 1, 0, nil)
		defer stop()

		got := statusOf(t, table, "result capped at 1 MB of memory")
		if !strings.Contains(got, "result capped at 1 MB of memory (max_result_memory_mb)") || strings.Contains(got, "truncated") {
			t.Errorf("status = %q", got)
		}
	})

	t.Run("budget and row limit together: the one reached first", func(t *testing.T) {
		table, _, stop := streamWith(t, newShapeStreamDriver(s), 1, 2000, nil)
		defer stop()

		if got := statusOf(t, table, "capped"); !strings.Contains(got, "capped") {
			t.Errorf("status = %q: the budget is reached long before 2000 rows", got)
		}
	})
}

// A query that is canceled while it approaches the budget keeps the rows that it had, says that
// it was canceled and not that it hit the budget, and what it keeps is what the estimate says.
func TestCancelingWhileApproachingTheBudget(t *testing.T) {
	const megabytes = 8

	s := shape{"mixed", 20_000, 10, func(r, c int) string { return fakeCell(r, c) }}
	limit := int64(megabytes) << 20

	// A little less than nine tenths of the budget.
	pause := (admittedBy(s.records(), limit) / 100) * 90 / 100 * 100
	if pause < 200 {
		t.Fatalf("the test is not set up: pauses at %d rows", pause)
	}

	driver := newShapeStreamDriver(s)
	driver.pauseAt = pause

	before := heapInUse()

	table, result, stop := streamWith(t, driver, megabytes, 0, func(table *ResultsTable) {
		select {
		case <-driver.reached:
		case <-time.After(30 * time.Second):
			t.Fatal("the stream never reached the pause")
		}

		App.QueueUpdate(func() { table.CancelActiveQuery() })
	})
	defer stop()

	want := fmt.Sprintf("%d rows — partial result: query canceled", pause)
	if got := statusOf(t, table, want); got != want {
		t.Fatalf("status = %q, want %q", got, want)
	}

	if result.Rows != pause {
		t.Errorf("the driver sent %d rows, it should have waited at %d", result.Rows, pause)
	}

	if rows := len(editorUIValue(table.GetRecords)) - 1; rows != pause {
		t.Errorf("the table keeps %d rows, want %d", rows, pause)
	}

	kept := float64(heapInUse() - before)
	estimate := float64(estimated(s.first(pause)))

	t.Logf("%d rows, estimate %.2f MB, heap %.2f MB (%.1f %% of the budget)", pause, estimate/1e6, kept/1e6, 100*kept/float64(limit))

	if kept < 0.85*estimate || kept > 1.15*estimate {
		t.Errorf("the heap is %.2f MB and the estimate %.2f MB", kept/1e6, estimate/1e6)
	}

	if kept > float64(limit) {
		t.Errorf("a result that was not stopped by the budget is over it: %.2f MB", kept/1e6)
	}
}

// The batch that crosses the limit is taken up to the row that fits, as it was before: the rows are
// counted one by one, not a batch at a time, and a batch is never taken whole to pass the limit.
func TestTheBatchThatCrossesTheLimitIsCutAtARow(t *testing.T) {
	m := resultbudget.NewMeasure(resultLayout())

	s := shape{"mixed", 300, 10, func(r, c int) string { return fakeCell(r, c) }}
	records := s.records()

	// The limit sits in the middle of the third batch.
	limit := m.ColumnsSize(records[0])
	for _, row := range records[1:251] {
		limit += m.RowSize(row)
	}

	limit += m.RowSize(records[251]) / 2

	budget := resultbudget.NewMeasured(limit, m)
	budget.Account(records[0])

	taken := 0

	for start := 1; start < len(records); start += 100 {
		n, exceeded := budget.Admit(records[start:min(start+100, len(records))])
		taken += n

		if exceeded {
			break
		}
	}

	if taken != 250 {
		t.Fatalf("%d rows taken, want 250: the row that does not fit is the 251st", taken)
	}
}
