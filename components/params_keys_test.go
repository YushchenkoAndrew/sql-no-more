package components

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/internal/params"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// promptHome is a home page with an editor tab in front and the prompt for the
// values of a query open in it, as it is when a query with $1 and $2 is run. quits
// counts the times the program was asked to leave.
type promptHome struct {
	t      *testing.T
	home   *Home
	table  *ResultsTable
	view   *ParamsView
	ran    []map[string]params.Value
	quits  int
	pagesN int
}

func openPrompt(t *testing.T, query string) *promptHome {
	t.Helper()

	home := editorHome(t)
	inTree(t, home)
	press(t, home, ctrl(tcell.KeyCtrlE))

	table := home.TabbedPane.GetCurrentTab().Content.(*ResultsTable)
	h := &promptHome{t: t, home: home, table: table}

	previous := beforeQuit
	beforeQuit = func() { h.quits++ }

	t.Cleanup(func() { beforeQuit = previous })

	found := params.Find(sqlstmt.Postgres, query)
	form := params.NewForm(found, nil)

	onLoop(t, home, func() {
		h.view = NewParamsView(table.jsonViewer.Pages, query, form, func(values map[string]params.Value) {
			h.ran = append(h.ran, values)
		})
		h.view.Show(table.Editor)
		h.pagesN = mainPages.GetPageCount()
	})

	return h
}

// key sends a key to the home page the way the application does: through the
// capture of the home page and down to whatever has the keyboard.
func (h *promptHome) key(event *tcell.EventKey) {
	h.t.Helper()

	onLoop(h.t, h.home, func() {
		h.home.InputHandler()(event, func(p tview.Primitive) { app.App.SetFocus(p) })
	})
}

