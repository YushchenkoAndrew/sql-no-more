package components

import (
	"fmt"
	"testing"
)

// The benchmarks of the results table that is selected and moved through.
//
//	go test ./components -run '^$' -bench 'Sel' -benchmem
//
// Every one is run for 100, 1,000 and 10,000 rows of 30 columns, so the way the
// cost grows with the size can be read from the numbers: a time that is ten
// times the size, when the rows are ten times, is linear; a hundred times is
// quadratic. The numbers are from one machine; they are
// there to say what is slow, not how many milliseconds it is
// elsewhere.

var selSizes = []int{100, 1000, 10_000}

const selColumns = 30

// selTable is a table of the rows, drawn in a window of 200 by 50, with the
// cursor in the first row.
func selTable(rows int) *ResultsTable {
	table := newPerfTable()
	table.addRowsFrom(fakeResult(rows, selColumns), 0)
	table.SetRect(0, 0, 200, 50)
	table.Select(1, 0)

	return table
}

func eachSize(b *testing.B, run func(b *testing.B, rows int)) {
	b.Helper()

	for _, rows := range selSizes {
		b.Run(fmt.Sprintf("%drows", rows), func(b *testing.B) {
			b.ReportAllocs()
			run(b, rows)
		})
	}
}

// BenchmarkSelPopulate is the table made from the rows that were read: the
// cells, their widths and their styles.
func BenchmarkSelPopulate(b *testing.B) {
	eachSize(b, func(b *testing.B, rows int) {
		records := fakeResult(rows, selColumns)

		b.ResetTimer()

		for range b.N {
			table := newPerfTable()
			table.addRowsFrom(records, 0)
		}
	})
}

// BenchmarkSelColumnWidths is the sizing of the columns of a result.
func BenchmarkSelColumnWidths(b *testing.B) {
	eachSize(b, func(b *testing.B, rows int) {
		records := fakeResult(rows, selColumns)
		table := newPerfTable()

		b.ResetTimer()

		for range b.N {
			table.sizerStale = true
			table.sizeColumns(records, 0)
		}
	})
}

// BenchmarkSelFocusSwitch is what the table does when the keyboard goes to the
// editor above it (Ctrl-K) and comes back: the colors of the cells follow the
// focus. Nothing is marked.
func BenchmarkSelFocusSwitch(b *testing.B) {
	eachSize(b, func(b *testing.B, rows int) {
		table := selTable(rows)

		b.ResetTimer()

		for range b.N {
			table.HighlightAll()
			table.RemoveHighlightTable()
		}
	})
}

// BenchmarkSelFocusSwitchAllMarked is the same with every row marked: the large
// selection of the report.
func BenchmarkSelFocusSwitchAllMarked(b *testing.B) {
	eachSize(b, func(b *testing.B, rows int) {
		table := selTable(rows)
		table.markRowRange(1, rows)

		b.ResetTimer()

		for range b.N {
			table.HighlightAll()
			table.RemoveHighlightTable()
		}
	})
}

// BenchmarkSelMarkRange marks every row, then takes the marks off.
func BenchmarkSelMarkRange(b *testing.B) {
	eachSize(b, func(b *testing.B, rows int) {
		table := selTable(rows)

		b.ResetTimer()

		for range b.N {
			table.markRowRange(1, rows)

			for row := 1; row <= rows; row++ {
				table.toggleRowMark(row)
			}
		}
	})
}

// BenchmarkSelMarkOneOfMany is the mark of one more row when many are marked.
func BenchmarkSelMarkOneOfMany(b *testing.B) {
	eachSize(b, func(b *testing.B, rows int) {
		table := selTable(rows)
		table.markRowRange(1, rows-1)

		b.ResetTimer()

		for range b.N {
			table.toggleRowMark(rows)
			table.toggleRowMark(rows)
		}
	})
}

// BenchmarkSelVisualRangeMove is the cursor moving one row while a range of
// half the result is selected with v, as the selection callback of the table does:
// every move changes the range.
func BenchmarkSelVisualRangeMove(b *testing.B) {
	eachSize(b, func(b *testing.B, rows int) {
		table := selTable(rows)
		table.state.rangeAnchor = 1
		table.previewRowRange(rows / 2)

		b.ResetTimer()

		for i := range b.N {
			table.previewRowRange(rows/2 + 1 + i%2)
		}
	})
}

// BenchmarkSelVisualRangeMoveWholeRange is the same with the full range made again
// for each move, as it was done before the range was kept between moves.
func BenchmarkSelVisualRangeMoveWholeRange(b *testing.B) {
	eachSize(b, func(b *testing.B, rows int) {
		table := selTable(rows)
		table.state.rangeAnchor = 1
		referencePreviewRowRange(table, rows/2)

		b.ResetTimer()

		for i := range b.N {
			referencePreviewRowRange(table, rows/2+1+i%2)
		}
	})
}

// BenchmarkSelCopyMarkedRows is the text of the marked rows (Copy).
func BenchmarkSelCopyMarkedRows(b *testing.B) {
	eachSize(b, func(b *testing.B, rows int) {
		table := selTable(rows)
		table.markRowRange(1, rows)

		b.ResetTimer()

		for range b.N {
			_ = table.markedRowsToText()
		}
	})
}

// BenchmarkSelDrawMarked draws the window with every row marked.
func BenchmarkSelDrawMarked(b *testing.B) {
	eachSize(b, func(b *testing.B, rows int) {
		table := selTable(rows)
		table.markRowRange(1, rows)
		table.Select(rows/2, 5)

		screen := drawnScreen(200, 50)
		defer screen.Fini()

		b.ResetTimer()

		for range b.N {
			table.Draw(screen)
		}
	})
}

// BenchmarkSelNavigate moves the cursor down through the result, drawing the
// window after every move, as a key held down does.
func BenchmarkSelNavigate(b *testing.B) {
	eachSize(b, func(b *testing.B, rows int) {
		table := selTable(rows)
		screen := drawnScreen(200, 50)

		defer screen.Fini()

		b.ResetTimer()

		for i := range b.N {
			table.Select(1+i%rows, i%selColumns)
			table.Draw(screen)
		}
	})
}

// BenchmarkSelNavigateWithRange is the same with a range selected with v from the
// first row.
func BenchmarkSelNavigateWithRange(b *testing.B) {
	eachSize(b, func(b *testing.B, rows int) {
		table := selTable(rows)
		table.state.rangeAnchor = 1
		screen := drawnScreen(200, 50)

		defer screen.Fini()

		b.ResetTimer()

		for i := range b.N {
			table.Select(2+i%(rows-1), 0)
			table.Draw(screen)
		}
	})
}
