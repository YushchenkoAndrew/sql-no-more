package components

import (
	"sort"
	"strconv"
	"strings"
)

// sortRowsByColumn returns the rows ordered by the column, the header row
// (rows[0]) staying first. Numbers are compared as numbers, everything else as
// text. The sort is stable, so rows with equal values keep their order.
func sortRowsByColumn(rows [][]string, column int, descending bool) [][]string {
	if len(rows) < 3 || column < 0 {
		return rows
	}

	sorted := make([][]string, len(rows))
	copy(sorted, rows)

	body := sorted[1:]
	sort.SliceStable(body, func(i, j int) bool {
		a, b := cellOf(body[i], column), cellOf(body[j], column)

		if descending {
			return compareValues(b, a) < 0
		}

		return compareValues(a, b) < 0
	})

	return sorted
}

func cellOf(row []string, column int) string {
	if column < len(row) {
		return row[column]
	}

	return ""
}

func compareValues(a, b string) int {
	x, errX := strconv.ParseFloat(strings.TrimSpace(a), 64)
	y, errY := strconv.ParseFloat(strings.TrimSpace(b), 64)

	if errX == nil && errY == nil {
		switch {
		case x < y:
			return -1
		case x > y:
			return 1
		}

		return 0
	}

	return strings.Compare(a, b)
}

// sortResults orders the rows of a result that has no table behind it, a
// query of the editor, in memory: there is no table to ask for a sorted page.
func (table *ResultsTable) sortResults(column int, direction string) {
	rows := table.GetRecords()
	if len(rows) < 3 {
		return
	}

	name := table.GetColumnNameByIndex(column)
	row, _ := table.GetSelection()
	sorted := sortRowsByColumn(rows, column, direction == "DESC")

	table.sizerKeep = true
	table.SetRecords(sorted)
	table.UpdateRows(sorted)
	table.updateSortHeader(name, direction)
	table.Select(row, column)
}
