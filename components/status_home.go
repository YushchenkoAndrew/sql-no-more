package components

import (
	"strings"

	"github.com/jorgerojas26/lazysql/internal/txn"
)

// statusRight builds the right side of the bar for the screen as it is now. It
// is called every time the bar is drawn, so it only reads what is already
// there and does no work that grows with the size of the results.
func (home *Home) statusRight(budget int) string {
	colors := themeChipColors()

	// An open transaction is first, and is not given up for anything: what it holds
	// is lost when the tab is closed.
	tx := home.transactionChip(colors)
	if tx != "" {
		budget = max(budget-plainWidth(tx)-3, 0)
		if rest := home.statusRightWithin(budget, colors); rest != "" {
			return tx + " · " + rest
		}

		return tx
	}

	return home.statusRightWithin(budget, colors)
}

// transactionChip is the transaction of the tab in front, or "" when it has none.
func (home *Home) transactionChip(colors chipColors) string {
	tab := home.TabbedPane.GetCurrentTab()
	if tab == nil {
		return ""
	}

	table, ok := tab.Content.(*ResultsTable)
	if !ok {
		return ""
	}

	summary, open := table.transactionSummary()
	if !open {
		return ""
	}

	color := colors.warn
	if summary.State == txn.Failed || summary.Idle {
		color = colors.bad
	}

	return color + "◆ " + escapeText(transactionText(summary)) + "[-]"
}

func (home *Home) statusRightWithin(budget int, colors chipColors) string {
	state := home.connMonitor.State()
	database := home.editorDatabaseName()

	context := home.statusContext()

	// The chip needs room of its own; when there is no room for both, it wins:
	// a lost connection or a read only mode is more important than a row number.
	if context != "" {
		chip := renderChip(home.connInfo, database, state, budget-plainWidth(context)-3, colors)
		if plainWidth(chip) >= 12 || (state != connConnected || home.connInfo.ReadOnly || home.connInfo.Env.Production()) && chip != "" {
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

			// The rows go with the time, not with "running" or "failed".
			if rows := table.rowTotalText(); rows != "" && !running && !table.Editor.RunFailed() {
				parts = append(parts, rows)
			}
		}
	}

	// The cached schema of the table is out of date: R reads it again.
	if text := schemaChangedText(table.SchemaChanged()); text != "" {
		parts = append(parts, text)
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
