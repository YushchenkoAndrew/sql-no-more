package components

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/coltype"
	"github.com/jorgerojas26/lazysql/internal/inspector"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

func inspectorTestRows() inspector.Rows {
	column := func(typeName string) coltype.Column {
		return coltype.Column{TypeName: typeName, Type: coltype.Parse(typeName)}
	}

	row := func(id, name, doc string, nullName bool) []inspector.Field {
		return []inspector.Field{
			{Column: 0, Name: "id", Text: id, Type: column("int8"), PrimaryKey: true},
			{Column: 1, Name: "name", Text: name, Null: nullName, Type: column("varchar(40)")},
			{Column: 2, Name: "owner_id", Text: "7", Type: column("int8"), ForeignKey: &inspector.ForeignKey{Table: "users", Columns: []string{"id"}}},
			{Column: 3, Name: "doc", Text: doc, Type: column("jsonb")},
			{Column: 4, Name: "note", Text: ""},
		}
	}

	return inspector.Rows{
		row("1", "ann", `{"a":[1,2],"b":"needle"}`, false),
		row("2", "", "plain\nneedle second\nline three", true),
		row("3", "cy", `[]`, false),
	}
}

type inspectorHarness struct {
	t      *testing.T
	view   *InspectorView
	pages  *tview.Pages
	screen tcell.SimulationScreen
	jumped []string
	closed bool
	copied []string
}

func newInspectorHarness(t *testing.T, rows inspector.Source, row int) *inspectorHarness {
	t.Helper()

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}

	screen.SetSize(100, 30)
	t.Cleanup(screen.Fini)

	h := &inspectorHarness{t: t, pages: tview.NewPages(), screen: screen}
	h.view = NewInspectorView(h.pages, rows, row, sqlstmt.Postgres)
	h.view.jump = func(row int, field inspector.Field) bool {
		h.jumped = append(h.jumped, fmt.Sprintf("%d:%s", row, field.Name))

		return true
	}
	h.view.onClose = func() { h.closed = true }
	h.view.write = func(text string) error {
		h.copied = append(h.copied, text)

		return nil
	}
	h.view.Show(tview.NewBox())

	return h
}

// draw draws the view and returns the screen as text.
func (h *inspectorHarness) draw() string {
	h.t.Helper()

	h.screen.Clear()
	h.view.SetRect(0, 0, 100, 30)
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

func (h *inspectorHarness) press(keys ...any) {
	h.t.Helper()

	for _, key := range keys {
		var event *tcell.EventKey

		switch k := key.(type) {
		case rune:
			event = tcell.NewEventKey(tcell.KeyRune, k, tcell.ModNone)
		case tcell.Key:
			event = tcell.NewEventKey(k, 0, tcell.ModNone)
		}

		h.view.InputHandler()(event, func(tview.Primitive) {})
	}
}

func (h *inspectorHarness) typeText(text string) {
	h.t.Helper()

	for _, r := range text {
		h.press(r)
	}
}

func TestInspectorViewDrawsFieldsAndTheValue(t *testing.T) {
	h := newInspectorHarness(t, inspectorTestRows(), 0)
	screen := h.draw()

	for _, want := range []string{"Inspector", "row 1 of 3", "Fields 5/5", "PK id", "name", "FK owner_id", "doc", "note", "empty"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the screen does not show %q:\n%s", want, screen)
		}
	}

	// the value of the first field is drawn on the right, with its type
	if !strings.Contains(screen, "id · int8 · primary key") {
		t.Errorf("the head of the value:\n%s", screen)
	}
}

func TestInspectorViewMovesBetweenFieldsAndShowsTheirValues(t *testing.T) {
	h := newInspectorHarness(t, inspectorTestRows(), 0)

	h.press('j', 'j', 'j')

	screen := h.draw()

	if !strings.Contains(screen, "doc · jsonb") || !strings.Contains(screen, `"needle"`) {
		t.Errorf("the value of doc is formatted JSON:\n%s", screen)
	}

	if !strings.Contains(screen, "\"a\": [") {
		t.Errorf("it is indented:\n%s", screen)
	}

	h.press('G')

	if !strings.Contains(h.draw(), "note · ") && !strings.Contains(h.draw(), "(empty string)") {
		t.Errorf("an empty string is said to be one:\n%s", h.draw())
	}

	h.press('g')

	if !strings.Contains(h.draw(), "id · int8") {
		t.Errorf("g goes to the first field")
	}
}

func TestInspectorViewRowNavigationKeepsTheFieldAndDoesNotClose(t *testing.T) {
	h := newInspectorHarness(t, inspectorTestRows(), 0)

	h.press('j') // name
	h.press(']')

	screen := h.draw()

	if !strings.Contains(screen, "row 2 of 3") {
		t.Errorf("the next row:\n%s", screen)
	}

	// name of the second row is NULL, and that is not an empty string
	if !strings.Contains(screen, "NULL") || strings.Contains(screen, "(empty string)") && !strings.Contains(screen, "name · varchar") {
		t.Errorf("NULL:\n%s", screen)
	}

	if !strings.Contains(screen, "name · varchar(40)") {
		t.Errorf("the cursor stayed on name:\n%s", screen)
	}

	if h.closed {
		t.Errorf("the view is still open")
	}

	h.press('[', '[')

	if !strings.Contains(h.draw(), "row 1 of 3") || !strings.Contains(h.draw(), "no more rows") {
		t.Errorf("stopping at the first row says so:\n%s", h.draw())
	}
}

