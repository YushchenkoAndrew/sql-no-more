package components

import (
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/models"
)

type ResultsTableFilter struct {
	*tview.Flex
	Input         *tview.InputField
	Label         *tview.TextView
	currentFilter string
	subscribers   []chan models.StateChange
	// accept says whether a WHERE clause may be used, and tells the person why
	// when it may not. The table sets it. It runs on the event loop.
	accept func(where string) bool
}

func NewResultsFilter() *ResultsTableFilter {
	recordsFilter := &ResultsTableFilter{
		Flex:  tview.NewFlex(),
		Input: tview.NewInputField(),
		Label: tview.NewTextView(),
	}
	recordsFilter.SetBorder(true)
	recordsFilter.SetDirection(tview.FlexRowCSS)
	recordsFilter.SetTitleAlign(tview.AlignLeft)
	recordsFilter.SetBorderPadding(0, 0, 1, 1)

	recordsFilter.Label.SetTextColor(app.Styles.TertiaryTextColor)
	recordsFilter.Label.SetText("WHERE")
	recordsFilter.Label.SetBorderPadding(0, 0, 0, 1)

	recordsFilter.Input.SetPlaceholder("Enter a WHERE clause to filter the results")
	recordsFilter.Input.SetPlaceholderStyle(tcell.StyleDefault.Foreground(app.Styles.PrimaryTextColor).Background(tview.Styles.PrimitiveBackgroundColor))
	recordsFilter.Input.SetFieldBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	recordsFilter.Input.SetFieldTextColor(app.Styles.PrimaryTextColor)
	recordsFilter.Input.SetDoneFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyEnter:
			if recordsFilter.Input.GetText() != "" {
				where := "WHERE " + recordsFilter.Input.GetText()
				// A refused filter is not kept: the count, the export and the
				// profile read the current filter too.
				if recordsFilter.accept != nil && !recordsFilter.accept(where) {
					return
				}
				recordsFilter.currentFilter = where
				recordsFilter.Publish(where)
			}
		case tcell.KeyEscape:
			if recordsFilter.Input.GetText() == "" {
				recordsFilter.currentFilter = ""
				recordsFilter.Input.SetText("")
			}

			recordsFilter.Publish("")

		}
	})
	recordsFilter.Input.SetAutocompleteStyles(app.Styles.PrimitiveBackgroundColor, tcell.StyleDefault.Foreground(tview.Styles.PrimaryTextColor).Background(tview.Styles.PrimitiveBackgroundColor), tcell.StyleDefault.Foreground(tview.Styles.SecondaryTextColor).Background(tview.Styles.PrimitiveBackgroundColor))

	recordsFilter.AddItem(recordsFilter.Label, 6, 0, false)
	recordsFilter.AddItem(recordsFilter.Input, 0, 1, false)

	return recordsFilter
}

func (filter *ResultsTableFilter) Subscribe() chan models.StateChange {
	subscriber := make(chan models.StateChange)
	filter.subscribers = append(filter.subscribers, subscriber)
	return subscriber
}

func (filter *ResultsTableFilter) Publish(message string) {
	for _, sub := range filter.subscribers {
		sub <- models.StateChange{
			Key:   eventResultsTableFiltering,
			Value: message,
		}
	}
}

func (filter *ResultsTableFilter) GetCurrentFilter() string {
	return filter.currentFilter
}

func (filter *ResultsTableFilter) SetCurrentFilterUnsafe(whereClause string) {
	trimmed := strings.TrimSpace(whereClause)
	if trimmed == "" {
		filter.currentFilter = ""
		filter.Input.SetText("")
		return
	}

	if strings.HasPrefix(strings.ToUpper(trimmed), "WHERE ") {
		filter.currentFilter = trimmed
		filter.Input.SetText(strings.TrimSpace(trimmed[6:]))
		return
	}

	filter.currentFilter = "WHERE " + trimmed
	filter.Input.SetText(trimmed)
}

// Function to blur
func (filter *ResultsTableFilter) RemoveHighlight() {
	filter.SetBorderColor(quietBorder(app.Styles.InverseTextColor, false))
	filter.Label.SetTextColor(app.Styles.InverseTextColor)
	filter.Input.SetPlaceholderTextColor(app.Styles.InverseTextColor)
	filter.Input.SetFieldTextColor(app.Styles.InverseTextColor)
}

func (filter *ResultsTableFilter) RemoveLocalHighlight() {
	filter.SetBorderColor(quietBorder(app.Styles.InverseTextColor, false))
	filter.Label.SetTextColor(app.Styles.TertiaryTextColor)
	filter.Input.SetPlaceholderTextColor(app.Styles.InverseTextColor)
	filter.Input.SetFieldTextColor(app.Styles.InverseTextColor)
}

func (filter *ResultsTableFilter) Highlight() {
	filter.SetBorderColor(quietBorder(app.Styles.InverseTextColor, false))
	filter.Label.SetTextColor(app.Styles.TertiaryTextColor)
	filter.Input.SetPlaceholderTextColor(app.Styles.InverseTextColor)
	filter.Input.SetFieldTextColor(app.Styles.PrimaryTextColor)
}

func (filter *ResultsTableFilter) HighlightLocal() {
	filter.SetBorderColor(quietBorder(app.Styles.ActiveBorderColor, true))
	filter.Label.SetTextColor(app.Styles.TertiaryTextColor)
	filter.Input.SetPlaceholderTextColor(app.Styles.InverseTextColor)
	filter.Input.SetFieldTextColor(app.Styles.PrimaryTextColor)
}