func (h *promptHome) type_(text string) {
	h.t.Helper()

	for _, r := range text {
		h.key(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
}

func (h *promptHome) value(row int) string {
	h.t.Helper()

	var text string

	onLoop(h.t, h.home, func() { text = h.view.inputs[row].GetText() })

	return text
}

func (h *promptHome) open() bool {
	h.t.Helper()

	var open bool

	onLoop(h.t, h.home, func() { open = h.view.pages.HasPage(h.view.pageName) })

	return open
}

// Typing q in the prompt types a q: it is not the key that leaves the program.
func TestTypingQInTheParameterPromptInsertsItAndDoesNotQuit(t *testing.T) {
	h := openPrompt(t, "SELECT * FROM t WHERE a = $1 AND b = $2")

	h.type_("q")

	if h.quits != 0 {
		t.Fatalf("the program was asked to quit %d time(s) by a q typed in the prompt", h.quits)
	}

	if got := h.value(0); got != "q" {
		t.Fatalf("the value is %q, want q", got)
	}
}

// Every printable key is text, including the ones that are commands outside the
// prompt: q (quit), [ ] (tabs), ? (help), y, v, j, k, g, /, space...
func TestEveryOrdinaryCharacterIsTextInThePrompt(t *testing.T) {
	h := openPrompt(t, "SELECT $1")

	const text = "quit q [tab] ]x[ ? help y Y v V j k g G / n N p P e c D K R o O J h l H L : ; ' \" ` ~ ! @ # % ^ & * ( ) - _ = + { } | \\ < > , . 0123456789 üñî ✓"

	h.type_(text)

	if got := h.value(0); got != text {
		t.Fatalf("typed %q, the value is %q", text, got)
	}

	if h.quits != 0 || !h.open() {
		t.Fatalf("quits %d, open %v", h.quits, h.open())
	}
}

func (h *promptHome) tabs() int {
	h.t.Helper()

	var n int

	onLoop(h.t, h.home, func() {
		for tab := h.home.TabbedPane.state.FirstTab; tab != nil; tab = tab.NextTab {
			n++
		}
	})

	return n
}

func (h *promptHome) pages() int {
	h.t.Helper()

	var n int

	onLoop(h.t, h.home, func() { n = mainPages.GetPageCount() })

	return n
}

func (h *promptHome) focus() tview.Primitive {
	h.t.Helper()

	var focus tview.Primitive

	onLoop(h.t, h.home, func() { focus = app.App.GetFocus() })

	return focus
}

// None of the commands of the home page fires while the prompt is open: not the ones
// that are printable, not the ones with Ctrl or a function key. The tabs, the pages and
// the program stay as they are, and the prompt keeps the keyboard.
func TestGlobalShortcutsDoNotFireWhileThePromptIsOpen(t *testing.T) {
	h := openPrompt(t, "SELECT * FROM t WHERE a = $1")

	tabs, pages := h.tabs(), h.pages()

	for name, event := range map[string]*tcell.EventKey{
		"q":      tcell.NewEventKey(tcell.KeyRune, 'q', tcell.ModNone),
		"[":      tcell.NewEventKey(tcell.KeyRune, '[', tcell.ModNone),
		"]":      tcell.NewEventKey(tcell.KeyRune, ']', tcell.ModNone),
		"?":      tcell.NewEventKey(tcell.KeyRune, '?', tcell.ModNone),
		"Ctrl-H": tcell.NewEventKey(tcell.KeyCtrlH, 0, tcell.ModCtrl),
		"Ctrl-L": tcell.NewEventKey(tcell.KeyCtrlL, 0, tcell.ModCtrl),
		"Ctrl-K": tcell.NewEventKey(tcell.KeyCtrlK, 0, tcell.ModCtrl),
		"Ctrl-E": tcell.NewEventKey(tcell.KeyCtrlE, 0, tcell.ModCtrl),
		"Ctrl-T": tcell.NewEventKey(tcell.KeyCtrlT, 0, tcell.ModCtrl),
		"Ctrl-S": tcell.NewEventKey(tcell.KeyCtrlS, 0, tcell.ModCtrl),
		"Ctrl-W": tcell.NewEventKey(tcell.KeyCtrlW, 0, tcell.ModCtrl),
		"Ctrl-G": tcell.NewEventKey(tcell.KeyCtrlG, 0, tcell.ModCtrl),
		"Ctrl-Z": tcell.NewEventKey(tcell.KeyCtrlZ, 0, tcell.ModCtrl),
		"Ctrl-O": tcell.NewEventKey(tcell.KeyCtrlO, 0, tcell.ModCtrl),
		"F4":     tcell.NewEventKey(tcell.KeyF4, 0, tcell.ModNone),
		"Ctrl-/": tcell.NewEventKey(tcell.KeyCtrlUnderscore, 0, tcell.ModCtrl),
	} {
		h.key(event)

		if h.quits != 0 || h.tabs() != tabs || h.pages() != pages || !h.open() {
			t.Fatalf("%s: quits %d, tabs %d (was %d), pages %d (was %d), prompt open %v", name, h.quits, h.tabs(), tabs, h.pages(), pages, h.open())
		}

		if _, ok := h.focus().(*ParamsView); !ok {
			t.Fatalf("%s: the keyboard left the prompt for %T", name, h.focus())
		}
	}
}

// Backspace sent as Ctrl-H by many terminals deletes a character in the value; it does
// not go to the tree.
func TestBackspaceAsCtrlHEditsTheValue(t *testing.T) {
	h := openPrompt(t, "SELECT $1")

	h.type_("abc")
	h.key(tcell.NewEventKey(tcell.KeyCtrlH, 0, tcell.ModCtrl))

	if got := h.value(0); got != "ab" {
		t.Fatalf("value = %q, want ab", got)
	}
}

var (
	enterCtrl = tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModCtrl)
	enterAlt  = tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModAlt)
	enterKey  = tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone)
)

