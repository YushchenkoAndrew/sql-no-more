package components

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// analyzedQuery is the statement Ctrl-A works on: the one that gave the results
// on the screen, or, when that was a script or nothing has run, the statement of
// the cursor in the editor. It is "" when there is no telling.
func (table *ResultsTable) analyzedQuery() string {
	if table.Editor == nil {
		return ""
	}

	if query := table.state.lastEditorQuery; len(sqlstmt.Split(table.dialect(), query)) == 1 {
		return query
	}

	query, _ := table.Editor.pickStatement()

	return query
}

// openAnalyze puts a copy of the query into a new editor tab and runs EXPLAIN
// ANALYZE on it there. The query of the first tab stays as it is.
func (table *ResultsTable) openAnalyze(query string) {
	if strings.TrimSpace(query) == "" || table.Home == nil || table.DBDriver == nil {
		return
	}

	if len(sqlstmt.Split(table.dialect(), query)) > 1 {
		table.SetError("EXPLAIN runs one statement: put the cursor on it, or select only it", nil)
		return
	}

	explain, ok := explainQuery(query, table.DBDriver.GetProvider())
	if !ok {
		table.SetError("EXPLAIN is not available for this database", nil)
		return
	}

	name := "EXPLAIN"
	if refs := sqlstmt.Tables(table.dialect(), query); len(refs) > 0 {
		name += " " + refs[0].Name
	}

	tab := table.Home.openQueryTab(name, explain)
	tab.Editor.Publish(eventSQLEditorQuery, explain)
}

// stylePlan makes the result of an EXPLAIN easy to read: the steps stand out,
// the lines that belong to them are dimmed, the full table scans are red and
// the index lookups green.
func (table *ResultsTable) stylePlan() {
	if table.Editor == nil || leadingQueryVerb(table.state.lastEditorQuery) != "EXPLAIN" {
		return
	}

	records := table.state.records
	if len(records) < 2 {
		return
	}

	switch {
	case len(records[0]) == 4 && records[0][3] == "detail":
		table.styleSqlitePlan(records)
	case len(records[0]) == 1:
		table.styleTextPlan(records)
	}
}

func (table *ResultsTable) styleTextPlan(records [][]string) {
	for i := 1; i < len(records); i++ {
		cell := table.GetCell(i, 0)
		if cell == nil {
			continue
		}

		table.stylePlanCell(cell, planLineKind(records[i][0]))
	}
}

func (table *ResultsTable) styleSqlitePlan(records [][]string) {
	depths := sqlitePlanDepths(records)

	for i := 1; i < len(records); i++ {
		cell := table.GetCell(i, 3)
		if cell == nil {
			continue
		}

		detail := records[i][3]
		if depths[i] > 0 {
			cell.SetText(strings.Repeat("   ", depths[i]-1) + "└─ " + escapeText(detail))
		}

		kind := planNode
		switch {
		case strings.HasPrefix(detail, "SCAN"):
			kind = planSlow
		case strings.HasPrefix(detail, "SEARCH"):
			kind = planFast
		}

		table.stylePlanCell(cell, kind)
	}
}

func (table *ResultsTable) stylePlanCell(cell *tview.TableCell, kind planKind) {
	switch kind {
	case planSlow:
		cell.SetTextColor(app.Styles.ErrorColor).SetAttributes(tcell.AttrBold)
	case planFast:
		cell.SetTextColor(app.Styles.SQLStringColor)
	case planDetail:
		cell.SetTextColor(app.Styles.TertiaryTextColor)
	case planSummary:
		cell.SetTextColor(app.Styles.ActiveBorderColor).SetAttributes(tcell.AttrBold)
	default:
		cell.SetTextColor(app.Styles.PrimaryTextColor)
	}
}
