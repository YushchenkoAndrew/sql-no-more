package components

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/cellmark"
	"github.com/jorgerojas26/lazysql/internal/resultbudget"
)

// BenchmarkPerfRenderFiftyThousand builds the cells of a result of 50,000 rows of
// 10 columns: the biggest size of the brief, in one piece.
func BenchmarkPerfRenderFiftyThousand(b *testing.B) {
	rows := fakeResult(50_000, 10)

	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		table := newPerfTable()
		table.addRowsFrom(rows, 0)
	}
}

// BenchmarkPerfFaceOfByKind is the making of the text of one cell, for each kind
// of cell a result has: a number, a short text, a long one, a text with something
// to escape, a uuid, JSON, NULL, an empty string and DEFAULT.
func BenchmarkPerfFaceOfByKind(b *testing.B) {
	for name, cell := range map[string]string{
		"number":  "123456",
		"text":    "alice",
		"long":    strings.Repeat("lorem ipsum ", 200),
		"escape":  "[red]not a tag[/] and [x]",
		"uuid":    "0000002a-0000-4000-8000-00000000000c",
		"json":    `{"id":42,"tag":"t7","nested":{"a":[1,2,3]}}`,
		"unicode": "日本語のテキスト, ünïcödé",
		"null":    cellmark.Null,
		"empty":   cellmark.Empty,
		"default": cellmark.Default,
	} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()

			for range b.N {
				_ = faceOf(cell, false)
			}
		})
	}
}

// BenchmarkPerfFrameLikeTheApplication draws a frame the way the application does:
// the screen is cleared, then the table is drawn. Without the Clear the cells of the
// screen already hold what is drawn, which is not what a frame costs.
func BenchmarkPerfFrameLikeTheApplication(b *testing.B) {
	for _, size := range []struct{ rows, columns int }{{1000, 30}, {10_000, 30}, {50_000, 10}, {10_000, 100}} {
		b.Run(fmt.Sprintf("%dx%d", size.rows, size.columns), func(b *testing.B) {
			table := newPerfTable()
			table.addRowsFrom(fakeResult(size.rows, size.columns), 0)
			table.SetRect(0, 0, 200, 50)
			table.Select(size.rows/2, 3)

			screen := drawnScreen(200, 50)
			defer screen.Fini()

			b.ReportAllocs()
			b.ResetTimer()

			for range b.N {
				screen.Clear()
				table.Draw(screen)
			}
		})
	}
}

// perfSizes are the sizes of the report: rows by columns.
var perfSizes = []struct{ rows, columns int }{{1000, 30}, {10_000, 30}, {50_000, 10}, {10_000, 100}}

// BenchmarkPerfBuildMatrix is the construction of the cells of a result, for each
// size of the report, with the memory that it keeps and what the budget of
// internal/resultbudget counts for the same rows.
func BenchmarkPerfBuildMatrix(b *testing.B) {
	for _, size := range perfSizes {
		b.Run(fmt.Sprintf("%dx%d", size.rows, size.columns), func(b *testing.B) {
			records := fakeResult(size.rows, size.columns)

			b.ReportAllocs()
			b.ResetTimer()

			for range b.N {
				table := newPerfTable()
				table.addRowsFrom(records, 0)
			}

			b.StopTimer()

			var estimated int64
			for _, row := range records {
				estimated += resultbudget.RowSize(row)
			}

			kept := retainedBytes(func() any {
				table := newPerfTable()
				table.addRowsFrom(records, 0)

				return table
			})

			b.ReportMetric(float64(kept), "retained-B")
			b.ReportMetric(float64(estimated), "budget-estimate-B")
		})
	}
}

// BenchmarkPerfMoveAndScroll is a key that moves the cursor, with the frame that
// follows it as the application draws it: one row down, a page down, one column to
// the right. Each key of a held key is one of these.
func BenchmarkPerfMoveAndScroll(b *testing.B) {
	moves := map[string]func(table *ResultsTable, i, rows, columns int){
		"row":    func(table *ResultsTable, i, rows, columns int) { table.Select(1+i%rows, 0) },
		"page":   func(table *ResultsTable, i, rows, columns int) { table.Select(1+(i*40)%rows, 0) },
		"column": func(table *ResultsTable, i, rows, columns int) { table.Select(1, i%columns) },
	}

	for _, size := range perfSizes {
		for _, name := range []string{"row", "page", "column"} {
			b.Run(fmt.Sprintf("%dx%d/%s", size.rows, size.columns, name), func(b *testing.B) {
				table := newPerfTable()
				table.addRowsFrom(fakeResult(size.rows, size.columns), 0)
				table.SetRect(0, 0, 200, 50)
				table.Select(1, 0)

				screen := drawnScreen(200, 50)
				defer screen.Fini()

				b.ReportAllocs()
				b.ResetTimer()

				for i := range b.N {
					moves[name](table, i, size.rows, size.columns)
					screen.Clear()
					table.Draw(screen)
				}
			})
		}
	}
}

// BenchmarkPerfSelectionChange is a change of what is selected, with the frame that
// follows it: a range of rows with v, a mark with a space, and the cells of a
// column range.
func BenchmarkPerfSelectionChange(b *testing.B) {
	for _, size := range perfSizes {
		b.Run(fmt.Sprintf("%dx%d", size.rows, size.columns), func(b *testing.B) {
			table := newPerfTable()
			table.addRowsFrom(fakeResult(size.rows, size.columns), 0)
			table.SetRect(0, 0, 200, 50)
			table.Select(1, 0)

			screen := drawnScreen(200, 50)
			defer screen.Fini()

			b.ReportAllocs()
			b.ResetTimer()

			for i := range b.N {
				table.toggleRowMark(1 + i%40)
				screen.Clear()
				table.Draw(screen)
			}
		})
	}
}
