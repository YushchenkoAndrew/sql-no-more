package components

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/params"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// ctrlEnter is the key that runs the query. A plain Enter is a line break.
var ctrlEnter = tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModCtrl)

type paramsHarness struct {
	t      *testing.T
	view   *ParamsView
	screen tcell.SimulationScreen
	ran    []map[string]params.Value
	closed int
	width  int
	height int
}

func newParamsHarness(t *testing.T, d sqlstmt.Dialect, sql string, remembered map[string]params.Value, width, height int) *paramsHarness {
	t.Helper()

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}

	screen.SetSize(width, height)
	t.Cleanup(screen.Fini)

	h := &paramsHarness{t: t, screen: screen, width: width, height: height}
	h.view = NewParamsView(tview.NewPages(), sql, params.NewForm(params.Find(d, sql), remembered), func(values map[string]params.Value) {
		h.ran = append(h.ran, values)
	})
	h.view.onClose = func() { h.closed++ }
	h.view.Show(tview.NewBox())

	return h
}

func (h *paramsHarness) draw() string {
	h.t.Helper()

	h.screen.Clear()
	h.view.SetRect(0, 0, h.width, h.height)
	h.view.Draw(h.screen)
	h.screen.Show()

	cells, width, height := h.screen.GetContents()

	var out strings.Builder

	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if runes := cells[y*width+x].Runes; len(runes) > 0 {
				out.WriteRune(runes[0])
			} else {
				out.WriteByte(' ')
			}
		}

		out.WriteByte('\n')
	}

	return out.String()
}

func (h *paramsHarness) press(keys ...any) {
	h.t.Helper()

	for _, key := range keys {
		var event *tcell.EventKey

		switch k := key.(type) {
		case *tcell.EventKey:
			event = k
		case rune:
			event = tcell.NewEventKey(tcell.KeyRune, k, tcell.ModNone)
		case tcell.Key:
			event = tcell.NewEventKey(k, 0, tcell.ModNone)
		case string:
			for _, r := range k {
				h.press(r)
			}

			continue
		}

		h.view.InputHandler()(event, func(tview.Primitive) {})
	}
}

func TestParamsViewDrawsTheQueryTheNamesAndTheTypes(t *testing.T) {
	h := newParamsHarness(t, sqlstmt.Postgres, "select * from orders\nwhere id = $1 and name = $2", nil, 90, 14)
	screen := h.draw()

	for _, want := range []string{"select * from orders …", "$1", "$2", "[auto]", "▸", "never part of its text", "Query values"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the screen lacks %q:\n%s", want, screen)
		}
	}
}

func TestParamsViewTypesIntoTheActiveValueAndRuns(t *testing.T) {
	h := newParamsHarness(t, sqlstmt.Postgres, "select $1, $2", nil, 90, 12)

	h.press("42", tcell.KeyTab, "O'Brien; drop table x", ctrlEnter)

	if len(h.ran) != 1 {
		t.Fatalf("ran %d times", len(h.ran))
	}
	if got := h.ran[0]["$1"]; got != (params.Value{Kind: params.Auto, Text: "42"}) {
		t.Errorf("$1 = %+v", got)
	}
	if got := h.ran[0]["$2"]; got.Text != "O'Brien; drop table x" {
		t.Errorf("$2 = %+v", got)
	}
	if h.closed != 1 {
		t.Errorf("closed %d times", h.closed)
	}

	bound, err := params.Bind("select $1, $2", params.Find(sqlstmt.Postgres, "select $1, $2"), h.ran[0], func(i int) string { return fmt.Sprintf("$%d", i) })
	if err != nil || bound.Args[0] != int64(42) || bound.Args[1] != "O'Brien; drop table x" || strings.Contains(bound.SQL, "drop") {
		t.Fatalf("bound = %+v, %v", bound, err)
	}
}

func TestParamsViewMovesBetweenValues(t *testing.T) {
	h := newParamsHarness(t, sqlstmt.Postgres, "select $1, $2, $3", nil, 90, 12)

	h.press(tcell.KeyTab, tcell.KeyDown)
	if h.view.form.Active != 2 {
		t.Fatalf("active = %d", h.view.form.Active)
	}
	h.press(tcell.KeyTab)
	if h.view.form.Active != 0 {
		t.Fatalf("goes round: active = %d", h.view.form.Active)
	}
	h.press(tcell.KeyBacktab)
	if h.view.form.Active != 2 {
		t.Fatalf("Shift-Tab: active = %d", h.view.form.Active)
	}
	h.press(tcell.KeyUp)
	if h.view.form.Active != 1 {
		t.Fatalf("Up: active = %d", h.view.form.Active)
	}

	// What is typed goes to the row that is active.
	h.press("x")
	if h.view.form.Rows[1].Value.Text != "x" || h.view.form.Rows[0].Value.Text != "" {
		t.Fatalf("rows = %+v", h.view.form.Rows)
	}
}

func TestParamsViewDoesNotRunWithAValueThatDoesNotFit(t *testing.T) {
	h := newParamsHarness(t, sqlstmt.Postgres, "select $1, $2", nil, 90, 12)

	h.press(tcell.KeyTab)                   // on $2
	h.press(tcell.KeyCtrlY, tcell.KeyCtrlY) // text, integer
	h.press("abc")
	h.press(tcell.KeyUp) // away from it
	h.press(ctrlEnter)

	if len(h.ran) != 0 || h.closed != 0 {
		t.Fatalf("a value that does not fit must not run: ran %d, closed %d", len(h.ran), h.closed)
	}
	if h.view.form.Active != 1 {
		t.Fatalf("the keyboard should go to the value that is wrong, active = %d", h.view.form.Active)
	}

	screen := h.draw()
	if !strings.Contains(screen, "$2: not an integer") || !strings.Contains(screen, "[integer]") {
		t.Fatalf("the problem is not said:\n%s", screen)
	}

	// Mend it.
	h.press(tcell.KeyCtrlU) // the field clears its text
	h.press("7", ctrlEnter)
	if len(h.ran) != 1 || h.ran[0]["$2"] != (params.Value{Kind: params.Integer, Text: "7"}) {
		t.Fatalf("ran = %+v", h.ran)
	}
}

