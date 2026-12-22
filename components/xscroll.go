package components

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
)

// The results scroll sideways by characters, not by whole columns. The table of
// tview moves by columns only, so the column that is at the left edge is given
// without the first few characters of its cells (see cutCell), and the table
// draws it that much narrower. scrollX is the distance in characters; the
// column that is at the left edge and the few characters of it that are cut off
// follow from it.
//
// The table is not drawn to the left of where it is: tview takes a rectangle
// that begins left of the screen as not set, and then it ignores the shift.
// That is what happened when the results were at the left edge (the tree
// closed, or the results zoomed).

// columnSpan is where a column is, in characters from the left of the first
// column. The width does not count the 1 character gap that follows it.
type columnSpan struct {
	start, width int
}

// spansTotal is the width of all the columns, with the gaps between them.
func spansTotal(spans []columnSpan) int {
	if len(spans) == 0 {
		return 0
	}

	last := spans[len(spans)-1]

	return last.start + last.width
}

// columnSpans measures the visible columns the way tview draws them: a column
// that has its width from the sizing (see column_sizing.go) has that width;
// another one is as wide as the widest text of the column among the header and
// the rows that are on screen, held to the largest width of a cell. One
// character is left between two columns. Only the rows that are shown are
// looked at: with thousands of rows the measuring of all of them for every
// frame is what made the table slow.
// The slice that is given is used again when it is long enough.
func (table *ResultsTable) columnSpans(spans []columnSpan, rowOffset, lines int) []columnSpan {
	columns := table.Table.GetColumnCount()
	rows := table.Table.GetRowCount()

	if cap(spans) < columns {
		spans = make([]columnSpan, columns)
	}

	spans = spans[:columns]

	first := 1 + max(rowOffset, 0)
	last := min(first+max(lines, 1), rows) // exclusive

	start := 0

	for column := 0; column < columns; column++ {
		// A column that has been sized is as wide as it was given, whatever
		// is on the screen: nothing is measured.
		width := table.sizer.width(table.realColumn(column))

		if width <= 0 {
			width = table.cellWidth(0, column)

			for row := first; row < last; row++ {
				width = max(width, table.cellWidth(row, column))
			}
		}

		spans[column] = columnSpan{start: start, width: width}
		start += width + 1
	}

	return spans
}

// displayWidth is the width of a text on screen. Most of what a database holds
// is plain ASCII, whose width is its length; only a text that has anything
// else in it (tags of color, wide characters, controls) is measured by tview,
// which is much slower.
func displayWidth(text string) int {
	for i := 0; i < len(text); i++ {
		if b := text[i]; b < 0x20 || b >= 0x7f || b == '[' {
			return tview.TaggedStringWidth(text)
		}
	}

	return len(text)
}

// cellWidth is how wide a cell is drawn, in characters.
func (table *ResultsTable) cellWidth(row, column int) int {
	cell := table.Table.GetCell(row, column)
	if cell == nil {
		return 0
	}

	width := displayWidth(cell.Text)
	if cell.MaxWidth > 0 {
		width = min(width, cell.MaxWidth)
	}

	return width
}

// revealColumn moves scrollX the least that shows the whole column in a view of
// viewWidth characters. A column wider than the view shows its start.
func revealColumn(spans []columnSpan, scrollX, viewWidth, column int) int {
	if column < 0 || column >= len(spans) {
		return scrollX
	}

	span := spans[column]

	switch {
	case span.start < scrollX, span.width > viewWidth:
		return span.start
	case span.start+span.width > scrollX+viewWidth:
		return span.start + span.width - viewWidth
	}

	return scrollX
}

// resolveScroll keeps scrollX inside the columns and says which column is the
// first one drawn and how many characters of it are cut off on the left.
func resolveScroll(spans []columnSpan, scrollX, viewWidth int) (x, firstColumn, cut int) {
	if len(spans) == 0 {
		return 0, 0, 0
	}

	x = min(max(scrollX, 0), max(spansTotal(spans)-viewWidth, 0))

	for column, span := range spans {
		if span.start > x {
			break
		}

		firstColumn = column
	}

	return x, firstColumn, x - spans[firstColumn].start
}

// stripedRow tells whether a line of the screen is a row that is tinted: every
// second row of data, never the header. line counts from the first line of the
// table; rowOffset is how many rows of data are scrolled out of the top.
func stripedRow(line, rowOffset, rowCount int) bool {
	if line < 1 {
		return false
	}

	row := line + rowOffset

	return row >= 1 && row < rowCount && row%2 == 0
}

// stripeColor is the tint of every second row: the background a little darker.
// With a theme that has no background of its own the one of the contrast
// background is taken and darkened.
func stripeColor() tcell.Color {
	base, share := app.Styles.PrimitiveBackgroundColor, 0.2

	if base.Hex() < 0 {
		base, share = app.Styles.ContrastBackgroundColor, 0.4
	}

	if base.Hex() < 0 {
		base = tcell.NewRGBColor(0x1e, 0x1e, 0x2e)
	}

	return app.BlendColors(base, tcell.NewRGBColor(0, 0, 0), share)
}

