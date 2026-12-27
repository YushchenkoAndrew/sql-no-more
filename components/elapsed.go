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
// title of the results, with how many rows it gave: " [^j] Results · 83 ms · 3
// rows ". Zero shows no time. Only the results of the SQL editor have that
// title.
func (table *ResultsTable) SetElapsed(elapsed time.Duration) {
	if table.Editor == nil {
		return
	}

	// The bar at the bottom shows it as well.
	table.lastElapsed = elapsed

	table.refreshResultsTitle()
}

// refreshResultsTitle writes the title again, for rows that changed after the
// time was set.
func (table *ResultsTable) refreshResultsTitle() {
	if table.Editor == nil {
		return
	}

	title := resultsTitle
	if table.lastElapsed > 0 {
		title += " · " + formatElapsed(table.lastElapsed)

		if rows := table.rowTotalText(); rows != "" {
			title += " · " + rows
		}
	}

	table.SetTitle(title + " ")
}

// rowTotalText is how many rows the result that is shown has: "1 row", "3
// rows", or "500+ rows" when there are more than were read (the result was
// cut, canceled or broke off). A statement that gives no rows says nothing.
func (table *ResultsTable) rowTotalText() string {
	if table.Editor == nil || !table.state.editorResultAvailable || len(table.GetRecords()) == 0 {
		return ""
	}

	// A change in a script is shown as one row that says what it changed: that
	// is not a row of a result.
	if script := table.state.script; script != nil && table.state.shownSnapshot.IsZero() &&
		script.shown >= 0 && script.shown < len(script.results) && !script.results[script.shown].returns {
		return ""
	}

	count := int64(table.editorQueryRowCount())
	complete := !table.state.resultPartial

	if table.Pagination != nil {
		total, exact := table.Pagination.GetExactTotal()
		if exact {
			count = total
		} else {
			complete = false
		}
	}

	switch {
	case !complete:
		return fmt.Sprintf("%d+ rows", count)
	case count == 1:
		return "1 row"
	default:
		return fmt.Sprintf("%d rows", count)
	}
}
