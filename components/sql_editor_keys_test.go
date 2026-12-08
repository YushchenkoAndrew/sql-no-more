package components

import (
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/internal/vimedit"
)

func editorKey(key tcell.Key) *tcell.EventKey {
	return tcell.NewEventKey(key, 0, tcell.ModNone)
}

func editorRune(r rune) *tcell.EventKey {
	return tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone)
}

// pressEditor sends events through the real input handler.
func pressEditor(editor *SQLEditor, events ...*tcell.EventKey) {
	handler := editor.InputHandler()
	for _, event := range events {
		handler(event, nil)
	}
}

func typeEditor(editor *SQLEditor, text string) {
	for _, r := range text {
		pressEditor(editor, editorRune(r))
	}
}

func newCompletingEditor() *SQLEditor {
	editor := NewSQLEditor("")
	editor.SetTables([]string{"users", "orders"})
	return editor
}

func TestEditorEscapeLeavesInsertEvenWithSuggestions(t *testing.T) {
	editor := newCompletingEditor()
	typeEditor(editor, "us")
	if !editor.acVisible {
		t.Fatal("typing a table prefix should open the completion popup")
	}

	pressEditor(editor, editorKey(tcell.KeyEscape))

	if editor.vimMode != VimModeNormal {
		t.Fatalf("mode = %v, want Normal after one Escape", editor.vimMode)
	}
	if editor.acVisible {
		t.Fatal("Escape must close the completion popup")
	}
	if got := editor.GetText(); got != "us" {
		t.Fatalf("text = %q, Escape must not change it", got)
	}
}

func TestEditorEscapeInNormalModeStaysInTheEditor(t *testing.T) {
	editor := NewSQLEditor("")
	left := 0
	editor.SetOnLeave(func() { left++ })

	pressEditor(editor, editorKey(tcell.KeyEscape))
	if left != 0 || editor.vimMode != VimModeNormal {
		t.Fatalf("first Escape: left=%d mode=%v, want 0 and Normal", left, editor.vimMode)
	}

	pressEditor(editor, editorKey(tcell.KeyEscape))
	if left != 0 || editor.vimMode != VimModeNormal {
		t.Fatalf("second Escape: left=%d mode=%v, want the editor to stay in Normal mode", left, editor.vimMode)
	}
}

func TestEditorTabInsertsTwoSpaces(t *testing.T) {
	editor := NewSQLEditor("")
	pressEditor(editor, editorKey(tcell.KeyTab))
	typeEditor(editor, "1")
	pressEditor(editor, editorKey(tcell.KeyTab))

	if got := editor.GetText(); got != "  1  " {
		t.Fatalf("text = %q, want Tab to insert two spaces", got)
	}

	pressEditor(editor, editorKey(tcell.KeyBacktab))
	if got := editor.GetText(); got != "1  " {
		t.Fatalf("text after Shift-Tab = %q", got)
	}
}

func TestEditorTabMovesThroughSuggestions(t *testing.T) {
	editor := NewSQLEditor("")
	editor.SetTables([]string{"users", "user_roles"})
	typeEditor(editor, "FROM us")
	if !editor.acVisible || len(editor.acItems) < 2 {
		t.Fatalf("popup should list several items, visible=%v items=%v", editor.acVisible, editor.acItems)
	}
	items := append([]CompletionItem(nil), editor.acItems...)

	pressEditor(editor, editorKey(tcell.KeyTab))
	if editor.acSelected != 1 {
		t.Fatalf("selected = %d after Tab, want 1", editor.acSelected)
	}
	if got := editor.GetText(); got != "FROM us" {
		t.Fatalf("text = %q, Tab must only move the selection", got)
	}

	pressEditor(editor, editorKey(tcell.KeyBacktab))
	if editor.acSelected != 0 {
		t.Fatalf("selected = %d after Shift-Tab, want 0", editor.acSelected)
	}

	// The selection wraps around instead of stopping at the end.
	pressEditor(editor, editorKey(tcell.KeyBacktab))
	if editor.acSelected != len(items)-1 {
		t.Fatalf("selected = %d after Shift-Tab on the first item, want %d", editor.acSelected, len(items)-1)
	}
	pressEditor(editor, editorKey(tcell.KeyTab))
	if editor.acSelected != 0 {
		t.Fatalf("selected = %d after Tab on the last item, want 0", editor.acSelected)
	}

	pressEditor(editor, editorKey(tcell.KeyTab))
	pressEditor(editor, editorKey(tcell.KeyEnter))
	if got, want := editor.GetText(), "FROM "+items[1].Text; got != want {
		t.Fatalf("text = %q, want Enter to take the selected suggestion %q", got, want)
	}
	if editor.acVisible {
		t.Fatal("accepting closes the popup")
	}
}