// stripesShown tells whether every second row is tinted. A transparent theme
// has none: a terminal draws a color that is set as it is, so a tinted row
// would be a solid band over the window while the other rows let it show
// through. The row of the cursor is still lit.
func stripesShown() bool {
	return !app.TransparentTheme
}

// currentRow tells whether a line of the screen is the row of the selection,
// which is lit from end to end while the cursor moves up and down. line counts
// from the first line of the table. Nothing is lit when on is false (a range
// of cells is being selected).
func currentRow(line, rowOffset, rowCount, selectedRow int, on bool) bool {
	if !on || line < 1 || selectedRow < 1 || selectedRow >= rowCount {
		return false
	}

	return line+rowOffset == selectedRow
}

// currentRowColor is the tint of the row of the selection: the background
// with a share of the color of the selected cell, so the cell stands out in
// its row. It is fainter while the table does not have the focus.
func currentRowColor(focused bool) tcell.Color {
	base := app.Styles.PrimitiveBackgroundColor
	if base.Hex() < 0 {
		base = app.Styles.ContrastBackgroundColor
	}

	if base.Hex() < 0 {
		base = tcell.NewRGBColor(0x1e, 0x1e, 0x2e)
	}

	accent, share := app.Styles.GraphicsColor, 0.18
	if focused {
		accent, share = app.Styles.SecondaryTextColor, 0.30
	}

	return app.BlendColors(base, accent, share)
}

// tableSurface sits between the table and the screen. Once the border is
// drawn it keeps the table to its visible rectangle, which the shift would
// leave, and tints every second row.
type tableSurface struct {
	tcell.Screen

	table  *ResultsTable
	active bool

	left, top, right, bottom int

	stripe, current tcell.Color
	striped         bool
	// Whether the row of the selection is lit.
	lightRow bool
	// For every line of the table: what kind of line it is (lineUnknown before
	// it is asked), and whether the whole line is painted with its color
	// already.
	lines  []int8
	filled []bool
}

const (
	lineUnknown int8 = iota
	linePlain
	lineStriped
	lineCurrent
)

func (s *tableSurface) start(screen tcell.Screen, table *ResultsTable) {
	s.Screen = screen
	s.table = table
	s.active = false
}

// begin starts keeping to the visible rectangle (x, y, width, height).
func (s *tableSurface) begin(x, y, width, height int) {
	s.active = true
	s.left, s.top, s.right, s.bottom = x, y, x+width, y+height
	s.stripe = stripeColor()
	s.striped = stripesShown()
	s.current = currentRowColor(s.table.Table.HasFocus())

	// The row of the cursor is lit, unless cells are being selected: then the
	// cells of the selection are what is lit. Which line it is follows from the
	// offset the table ends up with, so that is asked for the line (see kind).
	s.lightRow = !s.table.state.colRangeActive

	if cap(s.lines) < height {
		s.lines, s.filled = make([]int8, height), make([]bool, height)
	}

	s.lines, s.filled = s.lines[:height], s.filled[:height]
	clear(s.lines)
	clear(s.filled)
}

// kind tells what the line y is. It is asked for every character that is
// drawn, so the answer is kept for the line.
func (s *tableSurface) kind(y int) int8 {
	line := y - s.top

	if s.lines[line] == lineUnknown {
		rowOffset, _ := s.table.Table.GetOffset()
		rowCount := s.table.Table.GetRowCount()
		selectedRow, _ := s.table.Table.GetSelection()

		s.lines[line] = linePlain

		switch {
		case currentRow(line, rowOffset, rowCount, selectedRow, s.lightRow):
			s.lines[line] = lineCurrent
		case s.striped && stripedRow(line, rowOffset, rowCount):
			s.lines[line] = lineStriped
		}
	}

	return s.lines[line]
}

// SetContent keeps to the visible rectangle and tints the striped rows.
func (s *tableSurface) SetContent(x, y int, mainc rune, combc []rune, style tcell.Style) {
	if !s.active {
		s.put(x, y, mainc, combc, style)

		return
	}

	if x < s.left || x >= s.right || y < s.top || y >= s.bottom {
		return
	}

	if kind := s.kind(y); kind > linePlain {
		color := s.stripe
		if kind == lineCurrent {
			color = s.current
		}

		if line := y - s.top; !s.filled[line] {
			s.filled[line] = true

			fill := tcell.StyleDefault.Background(color)
			for column := s.left; column < s.right; column++ {
				s.put(column, y, ' ', nil, fill)
			}
		}

		if _, background, _ := style.Decompose(); background == tcell.ColorDefault || background == app.Styles.PrimitiveBackgroundColor {
			style = style.Background(color)
		}
	}

	s.put(x, y, mainc, combc, style)
}