func TestInspectorViewFilterAndEscape(t *testing.T) {
	h := newInspectorHarness(t, inspectorTestRows(), 0)

	h.press('/')
	h.typeText("OWN")

	screen := h.draw()

	if !strings.Contains(screen, "Fields 1/5") || !strings.Contains(screen, "filter fields: OWN") {
		t.Errorf("filtering as it is typed:\n%s", screen)
	}

	// Escape leaves the prompt and the filter with it; it does not close the view
	h.press(tcell.KeyEscape)

	if h.closed || !strings.Contains(h.draw(), "Fields 5/5") {
		t.Errorf("Escape closes the prompt first: closed=%v\n%s", h.closed, h.draw())
	}

	// Enter keeps the filter
	h.press('/')
	h.typeText("doc")
	h.press(tcell.KeyEnter)

	if h.closed || !strings.Contains(h.draw(), "Fields 1/5") {
		t.Errorf("Enter keeps the filter:\n%s", h.draw())
	}

	// a filter that matches nothing says so
	h.press('/')
	h.typeText("zzz")
	h.press(tcell.KeyEnter)

	if !strings.Contains(h.draw(), "no field matches the filter") {
		t.Errorf("nothing matches:\n%s", h.draw())
	}

	h.press(tcell.KeyEscape)

	if !h.closed {
		t.Errorf("Escape closes the view")
	}
}

func TestInspectorViewSearchInTheValue(t *testing.T) {
	h := newInspectorHarness(t, inspectorTestRows(), 1)

	h.press('j', 'j', 'j') // doc
	h.press(tcell.KeyTab)
	h.press('/')
	h.typeText("needle")
	h.press(tcell.KeyEnter)

	screen := h.draw()

	if !strings.Contains(screen, "/needle: 1 of 1 matches") {
		t.Errorf("one match:\n%s", screen)
	}

	// the value has three lines; the match is on the second
	if !strings.Contains(screen, "needle second") {
		t.Errorf("the value:\n%s", screen)
	}

	h.press('n')

	if !strings.Contains(h.draw(), "1 of 1") {
		t.Errorf("n goes round")
	}

	// the first Escape ends the search, the second closes the view
	h.press(tcell.KeyEscape)

	if h.closed || strings.Contains(h.draw(), "/needle") {
		t.Errorf("the first Escape ends the search")
	}

	h.press(tcell.KeyEscape)

	if !h.closed {
		t.Errorf("the second one closes")
	}
}

func TestInspectorViewSearchWithoutAMatch(t *testing.T) {
	h := newInspectorHarness(t, inspectorTestRows(), 0)

	h.press(tcell.KeyTab, '/')
	h.typeText("zzz")
	h.press(tcell.KeyEnter)

	if !strings.Contains(h.draw(), "no match") {
		t.Errorf("no match is said:\n%s", h.draw())
	}

	h.press('n')

	if h.closed {
		t.Errorf("n without a match does nothing")
	}
}

func TestInspectorViewCopies(t *testing.T) {
	h := newInspectorHarness(t, inspectorTestRows(), 0)
	h.press('j', 'j', 'j') // doc: {"a":[1,2],"b":"needle"}
	h.press('y', 'Y', 'S')

	if len(h.copied) != 3 {
		t.Fatalf("copied %q", h.copied)
	}

	if h.copied[0] != `{"a":[1,2],"b":"needle"}` {
		t.Errorf("raw: %q", h.copied[0])
	}

	if !strings.HasPrefix(h.copied[1], "{\n  \"a\": [") {
		t.Errorf("as shown: %q", h.copied[1])
	}

	if h.copied[2] != `'{"a":[1,2],"b":"needle"}'` {
		t.Errorf("as SQL: %q", h.copied[2])
	}

	// a number is a number in SQL, and NULL is NULL
	h.copied = nil
	h.press('g', 'S')

	if len(h.copied) != 1 || h.copied[0] != "1" {
		t.Errorf("the id as SQL: %q", h.copied)
	}

	h.press(']', 'j', 'S')

	if len(h.copied) != 2 || h.copied[1] != "NULL" {
		t.Errorf("NULL as SQL: %q", h.copied)
	}
}

func TestInspectorViewTreeAndPaths(t *testing.T) {
	h := newInspectorHarness(t, inspectorTestRows(), 0)
	h.press('j', 'j', 'j') // doc
	h.press('p')

	if len(h.copied) != 0 || !strings.Contains(h.draw(), "t shows the value as a tree") {
		t.Errorf("a path needs the tree: %q", h.copied)
	}

	h.press('t', tcell.KeyTab)

	// the lines are {, "a": [, 1, so two lines down is the first element
	h.press('j', 'j')
	h.press('p', 'P')

	if len(h.copied) != 2 || h.copied[0] != "$.a[0]" || h.copied[1] != "'{a,0}'" {
		t.Errorf("paths: %q", h.copied)
	}

	if !strings.Contains(h.draw(), "$.a[0]") {
		t.Errorf("the footer shows the path:\n%s", h.draw())
	}

	// t again goes back to the text
	h.press('t')

	if strings.Contains(h.draw(), "$.a[0]") {
		t.Errorf("the tree is off")
	}
}

