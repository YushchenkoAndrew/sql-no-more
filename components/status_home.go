package components

import (
	"strings"
)

// statusRight builds the right side of the bar for the screen as it is now. It
// is called every time the bar is drawn, so it only reads what is already
// there and does no work that grows with the size of the results.
func (home *Home) statusRight(budget int) string {
	colors := themeChipColors()
	state := home.connMonitor.State()
	database := home.editorDatabaseName()

	context := home.statusContext()

	// The chip needs room of its own; when there is no room for both, it wins:
	// a lost connection or a read only mode is more important than a row number.
	if context != "" {
		chip := renderChip(home.connInfo, database, state, budget-plainWidth(context)-3, colors)
		if plainWidth(chip) >= 12 || (state != connConnected || home.connInfo.ReadOnly) && chip != "" {
			return colors.dim + escapeText(context) + "[-]" + " · " + chip
		}
	}

	return renderChip(home.connInfo, database, state, budget, colors)
}

// statusContext is the part of the bar that depends on where the user is.
func (home *Home) statusContext() string {
	tab := home.TabbedPane.GetCurrentTab()
	if tab == nil {
		return ""
	}

	table, ok := tab.Content.(*ResultsTable)
	if !ok {
		return ""
	}

	var parts []string

	if table.Editor != nil {
		running := table.IsQueryActive()
		if text := queryStateText(running, table.Editor.RunFailed(), table.lastElapsed); text != "" {
			parts = append(parts, text)
		}
	}

	// The cursor of the results is shown only while the results have the focus.
	// This runs inside a draw, where tview holds the lock of the application, so
	// it must not ask the application for the focus (GetFocus takes that same
	// lock and would wait for itself for ever): the table knows by itself.
	if home.FocusedWrapper == focusedWrapperRight && table.HasFocus() {
		row, column := table.GetSelection()
		if text := positionText(row, table.GetRowCount()-1, column, table.GetColumnCount()); text != "" {
			parts = append(parts, text)
		}
	}

	return strings.Join(parts, " · ")
}
