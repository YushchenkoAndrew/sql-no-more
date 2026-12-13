package components

import (
	"fmt"
	"time"
)

// resultsTitle is the title of the results.
const resultsTitle = " [^j] Results"

// formatElapsed writes how long a query took: 0.4 ms, 83 ms, 2.35 s, 1m 05s.
func formatElapsed(elapsed time.Duration) string {
	switch {
	case elapsed < time.Millisecond:
		return fmt.Sprintf("%.1f ms", float64(elapsed)/float64(time.Millisecond))
	case elapsed < time.Second:
		return fmt.Sprintf("%d ms", elapsed.Milliseconds())
	case elapsed < time.Minute:
		return fmt.Sprintf("%.2f s", elapsed.Seconds())
	default:
		seconds := int(elapsed.Round(time.Second) / time.Second)
		return fmt.Sprintf("%dm %02ds", seconds/60, seconds%60)
	}
}

// SetElapsed shows how long the query of the results took, at the right of the
// title of the results: " [^j] Results · 83 ms ". Zero shows the title alone.
// Only the results of the SQL editor have that title.
func (table *ResultsTable) SetElapsed(elapsed time.Duration) {
	if table.Editor == nil {
		return
	}

	// The bar at the bottom shows it as well.
	table.lastElapsed = elapsed

	title := resultsTitle
	if elapsed > 0 {
		title += " · " + formatElapsed(elapsed)
	}

	table.SetTitle(title + " ")
}
