package components

import "testing"

func spansOf(widths ...int) []columnSpan {
	spans := make([]columnSpan, len(widths))
	start := 0

	for i, width := range widths {
		spans[i] = columnSpan{start: start, width: width}
		start += width + 1
	}

	return spans
}

func TestTheCursorColumnForAViewMovedSideways(t *testing.T) {
	// Columns at 0-9, 11-20, 22-31, 33-42, 44-53 (10 wide, one apart).
	spans := spansOf(10, 10, 10, 10, 10)

	for _, tc := range []struct {
		name                string
		x, width, at, wants int
	}{
		{"in view stays", 0, 25, 1, 1},
		{"view went right, the cursor goes to the first column that is whole", 12, 25, 0, 2},
		{"a column cut on the left is not in view", 5, 30, 0, 1},
		{"view went left, the cursor goes to the last whole column", 0, 25, 4, 1},
		{"view at the end", 29, 25, 0, 3},
		{"a column cut on the right is not in view", 0, 30, 3, 1},
		{"a view narrower than the columns: the one that is in it", 3, 5, 2, 0},
	} {
		if got := cursorColumnFor(spans, tc.x, tc.width, tc.at); got != tc.wants {
			t.Errorf("%s: column %d for a view at %d of %d, want %d", tc.name, got, tc.x, tc.width, tc.wants)
		}
	}

	// A column wider than the view can only be seen in part.
	wide := spansOf(10, 100, 10)
	if got := cursorColumnFor(wide, 20, 30, 1); got != 1 {
		t.Errorf("a wide column in view moved to %d", got)
	}
}

// Scrolling the view sideways takes the cursor with it, and the view stays where it
// was put (the draw does not bring it back to the cursor).
func TestScrollingSidewaysMovesTheCursorIntoTheView(t *testing.T) {
	table, screen := restyleTable(60)
	table.SetDrawFunc(table.shiftView)
	table.SetRect(0, 0, 40, 20)
	table.Select(3, 0)
	table.Draw(screen)

	if len(table.spans) < 6 {
		t.Fatalf("only %d columns have a width", len(table.spans))
	}

	table.scrollSidewaysChars(60)

	_, column := table.GetSelection()
	if column == 0 {
		t.Fatal("the cursor stayed on a column that is out of view")
	}

	scrolled := table.scrollX

	table.Draw(screen)

	if table.scrollX != scrolled {
		t.Fatalf("the draw moved the view from %d to %d to show the cursor", scrolled, table.scrollX)
	}

	if _, now := table.GetSelection(); now != column {
		t.Fatalf("the draw moved the cursor from %d to %d", column, now)
	}

	if row, _ := table.GetSelection(); row != 3 {
		t.Fatalf("the cursor changed row: %d", row)
	}

	// And back to the left: the cursor comes along.
	table.scrollSidewaysChars(-1000)
	table.Draw(screen)

	if _, back := table.GetSelection(); back > 1 {
		t.Fatalf("the cursor is on column %d with the view at the start", back)
	}
}