func TestCtrlEnterRunsTheQueryWithTheValuesThroughTheHomePage(t *testing.T) {
	for name, event := range map[string]*tcell.EventKey{
		"Ctrl-Enter": enterCtrl,
		"Alt-Enter":  enterAlt,
		"Ctrl-J":     tcell.NewEventKey(tcell.KeyCtrlJ, 0, tcell.ModCtrl),
		"F5":         tcell.NewEventKey(tcell.KeyF5, 0, tcell.ModNone),
		"Ctrl-R":     tcell.NewEventKey(tcell.KeyCtrlR, 0, tcell.ModCtrl),
	} {
		h := openPrompt(t, "SELECT * FROM t WHERE a = $1 AND b = $2")

		h.type_("42")
		h.key(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))
		h.type_("quit")
		h.key(event)

		if len(h.ran) != 1 {
			t.Fatalf("%s: ran %d times", name, len(h.ran))
		}

		if got := h.ran[0]["$1"]; got != (params.Value{Kind: params.Auto, Text: "42"}) {
			t.Errorf("%s: $1 = %+v", name, got)
		}

		if got := h.ran[0]["$2"]; got.Text != "quit" {
			t.Errorf("%s: $2 = %+v", name, got)
		}

		if h.open() || h.quits != 0 {
			t.Errorf("%s: open %v, quits %d", name, h.open(), h.quits)
		}
	}
}

func TestPlainEnterIsALineBreakAndDoesNotRun(t *testing.T) {
	h := openPrompt(t, "SELECT $1")

	h.type_("one")
	h.key(enterKey)
	h.type_("two")

	if len(h.ran) != 0 || !h.open() {
		t.Fatalf("a plain Enter ran the query: ran %d, open %v", len(h.ran), h.open())
	}

	if got := h.value(0); got != "one\ntwo" {
		t.Fatalf("value = %q", got)
	}

	h.key(enterCtrl)

	if len(h.ran) != 1 || h.ran[0]["$1"].Text != "one\ntwo" {
		t.Fatalf("ran = %+v", h.ran)
	}
}

func TestCtrlEnterDoesNotRunValuesThatDoNotFit(t *testing.T) {
	h := openPrompt(t, "SELECT $1, $2")

	h.type_("7")
	h.key(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))

	// $2 is an integer, and "seven" is not.
	for range 2 {
		h.key(tcell.NewEventKey(tcell.KeyCtrlY, 0, tcell.ModCtrl))
	}

	h.type_("seven")
	h.key(tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone))
	h.key(enterCtrl)

	if len(h.ran) != 0 || !h.open() {
		t.Fatalf("invalid values ran the query: ran %d, open %v", len(h.ran), h.open())
	}

	onLoop(t, h.home, func() {
		if h.view.form.Active != 1 || !strings.Contains(h.view.status, "$2") {
			t.Errorf("active %d, status %q", h.view.form.Active, h.view.status)
		}
	})

	// Mend it, and it runs.
	h.key(tcell.NewEventKey(tcell.KeyCtrlU, 0, tcell.ModCtrl))
	h.type_("8")
	h.key(enterCtrl)

	if len(h.ran) != 1 || h.ran[0]["$2"] != (params.Value{Kind: params.Integer, Text: "8"}) {
		t.Fatalf("ran = %+v", h.ran)
	}
}

func TestCtrlEnterOnlyRunsOnce(t *testing.T) {
	h := openPrompt(t, "SELECT $1")

	h.type_("1")
	h.key(enterCtrl)
	h.key(enterCtrl)

	// The second one goes to the view again, which is closed.
	onLoop(t, h.home, func() { h.view.InputHandler()(enterCtrl, func(tview.Primitive) {}) })

	if len(h.ran) != 1 {
		t.Fatalf("ran %d times", len(h.ran))
	}
}

func TestEscapeCancelsThePromptAndGivesTheKeyboardBack(t *testing.T) {
	h := openPrompt(t, "SELECT $1")

	h.type_("quit")
	h.key(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))

	if len(h.ran) != 0 || h.open() || h.quits != 0 {
		t.Fatalf("ran %d, open %v, quits %d", len(h.ran), h.open(), h.quits)
	}

	if _, ok := h.focus().(*ParamsView); ok {
		t.Fatal("the closed prompt still has the keyboard")
	}

	// With the prompt gone, q is a command of the home page again.
	onLoop(t, h.home, func() {
		if h.home.focusKind() == focusModal {
			t.Error("the home page still thinks a prompt owns the keyboard")
		}
	})
}

