package components

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/cellmark"
)

func TestPeekFieldsKnowsNullEmptyAndLineBreaks(t *testing.T) {
	fields := peekFields(
		[]string{"id", "note", "deleted_at", "name", "extra"},
		[]string{"7", "first\nsecond\tthird", cellmark.Null, cellmark.Empty},
	)

	if len(fields) != 5 {
		t.Fatalf("a field for each column: %v", fields)
	}

	if fields[0].Text != "7" || fields[1].Text != "first⏎second⇥third" {
		t.Errorf("text: %+v %+v", fields[0], fields[1])
	}

	if !fields[2].Null || fields[2].Text != "" {
		t.Errorf("NULL is not a text: %+v", fields[2])
	}

	if !fields[3].Empty || !fields[4].Empty {
		t.Errorf("an empty string and a value that is missing are empty: %+v %+v", fields[3], fields[4])
	}

	// The text NULL is a value like any other: only the marker is NULL.
	if got := peekFields([]string{"word"}, []string{"NULL"}); got[0].Null || got[0].Text != "NULL" {
		t.Errorf("the word NULL is not NULL: %+v", got[0])
	}
}

func TestPeekLineCutsTheValueAndNotTheName(t *testing.T) {
	long := strings.Repeat("x", 200)
	line := peekLine(peekField{Name: "description", Text: long}, 11, 40, "[red]", "[gray]")

	plain := stripTags(line)
	if !strings.HasPrefix(plain, "description  ") || !strings.HasSuffix(plain, "…") {
		t.Errorf("name, two blanks, the value cut with …: %q", plain)
	}

	if width := tview.TaggedStringWidth(plain); width > 40 {
		t.Errorf("the line is wider than the window: %d: %q", width, plain)
	}

	if got := stripTags(peekLine(peekField{Name: "n", Null: true}, 1, 40, "", "")); got != "n  NULL" {
		t.Errorf("a NULL: %q", got)
	}

	if got := stripTags(peekLine(peekField{Name: "n", Empty: true}, 1, 40, "", "")); got != "n  (empty)" {
		t.Errorf("an empty value: %q", got)
	}

	// Tags typed in a value are shown as they are, not taken as colours.
	if got := peekLine(peekField{Name: "n", Text: "[red]boom"}, 1, 40, "", ""); stripTags(got) != "n  [red]boom" {
		t.Errorf("a value that looks like a colour tag is shown as it is: %q", stripTags(got))
	}
}

// stripTags is the text of a line as it is drawn: the colour tags taken out and
// the escaped brackets given back.
func stripTags(line string) string {
	view := tview.NewTextView().SetDynamicColors(true)
	view.SetText(line)

	return strings.TrimRight(view.GetText(true), "\n")
}

func TestPeekNameWidthIsBounded(t *testing.T) {
	fields := []peekField{{Name: "id"}, {Name: strings.Repeat("n", 90)}}

	if got := peekNameWidth(fields, 28); got != 28 {
		t.Errorf("a very long name does not push the values away: %d", got)
	}

	if got := peekNameWidth(fields[:1], 28); got != 2 {
		t.Errorf("the longest name: %d", got)
	}
}

func TestPeekWhatNamesTheRowThatIsLookedFor(t *testing.T) {
	got := peekWhat("public.users", []string{"id", "tenant"}, []string{"42", "acme"})

	if got != "public.users · id = 42, tenant = acme" {
		t.Errorf("title: %q", got)
	}
}

// --- the window -------------------------------------------------------------

type peekHarness struct {
	t      *testing.T
	view   *ForeignKeyPeekView
	pages  *tview.Pages
	screen tcell.SimulationScreen
	went   int
	closed int
}

func newPeekHarness(t *testing.T) *peekHarness {
	t.Helper()

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}

	screen.SetSize(110, 30)
	t.Cleanup(screen.Fini)

	h := &peekHarness{t: t, screen: screen, pages: tview.NewPages()}
	h.view = NewForeignKeyPeekView(h.pages, peekSource{
		title:  "public.users · id = 42",
		goTo:   func() { h.went++ },
		closed: func() { h.closed++ },
	})
	h.view.Show(tview.NewBox())

	return h
}

