package history

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jorgerojas26/lazysql/models"
)

func readAll(t *testing.T, connection string) []models.QueryHistoryItem {
	t.Helper()

	path, err := GetHistoryFilePath(connection)
	if err != nil {
		t.Fatalf("history path: %v", err)
	}

	items, err := ReadHistory(path, 0)
	if err != nil {
		t.Fatalf("read history: %v", err)
	}

	return items
}

func intPtr(n int) *int { return &n }

func TestRecordQueryOutcomeFillsTheNewestEntry(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	if err := AddQueryToHistory("c", "SELECT 1"); err != nil {
		t.Fatal(err)
	}

	err := RecordQueryOutcome("c", "SELECT 1", models.QueryOutcome{
		Status:   models.QueryStatusOK,
		Duration: 83 * time.Millisecond,
		Rows:     intPtr(0),
	})
	if err != nil {
		t.Fatal(err)
	}

	items := readAll(t, "c")
	if len(items) != 1 {
		t.Fatalf("items = %v", items)
	}

	got := items[0]
	if got.Status != models.QueryStatusOK || got.DurationMs != 83 || got.Rows == nil || *got.Rows != 0 {
		t.Fatalf("outcome = %+v, want ok, 83 ms, 0 rows (known)", got)
	}
}

func TestRecordQueryOutcomeKeepsFirstLineOfError(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	_ = AddQueryToHistory("c", "SELECT nope")
	_ = RecordQueryOutcome("c", "SELECT nope", models.QueryOutcome{
		Status: models.QueryStatusError,
		Error:  "column \"nope\" does not exist\nLINE 1: SELECT nope\n        ^",
	})

	got := readAll(t, "c")[0]
	if got.Status != models.QueryStatusError || got.Error != `column "nope" does not exist` {
		t.Fatalf("got %+v", got)
	}

	long := strings.Repeat("x", 500)
	_ = AddQueryToHistory("c", "SELECT 2")
	_ = RecordQueryOutcome("c", "SELECT 2", models.QueryOutcome{Status: models.QueryStatusError, Error: long})

	if n := len([]rune(readAll(t, "c")[0].Error)); n != maxErrorLength {
		t.Fatalf("error length = %d, want %d", n, maxErrorLength)
	}
}

func TestRepeatedQueryForgetsTheOldOutcome(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	_ = AddQueryToHistory("c", "SELECT 1")
	_ = RecordQueryOutcome("c", "SELECT 1", models.QueryOutcome{Status: models.QueryStatusError, Error: "boom"})

	// Run again: the entry moves up, and shows no result until the run ends.
	_ = AddQueryToHistory("c", "SELECT 1")

	items := readAll(t, "c")
	if len(items) != 1 || items[0].Status != "" || items[0].Error != "" {
		t.Fatalf("items = %+v, want one entry without an outcome", items)
	}

	_ = RecordQueryOutcome("c", "SELECT 1", models.QueryOutcome{Status: models.QueryStatusOK, Rows: intPtr(3)})

	if got := readAll(t, "c")[0]; got.Status != models.QueryStatusOK || got.Error != "" {
		t.Fatalf("got %+v", got)
	}
}

func TestRecordQueryOutcomeIgnoresUnknownQueriesAndSecondOutcomes(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	if err := RecordQueryOutcome("c", "SELECT 1", models.QueryOutcome{Status: models.QueryStatusOK}); err != nil {
		t.Fatal(err)
	}

	if items := readAll(t, "c"); len(items) != 0 {
		t.Fatalf("an outcome made an entry: %+v", items)
	}

	_ = AddQueryToHistory("c", "SELECT 1")
	_ = RecordQueryOutcome("c", "SELECT 1", models.QueryOutcome{Status: models.QueryStatusCanceled})
	_ = RecordQueryOutcome("c", "SELECT 1", models.QueryOutcome{Status: models.QueryStatusOK})

	if got := readAll(t, "c")[0]; got.Status != models.QueryStatusCanceled {
		t.Fatalf("second outcome replaced the first: %+v", got)
	}
}

func TestOldHistoryFilesStillRead(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	path, err := GetHistoryFilePath("c")
	if err != nil {
		t.Fatal(err)
	}

	old := `[{"QueryText":"SELECT 1","Timestamp":"2026-01-02T03:04:05Z"}]`
	if err := writeFile(path, old); err != nil {
		t.Fatal(err)
	}

	items := readAll(t, "c")
	if len(items) != 1 || items[0].QueryText != "SELECT 1" || items[0].Status != "" || items[0].Rows != nil {
		t.Fatalf("items = %+v", items)
	}
}

func TestConcurrentWritersLoseNothing(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	var wg sync.WaitGroup

	for i := 0; i < 20; i++ {
		wg.Add(1)

		go func(i int) {
			defer wg.Done()

			query := strings.Repeat("a", i+1)
			_ = AddQueryToHistory("c", query)
			_ = RecordQueryOutcome("c", query, models.QueryOutcome{Status: models.QueryStatusOK})
		}(i)
	}

	wg.Wait()

	items := readAll(t, "c")
	if len(items) != 20 {
		t.Fatalf("len = %d, want 20", len(items))
	}

	for _, item := range items {
		if item.Status != models.QueryStatusOK {
			t.Fatalf("entry without outcome: %+v", item)
		}
	}
}