// put writes a character to the screen, unless the screen already shows exactly
// that: with the same character, no combining ones and the same style. Writing it
// again changes nothing (the screen finds what to send by comparing with what it
// sent), but costs two allocations in tcell, for a comparison with reflect, and a
// frame writes a character for every cell of the table, most of them spaces over
// spaces (see BenchmarkPerfFrameLikeTheApplication).
func (s *tableSurface) put(x, y int, mainc rune, combc []rune, style tcell.Style) {
	if len(combc) == 0 {
		if shown, combining, current, _ := s.Screen.GetContent(x, y); shown == mainc && len(combining) == 0 && current == style {
			return
		}
	}

	s.Screen.SetContent(x, y, mainc, combc, style)
}

// visibleRect is where the results are shown, which is not where the table
// thinks it is while it is shifted.
type visibleRect struct {
	x, y, width, height int
	valid               bool
}

// GetInnerRect is the rectangle that the results are shown in.
func (table *ResultsTable) GetInnerRect() (int, int, int, int) {
	if table.view.valid {
		return table.view.x, table.view.y, table.view.width, table.view.height
	}

	return table.Table.GetInnerRect()
}

// shiftView is the draw function of the table: it works out what the view
// shows and gives the first column its cut (see cutCell).
func (table *ResultsTable) shiftView(_ tcell.Screen, x, y, width, height int) (int, int, int, int) {
	if table.bordered {
		x, y, width, height = x+1, y+1, width-2, height-2
	}

	width, height = max(width, 0), max(height, 0)

	// The columns are measured whole, not cut.
	if table.columnView != nil {
		table.columnView.cutChars = 0
	}

	rowOffset, _ := table.Table.GetOffset()
	spans := table.columnSpans(table.spans, rowOffset, height)

	if column := table.Table.GetColumnCount(); column > 0 {
		_, selected := table.Table.GetSelection()
		if selected != table.lastSelected {
			table.lastSelected = selected
			table.scrollX = revealColumn(spans, table.scrollX, width, selected)
		}
	}

	scrollX, first, cut := resolveScroll(spans, table.scrollX, width)
	table.scrollX = scrollX
	table.firstColumn = first
	table.cutChars = cut
	table.spans = spans

	if table.columnView != nil {
		table.columnView.cutColumn, table.columnView.cutChars = first, cut
	}

	table.Table.SetOffset(rowOffset, first)

	table.view = visibleRect{x: x, y: y, width: width, height: height, valid: true}
	table.surface.begin(x, y, width, height)

	return x, y, width, height
}

// settleScroll runs after the table is drawn. When the table moved to another
// column on its own (to show the selection) scrollX follows it.
func (table *ResultsTable) settleScroll() {
	if len(table.spans) == 0 {
		return
	}

	_, column := table.Table.GetOffset()
	if column != table.firstColumn && column >= 0 && column < len(table.spans) {
		table.scrollX = table.spans[column].start
		table.firstColumn = column
	}
}

// scrollSidewaysChars moves the view by characters, to the right when
// positive. The cursor goes with it: when the view moves away from the cursor,
// the cursor goes to the column that is nearest in the view, so what the keys act
// on is always something that can be seen.
func (table *ResultsTable) scrollSidewaysChars(delta int) {
	table.scrollX = max(table.scrollX+delta, 0)
	table.keepCursorInView()
}

// keepCursorInView puts the cursor on a column that is in the view, when it is
// not. It uses the columns as they were at the last draw.
func (table *ResultsTable) keepCursorInView() {
	if !table.view.valid || len(table.spans) == 0 || table.Table.GetRowCount() == 0 {
		return
	}

	x, _, _ := resolveScroll(table.spans, table.scrollX, table.view.width)
	table.scrollX = x

	row, column := table.Table.GetSelection()

	target := cursorColumnFor(table.spans, x, table.view.width, column)
	if target == column {
		return
	}

	// The draw that follows scrolls to show a column that was chosen with the keys;
	// this one is in view already, and the view must stay where it was put.
	table.lastSelected = target
	table.Select(row, target)
}

// cursorColumnFor is the column the cursor has to be on when the view starts at x
// and is width characters wide: the column it is on when that can be seen whole (or
// is wider than the view and can be seen at all), else the nearest column to it,
// on the side where the view went, that can.
func cursorColumnFor(spans []columnSpan, x, width, column int) int {
	if column < 0 || column >= len(spans) {
		return column
	}

	visible := func(c int) bool {
		span := spans[c]
		end := span.start + span.width

		if span.width > width {
			return span.start < x+width && end > x
		}

		return span.start >= x && end <= x+width
	}

	if visible(column) {
		return column
	}

	// The view went to the right of a column that is on its left, and the other
	// way around: the nearest column on the way of the view comes first.
	if spans[column].start < x {
		for c := column + 1; c < len(spans); c++ {
			if visible(c) {
				return c
			}
		}

		for c := column - 1; c >= 0; c-- {
			if visible(c) {
				return c
			}
		}

		return column
	}

	for c := column - 1; c >= 0; c-- {
		if visible(c) {
			return c
		}
	}

	for c := column + 1; c < len(spans); c++ {
		if visible(c) {
			return c
		}
	}

	return column
}