func (h *peekHarness) draw() string {
	h.t.Helper()

	h.screen.Clear()
	h.view.Grid.SetRect(0, 0, 110, 30)
	h.view.Grid.Draw(h.screen)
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

func (h *peekHarness) mustShow(wants ...string) string {
	h.t.Helper()

	screen := h.draw()

	for _, want := range wants {
		if !strings.Contains(screen, want) {
			h.t.Errorf("the screen lacks %q:\n%s", want, screen)
		}
	}

	return screen
}

func (h *peekHarness) press(keys ...any) {
	h.t.Helper()

	for _, key := range keys {
		var event *tcell.EventKey

		switch k := key.(type) {
		case rune:
			event = tcell.NewEventKey(tcell.KeyRune, k, tcell.ModNone)
		case tcell.Key:
			event = tcell.NewEventKey(k, 0, tcell.ModNone)
		}

		h.view.text.InputHandler()(event, func(tview.Primitive) {})
	}
}

func TestThePeekOpensAtOnceAndSaysItIsLoading(t *testing.T) {
	h := newPeekHarness(t)

	h.mustShow("public.users · id = 42", "Loading the row", "Esc close")

	if !h.pages.HasPage(pageNameForeignKeyPeek) {
		t.Error("the window is on the pages")
	}

	// Enter has nothing to go to yet.
	h.press(tcell.KeyEnter)

	if h.went != 0 || h.view.Closed() {
		t.Errorf("Enter while loading: went %d, closed %v", h.went, h.view.Closed())
	}
}

func TestThePeekShowsTheRowAndEnterGoesToIt(t *testing.T) {
	h := newPeekHarness(t)

	h.view.SetRow([]string{"id", "name", "deleted_at"}, []string{"42", "Ann", cellmark.Null}, false)
	h.mustShow("id", "42", "name", "Ann", "deleted_at", "NULL", "Enter go to the row")

	h.press(tcell.KeyEnter)

	if h.went != 1 || h.closed != 1 || h.pages.HasPage(pageNameForeignKeyPeek) {
		t.Errorf("Enter goes once and closes: went %d, closed %d", h.went, h.closed)
	}

	// Once closed, keys and late answers do nothing.
	h.press(tcell.KeyEnter)
	h.view.SetRow([]string{"id"}, []string{"1"}, false)

	if h.went != 1 || h.closed != 1 {
		t.Errorf("after it was closed: went %d, closed %d", h.went, h.closed)
	}
}

func TestThePeekClosesWithEscapeQAndK(t *testing.T) {
	for _, key := range []any{tcell.KeyEscape, 'q', 'K'} {
		h := newPeekHarness(t)
		h.view.SetRow([]string{"id"}, []string{"1"}, false)
		h.press(key)

		if !h.view.Closed() || h.closed != 1 || h.went != 0 || h.pages.HasPage(pageNameForeignKeyPeek) {
			t.Errorf("%v: closed %v, closed calls %d, went %d", key, h.view.Closed(), h.closed, h.went)
		}
	}
}

func TestThePeekSaysWhenThereIsNoRowOrItCouldNotBeRead(t *testing.T) {
	h := newPeekHarness(t)
	h.view.SetMissing("users has no row with id = 42.")
	h.mustShow("No such row", "users has no row with id = 42.")

	h.press(tcell.KeyEnter)

	if h.went != 0 || h.view.Closed() {
		t.Error("there is no row to go to")
	}

	h = newPeekHarness(t)
	h.view.SetFailed("permission denied for table users")
	h.mustShow("The row could not be read", "permission denied for table users")
}

func TestThePeekSaysThatMoreRowsMatch(t *testing.T) {
	h := newPeekHarness(t)
	h.view.SetRow([]string{"id"}, []string{"1"}, true)
	h.mustShow("More than one row matches")
}

func TestThePeekScrollsAWideRowAndStopsAtTheEnds(t *testing.T) {
	header := make([]string, 60)
	row := make([]string, 60)

	for i := range header {
		header[i] = "column_" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		row[i] = "v" + header[i]
	}

	h := newPeekHarness(t)
	h.view.SetRow(header, row, false)

	first := h.mustShow("column_aa")

	h.press('G')

	last := h.draw()
	if strings.Contains(last, "column_aa ") || !strings.Contains(last, header[59]) {
		t.Errorf("G shows the last fields:\n%s", last)
	}

	h.press('g')

	if got := h.draw(); got != first {
		t.Errorf("g is back at the top:\n%s", got)
	}

	for range 200 {
		h.press('j')
	}

	if !strings.Contains(h.draw(), header[59]) {
		t.Error("j keeps the last field in the window")
	}

	for range 200 {
		h.press('k')
	}

	if h.draw() != first {
		t.Error("k stops at the top")
	}
}

func TestThePeekOnATinyScreenDoesNotBreak(t *testing.T) {
	h := newPeekHarness(t)
	h.view.SetRow([]string{"id", "name"}, []string{"1", strings.Repeat("long ", 50)}, false)

	for _, size := range [][2]int{{1, 1}, {10, 3}, {30, 5}, {200, 80}} {
		h.screen.Clear()
		h.view.Grid.SetRect(0, 0, size[0], size[1])
		h.view.Grid.Draw(h.screen)
	}
}

// --- the table ---------------------------------------------------------------

// peekDriver is a PostgreSQL that answers GetRecords with what the test says.
type peekDriver struct {
	*drivers.Postgres

	mu       sync.Mutex
	calls    []peekCall
	rows     [][]string
	hasMore  bool
	err      error
	block    chan struct{}
	canceled chan struct{}
}

type peekCall struct {
	database, table, where string
	limit                  int
}

func newPeekDriver() *peekDriver {
	db := &drivers.Postgres{}
	db.SetProvider(drivers.DriverPostgres)

	return &peekDriver{Postgres: db, canceled: make(chan struct{}, 1)}
}

func (d *peekDriver) GetRecords(ctx context.Context, database, table, where, _ string, _, limit int) (drivers.PageResult, error) {
	d.mu.Lock()
	d.calls = append(d.calls, peekCall{database, table, where, limit})
	rows, more, err, block := d.rows, d.hasMore, d.err, d.block
	d.mu.Unlock()

	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			d.canceled <- struct{}{}

			return drivers.PageResult{}, ctx.Err()
		}
	}

	return drivers.PageResult{Rows: rows, HasNextPage: more}, err
}

