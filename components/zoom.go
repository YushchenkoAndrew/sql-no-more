package components

import (
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
)

// Heights of the SQL editor in a tab: the usual one, in rows.
const editorHeight = 14

// layoutLargePopup puts a view in the middle of the screen with a margin of a
// few cells (about 94% of the width and 92% of the height), or over the whole
// screen when full is true.
func layoutLargePopup(flex *tview.Flex, view tview.Primitive, full bool) {
	flex.Clear()

	if full {
		flex.AddItem(view, 0, 1, true)

		return
	}

	flex.SetDirection(tview.FlexColumn).
		AddItem(nil, 0, 1, false).
		AddItem(tview.NewFlex().SetDirection(tview.FlexRow).
			AddItem(nil, 0, 1, false).
			AddItem(view, 0, 24, true).
			AddItem(nil, 0, 1, false), 0, 30, true).
		AddItem(nil, 0, 1, false)
}

// zoomSplit gives the whole tab to one half of an editor tab: the editor, or
// the results.
func (table *ResultsTable) zoomSplit(editor bool) {
	if table.Editor == nil || table.EditorPages == nil || table.Wrapper == nil {
		return
	}

	if editor {
		table.Wrapper.ResizeItem(table.Editor, 0, 1)
		table.Wrapper.ResizeItem(table.EditorPages, 0, 0)

		return
	}

	table.Wrapper.ResizeItem(table.Editor, 0, 0)
	table.Wrapper.ResizeItem(table.EditorPages, 0, 1)
}

// unzoomSplit gives the editor tab its usual layout back.
func (table *ResultsTable) unzoomSplit() {
	if table.Editor == nil || table.EditorPages == nil || table.Wrapper == nil {
		return
	}

	table.Wrapper.ResizeItem(table.Editor, editorHeight, 0)
	table.Wrapper.ResizeItem(table.EditorPages, 0, 1)
}

// layoutMainContent lays out the tree and the tabs the way they are when
// nothing is zoomed.
func (home *Home) layoutMainContent() {
	home.MainContent.Clear()

	if home.leftWrapperVisible {
		home.MainContent.AddItem(home.LeftWrapper, home.treeWidth, 1, false)
	}

	home.MainContent.AddItem(home.RightWrapper, 0, 5, false)
}

// toggleZoom makes the window that has the keyboard fill the screen, or puts
// everything back when one is zoomed already. The tree takes the whole width
// when it is the window. For the tabs, the tree is hidden and, in an editor tab,
// the editor or the results (whichever has the keyboard) takes the whole tab.
func (home *Home) toggleZoom() {
	if home.zoomed {
		home.unzoom()

		return
	}

	focus := app.App.GetFocus()
	home.zoomed = true
	home.zoomedLeft = home.FocusedWrapper == focusedWrapperLeft

	home.MainContent.Clear()

	if home.FocusedWrapper == focusedWrapperLeft {
		home.MainContent.AddItem(home.LeftWrapper, 0, 1, true)
	} else {
		home.MainContent.AddItem(home.RightWrapper, 0, 1, true)

		if tab := home.TabbedPane.GetCurrentTab(); tab != nil {
			if table, ok := tab.Content.(*ResultsTable); ok && table.Editor != nil {
				_, inEditor := focus.(*SQLEditor)
				table.zoomSplit(inEditor)

				home.zoomedTab = tab
			}
		}
	}

	if focus != nil {
		app.App.SetFocus(focus)
	}

	app.App.ForceDraw()
}

// unzoom puts the tree, the tabs and the editor back as they were.
func (home *Home) unzoom() {
	if !home.zoomed {
		return
	}

	focus := app.App.GetFocus()
	home.zoomed = false

	if home.zoomedTab != nil {
		if table, ok := home.zoomedTab.Content.(*ResultsTable); ok {
			table.unzoomSplit()
		}

		home.zoomedTab = nil
	}

	home.layoutMainContent()

	if focus != nil {
		app.App.SetFocus(focus)
	}

	app.App.ForceDraw()
}