func TestEditorEnterIsNewlineWithoutPopup(t *testing.T) {
	editor := newCompletingEditor()
	typeEditor(editor, "FROM ")
	pressEditor(editor, editorKey(tcell.KeyEnter))
	if got := editor.GetText(); got != "FROM \n" {
		t.Fatalf("text = %q, want a newline", got)
	}
}

func TestEditorCtrlKAcceptsSuggestion(t *testing.T) {
	editor := newCompletingEditor()
	typeEditor(editor, "FROM us")
	first := editor.acItems[0].Text

	pressEditor(editor, editorKey(tcell.KeyCtrlK))

	if got, want := editor.GetText(), "FROM "+first; got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
	if editor.acVisible {
		t.Fatal("accepting closes the popup")
	}
}

func TestEditorCtrlKOpensSuggestions(t *testing.T) {
	editor := newCompletingEditor()
	typeEditor(editor, "SELECT * FROM ")
	if editor.acVisible {
		t.Fatal("nothing is typed yet, the popup must be closed")
	}

	pressEditor(editor, editorKey(tcell.KeyCtrlK))

	if !editor.acVisible || len(editor.acItems) == 0 {
		t.Fatal("Ctrl-K must open the suggestions even without a typed word")
	}
	if got := editor.GetText(); got != "SELECT * FROM " {
		t.Fatalf("text = %q, opening the popup must not change it", got)
	}

	// With a complete word the popup opens as well.
	editor = newCompletingEditor()
	typeEditor(editor, "FROM users")
	pressEditor(editor, editorKey(tcell.KeyCtrlK))
	if !editor.acVisible {
		t.Fatal("Ctrl-K must open the suggestions for a complete word")
	}
}

func TestEditorCtrlKDoesNothingInNormalMode(t *testing.T) {
	editor := newCompletingEditor()
	typeEditor(editor, "us")
	pressEditor(editor, editorKey(tcell.KeyEscape))

	pressEditor(editor, editorKey(tcell.KeyCtrlK))

	if editor.acVisible || editor.GetText() != "us" || editor.vimMode != VimModeNormal {
		t.Fatalf("Ctrl-K in Normal mode changed something: visible=%v text=%q mode=%v", editor.acVisible, editor.GetText(), editor.vimMode)
	}
}

func TestEditorEnterNormalMode(t *testing.T) {
	editor := newCompletingEditor()
	typeEditor(editor, "us")
	if !editor.acVisible {
		t.Fatal("popup should be open")
	}

	editor.EnterNormalMode()

	if editor.vimMode != VimModeNormal || editor.acVisible {
		t.Fatalf("mode=%v popup=%v, want Normal and no popup", editor.vimMode, editor.acVisible)
	}
	if got := editor.GetText(); got != "us" {
		t.Fatalf("text = %q, must stay as it is", got)
	}
}

func TestEditorAltKeyIsEscapeThenKey(t *testing.T) {
	editor := NewSQLEditor("")
	typeEditor(editor, "ab")

	// A terminal reports a fast Escape,h as Alt+h.
	pressEditor(editor, tcell.NewEventKey(tcell.KeyRune, 'h', tcell.ModAlt))

	if editor.vimMode != VimModeNormal {
		t.Fatalf("mode = %v, want Normal", editor.vimMode)
	}
	if got := editor.GetText(); got != "ab" {
		t.Fatalf("text = %q, the key after Escape must be a command and not text", got)
	}
}

func TestEditorExecutePublishesText(t *testing.T) {
	editor := NewSQLEditor("")
	changes := editor.Subscribe()
	typeEditor(editor, "SELECT 1")

	pressEditor(editor, editorKey(tcell.KeyCtrlR))

	select {
	case change := <-changes:
		if change.Key != eventSQLEditorQuery || change.Value != "SELECT 1" {
			t.Fatalf("published %#v", change)
		}
	case <-time.After(time.Second):
		t.Fatal("Ctrl-R did not publish the query")
	}
}

