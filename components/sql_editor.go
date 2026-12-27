package components

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
	"github.com/jorgerojas26/lazysql/internal/telemetry"
	"github.com/jorgerojas26/lazysql/internal/vimedit"
	"github.com/jorgerojas26/lazysql/lib"
	"github.com/jorgerojas26/lazysql/models"
)

const (
	// editorTabWidth is both the width of an indent and what a literal tab
	// character takes on screen. Tab inserts that many spaces.
	editorTabWidth = 2
	// editorPopupRows is how many completions the popup shows at most.
	editorPopupRows = 10
	// editorClipboardDelay batches a burst of yanks into one clipboard write.
	editorClipboardDelay = 120 * time.Millisecond
)

// ---------------------------------------------------------------------------
// Vim mode
// ---------------------------------------------------------------------------

// VimMode represents the current editor mode.
type VimMode int

const (
	VimModeInsert VimMode = iota
	VimModeNormal
	VimModeVisual
	VimModeVisualLine
)

func (m VimMode) String() string {
	switch m {
	case VimModeInsert:
		return "-- INSERT --"
	case VimModeNormal:
		return "-- NORMAL --"
	case VimModeVisual:
		return "-- VISUAL --"
	case VimModeVisualLine:
		return "-- VISUAL LINE --"
	default:
		return ""
	}
}

// label is the short name shown in the status bar badge.
func (m VimMode) label() string {
	return strings.Trim(m.String(), "- ")
}

func vimModeOf(mode vimedit.Mode) VimMode {
	switch mode {
	case vimedit.Normal:
		return VimModeNormal
	case vimedit.Visual:
		return VimModeVisual
	case vimedit.VisualLine:
		return VimModeVisualLine
	default:
		return VimModeInsert
	}
}

// ---------------------------------------------------------------------------
// SQLEditor
// ---------------------------------------------------------------------------

// SQLEditorState holds focus state.
type SQLEditorState struct {
	isFocused bool
}

// SQLEditor is a custom multi-line SQL editor with syntax highlighting,
// vim keybindings, and autocomplete.
//
// It is a thin view: every text and cursor operation lives in the vimedit
// engine, which is plain Go with no terminal in it. The view only translates
// key events, draws the result, and runs the autocomplete popup.
type SQLEditor struct {
	*tview.Box

	// --- text buffer and vim engine ---
	ed      *vimedit.Editor
	vimMode VimMode // mirrors ed.Mode() after every key

	// --- the command line (":") ---
	// onEffect carries out what a command asks of the results (sort, search,
	// export); it returns why it could not, or "". notice is what the last
	// command said, shown in the status bar until the next key.
	onEffect    func(effect vimedit.Effect) string
	notice      string
	noticeError bool

	// --- scroll ---
	ox, oy int // display column offset, line offset
	// sideways is set while the view is moved by the touchpad: the view stays
	// where it was put until the next key.
	sideways bool

	// --- keys that can follow a half typed command ---
	whichKeyFor   string
	whichKeyAt    time.Time
	whichKeyTimer *time.Timer

	// --- syntax highlighting, cached per buffer revision ---
	hlValid  bool
	hlRev    int
	hlFg     tcell.Color
	hlBg     tcell.Color
	hlStyles []tcell.Style // one per rune of the whole text
	hlStarts []int         // rune offset of every line

	// --- system clipboard mirror for yanks ---
	clipMu    sync.Mutex
	clipText  string
	clipTimer *time.Timer

	// typedAt is when a key was last typed in Insert mode (see editor_mouse.go).
	typedAt time.Time
	// popup is where the suggestions were last drawn, for clicks on them.
	popup popupArea

	// --- autocomplete ---
	// dialect is the SQL of the connection: it decides what a string or a
	// comment is, in the statement around the cursor and in the highlighting.
	dialect     sqlstmt.Dialect
	completer   *Autocompleter
	acItems     []CompletionItem
	acSelected  int
	acOffset    int // scroll offset — index of first visible item
	acPrefix    string
	acTableHint string
	acWaiting   string // table whose columns are being loaded for the popup
	acVisible   bool

	// --- what the tab of the editor shows (see editor_state.go) ---
	tracker *textTracker

	// --- existing API fields ---
	state         *SQLEditorState
	subscribersMu sync.RWMutex
	subscribers   []chan models.StateChange
	ConnectionURL string
	cancelQuery   func() bool
	loadColumns   func(table string)
	onLeave       func()
}

// NewSQLEditor creates a new SQL editor.
func NewSQLEditor(connectionURL string) *SQLEditor {
	e := &SQLEditor{
		Box:       tview.NewBox(),
		ed:        vimedit.New(),
		tracker:   newTextTracker(),
		vimMode:   VimModeInsert,
		completer: NewAutocompleter(),
		state: &SQLEditorState{
			isFocused: false,
		},
		subscribers:   nil,
		ConnectionURL: connectionURL,
	}

	e.SetBorder(true)
	e.SetTitle(" [^k] Query ")
	e.SetTitleAlign(tview.AlignLeft)
	e.SetBorderColor(app.Styles.InverseTextColor)
	e.SetTitleColor(app.Styles.InverseTextColor)

	e.ed.SetIndent(strings.Repeat(" ", editorTabWidth))
	e.ed.SetAutoCase(upperCaseKeyword)
	e.ed.SetYankHook(e.mirrorToClipboard)

	return e
}

// ---------------------------------------------------------------------------
// Public API (compatible with old tview.TextArea wrapper)
// ---------------------------------------------------------------------------

// GetText returns the full editor content.
func (e *SQLEditor) GetText() string {
	return e.ed.Text()
}

// SetText replaces the editor content. With setCursor the cursor moves to the
// end of the text, otherwise to the start.
func (e *SQLEditor) SetText(text string, setCursor bool) {
	e.ed.SetText(text, setCursor)
	e.markClean()
	e.ox, e.oy = 0, 0
	e.hideAutocomplete()
	e.syncMode()
}

