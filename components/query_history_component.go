package components

import (
	"sort"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/internal/history"
	"github.com/jorgerojas26/lazysql/lib"
	"github.com/jorgerojas26/lazysql/models"
)

// historyQueryColumn is the column of the query in the table of the history.
const historyQueryColumn = 4

// QueryHistoryState holds the state for the QueryHistoryComponent.
type QueryHistoryState struct {
	isFiltering bool
}

// QueryHistoryComponent is a component that displays query history.
type QueryHistoryComponent struct {
	*tview.Flex
	state                *QueryHistoryState
	table                *tview.Table
	filterInput          *tview.InputField
	originalHistory      []models.QueryHistoryItem
	displayedHistory     []models.QueryHistoryItem
	onQuerySelected      func(query string)
	onSave               func()
	connectionIdentifier string
}

// NewQueryHistoryComponent creates a new QueryHistoryComponent.
func NewQueryHistoryComponent(connectionIdentifier string, onSelect func(query string), onSave func()) *QueryHistoryComponent {
	state := &QueryHistoryState{
		isFiltering: false,
	}

	qhc := &QueryHistoryComponent{
		state:                state,
		onQuerySelected:      onSelect,
		onSave:               onSave,
		connectionIdentifier: connectionIdentifier,
	}

	qhc.filterInput = tview.NewInputField().
		SetLabel("Search: ").
		SetFieldWidth(30).SetFieldStyle(
		tcell.StyleDefault.
			Background(app.Styles.SecondaryTextColor).
			Foreground(app.Styles.ContrastSecondaryTextColor),
	)

	qhc.filterInput.SetBorderPadding(1, 0, 1, 0)

	qhc.table = tview.NewTable().
		SetBorders(true).
		SetSelectable(true, false).
		SetFixed(1, 0)

	qhc.table.SetSelectedStyle(tcell.StyleDefault.Background(app.Styles.SecondaryTextColor).Foreground(tview.Styles.ContrastSecondaryTextColor))
	qhc.table.SetBorderColor(app.Styles.ActiveBorderColor)
	qhc.table.SetTitle(" Query History (Newest First) ")

	layout := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(qhc.filterInput, 2, 0, false).
		AddItem(qhc.table, 0, 1, true)

	qhc.Flex = layout

	layout.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		command := app.Keymaps.Group(app.QueryHistoryGroup).Resolve(event)

		switch command {
		case commands.Save:
			if !qhc.GetIsFiltering() {
				qhc.showSaveQueryModal()
				return nil
			}
			return event
		case commands.Search:
			qhc.SetIsFiltering(true)
			app.App.SetFocus(qhc.filterInput)
			return nil
		case commands.Copy:
			row, _ := qhc.table.GetSelection()
			if row < 1 || row-1 >= len(qhc.displayedHistory) {
				return event
			}

			queryStr := qhc.displayedHistory[row-1].QueryText

			clipboard := lib.NewClipboard()

			err := clipboard.Write(queryStr)
			if err != nil {
				logger.Info("Error copying query", map[string]any{"error": err.Error()})
				return event
			}
			return nil
		}

		return event
	})

	qhc.filterInput.SetChangedFunc(func(text string) {
		qhc.filterTable(text)
	})

	qhc.filterInput.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEnter || key == tcell.KeyEscape {
			qhc.SetIsFiltering(false)
			App.SetFocus(qhc.table)
		}
	})

	qhc.table.SetSelectedFunc(func(row int, _ int) {
		if row > 0 && row-1 < len(qhc.displayedHistory) {
			selectedQuery := qhc.displayedHistory[row-1].QueryText
			if qhc.onQuerySelected != nil {
				qhc.onQuerySelected(selectedQuery)
			}
		}
	})

	return qhc
}

