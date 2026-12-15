package components

import "fmt"

// resultBudgetStatus says why a result stops where it does when the memory that
// it may take ran out. The two ways to get the rest are named: a narrower query,
// and Export All, which writes the rows to a file instead of keeping them.
func resultBudgetStatus(rows int, budget int64) string {
	return fmt.Sprintf("%d rows shown — result capped at %d MB of memory (max_result_memory_mb); narrow the query or export it to get all rows", rows, budget>>20)
}