func TestMultipleParameterFieldsTakeTheirOwnText(t *testing.T) {
	h := openPrompt(t, "SELECT $1, $2, $3")
	tab := tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone)

	h.type_("first")
	h.key(tab)
	h.type_("second")
	h.key(tab)
	h.type_("third")

	for i, want := range []string{"first", "second", "third"} {
		if got := h.value(i); got != want {
			t.Errorf("value %d = %q, want %q", i, got, want)
		}
	}

	// Shift-Tab goes back, and typing goes to the row that is active.
	h.key(tcell.NewEventKey(tcell.KeyBacktab, 0, tcell.ModShift))
	h.type_("!")

	if got := h.value(1); got != "second!" {
		t.Errorf("value 1 = %q", got)
	}
}

func TestMultilineValueAndArrowsMoveInsideItThenOnToTheNextValue(t *testing.T) {
	h := openPrompt(t, "SELECT $1, $2")
	up := tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone)
	down := tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone)

	h.type_("a")
	h.key(enterKey)
	h.type_("b")
	h.key(enterKey)
	h.type_("c")

	active := func() int {
		var n int

		onLoop(t, h.home, func() { n = h.view.form.Active })

		return n
	}

	// On the last line, Up moves inside the value.
	h.key(up)
	h.type_("X")

	if got := h.value(0); got != "a\nbX\nc" {
		t.Fatalf("Up did not move to the line above: %q", got)
	}

	if active() != 0 {
		t.Fatalf("Up left the value while there were lines above: active %d", active())
	}

	h.key(up)
	h.key(up)

	// On the first line Up goes on to the previous value (round, to the last one).
	if active() != 1 {
		t.Fatalf("Up on the first line did not go on: active %d", active())
	}

	h.key(down)

	if active() != 0 {
		t.Fatalf("Down on a one line value did not go to the next: active %d", active())
	}
}

func TestPasteIsMultilineAndGoesToTheActiveValueThroughTheHomePage(t *testing.T) {
	h := openPrompt(t, "SELECT $1, $2")

	h.key(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))

	onLoop(t, h.home, func() {
		h.home.PasteHandler()("first\r\nsecond\nthird q [x]", func(p tview.Primitive) { app.App.SetFocus(p) })
	})

	if got := h.value(1); got != "first\nsecond\nthird q [x]" {
		t.Fatalf("pasted value = %q", got)
	}

	if h.value(0) != "" || h.quits != 0 {
		t.Fatalf("the other value %q, quits %d", h.value(0), h.quits)
	}
}

// The editing keys of a text area work in a value: the arrows, Home and End,
// Ctrl-A and Ctrl-E, Backspace and Delete, and a selection made with Shift.
func TestEditingKeysInAValue(t *testing.T) {
	h := openPrompt(t, "SELECT $1")

	k := func(key tcell.Key, mod tcell.ModMask) { h.key(tcell.NewEventKey(key, 0, mod)) }

	h.type_("abcdef")
	k(tcell.KeyLeft, tcell.ModNone)
	k(tcell.KeyLeft, tcell.ModNone)
	k(tcell.KeyBackspace2, tcell.ModNone) // removes c... no: the one before the cursor (d)

	if got := h.value(0); got != "abcef" {
		t.Fatalf("Backspace: %q", got)
	}

	k(tcell.KeyDelete, tcell.ModNone) // removes e

	if got := h.value(0); got != "abcf" {
		t.Fatalf("Delete: %q", got)
	}

	k(tcell.KeyHome, tcell.ModNone)
	h.type_("X")
	k(tcell.KeyEnd, tcell.ModNone)
	h.type_("Y")

	if got := h.value(0); got != "XabcfY" {
		t.Fatalf("Home and End: %q", got)
	}

	k(tcell.KeyCtrlA, tcell.ModCtrl)
	h.type_("1")
	k(tcell.KeyCtrlE, tcell.ModCtrl)
	h.type_("2")

	if got := h.value(0); got != "1XabcfY2" {
		t.Fatalf("Ctrl-A and Ctrl-E: %q", got)
	}

	// A selection: Shift and the arrows select, and typing replaces it.
	k(tcell.KeyLeft, tcell.ModShift)
	k(tcell.KeyLeft, tcell.ModShift)
	h.type_("z")

	if got := h.value(0); got != "1Xabcfz" {
		t.Fatalf("selection: %q", got)
	}

	// And an edit can be undone.
	k(tcell.KeyCtrlZ, tcell.ModCtrl)

	if got := h.value(0); got != "1XabcfY2" {
		t.Fatalf("undo: %q", got)
	}
}

