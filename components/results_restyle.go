package components

import (
	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/app"
)

// A change of focus changes how the cells are drawn (the cursor is quiet when the
// table does not have the focus, the header has another colour, and so on). Doing
// that to every cell of the result made Ctrl-K, and every other change of focus,
// take as long as the result is big: two passes over rows × columns cells, for
// cells that were off the screen and could not be seen.
//
// So the cells are put in their new style where they can be seen: the header, and
// the rows in the window that is shown, or about to be shown (see wanted). The
// rest are only noted as being out of date, and put in their style by Draw when
// they come into view. What is drawn is the same as it was; what changed is when
// the work is done.

// restylePlan is the style the rows have to be in, as of the last change of focus.
type restylePlan struct {
	// header and row are the colours of the header and of the rows.
	header, row tcell.Color
	// quiet is the state of the cursor that goes with the colours.
	quiet bool
	// marked says which columns have the mark of a foreign key, as they were then.
	marked []bool
	// epoch changes with every plan; a row that is in the style of the plan has it.
	epoch uint32
	// rows is how many rows the table had; the rows that came later were made in
	// the style that was set then.
	rows int
	// serial is the result the plan is about.
	serial uint64
	// seen has, for each row, the epoch of the plan it was put in the style of.
	seen []uint32
	// valid is false until there is a plan, and after the cells were made again.
	valid bool
}

// forgetRestyle drops the plan: the cells were made again, in the style they have.
func (table *ResultsTable) forgetRestyle() {
	table.state.restyle.valid = false
}

// restyleRow puts the cells of one row in the style of the plan.
func (table *ResultsTable) restyleRow(row int, plan *restylePlan) {
	columns := table.GetColumnCount()

	plain := tcell.StyleDefault
	underlined := tcell.StyleDefault.Underline(true)

	for column := 0; column < columns; column++ {
		cell := table.GetCell(row, column)

		if row == 0 && plan.header != 0 {
			if table.shouldShowForeignKeyHeaderMarker(column) {
				cell.SetStyle(tcell.StyleDefault.Bold(true).Underline(true))
			} else {
				cell.SetStyle(tcell.StyleDefault.Bold(true))
			}

			cell.SetTextColor(plan.header)

			continue
		}

		cellReference := cell.GetReference()

		switch {
		case isMarkerReference(cellReference) && (cell.BackgroundColor != app.Styles.TableDeleteColor && cell.BackgroundColor != app.Styles.TableChangeColor && cell.BackgroundColor != app.Styles.TableInsertColor):
			styleCell(cell, kindOfReference(cellReference), plan.quiet)
		case column < len(plan.marked) && plan.marked[column] && table.foreignKeyCellMarked(row, column, foreignKeyCellNavigable(cell)):
			cell.SetStyle(underlined)
			cell.SetTextColor(plan.row)
		default:
			cell.SetStyle(plain)
			cell.SetTextColor(plan.row)
		}
	}
}

// restyleWanted calls fn for the rows that can be seen, or are about to be: the
// window that is shown, and the one around the cursor, since tview moves the window
// to the cursor when it draws. Without a size (not drawn yet) it is every row.
func (table *ResultsTable) restyleWanted(fn func(row int)) {
	count := table.GetRowCount()
	_, _, _, height := table.GetInnerRect()

	if height <= 0 {
		for row := 1; row < count; row++ {
			fn(row)
		}

		return
	}

	offset, _ := table.GetOffset()
	selected, _ := table.GetSelection()

	// A page more on both sides, for what a scroll shows before the next frame.
	for _, window := range [][2]int{{offset - height, offset + 2*height}, {selected - height, selected + height}} {
		for row := max(window[0], 1); row <= window[1] && row < count; row++ {
			fn(row)
		}
	}
}

// restyleVisible puts the rows that are wanted in the style of the plan, when they
// are not in it yet. It is called before every draw, and costs a pass over a few
// numbers.
func (table *ResultsTable) restyleVisible() {
	plan := &table.state.restyle
	if !plan.valid || plan.serial != table.state.resultSerial {
		return
	}

	table.restyleWanted(func(row int) {
		if row >= plan.rows || row >= len(plan.seen) || plan.seen[row] == plan.epoch {
			return
		}

		table.restyleRow(row, plan)
		plan.seen[row] = plan.epoch
	})
}
