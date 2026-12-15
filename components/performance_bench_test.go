package components

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
	"github.com/jorgerojas26/lazysql/models"
)

// The benchmarks of this file are the workloads that decide whether the UI
// feels slow: they say how many allocations and bytes a result of a thousand
// rows costs, how much memory it keeps, and how that grows with the size.
//
//	go test ./components -run '^$' -bench 'Perf' -benchmem
//
// The tests next to them (performance_budget_test.go) do not look at the
// clock: they count allocations and the bytes that stay alive, which are the
// same on every machine and on every run, and fail when a change makes a
// workload allocate more than it should.

// fakeCell is the text of a cell of the fake results. The columns follow the
// shapes that the tables of the people who use the tool have: keys, short
// text, instants, uuids, decimals and a little JSON.
func fakeCell(row, column int) string {
	switch column % 6 {
	case 0:
		return strconv.Itoa(row*7 + column)
	case 1:
		return "name-" + strconv.Itoa((row*31+column)%997)
	case 2:
		return fmt.Sprintf("2024-%02d-%02d 10:%02d:%02d", row%12+1, row%28+1, row%60, (row+column)%60)
	case 3:
		return fmt.Sprintf("%08x-0000-4000-8000-%012x", row, column)
	case 4:
		return fmt.Sprintf("%d.%02d", row%10000, column%100)
	default:
		return fmt.Sprintf(`{"id":%d,"tag":"t%d"}`, row, row%13)
	}
}

// fakeResult makes a result of the rows and columns: the header and then the
// rows, as the records of a table are.
func fakeResult(rows, columns int) [][]string {
	records := make([][]string, 0, rows+1)

	header := make([]string, columns)
	for column := range header {
		header[column] = "column_" + strconv.Itoa(column)
	}

	records = append(records, header)

	for row := 1; row <= rows; row++ {
		line := make([]string, columns)
		for column := range line {
			line[column] = fakeCell(row, column)
		}

		records = append(records, line)
	}

	return records
}

// retainedBytes is the memory that stays alive after build has run and what it
// built is still referenced: the growth of the live heap, after the garbage
// has been collected, so that what the run threw away is not counted.
func retainedBytes(build func() any) (kept uint64) {
	var before, after runtime.MemStats

	runtime.GC()
	runtime.ReadMemStats(&before)

	value := build()

	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(value)

	if after.HeapAlloc < before.HeapAlloc {
		return 0
	}

	return after.HeapAlloc - before.HeapAlloc
}

// reportRetained adds the memory that is kept to the result of a benchmark.
func reportRetained(b *testing.B, build func() any) {
	b.Helper()

	b.ReportMetric(float64(retainedBytes(build)), "retained-B")
}

func newPerfTable() *ResultsTable {
	table := newSizedTable()
	changes := []models.DBDMLChange{}
	table.state = &ResultsTableState{markedRows: map[int]bool{}, fkRawCellValues: map[string]string{}, listOfDBChanges: &changes}

	return table
}

func drawnScreen(width, height int) tcell.SimulationScreen {
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		panic(err)
	}

	screen.SetSize(width, height)

	return screen
}

// BenchmarkPerfRenderThousandByThirty builds the cells of a result of 1,000
// rows of 30 columns, the way a page of a table is put on the screen.
func BenchmarkPerfRenderThousandByThirty(b *testing.B) {
	rows := fakeResult(1000, 30)

	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		table := newPerfTable()
		table.addRowsFrom(rows, 0)
	}

	b.StopTimer()
	reportRetained(b, func() any {
		table := newPerfTable()
		table.addRowsFrom(rows, 0)

		return table
	})
}

// BenchmarkPerfDrawThousandByThirty draws a screen of that result: what the
// terminal gets for every key that moves the cursor.
func BenchmarkPerfDrawThousandByThirty(b *testing.B) {
	table := newPerfTable()
	table.addRowsFrom(fakeResult(1000, 30), 0)
	table.SetRect(0, 0, 200, 50)
	table.Select(500, 12)

	screen := drawnScreen(200, 50)
	defer screen.Fini()

	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		table.Draw(screen)
	}
}

// BenchmarkPerfStreamBatches adds the rows of a stream, a batch of 200 at a
// time, to the table that shows them.
func BenchmarkPerfStreamBatches(b *testing.B) {
	batches := fakeBatches(10_000, 30, 200)

	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		table := newPerfTable()
		for _, batch := range batches {
			table.appendEditorQueryBatch(batch)
		}
	}
}

// BenchmarkPerfStreamLargeFakeResult is a stream of 50,000 rows of 10 columns,
// as a long query would send it: what it costs and what stays alive.
func BenchmarkPerfStreamLargeFakeResult(b *testing.B) {
	batches := fakeBatches(50_000, 10, 500)

	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		table := newPerfTable()
		for _, batch := range batches {
			table.appendEditorQueryBatch(batch)
		}
	}

	b.StopTimer()
	reportRetained(b, func() any {
		table := newPerfTable()
		for _, batch := range batches {
			table.appendEditorQueryBatch(batch)
		}

		return table
	})
}

// fakeBatches cuts a fake result into the batches of a stream. The first one
// has the columns.
func fakeBatches(rows, columns, size int) []drivers.QueryBatch {
	records := fakeResult(rows, columns)
	header, body := records[0], records[1:]

	var batches []drivers.QueryBatch

	for start := 0; start < len(body); start += size {
		end := min(start+size, len(body))
		batch := drivers.QueryBatch{Rows: body[start:end]}

		if start == 0 {
			batch.Columns = header
		}

		batches = append(batches, batch)
	}

	return batches
}