// Subscribe returns a channel for state change events.
func (e *SQLEditor) Subscribe() chan models.StateChange {
	subscriber := make(chan models.StateChange, 5)

	e.subscribersMu.Lock()
	e.subscribers = append(e.subscribers, subscriber)
	e.subscribersMu.Unlock()

	return subscriber
}

// Publish sends a state change event to all subscribers.
func (e *SQLEditor) Publish(key string, message string) {
	e.subscribersMu.RLock()
	defer e.subscribersMu.RUnlock()

	for _, sub := range e.subscribers {
		select {
		case sub <- models.StateChange{Key: key, Value: message}:
		default:
			// Drop if subscriber is slow
		}
	}
}

// GetIsFocused returns whether the editor is focused.
func (e *SQLEditor) GetIsFocused() bool {
	return e.state.isFocused
}

// SetIsFocused sets the focus state.
func (e *SQLEditor) SetIsFocused(isFocused bool) {
	e.state.isFocused = isFocused
}

// Focus overrides tview.Box.Focus to track focus state.
func (e *SQLEditor) Focus(delegate func(p tview.Primitive)) {
	e.Box.Focus(delegate)
	e.state.isFocused = true
}

// Blur overrides tview.Box.Blur to track focus state.
func (e *SQLEditor) Blur() {
	e.Box.Blur()
	e.state.isFocused = false
	e.hideAutocomplete()
}

// Highlight sets the border/foreground color to active.
func (e *SQLEditor) Highlight() {
	e.SetBorderColor(app.Styles.ActiveBorderColor)
	e.SetTitleColor(app.Styles.ActiveBorderColor)
}

// SetBlur sets the border/foreground color to inactive.
func (e *SQLEditor) SetBlur() {
	e.SetBorderColor(app.Styles.InverseTextColor)
	e.SetTitleColor(app.Styles.InverseTextColor)
}

// SetTables passes table names to the autocompleter.
func (e *SQLEditor) SetTables(tables []string) {
	e.completer.SetTables(tables)
}

// SetColumns passes column names for a table to the autocompleter. When the
// popup was waiting for exactly these columns, refreshing it here makes them
// available without another keypress.
func (e *SQLEditor) SetColumns(table string, columns []string) {
	e.completer.SetColumns(table, columns)
	if e.acWaiting != "" && strings.EqualFold(e.acWaiting, table) && e.completer.HasColumns(e.acWaiting) {
		e.acWaiting = ""
		if e.ed.Mode() == vimedit.Insert {
			e.triggerAutocomplete(false)
		}
	}
}

// SetDialect tells the editor which SQL it holds. The highlighting is worked
// out again, because the same text can read differently in another dialect.
func (e *SQLEditor) SetDialect(dialect sqlstmt.Dialect) {
	if e.dialect != dialect {
		e.dialect = dialect
		e.hlValid = false
	}
}

// SetColumnCompletionLoader installs the callback used when completion is
// requested for a known table whose columns are not cached yet.
func (e *SQLEditor) SetColumnCompletionLoader(load func(table string)) {
	e.loadColumns = load
}

// SetQueryCancelFunc installs the contextual Escape action used while an
// interactive result query is active. Returning true consumes Escape; false
// preserves the editor's normal vim/focus behavior.
func (e *SQLEditor) SetQueryCancelFunc(cancel func() bool) {
	e.cancelQuery = cancel
}

// SetOnLeave installs the function that runs when Escape is pressed in Normal
// mode and the editor should give up focus. It runs inside the key event, so
// focus has already moved when the next key arrives. Without it the editor
// publishes eventSQLEditorEscape instead.
func (e *SQLEditor) SetOnLeave(leave func()) {
	e.onLeave = leave
}

// SetOnEffect installs the function that carries out the commands of the
// command line that are about the results: sorting, searching and exporting.
func (e *SQLEditor) SetOnEffect(carryOut func(effect vimedit.Effect) string) {
	e.onEffect = carryOut
}

// commandHelp is what :help says: the commands, in one line.
const commandHelp = ":N  :/pattern  :[range]s/pat/rep/[gi]  :[range]sort[!] [inu]  :[range]normal keys  :[range]run  :rsort col [desc]  :rsearch text  :export [path]  :q"

