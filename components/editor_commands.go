package components

import (
	"strings"

	"github.com/jorgerojas26/lazysql/internal/vimedit"
)

// carryOutEditorEffect does what a command of the editor's command line asked
// of the results: sort them, search them, export them. It returns why it could
// not, or "". It runs on the screen's goroutine, inside the key event.
func (table *ResultsTable) carryOutEditorEffect(effect vimedit.Effect) string {
	switch effect.Kind {
	case vimedit.EffectSortResults:
		return table.sortResultsByName(effect.Column, effect.Desc)
	case vimedit.EffectSearchResults:
		return table.searchResultsFor(effect.Text)
	case vimedit.EffectExport:
		if len(table.GetRecords()) < 2 {
			return "There are no results to export"
		}

		table.showCSVExportModalAt(effect.Text)

		return ""
	}

	return ""
}

// sortResultsByName sorts the rows of the result by the column of that name,
// in the same way as the sort keys do.
func (table *ResultsTable) sortResultsByName(name string, descending bool) string {
	records := table.GetRecords()
	if len(records) < 3 {
		return "There are no rows to sort"
	}

	if table.editorQueryActive() {
		return "Sorting waits until the query has finished"
	}

	column := -1

	for i, header := range records[0] {
		if strings.EqualFold(header, name) {
			column = i

			break
		}
	}

	if column < 0 {
		return "There is no column named " + name
	}

	direction := sortAscending
	if descending {
		direction = sortDescending
	}

	table.sortResults(column, direction)

	return ""
}

// searchResultsFor narrows the rows down to those that match, as the search of
// the results does; an empty text brings every row back.
func (table *ResultsTable) searchResultsFor(text string) string {
	if text == "" {
		table.clearSearch()

		return ""
	}

	if table.state.searchFull == nil {
		if len(table.GetRecords()) < 2 {
			return "There are no rows to search"
		}

		table.state.searchFull = table.state.records
	}

	table.applySearch(text)

	return ""
}