func (d *peekDriver) lastCall() peekCall {
	d.mu.Lock()
	defer d.mu.Unlock()

	if len(d.calls) == 0 {
		return peekCall{}
	}

	return d.calls[len(d.calls)-1]
}

// peekTable is a table of orders with a foreign key user_id to users, and one
// row.
func peekTable(driver *peekDriver, value string) (*ResultsTable, *SQLEditor, *tview.Pages) {
	table, editor, pages := newEditorPipelineTable(driver)
	table.Home = &Home{peekOpened: func(view *ForeignKeyPeekView) { peekOf(table, view) }}

	table.SetDatabaseName("shop")
	table.state.columns = [][]string{{"Field"}, {"id"}, {"user_id"}}
	table.state.foreignKeyColumns = map[string]bool{"user_id": true}
	table.state.foreignKeyJumpTargets = map[string]foreignKeyJumpTarget{"user_id": {ReferencedTable: "public.users", ReferencedColumn: "id"}}
	table.state.fkRawCellValues = map[string]string{}

	table.SetCell(0, 0, tview.NewTableCell("id"))
	table.SetCell(0, 1, tview.NewTableCell("user_id"))
	table.SetCell(1, 0, tview.NewTableCell("1"))
	table.SetCell(1, 1, tview.NewTableCell(value))

	return table, editor, pages
}

// The windows that the tables of the tests opened, by table.
var (
	peekMu    sync.Mutex
	peekViews = map[*ResultsTable]*ForeignKeyPeekView{}
)

func peekOf(table *ResultsTable, view *ForeignKeyPeekView) {
	peekMu.Lock()
	peekViews[table] = view
	peekMu.Unlock()
}

func peekViewOf(table *ResultsTable) *ForeignKeyPeekView {
	peekMu.Lock()
	defer peekMu.Unlock()

	return peekViews[table]
}

