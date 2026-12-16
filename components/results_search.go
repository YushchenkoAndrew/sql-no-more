package components

import (
	"fmt"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/internal/cellmark"
)

// searchDelay is how long a pause in typing has to be before the rows are
// narrowed. The text field answers every key at once; the table follows when
// the keys stop, so a big result never holds up the typing.
const searchDelay = 120 * time.Millisecond

// openResultSearch shows a search bar under the results of the SQL editor tab.
// It works like fzf: the rows are narrowed down to those that hold all the
// words typed, and the matching characters are lit. Up and Down move in the
// rows that are left, Enter keeps the search, Esc drops it and brings all rows
// back.
func (table *ResultsTable) openResultSearch() {
	host := table.searchHost
	if host == nil || (table.state.searchFull == nil && table.GetRowCount() <= 1) {
		return
	}

	if table.state.searchFull == nil {
		table.state.searchFull = table.state.records
	}

	input := tview.NewInputField()
	input.SetLabelColor(app.Styles.ActiveBorderColor)
	input.SetFieldBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	input.SetFieldTextColor(app.Styles.PrimaryTextColor)

	showCount := func() {
		input.SetLabel(fmt.Sprintf("/ %d/%d ", max(len(table.state.records)-1, 0), max(len(table.state.searchFull)-1, 0)))
	}

	input.SetText(table.state.searchQuery)
	showCount()

	input.SetChangedFunc(func(text string) {
		table.scheduleSearch(text, showCount)
	})

	input.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		row, column := table.GetSelection()

		switch event.Key() {
		case tcell.KeyDown, tcell.KeyCtrlN, tcell.KeyCtrlJ:
			table.Select(min(row+1, table.GetRowCount()-1), column)
			return nil
		case tcell.KeyUp, tcell.KeyCtrlP, tcell.KeyCtrlK:
			table.Select(max(row-1, 1), column)
			return nil
		}

		return event
	})

	input.SetDoneFunc(func(key tcell.Key) {
		text := input.GetText()

		// Whatever is still waiting for its turn is not needed any more.
		table.state.searchGeneration++

		host.RemoveItem(input)
		App.SetFocus(table)

		if key == tcell.KeyEnter && text != "" {
			table.applySearch(text)
		} else {
			table.clearSearch()
		}
	})

	host.AddItem(input, 1, 0, true)
	App.SetFocus(input)
}

// scheduleSearch narrows the rows down once the typing has paused.
func (table *ResultsTable) scheduleSearch(query string, done func()) {
	table.state.searchGeneration++
	generation := table.state.searchGeneration

	time.AfterFunc(searchDelay, func() {
		App.QueueUpdateDraw(func() {
			if generation != table.state.searchGeneration {
				return
			}

			table.applySearch(query)
			done()
		})
	})
}

// applySearch narrows the shown rows down to the ones that match the query.
// The rows themselves are swapped, not hidden, so the row a command acts on is
// always the row that is on the screen.
func (table *ResultsTable) applySearch(query string) {
	if table.state.searchFull == nil {
		return
	}

	table.state.searchQuery = query
	records := fuzzyFilterRecords(table.state.searchFull, query)

	// Typing on narrows the same rows down again and again; then only the
	// lit characters change.
	if sameRows(records, table.state.records) {
		return
	}

	table.showRows(records)
}

// clearSearch brings all rows back.
func (table *ResultsTable) clearSearch() {
	full := table.state.searchFull
	if full == nil {
		return
	}

	table.state.searchFull = nil
	table.state.searchQuery = ""

	table.showRows(full)
}

// showRows replaces the rows on the screen. The draw that follows the key is
// enough, so unlike UpdateRows it does not draw on its own.
func (table *ResultsTable) showRows(records [][]string) {
	table.state.records = records
	table.state.fkRawCellValues = map[string]string{}
	table.clearRowMarks()
	table.Clear()
	table.AddRows(records)
	table.refreshColumnVisibility()
	table.Select(1, 0)
	table.colorChangedCells()
}

// sameRows reports whether both hold the very same rows.
func sameRows(a, b [][]string) bool {
	if len(a) != len(b) {
		return false
	}

	for i := range a {
		if len(a[i]) != len(b[i]) || (len(a[i]) > 0 && &a[i][0] != &b[i][0]) {
			return false
		}
	}

	return true
}

// searchStep moves the cursor to the next (dir 1) or previous (dir -1) cell
// that holds a part of the search. It wraps around.
func (table *ResultsTable) searchStep(dir int) {
	terms := fuzzyTerms(table.state.searchQuery)
	rows, cols := table.GetRowCount(), table.GetColumnCount()
	if len(terms) == 0 || rows <= 1 || cols == 0 {
		return
	}

	row, col := table.GetSelection()
	total := (rows - 1) * cols
	start := (row-1)*cols + col

	for i := 1; i <= total; i++ {
		index := ((start+dir*i)%total + total) % total
		r, c := index/cols+1, index%cols

		text := table.getRawCellValue(r, c)
		for _, term := range terms {
			if fuzzyPositions(term, text) != nil {
				table.Select(r, c)
				return
			}
		}
	}
}

// Draw draws the results and lights the characters that the search matched.
func (table *ResultsTable) Draw(screen tcell.Screen) {
	// The sidebar is drawn after the table; it is made here, once for the frame.
	if table.state.sidebarStale && table.GetShowSidebar() {
		table.UpdateSidebar()
	}

	if table.columnView != nil {
		table.columnView.forgetShown()
	}

	table.restyleVisible()

	table.surface.start(screen, table)
	table.Table.Draw(&table.surface)
	table.surface.active = false
	table.settleScroll()

	terms := fuzzyTerms(table.state.searchQuery)
	if len(terms) == 0 || table.state.searchFull == nil {
		return
	}

	left, top, width, height := table.GetInnerRect()
	firstRow, _ := table.GetOffset()

	for row := max(firstRow, 1); row < table.GetRowCount() && row <= firstRow+height; row++ {
		for column := 0; column < table.GetColumnCount(); column++ {
			cell := table.GetCell(row, column)
			if cell == nil {
				continue
			}

			x, y, _ := table.cellPosition(cell)
			if y < top || y >= top+height {
				continue
			}

			// The mark of an empty string is not text, and nothing in it matched.
			if cell.GetReference() == cellmark.Empty {
				continue
			}

			text := leadingRunes(cellText(cell), fuzzyMaxText)
			for _, term := range terms {
				for _, at := range fuzzyPositions(term, string(text)) {
					cellX := x + at
					if column == table.firstColumn {
						// The first column is drawn without its cut characters.
						cellX -= table.cutChars
					}

					if cellX < left || cellX >= left+width {
						continue
					}

					mainc, combc, style, _ := screen.GetContent(cellX, y)
					// The cell may be cut short or drawn somewhere else than it
					// was last time; only light what really is that character.
					if mainc != text[at] {
						continue
					}

					screen.SetContent(cellX, y, mainc, combc, style.Foreground(app.Styles.ActiveBorderColor).Bold(true).Underline(true))
				}
			}
		}
	}
}
