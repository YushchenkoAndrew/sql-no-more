package components

import (
	"testing"
	"time"

	"github.com/jorgerojas26/lazysql/models"
)

func rowsPtr(n int) *int { return &n }

func TestHistoryFilterBangKeepsOnlyFailedRuns(t *testing.T) {
	items := []models.QueryHistoryItem{
		{QueryText: "SELECT 1", Status: models.QueryStatusOK},
		{QueryText: "SELECT nope FROM users", Status: models.QueryStatusError, Error: `column "nope" does not exist`},
		{QueryText: "SELECT * FROM orders", Status: models.QueryStatusError, Error: "relation \"orders\" does not exist"},
		{QueryText: "SELECT 2"}, // no outcome: never counts as failed
	}

	if got := filterHistory(items, "!"); len(got) != 2 {
		t.Fatalf("! kept %d entries, want the 2 that failed", len(got))
	}

	if got := filterHistory(items, "! users"); len(got) != 1 || got[0].QueryText != "SELECT nope FROM users" {
		t.Fatalf("! users = %+v", got)
	}

	// The error text is searched too.
	if got := filterHistory(items, "!relation"); len(got) != 1 || got[0].QueryText != "SELECT * FROM orders" {
		t.Fatalf("!relation = %+v", got)
	}

	// Without the bang a text is searched in the queries and the errors of all runs.
	if got := filterHistory(items, "select 1"); len(got) != 1 {
		t.Fatalf("select 1 = %+v", got)
	}

	if got := filterHistory(items, "  "); len(got) != len(items) {
		t.Fatalf("a blank filter must keep everything, kept %d", len(got))
	}
}

func TestHistoryCellTexts(t *testing.T) {
	ok := models.QueryHistoryItem{Status: models.QueryStatusOK, DurationMs: 83, Rows: rowsPtr(0)}

	if mark, _ := historyMark(ok); mark != "✓" {
		t.Fatalf("mark = %q", mark)
	}

	if got := historyDuration(ok); got != "83 ms" {
		t.Fatalf("duration = %q", got)
	}

	if got := historyRows(ok); got != "0" {
		t.Fatalf("0 rows must show as 0, got %q", got)
	}

	if mark, _ := historyMark(models.QueryHistoryItem{Status: models.QueryStatusError}); mark != "✗" {
		t.Fatalf("mark = %q", mark)
	}

	if mark, _ := historyMark(models.QueryHistoryItem{Status: models.QueryStatusCanceled}); mark != "⊘" {
		t.Fatalf("mark = %q", mark)
	}

	// An entry from before outcomes were kept shows nothing, not "0 ms".
	old := models.QueryHistoryItem{QueryText: "SELECT 1", Timestamp: time.Now()}
	if historyDuration(old) != "" || historyRows(old) != "" {
		t.Fatalf("old entry shows %q / %q", historyDuration(old), historyRows(old))
	}

	if got := historyQueryLine("SELECT *\n  FROM\tusers"); got != "SELECT * FROM users" {
		t.Fatalf("query line = %q", got)
	}
}