func TestInspectorViewForeignKeyJump(t *testing.T) {
	h := newInspectorHarness(t, inspectorTestRows(), 1)

	h.press('j', 'j') // owner_id
	h.press(tcell.KeyEnter)

	if len(h.jumped) != 1 || h.jumped[0] != "1:owner_id" || !h.closed {
		t.Errorf("jumped %v closed %v", h.jumped, h.closed)
	}

	// a field that is not a foreign key does not jump
	h = newInspectorHarness(t, inspectorTestRows(), 1)
	h.press(tcell.KeyEnter)

	if len(h.jumped) != 0 || h.closed {
		t.Errorf("a plain field jumped")
	}

	// a NULL foreign key points nowhere
	rows := inspector.Rows{{
		{Name: "ref", Null: true, ForeignKey: &inspector.ForeignKey{Table: "t", Columns: []string{"id"}}},
	}}

	h = newInspectorHarness(t, rows, 0)
	h.press(tcell.KeyEnter)

	if len(h.jumped) != 0 || h.closed {
		t.Errorf("NULL jumped")
	}
}

func TestInspectorViewGoesWhenItsRowsAreReplaced(t *testing.T) {
	h := newInspectorHarness(t, inspectorTestRows(), 0)

	stale := false
	h.view.stale = func() bool { return stale }

	h.press('j')

	if h.closed {
		t.Fatal("not stale yet")
	}

	stale = true

	if !strings.Contains(h.draw(), "The result changed") {
		t.Errorf("a stale view says so:\n%s", h.draw())
	}

	// nothing else is done with the old rows: the key closes it
	h.copied = nil
	h.press('y')

	if !h.closed || len(h.copied) != 0 {
		t.Errorf("closed=%v copied=%q", h.closed, h.copied)
	}
}

func TestInspectorViewAWideRowDrawsOnlyWhatIsShown(t *testing.T) {
	fields := make([]inspector.Field, 2000)
	for i := range fields {
		fields[i] = inspector.Field{Column: i, Name: fmt.Sprintf("col_%04d", i), Text: "x"}
	}

	source := &inspectorCountingSource{rows: inspector.Rows{fields}}
	h := newInspectorHarness(t, source, 0)

	h.draw()

	for i := 0; i < 50; i++ {
		h.press('j')
	}

	screen := h.draw()

	if !strings.Contains(screen, "col_0050") || strings.Contains(screen, "col_0000") {
		t.Errorf("the list scrolled with the cursor:\n%s", screen)
	}

	if source.reads != 1 {
		t.Errorf("the row was read %d times; moving between fields does not read it", source.reads)
	}

	h.press('G')

	if !strings.Contains(h.draw(), "col_1999") {
		t.Errorf("the last field:\n%s", h.draw())
	}
}

type inspectorCountingSource struct {
	rows  inspector.Rows
	reads int
}

func (s *inspectorCountingSource) Len() int { return s.rows.Len() }

func (s *inspectorCountingSource) Row(i int) []inspector.Field {
	s.reads++

	return s.rows.Row(i)
}

func TestInspectorViewWrapsAndNumbersALongValue(t *testing.T) {
	lines := make([]string, 40)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d %s", i+1, strings.Repeat("w ", 60))
	}

	rows := inspector.Rows{{{Name: "text", Text: strings.Join(lines, "\n")}}}
	h := newInspectorHarness(t, rows, 0)

	h.press('w') // off: it starts on, as the JSON viewer does by config
	h.press('w')

	screen := h.draw()

	if !strings.Contains(screen, " 1 line 1 ") || !strings.Contains(screen, " 2 line 2 ") {
		t.Errorf("lines are numbered:\n%s", screen)
	}

	h.press(tcell.KeyTab, 'G')

	if !strings.Contains(h.draw(), "40 line 40") {
		t.Errorf("the end of a long value:\n%s", h.draw())
	}

	h.press('r')

	if !strings.Contains(h.draw(), "raw") {
		t.Errorf("raw mode is said:\n%s", h.draw())
	}
}

func TestInspectorGroupKeysAreUnique(t *testing.T) {
	// Pressing a key does one thing: no key is bound twice in the Inspector.
	seen := map[string]string{}

	for _, bind := range inspectorBinds() {
		key := bind.Key.String()
		if previous, ok := seen[key]; ok {
			t.Errorf("%s is bound to %s and to %s", key, previous, bind.Cmd)
		}

		seen[key] = bind.Cmd.String()

		if bind.Cmd.String() == "Unknown" || bind.Description == "" {
			t.Errorf("%s has no name or no description", key)
		}
	}
}
