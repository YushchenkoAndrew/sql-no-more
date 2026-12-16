package components

import (
	"fmt"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/drivers"
)

// These benchmarks use the real thing: a home page, an editor tab, the results
// of a query that arrived in a batch, and the keys of the keyboard going through
// homeInputCapture on the event loop, as they do when the program is used.

// realEditorWithResult makes the home page, opens an editor, and shows rows rows
// of selColumns columns in its results, as the first batch of a stream.
func realEditorWithResult(b testing.TB, rows int) (*Home, *ResultsTable) {
	b.Helper()

	home := editorHome(b)
	inTree(b, home)
	press(b, home, ctrl(tcell.KeyCtrlE))

	table := home.TabbedPane.GetCurrentTab().Content.(*ResultsTable)
	records := fakeResult(rows, selColumns)

	onLoop(b, home, func() {
		table.appendEditorQueryBatch(drivers.QueryBatch{Columns: records[0], Rows: records[1:]})
		table.SetRect(0, 0, 200, 40)
	})

	return home, table
}

// BenchmarkRealCtrlK is Ctrl-K and the way back to the results, with the rows
// marked or not.
func BenchmarkRealCtrlK(b *testing.B) {
	for _, marked := range []bool{false, true} {
		for _, rows := range selSizes {
			b.Run(fmt.Sprintf("%drows/marked=%v", rows, marked), func(b *testing.B) {
				home, table := realEditorWithResult(b, rows)

				if marked {
					onLoop(b, home, func() { table.markRowRange(1, rows) })
				}

				b.ReportAllocs()
				b.ResetTimer()

				for range b.N {
					onResults(b, home)
					press(b, home, ctrl(tcell.KeyCtrlK))
				}
			})
		}
	}
}

// BenchmarkRealLoadThousandRows is the first batch of 1,000 rows arriving in an
// editor's results, as the stream gives it: the table is built and its sizes set.
func BenchmarkRealLoadRows(b *testing.B) {
	for _, rows := range selSizes {
		b.Run(fmt.Sprintf("%drows", rows), func(b *testing.B) {
			home := editorHome(b)
			inTree(b, home)
			press(b, home, ctrl(tcell.KeyCtrlE))

			table := home.TabbedPane.GetCurrentTab().Content.(*ResultsTable)
			records := fakeResult(rows, selColumns)

			b.ReportAllocs()
			b.ResetTimer()

			for range b.N {
				onLoop(b, home, func() {
					table.state.records = nil
					table.Clear()
					table.appendEditorQueryBatch(drivers.QueryBatch{Columns: records[0], Rows: records[1:]})
				})
			}
		})
	}
}

// BenchmarkRealMoveDown is the cursor moving down one row on the real table, with
// the key going through its input capture and the screen drawn after it.
func BenchmarkRealMoveDown(b *testing.B) {
	for _, rows := range selSizes {
		b.Run(fmt.Sprintf("%drows", rows), func(b *testing.B) {
			home, _ := realEditorWithResult(b, rows)
			onResults(b, home)

			b.ReportAllocs()
			b.ResetTimer()

			for range b.N {
				press(b, home, tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone))
				onLoop(b, home, func() { App.ForceDraw() })
			}
		})
	}
}
