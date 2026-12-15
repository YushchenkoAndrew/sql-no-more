package components

import (
	"os"
	"strings"
	"testing"
)

// results_table.go holds the type, its state, its constructors and the drawing of
// rows; everything else is in a results_*.go file of its own (export, foreign
// key jump, keys, filtering and sorting, query, loading, selection, pending
// edits, UPDATE and DELETE queries, state, sidebar, editor schema). A change that
// grows it past this size belongs in one of those files, or in a new one.
func TestResultsTableFileStaysSmall(t *testing.T) {
	const limit = 650

	data, err := os.ReadFile("results_table.go")
	if err != nil {
		t.Fatal(err)
	}

	if lines := strings.Count(string(data), "\n"); lines > limit {
		t.Errorf("results_table.go has %d lines, the limit is %d: put the new code in the results_*.go file of its responsibility", lines, limit)
	}
}