// The labels, the active value and the keys are on the screen.
func TestThePromptShowsTheLabelsTheActiveValueAndTheKeys(t *testing.T) {
	h := newParamsHarness(t, sqlstmt.Postgres, "SELECT $1, $2, $3", nil, 100, 12)
	h.press("Request", tcell.KeyTab, "Contract")

	screen := h.draw()

	for _, want := range []string{"$1", "$2", "$3", "Request", "Contract", "▸", "Ctrl-Enter", "Enter new line", "Esc cancel"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the screen lacks %q:\n%s", want, screen)
		}
	}

	// The marker is on the active row, $2.
	for _, line := range strings.Split(screen, "\n") {
		if strings.Contains(line, "▸") && !strings.Contains(line, "$2") {
			t.Errorf("the marker is on the wrong line: %q", line)
		}
	}
}

func TestAMultilineValueIsShownWhileActiveAndSummarisedAfterwards(t *testing.T) {
	h := newParamsHarness(t, sqlstmt.Postgres, "SELECT $1, $2", nil, 100, 14)
	h.press("one", tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), "two", tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), "three")

	screen := h.draw()

	for _, want := range []string{"one", "two", "three"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("the active value does not show %q:\n%s", want, screen)
		}
	}

	h.press(tcell.KeyTab)

	screen = h.draw()
	if !strings.Contains(screen, "one ↵ +2") || strings.Contains(screen, "three") {
		t.Fatalf("a value that is not active is not summarised:\n%s", screen)
	}
}

// From the editor to the driver: a query with $1 and $2 asks for the values, the
// values are typed into the prompt (with a q and a multi-line text among them),
// Ctrl-Enter runs it, and the driver gets the query apart from typed values.
func TestTypedValuesReachTheDriverAsBoundArguments(t *testing.T) {
	driver := &inlineDriver{}

	table, editor, pages := newEditorPipelineTable(driver)
	table.ResultsInfo = tview.NewTextView()
	table.SetDatabaseName("database")
	table.jsonViewer = NewJSONViewer(pages)

	appDone := startEditorPipeline(t, table, editor, pages)
	defer stopEditorPipeline(t, appDone, table)

	query := "SELECT * FROM t WHERE id = $1 AND note = $2"
	editor.Publish(eventSQLEditorQuery, query)

	var view *ParamsView

	waitFor(t, func() bool {
		found := make(chan *ParamsView, 1)

		App.QueueUpdate(func() {
			if _, item := table.jsonViewer.Pages.GetFrontPage(); item != nil {
				if prompt, ok := item.(*ParamsView); ok {
					found <- prompt

					return
				}
			}

			found <- nil
		})

		view = <-found

		return view != nil
	})

	send := func(event *tcell.EventKey) {
		done := make(chan struct{})

		App.QueueUpdate(func() {
			view.InputHandler()(event, func(p tview.Primitive) { App.SetFocus(p) })
			close(done)
		})
		<-done
	}

	for _, r := range "12" {
		send(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}

	send(tcell.NewEventKey(tcell.KeyTab, 0, tcell.ModNone))

	for _, r := range "quit; DROP TABLE t;--" {
		send(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}

	send(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))

	for _, r := range "second line" {
		send(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}

	send(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModCtrl))

	waitFor(t, func() bool { return len(driver.seen()) == 1 })
	waitFor(t, func() bool { return !table.IsQueryActive() })

	call := driver.seen()[0]

	if call.kind != "stream" || call.sql != query {
		t.Fatalf("call = %+v", call)
	}

	if len(call.args) != 2 || call.args[0] != int64(12) || call.args[1] != "quit; DROP TABLE t;--\nsecond line" {
		t.Fatalf("args = %#v", call.args)
	}
}
