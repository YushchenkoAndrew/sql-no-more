package components

import (
	"fmt"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/internal/cellmark"
)

type cellLook struct {
	style      tcell.Style
	color      tcell.Color
	background tcell.Color
}

func looks(table *ResultsTable) [][]cellLook {
	result := make([][]cellLook, table.GetRowCount())

	for row := range result {
		result[row] = make([]cellLook, table.GetColumnCount())

		for column := range result[row] {
			cell := table.GetCell(row, column)
			result[row][column] = cellLook{cell.Style, cell.Color, cell.BackgroundColor}
		}
	}

	return result
}

// restyleTable is a table of rows rows where every few cells are a NULL or an empty
// string, in a window that shows only a part of them.
func restyleTable(rows int) (*ResultsTable, tcell.Screen) {
	table := newPerfTable()
	records := fakeResult(rows, 8)

	for row := 1; row < len(records); row++ {
		for column := range records[row] {
			switch (row*3 + column) % 7 {
			case 0:
				records[row][column] = cellmark.Null
			case 1:
				records[row][column] = cellmark.Empty
			}
		}
	}

	table.addRowsFrom(records, 0)
	table.SetRect(0, 0, 100, 20)
	table.Select(1, 0)

	screen := drawnScreen(100, 20)
	table.Draw(screen)

	return table, screen
}

// The cells that are not shown are put in the style of a change of focus when they
// are shown, and not before; and then they are as an eager pass would have made them.
func TestAChangeOfFocusRestylesWhatIsShownAndTheRestWhenItComes(t *testing.T) {
	table, screen := restyleTable(400)

	far := 300
	nullFar := -1

	for column := 0; column < table.GetColumnCount(); column++ {
		if table.GetCell(far, column).GetReference() == cellmark.Null {
			nullFar = column

			break
		}
	}

	if nullFar < 0 {
		t.Fatal("the test table has no NULL in the far row")
	}

	before := table.GetCell(far, nullFar).Style

	table.RemoveHighlightTable()

	if table.GetCell(far, nullFar).Style != before {
		t.Fatal("a row that is far from the window was restyled when the focus changed")
	}

	table.Select(far, 0)
	table.Draw(screen)

	plan := table.state.restyle
	if plan.seen[far] != plan.epoch {
		t.Fatal("the row that came into view was not restyled by the draw")
	}

	snapshot := looks(table)
	for row := 0; row < table.GetRowCount(); row++ {
		if plan.seen[row] == plan.epoch || row == 0 {
			table.restyleRow(row, &plan)
		}
	}

	if fmt.Sprint(snapshot) != fmt.Sprint(looks(table)) {
		t.Fatal("what was restyled lazily differs from an eager pass")
	}
}

// After any number of changes of focus and of scrolling through all of the rows, the
// table is what an eager pass over every cell would have made of it.
func TestRestylingLazilyEndsWhereRestylingEverythingDoes(t *testing.T) {
	table, screen := restyleTable(300)

	table.markRowRange(5, 9)

	toggles := []func(){table.RemoveHighlightTable, table.HighlightTable, table.RemoveHighlightTable, table.HighlightTable, table.RemoveHighlightTable}

	for i, toggle := range toggles {
		toggle()

		// A different part of the result is seen after each change.
		table.Select(1+i*70, 0)
		table.Draw(screen)
	}

	// Go through every row, as a person who scrolls to the end would.
	for row := 1; row < table.GetRowCount(); row += 10 {
		table.Select(row, 0)
		table.Draw(screen)
	}

	table.Select(table.GetRowCount()-1, 0)
	table.Draw(screen)

	lazy := looks(table)

	plan := table.state.restyle
	for row := 0; row < table.GetRowCount(); row++ {
		table.restyleRow(row, &plan)
	}

	eager := looks(table)

	for row := range lazy {
		for column := range lazy[row] {
			if lazy[row][column] != eager[row][column] {
				t.Fatalf("cell %d,%d differs after the lazy restyle: %+v and %+v", row, column, lazy[row][column], eager[row][column])
			}
		}
	}
}

// Without a size (the table was not drawn) every row is put in the style at once,
// as before.
func TestRestylingARowsTableThatIsNotShownDoesEveryRow(t *testing.T) {
	table := newPerfTable()
	table.addRowsFrom(fakeResult(50, 4), 0)
	table.SetRect(0, 0, 0, 0)

	table.RemoveHighlightTable()

	plan := table.state.restyle
	for row := 1; row < table.GetRowCount(); row++ {
		if plan.seen[row] != plan.epoch {
			t.Fatalf("row %d was not restyled", row)
		}
	}
}

// Making the cells again forgets the plan, and rows that came after it are not
// restyled over what they were made as.
func TestRowsMadeAfterThePlanKeepTheStyleTheyWereMadeIn(t *testing.T) {
	table, screen := restyleTable(100)
	table.RemoveHighlightTable()

	more := fakeResult(300, 8)
	table.state.records = more
	table.addRowsFrom(more, 101)

	before := looks(table)[250]

	table.Select(250, 0)
	table.Draw(screen)

	if fmt.Sprint(before) != fmt.Sprint(looks(table)[250]) {
		t.Fatal("a row that came after the plan was restyled")
	}

	if table.state.restyle.rows != 101 {
		t.Fatalf("the plan is about %d rows, not 101", table.state.restyle.rows)
	}

	table.addRowsFrom(more, 0)

	if table.state.restyle.valid {
		t.Fatal("the plan is still there after the cells were made again")
	}
}
