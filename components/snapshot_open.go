package components

import (
	"fmt"
	"strings"
	"time"

	"github.com/jorgerojas26/lazysql/internal/resultdiff"
)

// snapshotLimits are the limits that are set now.
func snapshotLimits() resultdiff.Limits {
	config := App.Config()
	if config == nil {
		return resultdiff.Limits{}
	}

	perTab, bytes := config.SnapshotLimits()

	return resultdiff.Limits{PerTab: perTab, Bytes: bytes}
}

// keepableResult is the rows on the screen, when they are a result that can be
// kept or compared; otherwise it says why not. A result that is still coming in
// is not one: it is not all of its rows yet.
func (table *ResultsTable) keepableResult() ([][]string, string) {
	switch {
	case table.Home == nil:
		return nil, "Snapshots are kept by the tab: this window has none"
	case table.GetIsLoading():
		return nil, "The result is still loading: wait for it, or cancel it with Esc"
	}

	records := table.GetRecords()
	if len(records) == 0 || len(records[0]) == 0 {
		return nil, "There is no result to keep: run a query first"
	}

	return records, ""
}

// snapshotLabel says where the rows of a result came from.
func (table *ResultsTable) snapshotLabel() string {
	if table.Editor != nil {
		query := strings.Join(strings.Fields(table.state.lastEditorQuery), " ")
		if query == "" {
			return "result of the editor"
		}

		return clipTo(query, 80)
	}

	name := table.GetTableName()
	if database := table.GetDatabaseName(); database != "" && name != "" {
		name = database + "." + name
	}

	return name + " (the rows on the screen)"
}

// takeSnapshot is the key m: it keeps a copy of the rows that are on the screen.
func (table *ResultsTable) takeSnapshot() {
	records, why := table.keepableResult()
	if why != "" {
		table.SetQueryStatus(why)

		return
	}

	now := time.Now()
	if !table.state.shownSnapshot.IsZero() {
		// The rows are those of an older snapshot, and they are as old.
		now = table.state.shownSnapshot
	}

	snap, err := resultdiff.NewSnapshot(table.snapshotLabel(), records, table.GetPrimaryKeyColumnNames(), now)
	if err != nil {
		table.SetQueryStatus("There is no result to keep: " + err.Error())

		return
	}

	snap.Partial = table.state.resultPartial

	history := table.Home.snapshots.history(table, snapshotLimits())

	stored, dropped, err := history.Add(snap)
	if err != nil {
		table.SetQueryStatus(err.Error())

		return
	}

	status := fmt.Sprintf("Snapshot %d kept: %d rows (%s). Run the query again and press M to compare",
		history.Len(), len(snap.Rows), formatBytes(stored.Bytes))
	if dropped > 0 {
		status += fmt.Sprintf(" · the oldest %s dropped for the limit", plural(dropped, "snapshot was", "snapshots were"))
	}

	if snap.Partial {
		status += " · partial result"
	}

	table.SetQueryStatus(status)
}

// openComparison is the key M: it sets the rows that are on the screen against
// the newest snapshot of this tab.
func (table *ResultsTable) openComparison() {
	records, why := table.keepableResult()
	if why != "" {
		table.SetQueryStatus(why)

		return
	}

	history := table.Home.snapshots.peek(table)
	if history == nil || history.Len() == 0 {
		table.SetQueryStatus("There is no snapshot of this tab: press m to keep this result, run the query again, then M")

		return
	}

	if table.jsonViewer == nil {
		return
	}

	source := DiffSource{
		// The rows as they are now: a later query may replace the table's
		// records, but not change these.
		Records:   records[:len(records):len(records)],
		Prefer:    table.GetPrimaryKeyColumnNames(),
		Partial:   table.state.resultPartial,
		Snapshots: history.List(),
		Drop: func(id int) []resultdiff.Snapshot {
			history.Remove(id)

			return history.List()
		},
	}

	if table.Editor == nil {
		source.RestoreWhy = "A table is the database's, not a snapshot's: restoring is for the results of the editor"
	} else {
		source.Restore = table.restoreSnapshot
	}

	NewDiffView(table.jsonViewer.Pages, source).Show(table)
}

// restoreSnapshot puts a snapshot back in the table of the editor as the result.
// It says why it did not, or returns "". What is shown is marked as a snapshot in
// the status and cannot be run again as the query: the query that gave it is
// still known, but the rows are not the current ones.
func (table *ResultsTable) restoreSnapshot(snap resultdiff.Snapshot) string {
	if table.Editor == nil {
		return "Only the results of the editor can be restored"
	}

	if table.GetIsLoading() {
		return "A query is running: wait for it, or cancel it with Esc"
	}

	records := make([][]string, 0, len(snap.Rows)+1)
	records = append(records, append([]string(nil), snap.Columns...))

	for _, row := range snap.Rows {
		records = append(records, append([]string(nil), row...))
	}

	table.state.lastEditorQueryReplaySafe = false
	table.state.shownSnapshot = snap.Taken
	table.state.resultPartial = snap.Partial
	table.SetRecords(records)
	table.Pagination.SetOffset(0)
	table.Pagination.SetPageInfo(len(snap.Rows), false)
	table.refreshResultsTitle()
	table.SetQueryStatus(fmt.Sprintf("%d rows — a snapshot kept at %s, not the current result: run the query to refresh",
		len(snap.Rows), snap.Taken.Local().Format("15:04:05")))

	return ""
}

// keepsPreviousResults says whether a new query keeps the result it replaces.
func (table *ResultsTable) keepsPreviousResults() bool {
	if table.Home == nil || table.Editor == nil {
		return false
	}

	if table.Home.keepPreviousResults != nil {
		return table.Home.keepPreviousResults()
	}

	config := App.Config()

	return config != nil && config.SnapshotPreviousResults
}

// keepPreviousResult keeps the rows on the screen as a snapshot just before a
// query of the editor replaces them, when the option asks for it. It runs on
// the screen's goroutine, before the new load starts: a result that is still
// loading is partial and is not kept, and neither is one that is already in the
// history (a snapshot that was put back), a plan, or one with no rows. What does
// not fit the limits is not kept, and nothing else is said: the query goes on.
func (table *ResultsTable) keepPreviousResult() {
	if !table.keepsPreviousResults() {
		return
	}

	records, why := table.keepableResult()
	if why != "" || len(records) < 2 || table.isPlanResult() || !table.state.shownSnapshot.IsZero() {
		return
	}

	snap, err := resultdiff.NewSnapshot(table.snapshotLabel(), records, table.GetPrimaryKeyColumnNames(), time.Now())
	if err != nil {
		return
	}

	snap.Partial = table.state.resultPartial

	_, _, _ = table.Home.snapshots.history(table, snapshotLimits()).Add(snap)
}
