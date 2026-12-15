// The sidebar of the results: the row that is selected, drawn as a list of fields. Moved out of results_table.go unchanged.

package components

import (
	"fmt"
	"strings"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/models"
)

func (table *ResultsTable) subscribeToSidebarChanges() {
	ch := table.Sidebar.Subscribe()

	for stateChange := range ch {
		switch stateChange.Key {
		case eventSidebarEditing:
			editing := stateChange.Value.(bool)
			table.SetIsEditing(editing)
		case eventSidebarUnfocusing:
			App.QueueUpdateDraw(func() {
				App.SetFocus(table)
			})
		case eventSidebarToggling:
			App.QueueUpdateDraw(func() {
				table.ShowSidebar(false)
			})
		case eventSidebarCommitEditing:
			params := stateChange.Value.(models.SidebarEditingCommitParams)

			App.QueueUpdateDraw(func() {
				table.SetInputCapture(table.tableInputCapture)
				table.SetIsEditing(false)

				row, _ := table.GetSelection()
				changedColumnIndex := table.GetColumnIndexByName(params.ColumnName)
				tableCell := table.GetCell(row, changedColumnIndex)

				tableCell.SetText(escapeText(params.NewValue))

				cellValue := models.CellValue{
					Type:             params.Type,
					Column:           params.ColumnName,
					Value:            params.NewValue,
					TableColumnIndex: changedColumnIndex,
					TableRowIndex:    row,
				}

				logger.Info("eventSidebarCommitEditing", map[string]any{"cellValue": cellValue, "params": params, "rowIndex": row, "changedColumnIndex": changedColumnIndex})
				err := table.AppendNewChange(models.DMLUpdateType, row, changedColumnIndex, cellValue)
				if err != nil {
					table.SetError(err.Error(), nil)
				}
			})
		case eventSidebarError:
			errorMessage := stateChange.Value.(string)
			App.QueueUpdateDraw(func() {
				table.SetError(errorMessage, nil)
			})
		}
	}
}

func (table *ResultsTable) GetShowSidebar() bool {
	return table.state.showSidebar
}

func (table *ResultsTable) ShowSidebar(show bool) {
	table.state.showSidebar = show

	if show {
		table.UpdateSidebar()

		if App.Config().SidebarOverlay {
			table.Page.SendToFront(pageNameSidebar)
			table.Page.ShowPage(pageNameSidebar)
		} else {
			table.SidebarContainer.AddItem(table.Sidebar, 0, 1, true)
		}
	} else {
		if App.Config().SidebarOverlay {
			table.Page.HidePage(pageNameSidebar)
		} else {
			table.SidebarContainer.RemoveItem(table.Sidebar)
		}
		App.SetFocus(table)
	}
}

func (table *ResultsTable) UpdateSidebar() {
	table.state.sidebarStale = false

	columns := table.GetColumns()
	selectedRow, _ := table.GetSelection()

	if selectedRow <= 0 {
		return
	}

	overlay := App.Config().SidebarOverlay
	if overlay {
		table.recomputeSidebarPosition()
	}

	table.Sidebar.Clear()

	isRecordsTab := table.Menu == nil || table.Menu.GetSelectedOption() == 1

	// The width is the same for every column, and the edits that wait are
	// the same for every column: the changes were searched for each of them.
	sidebarWidth := table.getSidebarWidth()
	pending := table.pendingEditsOfRow(selectedRow)
	borderTag := fmt.Sprintf("[%s]", app.Styles.SidebarTitleBorderColor)

	// What the driver said about the columns of this result: the type of a
	// column of a query, which has no metadata of a table.
	inspected := table.inspectorColumns()

	for i := 1; i <= table.GetColumnCount(); i++ {
		name := table.GetCell(0, i-1).Text

		colType := ""
		if isRecordsTab && i < len(columns) {
			colType = columns[i][1]
		}

		if colType == "" && isRecordsTab && i-1 < len(inspected) {
			colType = inspected[i-1].column().TypeName
		}

		text := cellFaceText(table.GetCell(selectedRow, i-1))

		repeatCount := sidebarWidth - len(name) - len(colType) - 4 // idk why 4 is needed, but it works.
		if repeatCount <= 0 {
			repeatCount = 1
		}

		title := name + borderTag + strings.Repeat("-", repeatCount) + colType

		pendingEditExist := false

		for _, v := range pending {
			if v.Column == name && v.TableColumnIndex == i-1 {
				pendingEditExist = true
				break
			}
		}

		table.Sidebar.AddField(title, text, sidebarWidth, pendingEditExist)
	}
}

func (table *ResultsTable) getSidebarWidth() int {
	if App.Config().SidebarOverlay {
		_, _, tableInnerWidth, _ := table.GetInnerRect()
		return (tableInnerWidth / 4)
	}

	_, _, width, _ := table.SidebarContainer.GetInnerRect()

	return width
}

// Only used when AppConfig.SidebarOverlay is true.
func (table *ResultsTable) recomputeSidebarPosition() {
	tableX, _, _, tableHeight := table.GetRect()
	_, _, tableInnerWidth, _ := table.GetInnerRect()
	_, tableMenuY, _, tableMenuHeight := table.Menu.GetRect()
	_, _, _, tableFilterHeight := table.Filter.GetRect()
	_, _, _, tablePaginationHeight := table.Pagination.GetRect()

	sidebarWidth := (tableInnerWidth / 4)
	sidebarHeight := tableHeight + tableMenuHeight + tableFilterHeight + tablePaginationHeight + 1

	table.Sidebar.SetRect(tableX+tableInnerWidth-sidebarWidth, tableMenuY, sidebarWidth, sidebarHeight)
}
