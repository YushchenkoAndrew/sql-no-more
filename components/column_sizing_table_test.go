package components

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
)

// newSizedTable is a table that is made like the results: the cells are in a
// visibleColumnContent, the header is a fixed row.
func newSizedTable() *ResultsTable {
	table := &ResultsTable{Table: tview.NewTable()}
	table.columnView = &visibleColumnContent{
		cells:   tview.NewTable(),
		widthOf: func(column int) int { return table.sizer.width(column) },
	}
	table.SetContent(table.columnView)
	table.SetSelectable(true, true).SetFixed(1, 0).SetBorders(false)

	return table
}

// fillSizedTable makes the cells of rows[first:] the way addRowsFrom does.
func fillSizedTable(table *ResultsTable, rows [][]string, first int) {
	table.sizeColumns(rows, first)

	for i := first; i < len(rows); i++ {
		for j, text := range rows[i] {
			display := text
			if i > 0 {
				display = escapeText(text)
			}

			cell := tview.NewTableCell(display).SetMaxWidth(table.cellLimit(j))
			cell.SetSelectable(i > 0)
			table.SetCell(i, j, cell)
		}
	}
}

// sizedScreen draws the table and returns the rows of the screen, cell by cell
// (the cell after a wide character is empty).
func sizedScreen(table *ResultsTable, width, height int) [][]string {
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		panic(err)
	}

	screen.SetSize(width, height)
	table.SetRect(0, 0, width, height)
	table.columnView.forgetShown()
	table.Table.Draw(screen)
	screen.Show()

	cells, w, h := screen.GetContents()
	rows := make([][]string, h)

	for y := range rows {
		rows[y] = make([]string, w)

		for x := 0; x < w; x++ {
			if runes := cells[y*w+x].Runes; len(runes) > 0 {
				rows[y][x] = string(runes[0])
			}
		}
	}

	return rows
}

func screenLine(cells []string) string { return strings.Join(cells, "") }

func manyRows(count int, value func(row int) []string, header ...string) [][]string {
	rows := [][]string{header}
	for i := 1; i <= count; i++ {
		rows = append(rows, value(i))
	}

	return rows
}

func TestSizedColumnsKeepTheirWidthWhileScrolling(t *testing.T) {
	rows := manyRows(2000, func(i int) []string {
		note := strings.Repeat("n", 12)
		if i > 1800 {
			note = strings.Repeat("N", 28) // the last tenth of the rows
		}

		return []string{fmt.Sprint(i), note, strings.Repeat("t", 3+i%7)}
	}, "id", "note", "tag")

	table := newSizedTable()
	fillSizedTable(table, rows, 0)

	widths := []int{table.sizer.width(0), table.sizer.width(1), table.sizer.width(2)}
	if widths[1] != 12 {
		t.Fatalf("note is %d wide, want 12: the long rows are the tail of the result", widths[1])
	}

	var header string

	for _, row := range []int{1, 900, 1500, 1990, 2000, 1, 1999, 10} {
		table.Select(row, 0)

		screen := sizedScreen(table, 80, 12)

		if header == "" {
			header = screenLine(screen[0])
		} else if got := screenLine(screen[0]); got != header {
			t.Fatalf("row %d: the header moved\n got %q\nwant %q", row, got, header)
		}

		offset, _ := table.Table.GetOffset()
		spans := table.columnSpans(nil, offset, 11)
		for column, span := range spans {
			if span.width != widths[column] {
				t.Fatalf("row %d: column %d is %d wide, was %d", row, column, span.width, widths[column])
			}

			// Every row that is shown starts its cell where the span says.
			for y := 1; y < 12; y++ {
				if screen[y][span.start] == "" {
					t.Fatalf("row %d: nothing at column %d (x=%d) of line %d", row, column, span.start, y)
				}
			}
		}
	}
}

func TestSizedColumnsDrawAtTheirSpans(t *testing.T) {
	rows := manyRows(40, func(i int) []string {
		return []string{fmt.Sprint(i), "日本語" + strings.Repeat("x", i%9), "plain"}
	}, "id", "名前", "kind")

	table := newSizedTable()
	fillSizedTable(table, rows, 0)

	screen := sizedScreen(table, 100, 10)
	spans := table.columnSpans(nil, 0, 9)

	for column, header := range rows[0] {
		first := []rune(header)[0]

		if got := []rune(screen[0][spans[column].start]); len(got) != 1 || got[0] != first {
			t.Errorf("the header %q is not at x=%d: %q", header, spans[column].start, screen[0][spans[column].start])
		}
	}

	// The CJK column is as wide as 日本語 plus up to eight x: 6 + 8.
	if got := spans[1].width; got != 14 {
		t.Errorf("the width of the CJK column is %d, want 14", got)
	}
}