func TestParamsViewNull(t *testing.T) {
	h := newParamsHarness(t, sqlstmt.Postgres, "select $1", nil, 90, 10)

	h.press("keep me", tcell.KeyCtrlN)
	if screen := h.draw(); !strings.Contains(screen, "NULL") || !strings.Contains(screen, "[null]") {
		t.Fatalf("NULL is not shown:\n%s", screen)
	}

	h.press(tcell.KeyCtrlN) // back
	if h.view.form.Rows[0].Value.Kind != params.Auto || h.view.form.Rows[0].Value.Text != "keep me" {
		t.Fatalf("row = %+v", h.view.form.Rows[0])
	}

	h.press(tcell.KeyCtrlN, ctrlEnter)
	if len(h.ran) != 1 || h.ran[0]["$1"].Kind != params.Null {
		t.Fatalf("ran = %+v", h.ran)
	}
}

func TestParamsViewEscapeRunsNothing(t *testing.T) {
	h := newParamsHarness(t, sqlstmt.Postgres, "select $1", nil, 90, 10)

	h.press("5", tcell.KeyEscape)

	if len(h.ran) != 0 || h.closed != 1 {
		t.Fatalf("ran %d, closed %d", len(h.ran), h.closed)
	}
}

func TestParamsViewStartsFromWhatWasTypedBefore(t *testing.T) {
	remembered := map[string]params.Value{"$1": {Kind: params.Integer, Text: "9"}, "$2": {Kind: params.Null}}
	h := newParamsHarness(t, sqlstmt.Postgres, "select $1, $2", remembered, 90, 10)

	screen := h.draw()
	if !strings.Contains(screen, "9") || !strings.Contains(screen, "[integer]") || !strings.Contains(screen, "NULL") {
		t.Fatalf("the values are not there:\n%s", screen)
	}

	h.press(ctrlEnter)
	if len(h.ran) != 1 || h.ran[0]["$1"].Text != "9" || h.ran[0]["$2"].Kind != params.Null {
		t.Fatalf("ran = %+v", h.ran)
	}
}

func TestParamsViewWithManyValuesKeepsTheActiveOneInView(t *testing.T) {
	var sql strings.Builder
	sql.WriteString("select ")
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&sql, "$%d, ", i)
	}
	sql.WriteString("1")

	h := newParamsHarness(t, sqlstmt.Postgres, sql.String(), nil, 80, 12)

	for i := 0; i < 25; i++ {
		h.press(tcell.KeyTab)
	}

	screen := h.draw()
	if !strings.Contains(screen, "$26") || !strings.Contains(screen, "26 of 40") {
		t.Fatalf("the active value is not shown:\n%s", screen)
	}

	h.press(tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyBacktab)
	if screen = h.draw(); !strings.Contains(screen, "$16") {
		t.Fatalf("scrolling back:\n%s", screen)
	}
}

func TestParamsViewPasteKeepsTheLinesAndGoesToTheActiveValue(t *testing.T) {
	h := newParamsHarness(t, sqlstmt.Postgres, "select $1, $2", nil, 90, 10)

	h.press(tcell.KeyTab)
	h.view.PasteHandler()("first\r\nsecond\nthird", func(tview.Primitive) {})

	if got := h.view.form.Rows[1].Value.Text; got != "first\nsecond\nthird" {
		t.Fatalf("pasted = %q", got)
	}
	if h.view.form.Rows[0].Value.Text != "" {
		t.Fatal("the other value is untouched")
	}
}

func TestParamsViewIsSafeInATinyWindowAndWithLongText(t *testing.T) {
	for _, size := range [][2]int{{0, 0}, {1, 1}, {10, 3}, {21, 5}, {40, 6}} {
		h := newParamsHarness(t, sqlstmt.MySQL, "select ?, :name -- "+strings.Repeat("é", 300), nil, size[0], size[1])
		h.press(strings.Repeat("ü", 400), tcell.KeyCtrlY, tcell.KeyTab, tcell.KeyCtrlN)
		_ = h.draw()
	}

	h := newParamsHarness(t, sqlstmt.Postgres, "select $1", nil, 60, 10)
	h.press(strings.Repeat("w", 600))
	if !strings.Contains(h.draw(), "▸") {
		t.Fatal("the row is not drawn")
	}
}

func TestParamsViewFocusFollowsTheActiveValue(t *testing.T) {
	h := newParamsHarness(t, sqlstmt.Postgres, "select $1, $2", nil, 90, 10)

	h.view.Focus(func(tview.Primitive) {})
	if !h.view.HasFocus() || !h.view.inputs[0].HasFocus() || h.view.inputs[1].HasFocus() {
		t.Fatal("the first value has the keyboard")
	}

	h.press(tcell.KeyTab)
	if h.view.inputs[0].HasFocus() || !h.view.inputs[1].HasFocus() {
		t.Fatal("the second value has the keyboard now")
	}

	h.view.Blur()
	for _, in := range h.view.inputs {
		in.Blur()
	}
	if h.view.HasFocus() {
		t.Fatal("nothing has the keyboard")
	}
}
