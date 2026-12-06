package components

import "testing"

var testSpans = []columnSpan{{0, 4}, {5, 20}, {26, 10}, {37, 8}} // gaps of 1, ends at 45

func TestSpansTotal(t *testing.T) {
	if got := spansTotal(testSpans); got != 45 {
		t.Errorf("total = %d", got)
	}

	if spansTotal(nil) != 0 {
		t.Error("no columns have no width")
	}
}

func TestResolveScroll(t *testing.T) {
	for _, tc := range []struct {
		scrollX, view    int
		wantX, wantFirst int
		wantCut          int
		name             string
	}{
		{0, 30, 0, 0, 0, "start"},
		{3, 30, 3, 0, 3, "inside the first column"},
		{5, 30, 5, 1, 0, "on the start of a column"},
		{12, 30, 12, 1, 7, "inside the second column"},
		{100, 30, 15, 1, 10, "past the end stops where the last column ends at the edge"},
		{-4, 30, 0, 0, 0, "before the start"},
		{10, 80, 0, 0, 0, "everything fits, no scrolling"},
	} {
		x, first, cut := resolveScroll(testSpans, tc.scrollX, tc.view)
		if x != tc.wantX || first != tc.wantFirst || cut != tc.wantCut {
			t.Errorf("%s: got (%d, %d, %d), want (%d, %d, %d)", tc.name, x, first, cut, tc.wantX, tc.wantFirst, tc.wantCut)
		}
	}

	if x, first, cut := resolveScroll(nil, 9, 30); x != 0 || first != 0 || cut != 0 {
		t.Errorf("no columns: (%d, %d, %d)", x, first, cut)
	}
}

func TestRevealColumn(t *testing.T) {
	// A column that is in view does not move the view.
	if got := revealColumn(testSpans, 3, 30, 1); got != 3 {
		t.Errorf("in view: %d", got)
	}

	// A column to the right is brought in by its right edge.
	if got := revealColumn(testSpans, 0, 30, 3); got != 15 {
		t.Errorf("to the right: %d", got)
	}

	// A column to the left is brought in by its left edge, even partly hidden.
	if got := revealColumn(testSpans, 12, 30, 1); got != 5 {
		t.Errorf("partly hidden: %d", got)
	}

	// A column wider than the view shows its start.
	if got := revealColumn(testSpans, 0, 10, 1); got != 5 {
		t.Errorf("wider than the view: %d", got)
	}

	if got := revealColumn(testSpans, 7, 30, 9); got != 7 {
		t.Errorf("no such column: %d", got)
	}
}

func TestStripedRow(t *testing.T) {
	// Rows of data count from 1; the header is the first line.
	for _, tc := range []struct {
		line, offset, rows int
		want               bool
	}{
		{0, 0, 10, false},  // header
		{1, 0, 10, false},  // row 1
		{2, 0, 10, true},   // row 2
		{3, 0, 10, false},  // row 3
		{2, 1, 10, false},  // scrolled by one: row 3
		{1, 1, 10, true},   // row 2
		{9, 0, 10, false},  // row 9
		{10, 0, 10, false}, // past the last row (9)
		{12, 0, 13, true},
	} {
		if got := stripedRow(tc.line, tc.offset, tc.rows); got != tc.want {
			t.Errorf("line %d offset %d rows %d: %v", tc.line, tc.offset, tc.rows, got)
		}
	}
}

func TestCurrentRow(t *testing.T) {
	cases := []struct {
		name                                   string
		line, rowOffset, rowCount, selectedRow int
		on                                     bool
		want                                   bool
	}{
		{"the selected row", 3, 0, 10, 3, true, true},
		{"scrolled", 3, 5, 20, 8, true, true},
		{"another row", 2, 0, 10, 3, true, false},
		{"the header is never lit", 0, 0, 10, 0, true, false},
		{"nothing is selected", 1, 0, 10, 0, true, false},
		{"past the last row", 12, 0, 10, 12, true, false},
		{"cells are being selected", 3, 0, 10, 3, false, false},
	}

	for _, c := range cases {
		if got := currentRow(c.line, c.rowOffset, c.rowCount, c.selectedRow, c.on); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