// BenchmarkPerfSortTenThousandRows sorts 10,000 rows by a number, by text and
// by an instant: each is read as what it is, not as text.
func BenchmarkPerfSortTenThousandRows(b *testing.B) {
	rows := fakeResult(10_000, 6)

	for name, column := range map[string]int{"number": 0, "text": 1, "instant": 2, "decimal": 4} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()

			for range b.N {
				sortRowsByColumn(sqlstmt.Postgres, rows, column, false)
			}
		})
	}
}

// BenchmarkPerfFilterLargeResult narrows 50,000 rows of 10 columns down with
// the search of the table, for a query that keeps few of them and for one
// that keeps many.
func BenchmarkPerfFilterLargeResult(b *testing.B) {
	rows := fakeResult(50_000, 10)

	for name, query := range map[string]string{"few": "name-12 2024-03", "many": "name"} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()

			for range b.N {
				fuzzyFilterRecords(rows, query)
			}
		})
	}
}

// newSidebarTable is a table of one row of the columns that has a sidebar.
func newSidebarTable(columns int) *ResultsTable {
	table := newPerfTable()
	table.Menu = nil
	table.Sidebar = NewSidebar("postgres", false)
	table.SidebarContainer = tview.NewFlex()
	table.SidebarContainer.SetRect(0, 0, 60, 60)
	table.addRowsFrom(fakeResult(3, columns), 0)
	table.Select(1, 0)

	return table
}

// BenchmarkPerfSidebarHundredTwentyColumns builds the fields of the sidebar
// for a row of a table of 120 columns, the widest the people who wrote the
// audit have seen.
func BenchmarkPerfSidebarHundredTwentyColumns(b *testing.B) {
	table := newSidebarTable(120)

	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		table.UpdateSidebar()
	}
}

// BenchmarkPerfJSONTreeLarge builds the tree of a JSON document of about
// 30,000 nodes and turns it into the lines that are shown.
func BenchmarkPerfJSONTreeLarge(b *testing.B) {
	text := fakeJSONDocument(3000)

	b.ReportAllocs()
	b.SetBytes(int64(len(text)))
	b.ResetTimer()

	for range b.N {
		node, err := parseJSONDocument(text)
		if err != nil {
			b.Fatal(err)
		}

		_ = newJSONTreeOf(node).plain()
	}
}

// fakeJSONDocument is an array of the count of objects of ten members each,
// two of them nested.
func fakeJSONDocument(count int) string {
	var text strings.Builder

	text.WriteString("[")

	for i := range count {
		if i > 0 {
			text.WriteString(",")
		}

		fmt.Fprintf(&text, `{"id":%d,"name":"user %d","active":%t,"score":%d.5,"tags":["a","b","c"],"address":{"city":"c%d","zip":"%05d"},"note":null}`,
			i, i, i%2 == 0, i%100, i%50, i%99999)
	}

	text.WriteString("]")

	return text.String()
}

// BenchmarkPerfHighlightLargeBuffer colours a script of about 200 KB.
func BenchmarkPerfHighlightLargeBuffer(b *testing.B) {
	script := fakeScript(2000)

	b.ReportAllocs()
	b.SetBytes(int64(len(script)))
	b.ResetTimer()

	for range b.N {
		tokenizeSQL(sqlstmt.Postgres, script, tcell.ColorWhite, tcell.ColorBlack)
	}
}

// BenchmarkPerfTokenizeLargeBuffer is the same script as tokens, which is
// what the completion and the statement under the cursor read.
func BenchmarkPerfTokenizeLargeBuffer(b *testing.B) {
	script := fakeScript(2000)

	b.ReportAllocs()
	b.SetBytes(int64(len(script)))
	b.ResetTimer()

	for range b.N {
		tokenizeIn(sqlstmt.Postgres, script)
	}
}

// BenchmarkPerfSplitLargeBuffer cuts the same script into its statements.
func BenchmarkPerfSplitLargeBuffer(b *testing.B) {
	script := fakeScript(2000)

	b.ReportAllocs()
	b.SetBytes(int64(len(script)))
	b.ResetTimer()

	for range b.N {
		sqlstmt.Split(sqlstmt.Postgres, script)
	}
}

// fakeScript is a script of the count of statements, with the things that make
// a scanner slow: strings, comments, quoted names and a dollar quoted body.
func fakeScript(count int) string {
	var script strings.Builder

	for i := range count {
		fmt.Fprintf(&script, "-- statement %d\n", i)
		fmt.Fprintf(&script, "SELECT u.id, u.\"Name\", 'it''s %d' AS label, /* inline */ COUNT(*) OVER (PARTITION BY u.team) AS n\n", i)
		fmt.Fprintf(&script, "  FROM public.users u JOIN orders o ON o.user_id = u.id WHERE u.id > %d AND o.total >= 10.5;\n", i)

		if i%10 == 0 {
			fmt.Fprintf(&script, "CREATE FUNCTION f%d() RETURNS int AS $$ BEGIN RETURN %d; END; $$ LANGUAGE plpgsql;\n", i, i)
		}
	}

	return script.String()
}