// peekScreen is what the window of the table shows, drawn the way the screen would.
func peekScreen(table *ResultsTable) string {
	view := peekViewOf(table)
	if view == nil {
		return ""
	}

	return editorUIValue(func() string {
		screen := tcell.NewSimulationScreen("UTF-8")
		_ = screen.Init()
		defer screen.Fini()

		screen.SetSize(110, 30)
		view.Grid.SetRect(0, 0, 110, 30)
		view.Grid.Draw(screen)
		screen.Show()

		cells, width, height := screen.GetContents()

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
	})
}

func waitForPeek(t *testing.T, table *ResultsTable, want string) string {
	t.Helper()

	var screen string

	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if screen = peekScreen(table); strings.Contains(screen, want) {
			return screen
		}
	}

	t.Fatalf("the peek never showed %q:\n%s", want, screen)

	return ""
}

func TestKOnAForeignKeyShowsTheRowItPointsTo(t *testing.T) {
	driver := newPeekDriver()
	driver.rows = [][]string{{"id", "email"}, {"42", "ann@example.com"}}

	table, editor, pages := peekTable(driver, "42")
	appDone := startEditorPipeline(t, table, editor, pages)

	defer stopEditorPipeline(t, appDone, table)

	if opened := editorUIValue(func() bool { return table.peekForeignKeyAt(1, 1) }); !opened {
		t.Fatal("K on a foreign key that has a value opens the peek")
	}

	screen := waitForPeek(t, table, "ann@example.com")

	for _, want := range []string{"public.users · id = 42", "email", "Enter go to the row"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the peek lacks %q:\n%s", want, screen)
		}
	}

	call := driver.lastCall()
	if call.database != "shop" || call.table != "public.users" || call.limit != 1 || call.where != `WHERE "id" = '42'` {
		t.Errorf("what was asked of the database: %+v", call)
	}
}

func TestThePeekQuotesWhatItLooksFor(t *testing.T) {
	driver := newPeekDriver()
	driver.rows = [][]string{{"id"}}

	table, editor, pages := peekTable(driver, "x' OR '1'='1")
	appDone := startEditorPipeline(t, table, editor, pages)

	defer stopEditorPipeline(t, appDone, table)

	editorUIValue(func() bool { return table.peekForeignKeyAt(1, 1) })
	waitForPeek(t, table, "No such row")

	if where := driver.lastCall().where; where != `WHERE "id" = 'x'' OR ''1''=''1'` {
		t.Errorf("the value is a literal, not SQL: %s", where)
	}
}

func TestThePeekSaysThatTheKeyPointsToNothing(t *testing.T) {
	driver := newPeekDriver()
	driver.rows = [][]string{{"id", "email"}}

	table, editor, pages := peekTable(driver, "999")
	appDone := startEditorPipeline(t, table, editor, pages)

	defer stopEditorPipeline(t, appDone, table)

	editorUIValue(func() bool { return table.peekForeignKeyAt(1, 1) })
	waitForPeek(t, table, "public.users has no row with id = 999.")
}

func TestThePeekSaysWhyTheRowCouldNotBeRead(t *testing.T) {
	driver := newPeekDriver()
	driver.err = errors.New("permission denied for table users")

	table, editor, pages := peekTable(driver, "42")
	appDone := startEditorPipeline(t, table, editor, pages)

	defer stopEditorPipeline(t, appDone, table)

	editorUIValue(func() bool { return table.peekForeignKeyAt(1, 1) })
	waitForPeek(t, table, "permission denied for table users")
}

func TestThePeekClosedBeforeTheAnswerCancelsTheQueryAndShowsNothing(t *testing.T) {
	driver := newPeekDriver()
	driver.block = make(chan struct{})
	driver.rows = [][]string{{"id", "email"}, {"42", "late@example.com"}}

	table, editor, pages := peekTable(driver, "42")
	appDone := startEditorPipeline(t, table, editor, pages)

	defer stopEditorPipeline(t, appDone, table)

	editorUIValue(func() bool { return table.peekForeignKeyAt(1, 1) })
	waitForPeek(t, table, "Loading the row")

	// Esc, where the keyboard is: on the window.
	closeThePeek(pages)

	select {
	case <-driver.canceled:
	case <-time.After(3 * time.Second):
		t.Fatal("closing the peek did not cancel the query")
	}

	if editorUIValue(func() bool { return pages.HasPage(pageNameForeignKeyPeek) }) {
		t.Error("the peek is still open")
	}
}

