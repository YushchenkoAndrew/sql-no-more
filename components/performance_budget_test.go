package components

import (
	"runtime"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// These tests are the regression checks for the workloads of
// performance_bench_test.go. None of them reads the clock: a clock says
// something different on every machine and on every run, and a limit on it
// fails for the wrong reasons. They count what a run allocates and what stays
// alive after it, which a change of the code moves and a busy machine does
// not, and they check how those grow with the size of the work, which is what
// finds the loop that became quadratic.
//
// A limit is the number that was measured, with some room (the room is said
// next to it). When a limit has to go up on purpose, the change says why.

// allocationsOf is how many allocations a run of work makes.
func allocationsOf(work func()) float64 {
	return testing.AllocsPerRun(3, work)
}

// bytesOf is the bytes that a run of work allocates, as the runtime counts
// them. The work runs once before, so that what it sets up once is not counted.
func bytesOf(work func()) uint64 {
	work()

	var before, after runtime.MemStats

	runtime.ReadMemStats(&before)
	work()
	runtime.ReadMemStats(&after)

	return after.TotalAlloc - before.TotalAlloc
}

// atMost fails when a count is over its limit. The limits are the counts of a
// normal run: with the race detector the runtime allocates more for the same
// work, so they are not checked then (the growth checks are, as they are ratios).
func atMost(t *testing.T, what string, got, limit float64) {
	t.Helper()

	if raceDetector {
		return
	}

	if got > limit {
		t.Errorf("%s: %.0f, the limit is %.0f: it allocates more than it did (see performance_bench_test.go to measure it)", what, got, limit)
	}
}

// growsLinearly checks that a work of twice the size costs between about
// the double and the double: a cost that is quadratic, or one that is paid
// again for what is already there, shows as a ratio far above two.
func growsLinearly(t *testing.T, what string, small, large float64) {
	t.Helper()

	if small <= 0 {
		t.Errorf("%s: the small work allocated nothing; the check measures nothing", what)

		return
	}

	if ratio := large / small; ratio < 1.6 || ratio > 2.4 {
		t.Errorf("%s: twice the work cost %.2f times the allocations (%.0f then %.0f), want about 2", what, ratio, small, large)
	}
}

func TestRenderingAResultAllocatesPerCellAndNotMore(t *testing.T) {
	render := func(rows int) float64 {
		records := fakeResult(rows, 30)

		return allocationsOf(func() {
			newPerfTable().addRowsFrom(records, 0)
		})
	}

	small, large := render(500), render(1000)

	// 36,108 measured for 30,000 cells (1.2 for each); 25% of room.
	atMost(t, "1,000 rows of 30 columns", large, 45_000)
	growsLinearly(t, "rendering", small, large)
}

func TestARenderedResultKeepsABoundedMemoryForEachCell(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the heap with the garbage collector")
	}

	records := fakeResult(1000, 30)
	best := ^uint64(0)

	// The heap is read after a collection; the smallest of a few runs is the
	// one that the other goroutines of the tests moved the least.
	for range 3 {
		best = min(best, retainedBytes(func() any {
			table := newPerfTable()
			table.addRowsFrom(records, 0)

			return table
		}))
	}

	perCell := float64(best) / float64(1000*30)

	// About 233 bytes measured for each cell (the cell, its text and the
	// widths); 35% of room.
	if perCell > 320 {
		t.Errorf("a cell of the table keeps %.0f bytes alive, the limit is 320", perCell)
	}
}

func TestDrawingAFrameDoesNotDependOnTheRowsThatAreLoaded(t *testing.T) {
	frame := func(rows int) float64 {
		table := newPerfTable()
		table.addRowsFrom(fakeResult(rows, 30), 0)
		table.SetRect(0, 0, 200, 50)
		table.Select(rows/2, 12)

		screen := drawnScreen(200, 50)
		defer screen.Fini()

		table.Draw(screen)

		return allocationsOf(func() { table.Draw(screen) })
	}

	few, many := frame(100), frame(10_000)

	// What a frame allocates is the screen and the cells that it shows; a
	// frame that walks the rows that are not shown grows with them.
	if many > few*1.15 {
		t.Errorf("a frame of 10,000 rows allocates %.0f, one of 100 rows %.0f: the frame depends on the rows that are not shown", many, few)
	}
}

func TestLaterBatchesCostWhatTheyAddAndNothingMore(t *testing.T) {
	batches := fakeBatches(8000, 30, 200) // 40 batches

	stream := func(count int) float64 {
		return allocationsOf(func() {
			table := newPerfTable()
			for _, batch := range batches[:count] {
				table.appendEditorQueryBatch(batch)
			}
		})
	}

	growsLinearly(t, "streaming 20 then 40 batches", stream(20), stream(40))

	// The cost of one more batch is the cost of its rows: the batches that
	// were shown before are not built again.
	last := bytesOf(func() {
		scratch := newPerfTable()
		for _, batch := range batches[:30] {
			scratch.appendEditorQueryBatch(batch)
		}
	})
	more := bytesOf(func() {
		scratch := newPerfTable()
		for _, batch := range batches[:31] {
			scratch.appendEditorQueryBatch(batch)
		}
	})

	oneBatch := more - last
	if raceDetector {
		oneBatch = 0
	}

	// A batch of 200 rows of 30 columns is 6,000 cells, 8 MB in 10,000 rows
	// was measured, so about 1.6 MB for this one; it is allowed 2.5 times.
	if oneBatch > 4_000_000 {
		t.Errorf("the 31st batch allocated %d bytes, the limit is 4,000,000: a later batch costs more than its own rows", oneBatch)
	}
}

