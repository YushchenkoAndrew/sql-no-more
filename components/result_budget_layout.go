package components

import (
	"unsafe"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/internal/resultbudget"
)

// columnBookkeeping is what the sizing of the columns keeps for each column apart
// from its histogram, counted from the arrays of the sizer (columnSizer in
// column_sizing.go): the width of the header, the type, the header of the
// histogram's slice, and the five counters (count, widest, marker, uuids, widths).
// Whether it is enough is checked on the heap, on results of one row of 3,000
// columns and of three rows of 1,000 (TestTheEstimateOfAResultAgreesWithTheHeap).
const columnBookkeeping = 8 + int64(unsafe.Sizeof(columnType{})) + 24 + 5*8

// resultLayout is what a result of the interactive table keeps for each cell and
// each column besides its text (see internal/resultbudget). The table makes a
// tview.TableCell for every cell, which is the part of the use that is not the
// text; its size is taken from the type, so a different version of tview is
// measured as it is. What the sizing keeps for a column is a histogram of the
// widths of its values, as long as the widest width that is told apart.
func resultLayout() resultbudget.Layout {
	layout := resultbudget.Layout{Cell: int64(unsafe.Sizeof(tview.TableCell{}))}

	config := app.App.Config()
	if config != nil && config.DisableAutoColumnWidth {
		return layout
	}

	top := noLimitMeasure
	if config != nil {
		if limit := capCellWidth(config.MaxCellWidth); limit > 0 {
			top = max(limit, uuidWidth)
		}
	}

	const widthCounter = 4 // a uint32 for every width

	layout.Column = resultbudget.SizeClass(widthCounter*int64(top+1)) + columnBookkeeping

	return layout
}
