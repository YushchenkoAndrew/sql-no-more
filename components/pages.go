package components

import (
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/lib"
)

var (
	mainPages *tview.Pages
	// quitConfirmationModal holds the currently visible quit dialog, if any, so
	// its focus can be re-asserted after an async callback steals it.
	quitConfirmationModal *ConfirmationModal
)

// quit leaves the program at once. Stop waits for the running tasks, which may
// be waiting for the event loop, so it must not run on it.
func quit() {
	// What is open is kept first, on the event loop where it can be read.
	if beforeQuit != nil {
		beforeQuit()
	}

	go app.App.Stop()
}

// beforeQuit is what runs before the program is left by quit (on the event
// loop). The home page sets it when the session is kept.
var beforeQuit func()

func closeQuitConfirmation() {
	if mainPages != nil {
		mainPages.RemovePage(pageNameConfirmation)
	}
	quitConfirmationModal = nil
}

// quitConfirmationVisible reports whether the quit dialog is currently shown.
// Async completion callbacks use it to avoid moving focus away from the dialog.
func quitConfirmationVisible() bool {
	return mainPages != nil && mainPages.HasPage(pageNameConfirmation)
}

// keepQuitConfirmationFocused re-asserts focus on the quit dialog when it is
// visible. Async completion callbacks that call SetFocus (table loads, filter
// changes, etc.) must call this last so they cannot strand the modal on-screen
// but unfocused, which would make it impossible to dismiss.
func keepQuitConfirmationFocused() {
	if quitConfirmationVisible() && quitConfirmationModal != nil {
		app.App.SetFocus(quitConfirmationModal)
	}
}

func showThemePicker() {
	if mainPages == nil {
		return
	}
	if mainPages.HasPage(pageNameThemePicker) {
		mainPages.ShowPage(pageNameThemePicker).SendToFront(pageNameThemePicker)
		_, picker := mainPages.GetFrontPage()
		app.App.SetFocus(picker)
		return
	}

	picker := NewThemePicker(func() {
		mainPages.RemovePage(pageNameThemePicker)
	})
	mainPages.AddPage(pageNameThemePicker, picker, true, true)
	app.App.SetFocus(picker.list)
}

func MainPages() *tview.Pages {
	mainPages = tview.NewPages()
	mainPages.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	mainPages.AddPage(pageNameConnections, NewConnectionPages().Grid, true, true)

	// Show global dialogs from application-level shortcuts. Ctrl-C and the
	// interrupt signal leave without asking.
	app.App.SetOnThemePickerRequest(showThemePicker)

	// The terminal library does not know the wheel to the side; the terminal
	// layer picks it up and it is handled here.
	app.App.OnSidewaysWheel = scrollSidewaysFront
	lib.TerminalCopy = app.App.CopyToTerminal

	return mainPages
}
