package components

import (
	"fmt"
	"math/rand"
	"testing"

	"github.com/jorgerojas26/lazysql/app"
)

// referencePreviewRowRange is how the range was shown before it was kept between
// moves: every row of the old range put back and every row of the new one done
// again. It stays here to say what the faster version has to give.
func referencePreviewRowRange(table *ResultsTable, end int) {
	if table.state.rangeAnchor == 0 || end <= 0 || end >= table.GetRowCount() {
		return
	}

	table.restoreRowRangeCells()
	table.state.rangeEnd = end
	table.state.rangeCells = map[int][]rowCellPresentation{}

	start := table.state.rangeAnchor
	if start > end {
		start, end = end, start
	}

	for row := start; row <= end; row++ {
		original := make([]rowCellPresentation, table.GetColumnCount())
		for col := range original {
			cell := table.GetCell(row, col)
			original[col] = rowCellPresentation{cell.Style, cell.BackgroundColor, cell.Transparent}
		}

		table.state.rangeCells[row] = original
		table.SetRowColor(row, app.Styles.TableMarkedColor)
	}
}

// Whatever way the cursor goes (down, up, across the anchor, far away, back), the
// range that is shown is the one that was shown by doing all of its rows again.
func TestTheRangeKeptBetweenMovesIsTheRangeMadeAgainEveryTime(t *testing.T) {
	const rows = 120

	for seed := int64(1); seed <= 20; seed++ {
		random := rand.New(rand.NewSource(seed))

		fast, _ := restyleTable(rows)
		slow, _ := restyleTable(rows)

		anchor := 1 + random.Intn(rows)
		fast.state.rangeAnchor, slow.state.rangeAnchor = anchor, anchor

		for step := 0; step < 150; step++ {
			cursor := 1 + random.Intn(rows)

			switch random.Intn(4) {
			case 0: // a step down or up
				cursor = min(max(fast.state.rangeEnd+random.Intn(3)-1, 1), rows)
			case 1: // the end of the result
				cursor = rows
			}

			if random.Intn(40) == 0 {
				fast.cancelRowRange()
				slow.cancelRowRange()

				anchor = 1 + random.Intn(rows)
				fast.state.rangeAnchor, slow.state.rangeAnchor = anchor, anchor
			}

			fast.previewRowRange(cursor)
			referencePreviewRowRange(slow, cursor)

			if fmt.Sprint(looks(fast)) != fmt.Sprint(looks(slow)) {
				t.Fatalf("seed %d step %d: the cells differ after the cursor went to %d with the anchor on %d", seed, step, cursor, anchor)
			}

			if fast.state.rangeEnd != slow.state.rangeEnd || len(fast.state.rangeCells) != len(slow.state.rangeCells) {
				t.Fatalf("seed %d step %d: range %d..%d with %d rows, want %d..%d with %d", seed, step, anchor, fast.state.rangeEnd, len(fast.state.rangeCells), anchor, slow.state.rangeEnd, len(slow.state.rangeCells))
			}
		}

		fast.cancelRowRange()
		slow.cancelRowRange()

		if fmt.Sprint(looks(fast)) != fmt.Sprint(looks(slow)) {
			t.Fatalf("seed %d: the cells differ after Esc", seed)
		}
	}
}
