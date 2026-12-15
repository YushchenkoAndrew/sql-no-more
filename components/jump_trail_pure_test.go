package components

import (
	"strings"
	"testing"

	"github.com/rivo/tview"
)

func trailTable(rows, columns int) *tview.Table {
	table := tview.NewTable().SetSelectable(true, true)

	for r := 0; r < rows; r++ {
		for c := 0; c < columns; c++ {
			table.SetCellSimple(r, c, "x")
		}
	}

	return table
}

func TestClampTrailPosition(t *testing.T) {
	saved := tablePosition{Row: 7, Column: 2, FirstRow: 4, Serial: 3}

	tests := []struct {
		name          string
		rows, columns int
		serial        uint64
		loading       bool
		row, column   int
		firstRow      int
		exact         bool
	}{
		{"the same result", 20, 5, 3, false, 7, 2, 4, true},
		{"loaded again, the row is still there", 20, 5, 4, false, 7, 2, 4, false},
		{"still loading", 20, 5, 3, true, 7, 2, 4, false},
		{"fewer rows than before", 6, 5, 3, false, 5, 2, 4, false},
		{"fewer columns than before", 20, 2, 3, false, 7, 1, 4, false},
		{"the first row is not after the row", 3, 5, 3, false, 2, 2, 2, false},
		{"only the header", 1, 5, 3, false, -1, 0, 0, false},
		{"nothing at all", 0, 0, 3, false, -1, 0, 0, false},
	}

	for _, tt := range tests {
		row, column, firstRow, exact := clampTrailPosition(saved, tt.rows, tt.columns, tt.serial, tt.loading)

		if row != tt.row || column != tt.column || firstRow != tt.firstRow || exact != tt.exact {
			t.Errorf("%s: got row %d column %d first %d exact %v, want %d %d %d %v",
				tt.name, row, column, firstRow, exact, tt.row, tt.column, tt.firstRow, tt.exact)
		}
	}

	// a position out of range in the other direction (a negative row, a column that never was)
	row, column, firstRow, _ := clampTrailPosition(tablePosition{Row: -4, Column: -2, FirstRow: -9}, 10, 4, 0, false)
	if row != 1 || column != 0 || firstRow != 0 {
		t.Errorf("negative: %d %d %d", row, column, firstRow)
	}
}

func TestApplyTrailPositionSelectsTheRowAndTheColumn(t *testing.T) {
	table := trailTable(50, 6)

	message, placed := applyTrailPosition(table, tablePosition{Row: 30, Column: 4, FirstRow: 25, Serial: 9}, 9, false)

	row, column := table.GetSelection()
	firstRow, _ := table.GetOffset()

	if !placed || row != 30 || column != 4 || firstRow != 25 || message != "row 30" {
		t.Errorf("%q %v at %d,%d first %d", message, placed, row, column, firstRow)
	}
}

func TestApplyTrailPositionSaysWhenTheResultChanged(t *testing.T) {
	table := trailTable(10, 3)

	message, placed := applyTrailPosition(table, tablePosition{Row: 30, Column: 1, Serial: 1}, 2, false)
	if !placed || !strings.Contains(message, "loaded again") {
		t.Errorf("%q %v", message, placed)
	}

	if row, _ := table.GetSelection(); row != 9 {
		t.Errorf("the last row is where a row that is gone ends: %d", row)
	}

	message, _ = applyTrailPosition(table, tablePosition{Row: 3, Column: 1, Serial: 2}, 2, true)
	if !strings.Contains(message, "still loading") {
		t.Errorf("%q", message)
	}
}

func TestApplyTrailPositionWithoutRowsChangesNothing(t *testing.T) {
	table := trailTable(1, 3) // the header of a load that was cancelled

	table.Select(0, 2)

	message, placed := applyTrailPosition(table, tablePosition{Row: 5, Column: 1}, 0, false)
	if placed || message != "no rows loaded" {
		t.Errorf("%q %v", message, placed)
	}

	if row, column := table.GetSelection(); row != 0 || column != 2 {
		t.Errorf("the selection moved to %d,%d", row, column)
	}
}

func TestTrailMessages(t *testing.T) {
	tests := []struct {
		got, want string
	}{
		{trailEndMessage(true, 0), "No earlier place: nothing was jumped from here"},
		{trailEndMessage(false, 0), "No later place: Ctrl-O goes back first"},
		{trailEndMessage(true, 1), "The tab to go back to was closed"},
		{trailEndMessage(false, 3), "The 3 tabs to go forward to were closed"},
		{trailStepMessage(true, "orders", 0, "row 7"), "Back to orders: row 7"},
		{trailStepMessage(false, "users", 2, ""), "Forward to users (2 closed tabs skipped)"},
	}

	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%q, want %q", tt.got, tt.want)
		}
	}
}
