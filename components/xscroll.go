package components

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
)

// The results scroll sideways by characters, not by whole columns. The table of
// tview moves by columns only, so the view is shifted: the table is drawn as if
// it began a few characters to the left of where it does, and what falls to
// the left of the real edge is not shown. scrollX is the distance in
// characters; the column that is at the left edge and the few characters of
// it that are cut off follow from it.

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

// columnSpans measures the visible columns the way tview does when it draws
// them: the widest text of the column among the header and the rows that are on
// screen, held to the largest width of a cell, and one character between two
// columns. Only the rows that are shown are looked at: with thousands of rows
// the measuring of all of them for every frame is what made the table slow.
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
		width := table.cellWidth(0, column)

		for row := first; row < last; row++ {
			width = max(width, table.cellWidth(row, column))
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
// With a transparent theme there is no color to darken, so the one of the
// contrast background is taken and darkened more, to be seen on any terminal.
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

// tableSurface sits between the table and the screen. Once the border is
// drawn it keeps the table to its visible rectangle, which the shift would
// leave, and tints every second row.
type tableSurface struct {
	tcell.Screen

	table  *ResultsTable
	active bool

	left, top, right, bottom int

	stripe tcell.Color
	// For every line of the table: whether it is a striped row (stripeYes or
	// stripeNo, stripeUnknown before it is asked), and whether the whole line
	// is painted with the stripe already.
	lines  []int8
	filled []bool
}

const (
	stripeUnknown int8 = iota
	stripeNo
	stripeYes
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

	if cap(s.lines) < height {
		s.lines, s.filled = make([]int8, height), make([]bool, height)
	}

	s.lines, s.filled = s.lines[:height], s.filled[:height]
	clear(s.lines)
	clear(s.filled)
}

// striped tells whether the line y is a tinted row. It is asked for every
// character that is drawn, so the answer is kept for the line.
func (s *tableSurface) striped(y int) bool {
	line := y - s.top

	if s.lines[line] == stripeUnknown {
		rowOffset, _ := s.table.Table.GetOffset()

		s.lines[line] = stripeNo
		if stripedRow(line, rowOffset, s.table.Table.GetRowCount()) {
			s.lines[line] = stripeYes
		}
	}

	return s.lines[line] == stripeYes
}

// SetContent keeps to the visible rectangle and tints the striped rows.
func (s *tableSurface) SetContent(x, y int, mainc rune, combc []rune, style tcell.Style) {
	if !s.active {
		s.Screen.SetContent(x, y, mainc, combc, style)

		return
	}

	if x < s.left || x >= s.right || y < s.top || y >= s.bottom {
		return
	}

	if s.striped(y) {
		if line := y - s.top; !s.filled[line] {
			s.filled[line] = true

			fill := tcell.StyleDefault.Background(s.stripe)
			for column := s.left; column < s.right; column++ {
				s.Screen.SetContent(column, y, ' ', nil, fill)
			}
		}

		if _, background, _ := style.Decompose(); background == tcell.ColorDefault || background == app.Styles.PrimitiveBackgroundColor {
			style = style.Background(s.stripe)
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

// shiftView is the draw function of the table: the table is told that its
// inner rectangle starts cut characters to the left of the visible one.
func (table *ResultsTable) shiftView(_ tcell.Screen, x, y, width, height int) (int, int, int, int) {
	if table.bordered {
		x, y, width, height = x+1, y+1, width-2, height-2
	}

	width, height = max(width, 0), max(height, 0)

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
	table.spans = spans

	table.Table.SetOffset(rowOffset, first)

	table.view = visibleRect{x: x, y: y, width: width, height: height, valid: true}
	table.surface.begin(x, y, width, height)

	return x - cut, y, width + cut, height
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
// positive.
func (table *ResultsTable) scrollSidewaysChars(delta int) {
	table.scrollX = max(table.scrollX+delta, 0)
}