func TestHeaderIsPaddedButKeepsItsText(t *testing.T) {
	rows := manyRows(5, func(i int) []string { return []string{strings.Repeat("v", 20)} }, "id")

	table := newSizedTable()
	fillSizedTable(table, rows, 0)

	drawn := table.columnView.GetCell(0, 0)
	if got := displayWidth(drawn.Text); got != 20 {
		t.Errorf("the header is drawn %d wide, want 20", got)
	}

	if text := table.columnView.cells.GetCell(0, 0).Text; text != "id" {
		t.Errorf("the header cell changed: %q", text)
	}

	if table.columnView.GetCell(0, 0) != drawn {
		t.Errorf("the padded header is made again for each lookup of a frame")
	}
}

func TestHiddenColumnsKeepTheWidthsOfTheOthers(t *testing.T) {
	rows := manyRows(30, func(i int) []string {
		return []string{fmt.Sprint(i), strings.Repeat("b", 9), strings.Repeat("c", 17)}
	}, "a", "b", "c")

	table := newSizedTable()
	fillSizedTable(table, rows, 0)

	want := []int{table.sizer.width(0), table.sizer.width(1), table.sizer.width(2)}

	table.columnView.columns = []int{0, 2}
	spans := table.columnSpans(nil, 0, 10)

	if spans[0].width != want[0] || spans[1].width != want[2] {
		t.Errorf("widths with b hidden: %v, want %d and %d", spans, want[0], want[2])
	}

	screen := sizedScreen(table, 80, 8)
	if got := []rune(screen[0][spans[1].start]); len(got) != 1 || got[0] != 'c' {
		t.Errorf("c is not drawn where its span is: %q", screen[0][spans[1].start])
	}

	table.columnView.columns = nil

	for column := range want {
		if got := table.sizer.width(column); got != want[column] {
			t.Errorf("column %d is %d wide after the columns came back, was %d", column, got, want[column])
		}
	}
}

func TestRowsThatArriveWidenTheCellsThatAreShown(t *testing.T) {
	header := []string{"id", "note"}
	rows := manyRows(40, func(i int) []string { return []string{fmt.Sprint(i), strings.Repeat("a", 10)} }, header...)

	table := newSizedTable()
	fillSizedTable(table, rows, 0)

	before := table.sizer.width(1)
	if before != 10 {
		t.Fatalf("note is %d wide, want 10", before)
	}

	first := len(rows)
	for i := 0; i < 400; i++ {
		rows = append(rows, []string{fmt.Sprint(first + i), strings.Repeat("b", 20)})
	}

	fillSizedTable(table, rows, first)

	if got := table.sizer.width(1); got != 20 {
		t.Fatalf("note is %d wide, want 20", got)
	}

	for _, row := range []int{0, 1, 40, 41, 440} {
		if got := table.GetCell(row, 1).MaxWidth; got != 20 {
			t.Errorf("row %d: the cell may be %d wide, want 20", row, got)
		}
	}

	spans := table.columnSpans(nil, 0, 10)
	if spans[1].width != 20 {
		t.Errorf("the span is %d wide, want 20", spans[1].width)
	}

	// Rows that are shorter do not narrow it.
	more := append([][]string(nil), rows...)
	for i := 0; i < 2000; i++ {
		more = append(more, []string{"1", "x"})
	}

	fillSizedTable(table, more, len(rows))

	if got := table.sizer.width(1); got != 20 {
		t.Errorf("note is %d wide after short rows, want 20", got)
	}
}

