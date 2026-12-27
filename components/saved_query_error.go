package components

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
)

// showSavedQueryError says why something with the saved queries did not work,
// and gives the focus back when it is closed. The errors of internal/saved name
// the file and the query; neither holds a password or a connection URL.
func showSavedQueryError(message string) {
	previous := app.App.GetFocus()

	modal := tview.NewModal()
	modal.SetText(tview.Escape(message))
	modal.AddButtons([]string{"OK"})
	modal.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	modal.SetBorderStyle(tcell.StyleDefault.Background(app.Styles.PrimitiveBackgroundColor))
	modal.SetButtonActivatedStyle(tcell.StyleDefault.
		Background(app.Styles.InverseTextColor).
		Foreground(app.Styles.ContrastSecondaryTextColor))
	modal.SetTextColor(app.Styles.PrimaryTextColor)
	modal.SetDoneFunc(func(int, string) {
		mainPages.RemovePage(pageNameSavedQueryError)
		if previous != nil {
			app.App.SetFocus(previous)
		}
	})

	mainPages.AddPage(pageNameSavedQueryError, modal, true, true)
	app.App.SetFocus(modal)
}