func TestEditorCtrlSlashTogglesComment(t *testing.T) {
	editor := NewSQLEditor("")
	typeEditor(editor, "SELECT 1")

	// Terminals send Ctrl-/ as Ctrl-_.
	pressEditor(editor, editorKey(tcell.KeyCtrlUnderscore))
	if got := editor.GetText(); got != "-- SELECT 1" {
		t.Fatalf("text = %q", got)
	}

	pressEditor(editor, editorKey(tcell.KeyCtrlUnderscore))
	if got := editor.GetText(); got != "SELECT 1" {
		t.Fatalf("text = %q", got)
	}

	editor.SetText("a\nb\nc", false)
	pressEditor(editor, editorKey(tcell.KeyEscape), editorRune('V'), editorRune('j'), editorKey(tcell.KeyCtrlUnderscore))
	if got := editor.GetText(); got != "-- a\n-- b\nc" {
		t.Fatalf("text after commenting a selection = %q", got)
	}
	if editor.vimMode != VimModeNormal {
		t.Fatalf("mode = %v, want Normal after commenting a selection", editor.vimMode)
	}
}

func TestEditorPasteIsInsertedVerbatim(t *testing.T) {
	editor := newCompletingEditor()
	editor.PasteHandler()("SELECT *\n  FROM users\n", nil)

	if got := editor.GetText(); got != "SELECT *\n  FROM users\n" {
		t.Fatalf("text = %q", got)
	}
	if editor.acVisible {
		t.Fatal("pasting must not open the completion popup")
	}
}

func TestEditorBackspaceRemovesWholeCharacter(t *testing.T) {
	editor := NewSQLEditor("")
	typeEditor(editor, "aé😀")
	pressEditor(editor, editorKey(tcell.KeyBackspace2), editorKey(tcell.KeyBackspace2))

	if got := editor.GetText(); got != "a" {
		t.Fatalf("text = %q", got)
	}
}

func TestEditorPopupClosesWhenWordIsTypedInFull(t *testing.T) {
	editor := newCompletingEditor()
	typeEditor(editor, "orders")

	if editor.acVisible {
		t.Fatal("nothing is left to complete, the popup should be closed")
	}
}

func TestEditorKeywordsAreUpperCased(t *testing.T) {
	editor := NewSQLEditor("")
	typeEditor(editor, "select 1 from t ")

	if got := editor.GetText(); got != "SELECT 1 FROM t " {
		t.Fatalf("text = %q", got)
	}
}

func TestEditorCompletionUsesOnlyTheCurrentStatement(t *testing.T) {
	editor := newCompletingEditor()
	editor.SetColumns("users", []string{"id", "email"})
	typeEditor(editor, "SELECT u.id FROM users u; SELECT ")
	typeEditor(editor, "u.")

	for _, item := range editor.acItems {
		if item.Text == "email" {
			t.Fatal("alias u of the previous statement leaked into this one")
		}
	}
}

func TestToVimKeyMapsTerminalKeys(t *testing.T) {
	tests := []struct {
		name  string
		event *tcell.EventKey
		ok    bool
	}{
		{"rune", editorRune('a'), true},
		{"backspace", editorKey(tcell.KeyBackspace2), true},
		{"ctrl-h", editorKey(tcell.KeyCtrlH), true},
		{"ctrl-slash", editorKey(tcell.KeyCtrlUnderscore), true},
		{"ctrl-d", editorKey(tcell.KeyCtrlD), true},
		{"page up", editorKey(tcell.KeyPgUp), true},
		{"function key", editorKey(tcell.KeyF10), false},
	}
	for _, tt := range tests {
		if _, ok := toVimKey(tt.event); ok != tt.ok {
			t.Errorf("%s: ok = %v, want %v", tt.name, ok, tt.ok)
		}
	}
}

func TestEditorCtrlEnterAndAltEnterExecute(t *testing.T) {
	for name, event := range map[string]*tcell.EventKey{
		"Ctrl-Enter": tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModCtrl),
		"Alt-Enter":  tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModAlt),
	} {
		editor := NewSQLEditor("")
		changes := editor.Subscribe()
		typeEditor(editor, "SELECT 2")

		pressEditor(editor, event)

		select {
		case change := <-changes:
			if change.Key != eventSQLEditorQuery || change.Value != "SELECT 2" {
				t.Fatalf("%s published %#v", name, change)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s did not publish the query", name)
		}
		if got := editor.GetText(); got != "SELECT 2" {
			t.Fatalf("%s changed the text to %q", name, got)
		}
	}
}

func TestEditorExecuteLeavesInsertMode(t *testing.T) {
	editor := NewSQLEditor("")
	changes := editor.Subscribe()
	typeEditor(editor, "SELECT 1")

	pressEditor(editor, editorKey(tcell.KeyCtrlR))

	<-changes
	if editor.vimMode != VimModeNormal {
		t.Fatalf("mode = %v after running the query, want Normal", editor.vimMode)
	}
	if got := editor.GetText(); got != "SELECT 1" {
		t.Fatalf("text = %q, running must not change it", got)
	}
}