func TestANewResultStartsAgainButTheSameRowsKeepTheirWidths(t *testing.T) {
	wide := manyRows(20, func(i int) []string { return []string{strings.Repeat("w", 25)} }, "v")
	narrow := manyRows(20, func(i int) []string { return []string{"n"} }, "v")

	table := newSizedTable()
	fillSizedTable(table, wide, 0)

	if got := table.sizer.width(0); got != 25 {
		t.Fatalf("width = %d, want 25", got)
	}

	// The same header again, as a search or a sort shows it: nothing changes.
	table.Clear()
	fillSizedTable(table, narrow, 0)

	if got := table.sizer.width(0); got != 25 {
		t.Errorf("a search narrowed the column to %d, want 25", got)
	}

	// A new result is sized again.
	table.sizerStale = true
	table.Clear()
	fillSizedTable(table, narrow, 0)

	if got := table.sizer.width(0); got != 4 {
		t.Errorf("a new result is %d wide, want 4", got)
	}

	// Another header is another result too.
	table.Clear()
	fillSizedTable(table, wide, 0)
	fillSizedTable(table, manyRows(3, func(i int) []string { return []string{"x"} }, "other"), 0)

	if got := table.sizer.width(0); got != 7 {
		t.Errorf("a result with another header is %d wide, want 7 (its header and the arrow)", got)
	}
}

func TestTypesThatArriveAfterTheRowsWidenTheColumns(t *testing.T) {
	rows := manyRows(10, func(i int) []string { return []string{"x"} }, "created_at")

	table := newSizedTable()
	table.state = &ResultsTableState{}
	fillSizedTable(table, rows, 0)

	// created_at is 10 wide because of its header.
	if got := table.sizer.width(0); got != 12 {
		t.Fatalf("width = %d, want 12 (created_at and the arrow)", got)
	}

	table.state.columns = [][]string{{"column_name", "data_type"}, {"created_at", "uuid"}}
	table.applyColumnTypes()

	if got := table.sizer.width(0); got != 36 {
		t.Errorf("width = %d, want 36 after the type came", got)
	}

	if got := table.GetCell(3, 0).MaxWidth; got != 36 {
		t.Errorf("a cell may be %d wide, want 36", got)
	}
}

func TestMaxCellWidthStaysTheCeiling(t *testing.T) {
	config := app.App.Config()
	previous := config.MaxCellWidth

	t.Cleanup(func() { config.MaxCellWidth = previous })

	rows := manyRows(30, func(i int) []string { return []string{strings.Repeat("m", 60)} }, "v")

	for configured, want := range map[int]int{10: 10, 32: 32, 0: 60} {
		config.MaxCellWidth = configured

		table := newSizedTable()
		fillSizedTable(table, rows, 0)

		if got := table.sizer.width(0); got != want {
			t.Errorf("MaxCellWidth %d: width %d, want %d", configured, got, want)
		}

		if got := table.GetCell(1, 0).MaxWidth; got != want && configured != 0 {
			t.Errorf("MaxCellWidth %d: a cell may be %d wide, want %d", configured, got, want)
		}
	}
}

func TestAutoColumnWidthCanBeTurnedOff(t *testing.T) {
	config := app.App.Config()
	previous := config.DisableAutoColumnWidth

	t.Cleanup(func() { config.DisableAutoColumnWidth = previous })

	config.DisableAutoColumnWidth = true

	rows := manyRows(5, func(i int) []string { return []string{"short"} }, "v")
	table := newSizedTable()
	fillSizedTable(table, rows, 0)

	if table.sizer != nil {
		t.Fatalf("a sizer was made although the sizing is off")
	}

	if got := table.GetCell(1, 0).MaxWidth; got != cellMaxWidth() {
		t.Errorf("a cell may be %d wide, want MaxCellWidth %d", got, cellMaxWidth())
	}

	if drawn := table.columnView.GetCell(0, 0); displayWidth(drawn.Text) != 1 {
		t.Errorf("the header was padded: %q", drawn.Text)
	}

	// The spans fall back on what is on the screen.
	if spans := table.columnSpans(nil, 0, 5); spans[0].width != 5 {
		t.Errorf("span width = %d, want 5", spans[0].width)
	}
}

func TestSizedHeaderGetsItsSortArrow(t *testing.T) {
	rows := manyRows(5, func(i int) []string { return []string{"1"} }, "id")

	table := newSizedTable()
	fillSizedTable(table, rows, 0)

	// The header of a table keeps room for the arrow of the sort, so the
	// arrow does not change the width.
	width := table.sizer.width(0)

	arrow := tview.NewTableCell("id ▲").SetMaxWidth(table.cellLimit(0))
	table.SetCell(0, 0, arrow)

	if displayWidth(arrow.Text) > width {
		t.Errorf("the header with its arrow is %d wide, the column %d", displayWidth(arrow.Text), width)
	}

	if spans := table.columnSpans(nil, 0, 5); spans[0].width != width {
		t.Errorf("the column is %d wide after the arrow, was %d", spans[0].width, width)
	}
}
