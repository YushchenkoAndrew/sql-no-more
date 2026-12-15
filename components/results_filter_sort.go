// Filtering and sorting of the results: the WHERE filter, the search and the sorted column. Moved out of results_table.go unchanged.

package components

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
)

func (table *ResultsTable) subscribeToFilterChanges() {
	ch := table.Filter.Subscribe()

	for stateChange := range ch {
		switch stateChange.Key {
		case eventResultsTableFiltering:
			if stateChange.Value != "" {
				table.FetchRecords(nil, func() {
					records := table.GetRecords()
					if len(records) > 0 {
						table.Menu.SetSelectedOption(1)
						table.SetIsFiltering(false)
						App.SetFocus(table)
						table.HighlightTable()
						table.Filter.HighlightLocal()
						table.SetInputCapture(table.tableInputCapture)
					}
				})
			} else {
				table.FetchRecords(nil, func() {
					table.SetIsFiltering(false)
					table.SetInputCapture(table.tableInputCapture)
					App.SetFocus(table)
					table.HighlightTable()
					table.Filter.HighlightLocal()
				})
			}
		}
	}
}

func (table *ResultsTable) GetCurrentSort() string {
	return table.state.currentSort
}

// GetPrimaryKeySort returns an ORDER BY clause using the primary key columns,
// all of them and quoted. Returns empty string if no primary key columns are
// available.
func (table *ResultsTable) GetPrimaryKeySort() string {
	return keyOrderBy(table.dialect(), table.GetPrimaryKeyColumnNames())
}

func (table *ResultsTable) SetCurrentSort(sort string) {
	table.state.currentSort = sort
}

func (table *ResultsTable) SetSortedBy(column string, direction string) {
	sort := orderByClause(table.dialect(), column, direction, table.GetPrimaryKeyColumnNames())
	if table.GetCurrentSort() == sort {
		return
	}

	previousRow, previousColumn := table.GetSelection()
	table.fetchRecords(sort, nil, func() {
		table.SetCurrentSort(sort)
		table.state.sortedColumn, table.state.sortedDirection = column, direction
		table.Select(previousRow, previousColumn)
		table.updateSortHeader(column, direction)
		App.ForceDraw()
	})
}

func (table *ResultsTable) updateSortHeader(column, direction string) {
	var columnNames []string
	columns := table.GetColumns()
	for i := 1; i < len(columns); i++ {
		if len(columns[i]) > 0 {
			columnNames = append(columnNames, columns[i][0])
		}
	}

	if len(columnNames) == 0 {
		records := table.GetRecords()
		if len(records) > 0 {
			columnNames = records[0]
		}
	}

	iconDirection := "▲"
	if direction == sortDescending {
		iconDirection = "▼"
	}

	for i, columnName := range columnNames {
		tableCell := tview.NewTableCell(columnName)
		tableCell.SetSelectable(false)
		tableCell.SetMaxWidth(table.cellLimit(i))
		tableCell.SetAttributes(tcell.AttrBold)
		tableCell.SetTextColor(app.Styles.PrimaryTextColor)
		if columnName == column {
			tableCell.SetText(fmt.Sprintf("%s %s", columnName, iconDirection))
		}
		table.SetCell(0, i, tableCell)
	}
}

func (table *ResultsTable) search() {
	if table.Editor != nil {
		table.openResultSearch()
		return
	}

	App.SetFocus(table.Filter.Input)
	table.RemoveHighlightTable()
	table.Filter.HighlightLocal()
	table.SetIsFiltering(true)

	if table.Filter.Input.GetText() == "/" {
		go table.Filter.Input.SetText("")
	}

	table.Filter.Input.SetAutocompleteFunc(func(currentText string) []string {
		split := strings.Split(currentText, " ")
		comparators := []string{
			"=", "!=",
			">", "<",
			">=", "<=",
			"between", "not between",
			"ilike", "not ilike",
			"in", "not in",
			"is", "is not",
			"like", "not like",
			"regexp", "not regexp",
		}

		matches := []string{}

		switch len(split) {
		case 1:
			cols := table.GetColumns()
			if len(cols) > 1 {
				for _, col := range cols[1:] {
					matches = append(matches, col[0])
				}
			}

		case 2:
			for _, comparator := range comparators {
				if strings.HasPrefix(comparator, split[1]) {
					matches = append(matches, fmt.Sprintf("%s %s", split[0], comparator))
				}
			}

		case 3:
			switch split[1] {
			case "not":
				comparators = []string{"between", "ilike", "in", "like", "regexp"}
			case "is":
				comparators = []string{"not", "null"}
			default:
				return matches
			}
			for _, comparator := range comparators {
				if strings.HasPrefix(comparator, split[2]) {
					matches = append(matches, fmt.Sprintf("%s %s %s", split[0], split[1], comparator))
				}
			}

		case 4:
			switch split[2] {
			case "not":
				comparators = []string{"null"}
			case "is":
				comparators = []string{"not", "null"}
			default:
				return matches
			}
			for _, comparator := range comparators {
				if strings.HasPrefix(comparator, split[3]) {
					matches = append(matches,
						fmt.Sprintf("%s %s %s %s", split[0], split[1], split[2], comparator),
					)
				}
			}
		}

		return matches
	})

	table.Filter.Input.SetAutocompletedFunc(func(text string, _ int, source int) bool {
		if source != tview.AutocompletedNavigate {
			inputText := strings.Split(table.Filter.Input.GetText(), " ")

			if len(inputText) == 1 {
				table.Filter.Input.SetText(fmt.Sprintf("%s =", text))
			} else if len(inputText) == 2 {
				table.Filter.Input.SetText(fmt.Sprintf("%s %s", inputText[0], text))
			}

			table.Filter.Input.SetText(text)
		}
		return source == tview.AutocompletedEnter || source == tview.AutocompletedClick
	})

	table.SetInputCapture(nil)
}
