package components

import (
	"strings"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/plan"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// planSource says which result a plan came from: the table and the rows that are
// shown in it. Opening the plan of the same result again is not a new plan, so
// the plan before it is still the one it is compared with.
type planSource struct {
	table  *ResultsTable
	serial uint64
}

// openPlanTree is the key E. When the result on the screen is the JSON plan of a
// query the plan is shown as a tree; otherwise the query of the editor is
// explained in a new tab (it is run there like any query, and can be cancelled
// there), and the tree opens when the plan arrives.
func (table *ResultsTable) openPlanTree() {
	if parsed, raw, ok := planFromRecords(table.GetRecords()); ok {
		table.showPlan(parsed, raw)

		return
	}

	if table.Editor == nil {
		table.SetQueryStatus("The plan tree is for the result of a query: run one in the editor and press P")

		return
	}

	provider := ""
	if table.DBDriver != nil {
		provider = table.DBDriver.GetProvider()
	}

	query := table.analyzedQuery()

	explain, ok := explainJSONQuery(query, provider)
	if !ok {
		table.SetQueryStatus(planUnavailable(provider, query))

		return
	}

	if table.Home == nil {
		return
	}

	name := "EXPLAIN"
	if refs := sqlstmt.Tables(table.dialect(), query); len(refs) > 0 {
		name += " " + refs[0].Name
	}

	tab := table.Home.openQueryTab(name, explain)
	tab.state.openPlanWhenReady = true
	tab.Editor.Publish(eventSQLEditorQuery, explain)
}

// planUnavailable says why E has no plan to show.
func planUnavailable(provider, query string) string {
	switch {
	case provider != drivers.DriverPostgres:
		return "The plan tree is for PostgreSQL; Ctrl-A gives the plan as text for this database"
	case strings.TrimSpace(query) == "":
		return "There is no query to explain"
	}

	return "This query is an EXPLAIN already: run it with (FORMAT JSON) to see it as a tree"
}

// maybeOpenPlan opens the tree of the plan that a query of E has just given.
func (table *ResultsTable) maybeOpenPlan() {
	if !table.state.openPlanWhenReady {
		return
	}

	table.state.openPlanWhenReady = false

	if parsed, raw, ok := planFromRecords(table.GetRecords()); ok {
		table.showPlan(parsed, raw)

		return
	}

	table.SetQueryStatus("The result is not a plan that can be shown as a tree")
}

// showPlan opens the tree of a plan, set against the plan of the same query that
// came before it when there is one.
func (table *ResultsTable) showPlan(parsed *plan.Plan, raw string) {
	if table.jsonViewer == nil {
		return
	}

	var previous *plan.Plan

	if table.Home != nil {
		source := planSource{table: table, serial: table.state.resultSerial}
		previous = table.Home.plans.observe(planKey(table.state.lastEditorQuery), source, parsed)
	}

	view := NewPlanView(table.jsonViewer.Pages, parsed, raw, previous)
	view.Show(table)
}