func TestEditorEnterRunsTheQueryInNormalMode(t *testing.T) {
	editor := NewSQLEditor("")
	changes := editor.Subscribe()
	typeEditor(editor, "SELECT 3")
	editor.EnterNormalMode()

	pressEditor(editor, editorKey(tcell.KeyEnter))

	select {
	case change := <-changes:
		if change.Key != eventSQLEditorQuery || change.Value != "SELECT 3" {
			t.Fatalf("published %#v", change)
		}
	case <-time.After(time.Second):
		t.Fatal("Enter in Normal mode did not run the query")
	}
}

func TestEditorEnterStaysANewlineWhileTyping(t *testing.T) {
	editor := NewSQLEditor("")
	changes := editor.Subscribe()
	typeEditor(editor, "SELECT 3")

	pressEditor(editor, editorKey(tcell.KeyEnter))

	select {
	case change := <-changes:
		t.Fatalf("Enter in Insert mode published %#v", change)
	default:
	}
	if got := editor.GetText(); got != "SELECT 3\n" {
		t.Fatalf("text = %q, want a new line", got)
	}
}

func TestEditorAppendQueryKeepsWhatIsThere(t *testing.T) {
	editor := NewSQLEditor("")
	editor.AppendQuery("SELECT 1;")
	if got := editor.GetText(); got != "SELECT 1;" {
		t.Fatalf("text = %q, an empty editor just gets the query", got)
	}

	editor.AppendQuery("SELECT 2;")
	if got := editor.GetText(); got != "SELECT 1;\n\nSELECT 2;" {
		t.Fatalf("text = %q, want the new query below the old one", got)
	}
	if editor.vimMode != VimModeNormal {
		t.Fatalf("mode = %v, want Normal", editor.vimMode)
	}
}

func TestEditorCtrlAAnalyzesWhileTyping(t *testing.T) {
	editor := NewSQLEditor("")
	changes := editor.Subscribe()
	typeEditor(editor, "SELECT 4")

	pressEditor(editor, editorKey(tcell.KeyCtrlA))

	select {
	case change := <-changes:
		if change.Key != eventSQLEditorAnalyze || change.Value != "SELECT 4" {
			t.Fatalf("published %#v", change)
		}
	case <-time.After(time.Second):
		t.Fatal("Ctrl-A did not ask for the plan")
	}

	if got := editor.GetText(); got != "SELECT 4" {
		t.Fatalf("text = %q, the query must stay as it was", got)
	}
}

func TestEditorCtrlAndAltBackspaceDeleteAWord(t *testing.T) {
	for name, event := range map[string]*tcell.EventKey{
		"alt":  tcell.NewEventKey(tcell.KeyBackspace2, 0, tcell.ModAlt),
		"ctrl": tcell.NewEventKey(tcell.KeyBackspace2, 0, tcell.ModCtrl),
	} {
		editor := NewSQLEditor("")
		typeEditor(editor, "SELECT name FROM users")

		pressEditor(editor, event)
		if got := editor.GetText(); got != "SELECT name FROM " {
			t.Fatalf("%s: text = %q, want the last word gone", name, got)
		}

		pressEditor(editor, event)
		if got := editor.GetText(); got != "SELECT name " {
			t.Fatalf("%s: text = %q, want one more word gone", name, got)
		}

		pressEditor(editor, editorKey(tcell.KeyBackspace2))
		if got := editor.GetText(); got != "SELECT name" {
			t.Fatalf("%s: text = %q, plain Backspace deletes one character", name, got)
		}
	}
}

func TestCtrlBackspaceDeletesAWordInTheEditor(t *testing.T) {
	// A terminal that cannot tell Ctrl-Backspace apart sends the byte of Ctrl-H.
	for name, event := range map[string]*tcell.EventKey{
		"Ctrl-H byte":    editorKey(tcell.KeyCtrlH),
		"Ctrl-Backspace": tcell.NewEventKey(tcell.KeyBackspace2, 0, tcell.ModCtrl),
		"Alt-Backspace":  tcell.NewEventKey(tcell.KeyBackspace2, 0, tcell.ModAlt),
	} {
		key, ok := toVimKey(event)
		if !ok || key != vimedit.CtrlKey('w') {
			t.Errorf("%s gives %+v, expected the word delete", name, key)
		}
	}

	if key, _ := toVimKey(editorKey(tcell.KeyBackspace2)); key != (vimedit.Key{Code: vimedit.KeyBackspace}) {
		t.Errorf("plain Backspace gives %+v", key)
	}
}
