package components

import (
	"testing"
	"time"

	"github.com/jorgerojas26/lazysql/internal/resultdiff"
)

// previousTable is an editor tab that shows a result and may keep it.
func previousTable(keep bool) *ResultsTable {
	driver := newProfileDriver()
	table, _, _ := newEditorPipelineTable(driver)
	table.Home = &Home{keepPreviousResults: func() bool { return keep }}
	table.state.lastEditorQuery = "select id, name from users"
	table.state.records = [][]string{{"id", "name"}, {"1", "ann"}, {"2", "bob"}}

	return table
}

func keptSnapshots(table *ResultsTable) []resultdiff.Snapshot {
	history := table.Home.snapshots.peek(table)
	if history == nil {
		return nil
	}

	return history.List()
}

func TestAResultIsNotKeptWhenTheOptionIsOff(t *testing.T) {
	table := previousTable(false)

	table.keepPreviousResult()

	if got := keptSnapshots(table); len(got) != 0 {
		t.Errorf("%d snapshots, the option is off", len(got))
	}
}

func TestAResultIsKeptBeforeANewQueryReplacesIt(t *testing.T) {
	table := previousTable(true)

	table.keepPreviousResult()

	snaps := keptSnapshots(table)
	if len(snaps) != 1 || len(snaps[0].Rows) != 2 || snaps[0].Label != "select id, name from users" {
		t.Fatalf("%+v", snaps)
	}

	// Changing the records afterwards does not change what was kept.
	table.state.records[1][1] = "changed"

	if got := keptSnapshots(table)[0].Rows[0]; got[1] != "ann" {
		t.Errorf("the snapshot is a copy: %v", got)
	}
}

func TestWhatIsNotWorthKeepingIsNotKept(t *testing.T) {
	cases := map[string]func(*ResultsTable){
		"no rows":           func(table *ResultsTable) { table.state.records = [][]string{{"id"}} },
		"nothing":           func(table *ResultsTable) { table.state.records = nil },
		"still loading":     func(table *ResultsTable) { table.state.isLoading = true },
		"a plan":            func(table *ResultsTable) { table.state.lastEditorQuery = "EXPLAIN SELECT 1" },
		"already a history": func(table *ResultsTable) { table.state.shownSnapshot = time.Now() },
		"no home":           func(table *ResultsTable) { table.Home = nil },
	}

	for name, spoil := range cases {
		table := previousTable(true)
		spoil(table)

		table.keepPreviousResult()

		if table.Home != nil && len(keptSnapshots(table)) != 0 {
			t.Errorf("%s: it was kept", name)
		}
	}

	// A tab of a table (no editor) keeps nothing by itself.
	table := previousTable(true)
	table.Editor = nil
	table.keepPreviousResult()

	if len(keptSnapshots(table)) != 0 {
		t.Error("only the tabs of the editor keep their previous results")
	}
}

func TestThePreviousResultsAreHeldToTheLimitOfTheTab(t *testing.T) {
	table := previousTable(true)

	for i := range 8 {
		table.state.records = [][]string{{"id"}, {string(rune('a' + i))}}
		table.keepPreviousResult()
	}

	snaps := keptSnapshots(table)
	if len(snaps) != 5 {
		t.Fatalf("the default is 5 snapshots a tab: %d", len(snaps))
	}

	if newest := snaps[0].Rows[0][0]; newest != "h" {
		t.Errorf("the oldest were dropped, the newest is first: %q", newest)
	}
}

func TestANewQueryKeepsTheResultItReplacesAndTheTableIsClearedAfter(t *testing.T) {
	driver := &errorEditorStreamDriver{called: make(chan struct{})}
	table, editor, pages := newEditorPipelineTable(driver)
	table.Home = &Home{keepPreviousResults: func() bool { return true }}
	table.state.lastEditorQuery = "select 1"
	table.state.records = [][]string{{"n"}, {"1"}}

	appDone := startEditorPipeline(t, table, editor, pages)
	defer stopEditorPipeline(t, appDone, table)

	go table.dispatchEditorQuery("SELECT 2", nil)

	select {
	case <-driver.called:
	case <-time.After(3 * time.Second):
		t.Fatal("the query did not start")
	}

	snaps := editorUIValue(func() []resultdiff.Snapshot { return keptSnapshots(table) })
	if len(snaps) != 1 || snaps[0].Label != "select 1" || len(snaps[0].Rows) != 1 {
		t.Fatalf("the result that was on the screen was kept: %+v", snaps)
	}
}
