package components

import (
	"strconv"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/models"
)

// historyMark is the sign in front of an entry of the history: whether the
// last run worked, failed or was stopped. An entry without an outcome (it is
// still running, or it was written before outcomes were kept) has none.
func historyMark(item models.QueryHistoryItem) (string, tcell.Color) {
	switch item.Status {
	case models.QueryStatusOK:
		return "✓", app.Styles.SecondaryTextColor
	case models.QueryStatusError:
		return "✗", app.Styles.ErrorColor
	case models.QueryStatusCanceled:
		return "⊘", app.Styles.TertiaryTextColor
	}

	return " ", app.Styles.PrimaryTextColor
}

// historyDuration is how long the last run took, or "" when it is not known.
func historyDuration(item models.QueryHistoryItem) string {
	if item.Status == "" {
		return ""
	}

	return formatElapsed(time.Duration(item.DurationMs) * time.Millisecond)
}

// historyRows is the number of rows of the last run, or "" when it is not known.
func historyRows(item models.QueryHistoryItem) string {
	if item.Rows == nil {
		return ""
	}

	return strconv.Itoa(*item.Rows)
}

// historyQueryLine is the query on one line, for a cell of the table: a query of
// several lines would make the row taller than the one that is shown.
func historyQueryLine(query string) string {
	return strings.Join(strings.Fields(query), " ")
}

// filterHistory keeps the entries that the text of the filter allows. A text
// that starts with "!" keeps only the runs that failed (the rest of the text
// still narrows them by the query or by its error).
func filterHistory(items []models.QueryHistoryItem, filter string) []models.QueryHistoryItem {
	filter = strings.ToLower(strings.TrimSpace(filter))
	if filter == "" {
		return items
	}

	failedOnly := strings.HasPrefix(filter, "!")
	filter = strings.TrimSpace(strings.TrimPrefix(filter, "!"))

	var kept []models.QueryHistoryItem

	for _, item := range items {
		if failedOnly && item.Status != models.QueryStatusError {
			continue
		}

		if filter != "" &&
			!strings.Contains(strings.ToLower(item.QueryText), filter) &&
			!strings.Contains(strings.ToLower(item.Error), filter) {
			continue
		}

		kept = append(kept, item)
	}

	return kept
}
