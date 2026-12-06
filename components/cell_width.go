package components

import "github.com/jorgerojas26/lazysql/app"

// minCellWidth is the narrowest a capped cell is made, so that a value can
// still be told from the next one.
const minCellWidth = 6

// capCellWidth turns the MaxCellWidth of the configuration into the width that
// tview takes: 0, no limit, for zero or less.
func capCellWidth(configured int) int {
	if configured <= 0 {
		return 0
	}

	return max(configured, minCellWidth)
}

// cellMaxWidth is the widest that a cell of the results is drawn. A value that
// is longer ends in an ellipsis; the preview (Ctrl-V) and the JSON viewer show
// all of it.
func cellMaxWidth() int {
	return capCellWidth(app.App.Config().MaxCellWidth)
}