// carryOutCommandResult shows what the command line said and does what it asked.
func (e *SQLEditor) carryOutCommandResult(res vimedit.Result) {
	switch {
	case res.Error != "":
		e.notice, e.noticeError = res.Error, true
	case res.Message != "":
		e.notice, e.noticeError = res.Message, false
	}

	for _, effect := range res.Effects {
		switch effect.Kind {
		case vimedit.EffectRun:
			// The same way as Ctrl-R: the write guard, the transaction and the
			// parameters all see the query.
			e.Publish(eventSQLEditorQuery, effect.Text)
		case vimedit.EffectLeave:
			e.leave()
		case vimedit.EffectHelp:
			e.notice, e.noticeError = commandHelp, false
		default:
			if e.onEffect == nil {
				e.notice, e.noticeError = "There are no results here to do that with", true

				continue
			}

			if problem := e.onEffect(effect); problem != "" {
				e.notice, e.noticeError = problem, true
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Input handling
// ---------------------------------------------------------------------------

// InputHandler returns the event handler for this widget.
func (e *SQLEditor) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	return func(event *tcell.EventKey, _ func(p tview.Primitive)) {
		e.handleKey(event)
	}
}

// PasteHandler inserts bracketed paste text in one piece. Typing it key by key
// would auto-indent every line and pop the autocomplete up.
func (e *SQLEditor) PasteHandler() func(text string, setFocus func(p tview.Primitive)) {
	return func(text string, _ func(p tview.Primitive)) {
		e.ed.Paste(text)
		e.hideAutocomplete()
		e.syncMode()
	}
}

// run sends a query to be run.
func (e *SQLEditor) run(query string) {
	e.markRunStarted()
	e.Publish(eventSQLEditorQuery, query)
	// Running a query ends the typing: back to Normal mode.
	e.ed.EnterNormal()
	e.syncMode()
}

// pickStatement is the one statement to work on: the selected text, or the
// statement of the cursor. The status line says which it was when the editor
// holds more than that, and why there is none.
func (e *SQLEditor) pickStatement() (string, bool) {
	if selected, ok := e.ed.SelectionText(); ok {
		e.notice, e.noticeError = "Ran the selection", false
		return selected, strings.TrimSpace(selected) != ""
	}

	picked, found, err := sqlstmt.At(e.dialect, e.GetText(), e.ed.CursorOffset())
	switch {
	case err != nil:
		e.notice, e.noticeError = err.Error(), true
		return "", false
	case !found:
		return "", false
	case picked.Of > 1:
		e.notice, e.noticeError = fmt.Sprintf("Ran statement %d of %d", picked.Number, picked.Of), false
	default:
		e.notice = ""
	}

	return picked.Text, true
}

// handleKey is the whole key pipeline. Everything happens synchronously, so
// the state a key sees is always the state the previous key left behind.
func (e *SQLEditor) handleKey(event *tcell.EventKey) {
	mode := e.ed.Mode()

	// A key brings the view back to the cursor.
	e.sideways = false
	if mode == vimedit.Insert {
		e.typedAt = time.Now()
	}
	defer e.armWhichKey()

	// A terminal reports Escape followed quickly by a key as Alt+key. In
	// Insert and Visual mode that is "leave the mode, then press the key".
	if event.Key() == tcell.KeyRune && event.Modifiers()&tcell.ModAlt != 0 {
		if mode == vimedit.Normal {
			return
		}
		e.handleKey(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
		e.handleKey(tcell.NewEventKey(tcell.KeyRune, event.Rune(), event.Modifiers()&^tcell.ModAlt))
		return
	}

	cmd := app.Keymaps.Group(app.EditorGroup).Resolve(event)

	// Ctrl-Enter and Alt-Enter run the query as well. Terminals that cannot
	// tell Ctrl-Enter from Enter only deliver Alt-Enter.
	if event.Key() == tcell.KeyEnter && event.Modifiers()&(tcell.ModCtrl|tcell.ModAlt) != 0 {
		cmd = commands.Execute
	}

	// Most terminals send a plain Enter for Ctrl-Enter. In Normal mode Enter
	// has no use of its own, so there it runs the query as well.
	if event.Key() == tcell.KeyEnter && mode == vimedit.Normal && e.ed.Pending() == "" && app.App.Config().EnterRunsQuery {
		cmd = commands.Execute
	}

	if (event.Key() == tcell.KeyEscape || cmd == commands.CancelQuery) && e.cancelQuery != nil && e.cancelQuery() {
		return
	}

	switch cmd {
	case commands.OpenInExternalEditor:
		e.openInExternalEditor()
		return
	case commands.Analyze:
		e.hideAutocomplete()
		// EXPLAIN is of one statement: the selection, or that of the cursor.
		if query, ok := e.pickStatement(); ok {
			e.Publish(eventSQLEditorAnalyze, query)
		}
		return
	case commands.ExecuteStatement:
		e.hideAutocomplete()
		if query, ok := e.pickStatement(); ok {
			e.run(query)
		}
		return
	case commands.Execute:
		e.hideAutocomplete()
		query := e.GetText()
		if selected, ok := e.ed.SelectionText(); ok {
			if strings.TrimSpace(selected) == "" {
				return
			}
			query = selected
			e.notice, e.noticeError = "Ran the selection", false
		} else {
			e.notice = ""
		}
		e.run(query)
		return
	}

	// Ctrl-K is the completion key: it takes the selected suggestion, or opens
	// the list when there is none yet.
	if event.Key() == tcell.KeyCtrlK {
		if mode != vimedit.Insert {
			return
		}

		if e.acVisible {
			e.acceptCompletion()
		} else {
			e.triggerAutocomplete(true)
		}
		return
	}

	if e.acVisible && mode == vimedit.Insert && e.handlePopupKey(event) {
		return
	}

	key, ok := toVimKey(event)
	if !ok {
		return
	}

	e.notice = ""

	res := e.ed.Handle(key)
	e.syncMode()
	e.carryOutCommandResult(res)

	if res.Leave {
		// Esc in Normal mode stays in the editor: it is a key that is pressed
		// out of habit, and the results are one Ctrl-J away. The option
		// EscLeavesEditor brings the old way back.
		e.hideAutocomplete()

		if app.App.Config().EscLeavesEditor {
			e.leave()
		}

		return
	}

	e.updateAutocomplete(event, res)
}

// handlePopupKey handles the keys that act on the open completion popup. It
// reports whether the key was used. Escape is not one of them: it closes the
// popup and still leaves Insert mode in the same key press.
func (e *SQLEditor) handlePopupKey(event *tcell.EventKey) bool {
	switch event.Key() {
	case tcell.KeyTab, tcell.KeyDown, tcell.KeyCtrlN:
		e.selectCompletion(1)
		return true
	case tcell.KeyBacktab, tcell.KeyUp, tcell.KeyCtrlP:
		e.selectCompletion(-1)
		return true
	case tcell.KeyEnter, tcell.KeyCtrlY:
		e.acceptCompletion()
		return true
	case tcell.KeyEscape:
		e.hideAutocomplete()
	}
	return false
}

// selectCompletion moves the selection of the popup and wraps around at both
// ends, so Tab can be pressed until the wanted item comes up.
func (e *SQLEditor) selectCompletion(delta int) {
	n := len(e.acItems)
	if n == 0 {
		return
	}

	e.acSelected = (e.acSelected + delta + n) % n
	e.scrollAutocomplete()
}

// leave gives focus away after Escape in Normal mode.
func (e *SQLEditor) leave() {
	if e.onLeave != nil {
		e.onLeave()
		return
	}
	e.Publish(eventSQLEditorEscape, "")
}

// AppendQuery adds a query after the text that is already there, separated by
// a blank line, and moves the cursor to its end. An empty editor just gets it.
func (e *SQLEditor) AppendQuery(query string) {
	text := strings.TrimRight(e.GetText(), " \t\n")
	if text != "" {
		query = text + "\n\n" + query
	}

	e.SetText(query, true)
	e.EnterNormalMode()
}

// EnterNormalMode puts the editor in Normal mode, which is how it opens when
// it is reached with a shortcut. Typing starts with i or a.
func (e *SQLEditor) EnterNormalMode() {
	e.ed.EnterNormal()
	e.hideAutocomplete()
	e.syncMode()
}

func (e *SQLEditor) syncMode() {
	e.vimMode = vimModeOf(e.ed.Mode())
}

func (e *SQLEditor) openInExternalEditor() {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		return
	}

	var newText string
	app.App.Suspend(func() {
		newText = openExternalEditor(e.GetText(), e.ConnectionURL)
	})
	if newText != e.GetText() {
		e.SetText(newText, true)
	}
}

// toVimKey translates a terminal key event into an engine key.
func toVimKey(event *tcell.EventKey) (vimedit.Key, bool) {
	ctrl := event.Modifiers()&tcell.ModCtrl != 0

	switch event.Key() {
	case tcell.KeyRune:
		if ctrl {
			return vimedit.CtrlKey(event.Rune()), true
		}
		return vimedit.RuneKey(event.Rune()), true
	case tcell.KeyEscape:
		return vimedit.Key{Code: vimedit.KeyEsc}, true
	case tcell.KeyEnter:
		return vimedit.Key{Code: vimedit.KeyEnter}, true
	case tcell.KeyTab:
		return vimedit.Key{Code: vimedit.KeyTab}, true
	case tcell.KeyBacktab:
		return vimedit.Key{Code: vimedit.KeyBacktab}, true
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		// Ctrl-Backspace and Alt-Backspace delete a word, like Ctrl-W of Vim.
		// A terminal that cannot tell Ctrl-Backspace apart sends the byte of
		// Ctrl-H (KeyBackspace) for it, where the Backspace key itself sends
		// 0x7f (KeyBackspace2).
		if event.Key() == tcell.KeyBackspace || event.Modifiers()&(tcell.ModCtrl|tcell.ModAlt) != 0 {
			return vimedit.CtrlKey('w'), true
		}
		return vimedit.Key{Code: vimedit.KeyBackspace}, true
	case tcell.KeyDelete:
		return vimedit.Key{Code: vimedit.KeyDelete}, true
	case tcell.KeyUp:
		return vimedit.Key{Code: vimedit.KeyUp, Ctrl: ctrl}, true
	case tcell.KeyDown:
		return vimedit.Key{Code: vimedit.KeyDown, Ctrl: ctrl}, true
	case tcell.KeyLeft:
		return vimedit.Key{Code: vimedit.KeyLeft, Ctrl: ctrl}, true
	case tcell.KeyRight:
		return vimedit.Key{Code: vimedit.KeyRight, Ctrl: ctrl}, true
	case tcell.KeyHome:
		return vimedit.Key{Code: vimedit.KeyHome}, true
	case tcell.KeyEnd:
		return vimedit.Key{Code: vimedit.KeyEnd}, true
	case tcell.KeyPgUp:
		return vimedit.Key{Code: vimedit.KeyPageUp}, true
	case tcell.KeyPgDn:
		return vimedit.Key{Code: vimedit.KeyPageDown}, true
	case tcell.KeyCtrlUnderscore:
		// Terminals send Ctrl+/ as the byte 0x1f.
		return vimedit.CtrlKey('/'), true
	}

	if event.Key() >= tcell.KeyCtrlA && event.Key() <= tcell.KeyCtrlZ {
		return vimedit.CtrlKey(rune('a' + event.Key() - tcell.KeyCtrlA)), true
	}

	return vimedit.Key{}, false
}

// upperCaseKeyword is the auto-case hook of the engine: SQL keywords become
// upper case when the word ends.
func upperCaseKeyword(word string) (string, bool) {
	upper := strings.ToUpper(word)
	if upper == word || !isKeyword(upper) {
		return "", false
	}
	return upper, true
}

// ---------------------------------------------------------------------------
// System clipboard
// ---------------------------------------------------------------------------

// mirrorToClipboard copies yanked text to the system clipboard. The write
// runs later on its own goroutine, so a slow clipboard tool never delays a key.
func (e *SQLEditor) mirrorToClipboard(text string) {
	e.clipMu.Lock()
	defer e.clipMu.Unlock()

	e.clipText = text
	if e.clipTimer != nil {
		e.clipTimer.Stop()
	}
	e.clipTimer = time.AfterFunc(editorClipboardDelay, func() {
		e.clipMu.Lock()
		pending := e.clipText
		e.clipMu.Unlock()

		if err := lib.NewClipboard().Write(pending); err != nil {
			logger.Error("Failed to copy yanked text to the clipboard", map[string]any{"error": err.Error()})
		}
	})
}

// ---------------------------------------------------------------------------
// Autocomplete
// ---------------------------------------------------------------------------

// updateAutocomplete decides after a key whether the popup opens, refreshes
// or closes.
func (e *SQLEditor) updateAutocomplete(event *tcell.EventKey, res vimedit.Result) {
	if e.ed.Mode() != vimedit.Insert {
		e.hideAutocomplete()
		return
	}

	if !res.Changed {
		if res.Moved {
			e.hideAutocomplete()
		}
		return
	}

	switch event.Key() {
	case tcell.KeyRune:
		if event.Modifiers()&(tcell.ModCtrl|tcell.ModAlt) == 0 && isCompletionRune(event.Rune()) {
			e.triggerAutocomplete(false)
			return
		}
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if e.acVisible {
			e.triggerAutocomplete(false)
			return
		}
	}

	e.hideAutocomplete()
}

func isCompletionRune(r rune) bool {
	return r == '_' || r == '.' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func (e *SQLEditor) hideAutocomplete() {
	e.acVisible = false
	e.acWaiting = ""
}

// triggerAutocomplete looks at the statement around the cursor, so aliases
// and tables of other statements in the buffer do not leak into it. With force
// the popup also opens without a typed word and for a word that is already
// complete: that is what Ctrl-K asks for.
func (e *SQLEditor) triggerAutocomplete(force bool) {
	stmt, pos := sqlstmt.Text(e.dialect, e.GetText(), e.ed.CursorOffset())

	// 1. Extract context: handles "table.col", "alias.col", and plain words
	prefix, qualifier := extractCompletionContext(stmt, pos)

	// 2. Resolve table name: check aliases, then fall back to FROM/JOIN hints
	tableName := qualifier
	if qualifier != "" {
		aliases := resolveAliasesIn(e.dialect, stmt, pos)
		if resolved, ok := aliases[strings.ToLower(qualifier)]; ok {
			tableName = resolved
		}
		// Keep the original name if alias resolution didn't find it
		// (it might be a real table name, not an alias)
	} else {
		tableName = extractTableHintIn(e.dialect, stmt, pos)
	}

	e.acPrefix = prefix
	e.acTableHint = tableName

	// A table-qualified completion is the explicit signal that its columns are
	// needed. The callback is deduplicated by the shared metadata cache.
	if tableName != "" && !e.completer.HasColumns(tableName) && e.loadColumns != nil {
		e.acWaiting = tableName
		e.loadColumns(tableName)
	}

	// Show completions after "table." (even with nothing typed behind the dot)
	// or once at least one character of a word has been typed. A hint from the
	// FROM clause alone never opens the popup.
	if qualifier != "" || prefix != "" || force {
		items := e.completer.GetCompletions(prefix, tableName)
		if len(items) == 0 && prefix == "" {
			items = e.completer.All(tableName)
		}

		// Nothing left to complete when the word is already typed in full.
		if !force && len(items) == 1 && qualifier == "" && strings.EqualFold(items[0].Text, prefix) {
			e.acVisible = false
			return
		}

		if len(items) > 0 {
			e.acItems = items
			e.acSelected = 0
			e.acOffset = 0
			e.acVisible = true
			return
		}
	}

	e.acVisible = false
}

// scrollAutocomplete adjusts acOffset so the selected item stays visible.
func (e *SQLEditor) scrollAutocomplete() {
	// Use a generous estimate for the scroll window. The exact visible count
	// is computed in drawAutocomplete, but we need a reasonable window here so
	// the user can see scrolling happening. Any minor mismatch at boundaries is
	// corrected in drawAutocomplete.
	w := min(editorPopupRows, len(e.acItems))
	if e.acSelected < e.acOffset {
		e.acOffset = e.acSelected
	}
	if e.acSelected >= e.acOffset+w {
		e.acOffset = e.acSelected - w + 1
	}
}

// acceptCompletion replaces the word in front of the cursor with the selected
// item. This also works when there is no word yet, as after "table.".
func (e *SQLEditor) acceptCompletion() {
	defer e.hideAutocomplete()

	if e.acSelected < 0 || e.acSelected >= len(e.acItems) {
		return
	}

	stmt, pos := sqlstmt.Text(e.dialect, e.GetText(), e.ed.CursorOffset())
	prefix := extractPrefix(stmt, pos)

	e.ed.Complete(len(prefix), e.acItems[e.acSelected].Text)
	e.syncMode()
}

// ---------------------------------------------------------------------------
// Highlighting
// ---------------------------------------------------------------------------

// highlight tokenizes the whole buffer when it changed since the last frame.
// Tokenizing everything at once keeps block comments and strings that span
// lines correct, and drawing a frame stays cheap.
func (e *SQLEditor) highlight(fg, bg tcell.Color) {
	rev := e.ed.Revision()
	if e.hlValid && e.hlRev == rev && e.hlFg == fg && e.hlBg == bg {
		return
	}

	e.hlStyles = tokenizeSQL(e.dialect, e.ed.Text(), fg, bg)

	lines := e.ed.Lines()
	e.hlStarts = e.hlStarts[:0]
	offset := 0
	for _, line := range lines {
		e.hlStarts = append(e.hlStarts, offset)
		offset += len([]rune(line)) + 1
	}

	e.hlValid, e.hlRev, e.hlFg, e.hlBg = true, rev, fg, bg
}

// lineStyles returns the styles of the runes of line row.
func (e *SQLEditor) lineStyles(row, runes int) []tcell.Style {
	if row >= len(e.hlStarts) {
		return nil
	}
	start := e.hlStarts[row]
	if start >= len(e.hlStyles) {
		return nil
	}
	return e.hlStyles[start:min(start+runes, len(e.hlStyles))]
}

// ---------------------------------------------------------------------------
// Drawing
// ---------------------------------------------------------------------------

// Draw renders the editor on the screen.
func (e *SQLEditor) Draw(screen tcell.Screen) {
	e.DrawForSubclass(screen, e)
	x, y, width, height := e.GetInnerRect()

	if width <= 0 || height <= 0 {
		return
	}

	// Reserve bottom line for status bar
	statusY := y + height - 1
	textHeight := max(height-1, 1)

	e.ed.SetPageSize(textHeight)
	e.scrollToCursor(width, textHeight)

	// Default colors
	defaultFg := app.Styles.PrimaryTextColor
	defaultBg := app.Styles.PrimitiveBackgroundColor
	e.highlight(defaultFg, defaultBg)

	lines := e.ed.Lines()

	// Draw text lines
	for lineIdx := 0; lineIdx < textHeight; lineIdx++ {
		row := e.oy + lineIdx
		if row >= len(lines) {
			e.drawLineText(screen, x, y+lineIdx, width, "", nil, defaultFg, defaultBg)
			continue
		}

		line := lines[row]
		e.drawLineText(screen, x, y+lineIdx, width, line, e.lineStyles(row, len([]rune(line))), defaultFg, defaultBg)

		if from, to, newline, ok := e.ed.SelectionSpan(row); ok {
			e.drawSelection(screen, x, y+lineIdx, width, line, from, to, newline)
		}
	}

	cursorRow, cursorCol := e.ed.Cursor()
	cursorScreenX := x - e.ox + visibleLen(lines[cursorRow][:min(cursorCol, len(lines[cursorRow]))], editorTabWidth)
	cursorScreenY := y + cursorRow - e.oy

	if e.HasFocus() {
		e.drawCursorLine(screen, x, cursorScreenY, width, y, statusY, defaultBg)
		e.drawCursor(screen, cursorScreenX, cursorScreenY, x, y, width, statusY, cursorCol >= len(lines[cursorRow]))
	}

	e.drawWhichKey(screen, x, y, width, textHeight)

	// Draw status bar
	e.drawStatusBar(screen, x, statusY, width)

	// Draw autocomplete popup
	if e.acVisible && len(e.acItems) > 0 {
		e.drawAutocomplete(screen, x, y, width, textHeight, cursorScreenX, cursorScreenY)
	}
}

func (e *SQLEditor) drawLineText(screen tcell.Screen, x, y, width int, lineText string, styles []tcell.Style, defaultFg, defaultBg tcell.Color) {
	defaultStyle := tcell.StyleDefault.Foreground(defaultFg).Background(defaultBg)

	col := -e.ox // display column of the next rune, relative to the left edge
	for i, ch := range []rune(lineText) {
		if col >= width {
			break
		}

		style := defaultStyle
		if i < len(styles) {
			style = styles[i]
		}

		if ch == '\t' {
			next := col + editorTabWidth - ((col + e.ox) % editorTabWidth)
			for ; col < next; col++ {
				if col >= 0 && col < width {
					screen.SetContent(x+col, y, ' ', nil, style)
				}
			}
			continue
		}

		w := max(runeWidth(ch), 1)
		if col >= 0 && col+w <= width {
			screen.SetContent(x+col, y, ch, nil, style)
		}
		col += w
	}

	// Fill remaining line with spaces
	for col = max(col, 0); col < width; col++ {
		screen.SetContent(x+col, y, ' ', nil, defaultStyle)
	}
}

// drawSelection highlights the selected byte range [from, to) of a line.
func (e *SQLEditor) drawSelection(screen tcell.Screen, x, y, width int, lineText string, from, to int, newline bool) {
	from = min(from, len(lineText))
	to = min(to, len(lineText))

	startCol := visibleLen(lineText[:from], editorTabWidth) - e.ox
	endCol := visibleLen(lineText[:to], editorTabWidth) - e.ox
	if newline {
		// The line break is part of the selection: show it as one extra cell.
		endCol++
	}

	for col := max(startCol, 0); col < min(endCol, width); col++ {
		mainc, combc, style, _ := screen.GetContent(x+col, y)
		screen.SetContent(x+col, y, mainc, combc, style.Background(app.Styles.EditorSelectionColor))
	}
}

// drawCursorLine gives the line of the cursor its own background. Text that
// has a background of its own, such as a selection, keeps it.
func (e *SQLEditor) drawCursorLine(screen tcell.Screen, left, cursorY, width, top, statusY int, defaultBg tcell.Color) {
	lineBg := app.Styles.EditorCursorLineColor
	if lineBg == defaultBg || cursorY < top || cursorY >= statusY {
		return
	}

	for x := left; x < left+width; x++ {
		mainc, combc, style, _ := screen.GetContent(x, cursorY)
		if _, bg, _ := style.Decompose(); bg == defaultBg {
			screen.SetContent(x, cursorY, mainc, combc, style.Background(lineBg))
		}
	}
}

// drawCursor shows the cursor, and its shape tells the mode. Insert mode uses
// the terminal's own cursor as a thin vertical bar, so it sits between two
// characters and hides none of them. Normal and Visual mode draw a block as a
// cell of their own, which stays visible whatever the terminal does with its
// cursor.
func (e *SQLEditor) drawCursor(screen tcell.Screen, cursorX, cursorY, left, top, width, statusY int, atLineEnd bool) {
	if cursorX < left || cursorX >= left+width || cursorY < top || cursorY >= statusY {
		screen.HideCursor()
		return
	}

	if e.ed.Mode() == vimedit.Insert {
		screen.SetCursorStyle(tcell.CursorStyleSteadyBar)
		screen.ShowCursor(cursorX, cursorY)
		return
	}

	screen.HideCursor()

	mainc, combc, style, _ := screen.GetContent(cursorX, cursorY)
	if atLineEnd || mainc == 0 {
		mainc, combc = ' ', nil
	}

	if cursor := app.Styles.EditorCursorColor; cursor != tcell.ColorDefault {
		style = style.Background(cursor).Foreground(app.Styles.ContrastSecondaryTextColor)
	} else {
		style = style.Reverse(true)
	}
	screen.SetContent(cursorX, cursorY, mainc, combc, style)
}

// modeColor is the badge color of a mode in the status bar.
func modeColor(mode VimMode) tcell.Color {
	switch mode {
	case VimModeNormal:
		return app.Styles.SQLKeywordColor
	case VimModeVisual, VimModeVisualLine:
		return app.Styles.SQLNumberColor
	default:
		return app.Styles.SQLStringColor
	}
}

func (e *SQLEditor) drawStatusBar(screen tcell.Screen, x, y, width int) {
	row, col := e.ed.Cursor()
	posText := "Ln " + itoa(row+1) + ", Col " + itoa(cursorDisplayCol(e.ed.Lines(), row, col, editorTabWidth)+1)

	statusBg := app.Styles.EditorStatusBarBackgroundColor
	statusFg := app.Styles.EditorStatusBarTextColor
	barStyle := tcell.StyleDefault.Foreground(statusFg).Background(statusBg)

	// Clear status line
	for i := 0; i < width; i++ {
		screen.SetContent(x+i, y, ' ', nil, barStyle)
	}

	// Mode badge, then the keys of an unfinished command such as "2d"
	badge := " " + e.vimMode.label() + " "
	badgeStyle := tcell.StyleDefault.Foreground(app.Styles.PrimitiveBackgroundColor).Background(modeColor(e.vimMode)).Bold(true)
	col = 0
	for _, ch := range badge {
		if col >= width {
			break
		}
		screen.SetContent(x+col, y, ch, nil, badgeStyle)
		col++
	}

	status := " " + e.ed.Pending()
	if e.notice != "" && e.ed.Pending() == "" {
		status = " " + e.notice
	}

	if recording := e.ed.Recording(); recording != 0 {
		status += " recording @" + string(recording)
	}

	statusStyle := barStyle.Bold(true)
	if e.noticeError && e.notice != "" && e.ed.Pending() == "" {
		statusStyle = statusStyle.Foreground(app.Styles.ErrorColor)
	}

	for _, ch := range status {
		if col >= width {
			break
		}
		screen.SetContent(x+col, y, ch, nil, statusStyle)
		col++
	}

	// Draw position text (right-aligned)
	posStart := max(width-len(posText), 0)
	if posStart < col {
		return
	}
	for i, ch := range posText {
		screen.SetContent(x+posStart+i, y, ch, nil, barStyle)
	}
}

func (e *SQLEditor) drawAutocomplete(screen tcell.Screen, x, y, width, height, cursorX, cursorY int) {
	if len(e.acItems) == 0 {
		return
	}

	// Calculate popup position: near the cursor, but avoid overflow
	popupX := cursorX
	if popupX+30 > x+width {
		popupX = max(x+width-30, x)
	}

	// Determine how many popup items fit within the editor's vertical space
	spaceBelow := y + height - cursorY - 1 // rows from cursor+1 to editor bottom
	spaceAbove := cursorY - y              // rows from editor top to cursor-1

	wanted := min(editorPopupRows, len(e.acItems))
	need := wanted + 2 // items + top/bottom borders

	var maxItems int
	var popupY int

	if need <= spaceBelow {
		// All requested items fit below the cursor
		maxItems = wanted
		popupY = cursorY + 1
	} else if need <= spaceAbove {
		// All requested items fit above the cursor
		maxItems = wanted
		popupY = cursorY - need
	} else {
		// Neither side fits all items — use the side with more room
		if spaceBelow >= spaceAbove {
			maxItems = max(spaceBelow-2, 1)
			popupY = cursorY + 1
		} else {
			maxItems = max(spaceAbove-2, 1)
			popupY = max(cursorY-(maxItems+2), y)
		}
		maxItems = min(maxItems, len(e.acItems))
	}

	// Keep the scroll window in sync with the actual visible item count
	if e.acOffset+maxItems > len(e.acItems) {
		e.acOffset = len(e.acItems) - maxItems
	}
	if e.acOffset < 0 {
		e.acOffset = 0
	}
	if e.acSelected < e.acOffset {
		e.acOffset = e.acSelected
	}
	if e.acSelected >= e.acOffset+maxItems {
		e.acOffset = e.acSelected - maxItems + 1
	}

	maxWidth := 0
	for i := e.acOffset; i < e.acOffset+maxItems; i++ {
		item := e.acItems[i]
		w := visibleLen(item.Text, editorTabWidth)
		if item.Description != "" {
			w += 3 + visibleLen(item.Description, editorTabWidth) // " - desc"
		}
		maxWidth = max(maxWidth, w)
	}
	maxWidth = max(min(maxWidth+2, width-2), 10)
	popupWidth := maxWidth + 2  // border
	popupHeight := maxItems + 2 // border

	// Ensure popup fits horizontally
	if popupX+popupWidth > x+width {
		popupX = x + width - popupWidth
	}

	e.popup = popupArea{x: popupX, y: popupY, width: popupWidth, height: popupHeight}

	// Draw popup border and background
	borderStyle := tcell.StyleDefault.Foreground(app.Styles.AutocompleteTextColor).Background(app.Styles.AutocompleteBackgroundColor)
	contentStyle := borderStyle
	selectedBg := app.Styles.AutocompleteSelectedColor

	for py := 0; py < popupHeight; py++ {
		for px := 0; px < popupWidth; px++ {
			sx := popupX + px
			sy := popupY + py
			if sx < x || sx >= x+width || sy < y || sy >= y+height {
				continue
			}
			// Border
			if py == 0 || py == popupHeight-1 || px == 0 || px == popupWidth-1 {
				ch := ' '
				if py == 0 && px == 0 {
					ch = tcell.RuneULCorner
				} else if py == 0 && px == popupWidth-1 {
					ch = tcell.RuneURCorner
				} else if py == popupHeight-1 && px == 0 {
					ch = tcell.RuneLLCorner
				} else if py == popupHeight-1 && px == popupWidth-1 {
					ch = tcell.RuneLRCorner
				} else if py == 0 || py == popupHeight-1 {
					ch = tcell.RuneHLine
				} else if px == 0 || px == popupWidth-1 {
					ch = tcell.RuneVLine
				}
				screen.SetContent(sx, sy, ch, nil, borderStyle)
				continue
			}

			itemIdx := py - 1
			if itemIdx >= maxItems {
				screen.SetContent(sx, sy, ' ', nil, contentStyle)
				continue
			}

			actualIdx := e.acOffset + itemIdx
			item := e.acItems[actualIdx]
			itemStyle := contentStyle
			if actualIdx == e.acSelected {
				itemStyle = contentStyle.Background(selectedBg)
			}

			// Draw item text
			text := []rune(item.Text)
			desc := []rune(item.Description)
			textX := px - 1
			if textX < len(text) {
				screen.SetContent(sx, sy, text[textX], nil, itemStyle)
			} else if item.Description != "" {
				descStart := len(text) + 1
				if textX == descStart {
					screen.SetContent(sx, sy, ' ', nil, itemStyle)
				} else if textX == descStart+1 {
					screen.SetContent(sx, sy, '-', nil, itemStyle.Foreground(app.Styles.AutocompleteSeparatorColor))
				} else if textX > descStart+2 {
					descIdx := textX - descStart - 3
					if descIdx < len(desc) {
						screen.SetContent(sx, sy, desc[descIdx], nil, itemStyle.Foreground(app.Styles.AutocompleteDescriptionColor))
					} else {
						screen.SetContent(sx, sy, ' ', nil, itemStyle)
					}
				} else {
					screen.SetContent(sx, sy, ' ', nil, itemStyle)
				}
			} else {
				screen.SetContent(sx, sy, ' ', nil, itemStyle)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Scroll management
// ---------------------------------------------------------------------------

// editorSideStep is how many columns one tick of the touchpad moves the text.
const editorSideStep = 1

// scrollSideways moves the view of the text to the left (negative) or to the
// right, and leaves the cursor where it is.
func (e *SQLEditor) scrollSideways(columns int) {
	widest := 0
	for _, line := range e.ed.Lines() {
		widest = max(widest, visibleLen(line, editorTabWidth))
	}

	e.ox = min(max(e.ox+columns, 0), max(widest-1, 0))
	e.sideways = true
}

func (e *SQLEditor) scrollToCursor(width, textHeight int) {
	lines := e.ed.Lines()
	row, col := e.ed.Cursor()

	// Vertical scroll
	if row < e.oy {
		e.oy = row
	}
	if row >= e.oy+textHeight {
		e.oy = row - textHeight + 1
	}
	e.oy = min(max(e.oy, 0), max(len(lines)-textHeight, 0))
	if row < e.oy || row >= e.oy+textHeight {
		e.oy = max(row-textHeight+1, 0)
	}

	// Horizontal scroll, keeping a few columns of context around the cursor
	if e.sideways {
		return
	}

	margin := min(4, width/4)
	cursorCol := visibleLen(lines[row][:min(col, len(lines[row]))], editorTabWidth)
	if cursorCol < e.ox+margin {
		e.ox = max(cursorCol-margin, 0)
	}
	if cursorCol >= e.ox+width-margin {
		e.ox = cursorCol - width + margin + 1
	}
	e.ox = max(e.ox, 0)
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func cursorDisplayCol(lines []string, cy, cx, tabWidth int) int {
	if cy < 0 || cy >= len(lines) {
		return 0
	}
	if cx > len(lines[cy]) {
		cx = len(lines[cy])
	}
	return visibleLen(lines[cy][:cx], tabWidth)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	// Simple conversion (no import needed beyond standard)
	var buf [20]byte
	i := len(buf)
	neg := false
	if n < 0 {
		neg = true
		n = -n
	}
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// ---------------------------------------------------------------------------
// External editor (unchanged from original)
// ---------------------------------------------------------------------------

// openExternalEditor opens the user's preferred editor to edit the query.
// It should be called within app.Suspend() to ensure the TUI is properly restored.
func openExternalEditor(currentText string, connectionURL string) string {
	usage.Feature(telemetry.ExternalEditor)
	tmpFile, err := os.CreateTemp("", "lazysql-*.sql")
	if err != nil {
		logger.Error("Failed to create temporary file", map[string]any{"error": err.Error()})
		return currentText
	}
	defer os.Remove(tmpFile.Name())

	path := tmpFile.Name()
	content := []byte(currentText)

	if _, err := tmpFile.Write(content); err != nil {
		logger.Error("Failed to write to temporary file", map[string]any{"error": err.Error()})
		err := tmpFile.Close()
		if err != nil {
			logger.Error("Failed to close temporary file", map[string]any{"error": err.Error()})
		}
		return currentText
	}

	if err := tmpFile.Close(); err != nil {
		logger.Error("Failed to close temporary file", map[string]any{"error": err.Error()})
		return currentText
	}

	if connectionURL != "" {
		err := os.Setenv("LAZYSQL_CONNECTION_URL", connectionURL)
		if err != nil {
			logger.Error("Failed to set environment variable", map[string]any{"error": err.Error()})
			return currentText
		}
		defer os.Unsetenv("LAZYSQL_CONNECTION_URL")
	}

	editor := getEditor()

	cmd := exec.Command(editor, path) // #nosec G204 -- launching the user's configured external editor
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		logger.Error("Error executing command", map[string]any{"error": err.Error(), "command": cmd.String()})
	}

	updatedContent, err := os.ReadFile(path)
	if err != nil {
		logger.Error("Failed to read from temporary file", map[string]any{"error": err.Error()})
		return currentText
	}

	return string(updatedContent)
}

func getEditor() string {
	editor := os.Getenv("SQL_EDITOR")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}

	if editor == "" {
		editor = os.Getenv("VISUAL")
	}

	if editor == "" {
		editor = "vi"
	}

	return editor
}

// Ensure SQLEditor implements tview.Primitive (compile-time check).
var _ tview.Primitive = (*SQLEditor)(nil)