// closeThePeek presses Esc where the keyboard is: on the text of the window.
func closeThePeek(pages *tview.Pages) {
	editorUIValue(func() bool {
		focus := App.GetFocus()
		if focus == nil {
			return false
		}

		focus.InputHandler()(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone), func(tview.Primitive) {})

		return true
	})
}

func TestKDoesNotPeekWhereThereIsNothingToPeekAt(t *testing.T) {
	driver := newPeekDriver()

	for name, test := range map[string]struct {
		value        string
		row, column  int
		makeNullCell bool
	}{
		"a column that is not a foreign key": {"42", 1, 0, false},
		"the header":                         {"42", 0, 1, false},
		"a NULL":                             {cellmark.Null, 1, 1, false},
	} {
		table, _, _ := peekTable(driver, test.value)

		if test.value == cellmark.Null {
			table.GetCell(1, 1).SetReference(cellmark.Null)
		}

		if table.peekForeignKeyAt(test.row, test.column) {
			t.Errorf("%s: K sorts there, it does not peek", name)
		}
	}

	if len(driver.calls) != 0 {
		t.Errorf("nothing was asked of the database: %v", driver.calls)
	}
}

func TestKOnACompositeKeyWithAMissingColumnSaysSo(t *testing.T) {
	driver := newPeekDriver()
	table, _, _ := peekTable(driver, "42")

	table.state.foreignKeyJumpTargets["user_id"] = foreignKeyJumpTarget{
		ReferencedTable: "public.users", ReferencedColumn: "id",
		Composite: []foreignKeyColumnPair{{Column: "user_id", ReferencedColumn: "id"}, {Column: "tenant_id", ReferencedColumn: "tenant"}},
	}

	if !table.peekForeignKeyAt(1, 1) {
		t.Error("a key that cannot be followed is said, and K does not sort instead")
	}

	if !strings.Contains(table.state.error, "tenant_id") {
		t.Errorf("the message: %q", table.state.error)
	}
}

func TestOnlyTheKKeyPeeksAndTheOtherSortKeysSort(t *testing.T) {
	// K and = are both "sort ascending": only K is the peek.
	driver := newPeekDriver()
	driver.rows = [][]string{{"id"}, {"42"}}

	table, editor, pages := peekTable(driver, "42")
	appDone := startEditorPipeline(t, table, editor, pages)

	defer stopEditorPipeline(t, appDone, table)

	editorUIValue(func() bool {
		table.Select(1, 1)
		table.tableInputCapture(tcell.NewEventKey(tcell.KeyRune, '=', tcell.ModNone))

		return true
	})

	if editorUIValue(func() bool { return pages.HasPage(pageNameForeignKeyPeek) }) {
		t.Fatal("= sorts, it does not peek")
	}

	editorUIValue(func() bool {
		table.tableInputCapture(tcell.NewEventKey(tcell.KeyRune, 'K', tcell.ModNone))

		return true
	})

	waitForPeek(t, table, "public.users")
}

func TestThePeekDoesNotStartALoadOfTheTableItIsOpenedFrom(t *testing.T) {
	driver := newPeekDriver()
	driver.rows = [][]string{{"id", "email"}, {"42", "ann@example.com"}}

	table, editor, pages := peekTable(driver, "42")
	appDone := startEditorPipeline(t, table, editor, pages)

	defer stopEditorPipeline(t, appDone, table)

	generation := editorUIValue(func() uint64 { return table.state.loadGeneration })

	editorUIValue(func() bool { return table.peekForeignKeyAt(1, 1) })
	waitForPeek(t, table, "ann@example.com")

	if got := editorUIValue(func() uint64 { return table.state.loadGeneration }); got != generation {
		t.Error("the peek started a load: it would cancel the one of the table")
	}

	if editorUIValue(table.GetIsLoading) {
		t.Error("the table shows the loading indicator for a peek")
	}

	if rows := editorUIValue(table.GetRowCount); rows != 2 {
		t.Errorf("the table was changed: %d rows", rows)
	}
}