func (qhc *QueryHistoryComponent) showSaveQueryModal() {
	row, _ := qhc.table.GetSelection()
	if row > 0 && row-1 < len(qhc.displayedHistory) {
		selectedQuery := qhc.displayedHistory[row-1].QueryText

		if selectedQuery != "" {
			saveModal := NewSaveQueryModal(qhc.connectionIdentifier, selectedQuery, func() {
				mainPages.RemovePage(pageNameSaveQuery)
				if qhc.onSave != nil {
					qhc.onSave()
				}
			})
			mainPages.AddPage(pageNameSaveQuery, saveModal, true, true)
			App.SetFocus(saveModal.form.GetFormItem(0))
		}
	}
}

func (qhc *QueryHistoryComponent) populateTable(items []models.QueryHistoryItem) {
	qhc.table.Clear()
	qhc.displayedHistory = make([]models.QueryHistoryItem, len(items))
	copy(qhc.displayedHistory, items)

	sort.SliceStable(qhc.displayedHistory, func(i, j int) bool {
		return qhc.displayedHistory[i].Timestamp.After(qhc.displayedHistory[j].Timestamp)
	})

	// The query is the last column and takes what the others leave.
	headers := []string{" ", "When", "Took", "Rows", "Query"}
	for c, header := range headers {
		expansion := 0
		if c == historyQueryColumn {
			expansion = 1
		}

		qhc.table.SetCell(0, c, tview.NewTableCell(header).
			SetSelectable(false).
			SetTextColor(app.Styles.TertiaryTextColor).
			SetAlign(tview.AlignCenter).SetExpansion(expansion))
	}

	for r, item := range qhc.displayedHistory {
		mark, markColor := historyMark(item)

		qhc.table.SetCell(r+1, 0, tview.NewTableCell(mark).SetTextColor(markColor))
		qhc.table.SetCell(r+1, 1, tview.NewTableCell(item.Timestamp.Local().Format("2006-01-02 15:04:05")).SetMaxWidth(20))
		qhc.table.SetCell(r+1, 2, tview.NewTableCell(historyDuration(item)).SetAlign(tview.AlignRight))
		qhc.table.SetCell(r+1, 3, tview.NewTableCell(historyRows(item)).SetAlign(tview.AlignRight))

		queryCell := tview.NewTableCell(escapeText(historyQueryLine(item.QueryText))).SetExpansion(1)
		queryCell.SetReference(item.QueryText)
		qhc.table.SetCell(r+1, historyQueryColumn, queryCell)
	}

	if len(qhc.displayedHistory) > 0 {
		qhc.table.Select(1, 0)
	}
}

func (qhc *QueryHistoryComponent) filterTable(filterText string) {
	qhc.populateTable(filterHistory(qhc.originalHistory, filterText))
}

// GetPrimitive returns the primitive for this component.
func (qhc *QueryHistoryComponent) GetPrimitive() tview.Primitive {
	return qhc.Flex
}

// SetIsFiltering sets the filtering state of the component.
func (qhc *QueryHistoryComponent) SetIsFiltering(filtering bool) {
	qhc.state.isFiltering = filtering
	if filtering {
		qhc.table.SetTitle(" Query History (Filtered · ! shows the failed) ")
	} else {
		qhc.table.SetTitle(" Query History (Newest First) ")
	}
}

func (qhc *QueryHistoryComponent) LoadHistory(connectionIdentifier string) {
	historyFilePath, err := history.GetHistoryFilePath(connectionIdentifier)
	if err != nil {
		logger.Error("Failed to get history file path", map[string]any{"error": err, "connection": connectionIdentifier})
		return
	}

	historyLimit := app.App.Config().MaxQueryHistoryPerConnection
	if historyLimit <= 0 {
		historyLimit = 100
	}

	historyItems, err := history.ReadHistory(historyFilePath, historyLimit)
	if err != nil {
		logger.Error("Failed to read query history", map[string]any{"error": err, "path": historyFilePath})
		// Show empty history on error, or an error message to the user.
		// For now, proceed with empty items.
		historyItems = []models.QueryHistoryItem{}
	}
	qhc.originalHistory = historyItems
	qhc.populateTable(historyItems)
	App.ForceDraw()
}

// GetIsFiltering returns the filtering state of the component.
func (qhc *QueryHistoryComponent) GetIsFiltering() bool {
	return qhc.state.isFiltering
}