func TestStreamingALargeResultKeepsABoundedMemoryForEachCell(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the heap with the garbage collector")
	}

	batches := fakeBatches(20_000, 10, 500)
	best := ^uint64(0)

	for range 3 {
		best = min(best, retainedBytes(func() any {
			table := newPerfTable()
			for _, batch := range batches {
				table.appendEditorQueryBatch(batch)
			}

			return table
		}))
	}

	perCell := float64(best) / float64(20_000*10)

	// About 256 bytes measured for each cell of a result that was streamed;
	// 35% of room. The memory budget of a result counts the text of the rows
	// and not these, so this is what the table itself adds to it.
	if perCell > 350 {
		t.Errorf("a cell of a streamed result keeps %.0f bytes alive, the limit is 350", perCell)
	}
}

func TestSortingDoesNotAllocateForEachRowOfANumberOrText(t *testing.T) {
	rows := fakeResult(10_000, 6)

	for _, test := range []struct {
		name   string
		column int
		limit  float64
	}{
		// Measured: 6, 5 and 5 for the whole sort; the rows are sorted by
		// index and a key is not made for each of them.
		{"number", 0, 30},
		{"text", 1, 30},
		{"decimal", 4, 30},
		// Measured: 120,007, which is 12 for each row: reading an instant
		// tries the layouts until one fits, and each that does not fit
		// allocates its error. It is a known cost; the limit keeps it from
		// growing, 15% of room.
		{"instant", 2, 140_000},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := allocationsOf(func() { sortRowsByColumn(sqlstmt.Postgres, rows, test.column, false) })
			atMost(t, "sorting 10,000 rows by "+test.name, got, test.limit)
		})
	}

	small, large := fakeResult(5000, 6), rows

	growsLinearly(t, "sorting by an instant",
		allocationsOf(func() { sortRowsByColumn(sqlstmt.Postgres, small, 2, false) }),
		allocationsOf(func() { sortRowsByColumn(sqlstmt.Postgres, large, 2, false) }))
}

func TestFilteringDoesNotAllocateForEachCell(t *testing.T) {
	rows := fakeResult(50_000, 10)

	for _, query := range []string{"name-12 2024-03", "name", "zzzz"} {
		got := allocationsOf(func() { fuzzyFilterRecords(rows, query) })

		// 8 measured for the whole filter: the terms, the buffer and the
		// rows that are kept. 500,000 cells are read and none allocates.
		atMost(t, "filtering 500,000 cells by "+query, got, 60)
	}
}

func TestTheSidebarCostsWhatItsColumnsCost(t *testing.T) {
	update := func(columns int) float64 {
		table := newSidebarTable(columns)

		return allocationsOf(table.UpdateSidebar)
	}

	few, many := update(60), update(120)

	// 2,021 measured for 120 columns (17 for each); 25% of room.
	atMost(t, "the sidebar of 120 columns", many, 2_550)
	growsLinearly(t, "the sidebar", few, many)
}

func TestTheJSONTreeCostsWhatItsNodesCost(t *testing.T) {
	build := func(count int) float64 {
		text := fakeJSONDocument(count)

		return allocationsOf(func() {
			node, err := parseJSONDocument(text)
			if err != nil {
				t.Fatal(err)
			}

			_ = newJSONTreeOf(node).plain()
		})
	}

	small, large := build(750), build(1500)

	// 765,079 measured for 3,000 objects of 16 nodes (255 for each object);
	// 25% of room, on 1,500 of them.
	atMost(t, "the tree of 1,500 objects", large, 480_000)
	growsLinearly(t, "building the tree", small, large)
}

func TestHighlightingAndSplittingCostWhatTheTextCosts(t *testing.T) {
	small, large := fakeScript(500), fakeScript(1000)

	highlight := func(script string) float64 {
		return allocationsOf(func() {
			tokenizeSQL(sqlstmt.Postgres, script, tcell.ColorWhite, tcell.ColorBlack)
		})
	}
	split := func(script string) float64 {
		return allocationsOf(func() { sqlstmt.Split(sqlstmt.Postgres, script) })
	}

	// 40,639 and 15,017 measured for 2,000 statements; 25% of room, on 1,000.
	atMost(t, "highlighting 1,000 statements", highlight(large), 25_500)
	atMost(t, "splitting 1,000 statements", split(large), 9_500)
	growsLinearly(t, "highlighting", highlight(small), highlight(large))
	growsLinearly(t, "splitting", split(small), split(large))

	// The bytes: highlighting makes a style for each byte of the text. It is
	// about 118 bytes for each byte measured; 25% of room.
	perByte := float64(bytesOf(func() {
		tokenizeSQL(sqlstmt.Postgres, large, tcell.ColorWhite, tcell.ColorBlack)
	})) / float64(len(large))
	if perByte > 150 {
		t.Errorf("highlighting allocates %.0f bytes for each byte of the text, the limit is 150", perByte)
	}
}
