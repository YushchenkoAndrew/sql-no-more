package components

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
)

// focusKind tells what kind of widget currently owns the keyboard.
//
// Containers such as Home sit in front of the focused widget in tview's event
// chain, so they must know whether a key is a command or text that is being
// typed. Asking the focused widget is always right; a boolean that somebody
// has to remember to flip on every focus change goes stale.
type focusKind int

const (
	// focusPlain is a list, tree or table: keys are commands.
	focusPlain focusKind = iota
	// focusInput is a text field: printable keys are typed text.
	focusInput
	// focusEditor is the SQL editor, which has its own key handling.
	focusEditor
	// focusModal is a prompt or popup that takes every key while it is open (see
	// keyboardOwner): no command of the home page or of the tabs is for it.
	focusModal
)

// A keyboardOwner is a prompt or a popup that owns the keyboard while it is open:
// every key is for it, the printable ones as text, and a command of the home page
// (q to quit, [ ] for the tabs, Ctrl-H to the tree...) never is. A widget that
// holds text fields of its own cannot be told from a list or a table by its type,
// so it says so itself.
type keyboardOwner interface {
	OwnsKeyboard() bool
}

// currentFocusKind looks at the focused widget. The sidebar fields are text
// areas that stay focused while they are only browsed, so they count as text
// only while sidebarEditing says a field is being edited.
func currentFocusKind(sidebarEditing bool) focusKind {
	focus := app.App.GetFocus()

	if owner, ok := focus.(keyboardOwner); ok && owner.OwnsKeyboard() {
		return focusModal
	}

	switch focus.(type) {
	case *SQLEditor:
		return focusEditor
	case *tview.InputField:
		return focusInput
	case *tview.TextArea:
		if sidebarEditing {
			return focusInput
		}
	}

	return focusPlain
}

// focusKind is currentFocusKind for the table that is on screen.
func (home *Home) focusKind() focusKind {
	editing := false
	if tab := home.TabbedPane.GetCurrentTab(); tab != nil {
		if table, ok := tab.Content.(*ResultsTable); ok && table.Sidebar != nil {
			editing = table.Sidebar.IsEditing()
		}
	}

	return currentFocusKind(editing)
}

// isTextEntryFocused reports whether a text field or the SQL editor has focus.
func (home *Home) isTextEntryFocused() bool {
	return home.focusKind() != focusPlain
}

// editorInCommandMode reports whether the SQL editor has focus in Normal mode
// with no command half typed. A key that Vim has no use for may then be a
// command of the app.
func editorInCommandMode() bool {
	editor, ok := app.App.GetFocus().(*SQLEditor)
	return ok && editor.vimMode == VimModeNormal && editor.ed.Pending() == ""
}

// homeAllowsWhileTyping reports whether a Home command may still run while a
// widget takes text. Printable keys and the keys of text editing never may.
func homeAllowsWhileTyping(kind focusKind, command commands.Command, event *tcell.EventKey) bool {
	// A modal owns every key.
	if kind == focusModal {
		return false
	}

	editor, inEditor := app.App.GetFocus().(*SQLEditor)
	inEditor = inEditor && kind == focusEditor

	switch command {
	case commands.Save, commands.SwitchToEditorView, commands.NewEditor, commands.SearchGlobal, commands.ToggleQueryHistory, commands.OpenTransaction, commands.OpenObjects, commands.ZoomPane:
	case commands.MoveLeft:
		// Pane navigation from the editor works in every mode with keys that
		// are not text. Ctrl-K, Ctrl-L and Ctrl-J stay with the editor: Ctrl-K
		// is its completion key and Ctrl-J is what some terminals send for
		// Ctrl-Enter, which runs the query.
		if !inEditor || event.Key() == tcell.KeyRune {
			return false
		}

		// Most terminals send Ctrl-Backspace as the byte of Ctrl-H. While
		// typing it deletes a word, so it must not move to the tree.
		if event.Key() == tcell.KeyCtrlH && editor.vimMode == VimModeInsert {
			return false
		}
	case commands.HelpPopup:
		// ? is only a command where it is not text.
		if !inEditor || editor.vimMode == VimModeInsert {
			return false
		}
	default:
		return false
	}

	// Ctrl-/ comments a line in the editor. Terminals send it as Ctrl-_.
	if kind == focusEditor && event.Key() == tcell.KeyCtrlUnderscore {
		return false
	}

	return true
}
