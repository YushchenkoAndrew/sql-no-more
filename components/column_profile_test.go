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
	"github.com/jorgerojas26/lazysql/internal/colprofile"
	"github.com/jorgerojas26/lazysql/internal/coltype"
)

func TestProfileCellsReadTheMarkersAndSkipTheHeader(t *testing.T) {
	records := [][]string{{"a"}, {"1"}, {cellmark.Null}, {cellmark.Empty}, {"NULL"}, {"x"}}

	cells := profileCells(records, 0)
	if len(cells) != 5 {
		t.Fatalf("the header is not a value: %v", cells)
	}

	if !cells[1].Null || cells[2].Null || cells[2].Text != "" {
		t.Errorf("the NULL marker is NULL and the empty marker is an empty text: %+v", cells[1:3])
	}

	if cells[3].Null || cells[3].Text != "NULL" {
		t.Errorf("the text NULL is a text: %+v", cells[3])
	}

	if profileCells([][]string{{"a"}}, 0) != nil || profileCells(nil, 0) != nil {
		t.Error("no rows, no values")
	}

	if got := profileCells([][]string{{"a", "b"}, {"1"}}, 1); len(got) != 1 || got[0].Text != "" {
		t.Errorf("a short row has an empty value: %+v", got)
	}
}

func TestAColumnTheDriverCallsTextIsNeverReadAsNumbers(t *testing.T) {
	records := [][]string{{"zip"}, {"9"}, {"10"}, {"100"}}

	text := colprofile.Compute(profileCells(records, 0), profileOptions(coltype.KindText))
	if text.Kind != colprofile.Text || text.Max != "9" {
		t.Errorf("a zip code is text, and the largest text is 9: %+v", text)
	}

	numbers := colprofile.Compute(profileCells(records, 0), profileOptions(coltype.KindInt))
	if numbers.Kind != colprofile.Number || numbers.Max != "100" {
		t.Errorf("an integer column is numbers: %+v", numbers)
	}

	unknown := colprofile.Compute(profileCells(records, 0), profileOptions(coltype.KindUnknown))
	if unknown.Kind != colprofile.Number {
		t.Errorf("a column of unknown type is read by what it holds: %+v", unknown)
	}
}

func TestTheWholeTableQuestionsQuoteEveryName(t *testing.T) {
	quote := func(name string) string { return `"` + name + `"` }

	queries, ok := wholeProfileQueries(quote, "public.orders", "total", "WHERE status = 'new'")
	if !ok {
		t.Fatal("a plain name can be asked")
	}

	want := [3]string{
		`SELECT COUNT(*), COUNT("total") FROM "public"."orders" WHERE status = 'new'`,
		`SELECT COUNT(DISTINCT "total") FROM "public"."orders" WHERE status = 'new'`,
		`SELECT MIN("total"), MAX("total") FROM "public"."orders" WHERE status = 'new'`,
	}
	if queries != want {
		t.Errorf("%v", queries)
	}

	queries, _ = wholeProfileQueries(quote, "orders", "total", "  ")
	if queries[0] != `SELECT COUNT(*), COUNT("total") FROM "orders"` {
		t.Errorf("a table with no filter has no WHERE: %q", queries[0])
	}
}

func TestANameThatCouldBreakOutOfTheQuotesIsNotAsked(t *testing.T) {
	quote := func(name string) string { return `"` + name + `"` }

	for _, c := range []struct{ table, column string }{
		{"orders", `x") FROM orders; DROP TABLE orders; --`},
		{"orders", "a`b"},
		{"orders", "a'b"},
		{"orders", `a"b`},
		{"orders", "a\nb"},
		{"orders", ""},
		{"", "total"},
		{"a.b.c", "total"},
		{`or"ders`, "total"},
		{"orders.", "total"},
	} {
		if _, ok := wholeProfileQueries(quote, c.table, c.column, ""); ok {
			t.Errorf("%q.%q was put in a query", c.table, c.column)
		}
	}
}

// profileDriver answers the questions of the whole table.
type profileDriver struct {
	*drivers.Postgres

	mu      sync.Mutex
	asked   []string
	answers map[string][][]string
	errs    map[string]error
	block   chan struct{}
}

func newProfileDriver() *profileDriver {
	db := &drivers.Postgres{}
	db.SetProvider(drivers.DriverPostgres)

	return &profileDriver{Postgres: db, answers: map[string][][]string{}, errs: map[string]error{}}
}

func (d *profileDriver) ExecuteQuery(ctx context.Context, _, query string) ([][]string, int, error) {
	d.mu.Lock()
	d.asked = append(d.asked, query)
	rows, err, block := d.answers[query], d.errs[query], d.block
	d.mu.Unlock()

	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return nil, 0, ctx.Err()
		}
	}

	return rows, len(rows), err
}

func (d *profileDriver) askedCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()

	return len(d.asked)
}

var profileQueries = [3]string{"q1", "q2", "q3"}

func TestOneQuestionThatFailsDoesNotTakeTheOthersWithIt(t *testing.T) {
	driver := newProfileDriver()
	driver.answers["q1"] = [][]string{{"count", "count"}, {"120", "100"}}
	driver.errs["q2"] = errors.New("could not identify an equality operator for type json")
	driver.answers["q3"] = [][]string{{"min", "max"}, {"1", cellmark.Null}}

	data, err := askWholeProfile(context.Background(), driver, "db", profileQueries, true)
	if err != nil {
		t.Fatal(err)
	}

	if data.Rows.Value != "120" || data.NonNull.Value != "100" || !data.Filtered {
		t.Errorf("the counts: %+v", data)
	}

	if !strings.Contains(data.Distinct.Err, "equality operator") || data.Distinct.Value != "" {
		t.Errorf("the failed question says why: %+v", data.Distinct)
	}

	if data.Min.Value != "1" || data.Max.Value != "NULL" {
		t.Errorf("a NULL answer is NULL: %+v %+v", data.Min, data.Max)
	}
}

func TestEveryQuestionFailingIsAFailure(t *testing.T) {
	driver := newProfileDriver()
	for _, q := range profileQueries {
		driver.errs[q] = errors.New("permission denied")
	}

	if _, err := askWholeProfile(context.Background(), driver, "db", profileQueries, false); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("%v", err)
	}
}

func TestAnEmptyAnswerIsNotAFigure(t *testing.T) {
	driver := newProfileDriver()
	driver.answers["q1"] = [][]string{{"count", "count"}}

	data, _ := askWholeProfile(context.Background(), driver, "db", profileQueries, false)
	if data.Rows.Err == "" || data.Rows.Value != "" {
		t.Errorf("no row is no number: %+v", data.Rows)
	}
}

func TestTheQuestionsStopWhenTheWindowIsClosed(t *testing.T) {
	driver := newProfileDriver()
	driver.block = make(chan struct{})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)

	go func() {
		_, err := askWholeProfile(ctx, driver, "db", profileQueries, false)
		done <- err
	}()

	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the questions went on after the window was closed")
	}

	if driver.askedCount() != 1 {
		t.Errorf("the second question was not asked: %d", driver.askedCount())
	}
}

func profileViewFor(src profileSource) (*ColumnProfileView, *tview.Pages) {
	pages := tview.NewPages()
	pages.AddPage(pageNameTable, tview.NewFlex(), true, true)

	return NewColumnProfileView(pages, src), pages
}

func TestTheWindowSaysWhatTheColumnHoldsAndOfWhichRows(t *testing.T) {
	p := colprofile.Compute(profileCells([][]string{{"n"}, {"1"}, {"2"}, {"2"}, {cellmark.Null}, {cellmark.Empty}}, 0), profileOptions(coltype.KindUnknown))
	view, _ := profileViewFor(profileSource{column: "n", profile: p, scope: "the 5 rows that are loaded"})

	text := view.String()

	for _, want := range []string{"the 5 rows that are loaded", "numbers", "NULL", "(20.0%)", "Different", "Smallest", "Largest", "Mean", "Most common", "Spread"} {
		if !strings.Contains(text, want) {
			t.Errorf("the profile lacks %q:\n%s", want, text)
		}
	}
}

func TestAColumnWithNoValueSaysSo(t *testing.T) {
	p := colprofile.Compute(profileCells([][]string{{"n"}, {cellmark.Null}, {cellmark.Null}}, 0), profileOptions(coltype.KindUnknown))
	view, _ := profileViewFor(profileSource{column: "n", profile: p, scope: "the 2 rows that are loaded"})

	if text := view.String(); !strings.Contains(text, "No values to describe") || strings.Contains(text, "Spread") {
		t.Errorf("%s", text)
	}
}

func TestTheTextOfAValueIsNotTakenForColourTags(t *testing.T) {
	p := colprofile.Compute([]colprofile.Cell{{Text: "[red]boom"}, {Text: "[red]boom"}, {Text: "x"}}, colprofile.Options{})
	view, _ := profileViewFor(profileSource{column: "[blue]c", profile: p, scope: "s"})

	if text := view.String(); !strings.Contains(text, "[red]boom") {
		t.Errorf("a value that looks like a tag is shown as it is:\n%s", text)
	}
}

func keyOf(r rune) *tcell.EventKey { return tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone) }

func TestEscapeClosesTheProfileOnceAndStopsWhatItAsked(t *testing.T) {
	closed := 0
	view, pages := profileViewFor(profileSource{column: "n", scope: "s", closed: func() { closed++ }})

	view.Show(nil)

	if !pages.HasPage(pageNameColumnProfile) {
		t.Fatal("the profile is shown")
	}

	view.key(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	view.key(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	view.Close()

	if pages.HasPage(pageNameColumnProfile) || !view.Closed() || closed != 1 {
		t.Errorf("closed %d times, page still there: %v", closed, pages.HasPage(pageNameColumnProfile))
	}
}

func TestTAsksTheDatabaseOnceWhileItIsAsking(t *testing.T) {
	asked := 0

	var view *ColumnProfileView

	view, _ = profileViewFor(profileSource{column: "n", scope: "s", askTable: func(v *ColumnProfileView) {
		if v != view {
			t.Error("the answer goes to the window that asked")
		}

		asked++
	}})

	view.Show(nil)

	view.key(keyOf('t'))
	view.key(keyOf('t'))

	if asked != 1 || view.Whole() != wholeLoading {
		t.Errorf("asked %d times, state %v", asked, view.Whole())
	}

	if !strings.Contains(view.String(), "Asking the database") {
		t.Errorf("%s", view.String())
	}

	view.SetWhole(wholeProfile{Rows: wholeStat{Value: "1,234"}, Min: wholeStat{Err: "cannot compare"}})
	text := view.String()

	if view.Whole() != wholeDone || !strings.Contains(text, "The whole table") || !strings.Contains(text, "1,234") || !strings.Contains(text, "cannot compare") {
		t.Errorf("%s", text)
	}

	view.key(keyOf('t'))

	if asked != 2 {
		t.Errorf("it can be asked again once it has answered: %d", asked)
	}
}

func TestWithoutAWayToAskTIsNotOffered(t *testing.T) {
	view, _ := profileViewFor(profileSource{column: "n", scope: "s"})
	view.Show(nil)

	view.key(keyOf('t'))

	if view.Whole() != wholeNone || strings.Contains(view.hint.GetText(true), "whole table") {
		t.Errorf("state %v hint %q", view.Whole(), view.hint.GetText(true))
	}
}

func TestAnAnswerThatComesAfterTheWindowWasClosedIsDropped(t *testing.T) {
	view, _ := profileViewFor(profileSource{column: "n", scope: "s"})
	view.Show(nil)
	view.Close()

	view.SetWhole(wholeProfile{Rows: wholeStat{Value: "7"}})
	view.SetWholeFailed("late")
	view.SetWholeLoading()

	if view.Whole() != wholeNone {
		t.Error("a closed window does not take an answer")
	}

	if view.key(keyOf('t')) != nil {
		t.Error("a closed window does not take keys")
	}
}

func TestAFailedAskShowsTheReason(t *testing.T) {
	view, _ := profileViewFor(profileSource{column: "n", scope: "s"})
	view.SetWholeFailed("connection refused")

	if view.Whole() != wholeFailed || !strings.Contains(view.String(), "connection refused") {
		t.Errorf("%s", view.String())
	}
}

func TestThePositionsOfTheProfileKeysAreInTheHelp(t *testing.T) {
	view, _ := profileViewFor(profileSource{column: "n", scope: "s", askTable: func(*ColumnProfileView) {}})

	for _, want := range []string{"t ask the database", "Esc close"} {
		if !strings.Contains(view.hint.GetText(true), want) {
			t.Errorf("the hint lacks %q: %q", want, view.hint.GetText(true))
		}
	}
}

// profileTable is a table of an orders table with a column of totals.
func profileTable(driver drivers.Driver, filter string) (*ResultsTable, **ColumnProfileView, *SQLEditor, *tview.Pages) {
	table, editor, pages := newEditorPipelineTable(driver)
	table.SetDatabaseName("shop")
	table.SetTableName("public.orders")

	var opened *ColumnProfileView

	table.Home = &Home{profileOpened: func(view *ColumnProfileView) { opened = view }}
	table.state.records = [][]string{{"id", "total"}, {"1", "9"}, {"2", "10"}, {"3", cellmark.Null}, {"4", "100"}}
	table.state.columns = [][]string{{"Field", "Type"}, {"id", "integer"}, {"total", "numeric"}}

	_ = filter

	for r, row := range table.state.records {
		for c, text := range row {
			table.SetCell(r, c, tview.NewTableCell(text))
		}
	}

	return table, &opened, editor, pages
}

func TestAProfileOfTheColumnOfTheCursorIsShownForTheLoadedRows(t *testing.T) {
	table, opened, _, _ := profileTable(newProfileDriver(), "")

	table.openColumnProfile(1)

	if *opened == nil {
		t.Fatal("the profile is shown")
	}

	text := (*opened).String()
	for _, want := range []string{"the 4 rows that are loaded", "numbers", "100", "(25.0%)"} {
		if !strings.Contains(text, want) {
			t.Errorf("lacks %q:\n%s", want, text)
		}
	}

	if (*opened).src.askTable == nil {
		t.Error("the Records of a table can ask the database")
	}

	(*opened).Close()
}

func TestAResultWithNoRowsHasNothingToProfile(t *testing.T) {
	table, opened, _, _ := profileTable(newProfileDriver(), "")
	table.state.records = [][]string{{"id", "total"}}

	table.openColumnProfile(1)

	if *opened != nil {
		t.Error("nothing to profile is not a window")
	}

	if table.state.error == "" {
		t.Error("the user is told")
	}
}

func TestAResultOfAQueryCannotAskForTheWholeTable(t *testing.T) {
	table, opened, _, _ := profileTable(newProfileDriver(), "")
	table.SetTableName("")

	table.openColumnProfile(1)

	if *opened == nil || (*opened).src.askTable != nil {
		t.Errorf("a query has no table to ask about")
	}

	(*opened).Close()
}

func TestAskingTheWholeTableShowsTheAnswerAndClosingStopsTheQuestions(t *testing.T) {
	driver := newProfileDriver()
	driver.answers[`SELECT COUNT(*), COUNT("total") FROM "public"."orders"`] = [][]string{{"c", "c"}, {"4", "3"}}
	driver.answers[`SELECT COUNT(DISTINCT "total") FROM "public"."orders"`] = [][]string{{"c"}, {"3"}}
	driver.answers[`SELECT MIN("total"), MAX("total") FROM "public"."orders"`] = [][]string{{"a", "b"}, {"9", "100"}}

	table, opened, editor, pages := profileTable(driver, "")
	appDone := startEditorPipeline(t, table, editor, pages)

	defer stopEditorPipeline(t, appDone, table)

	view := editorUIValue(func() *ColumnProfileView {
		table.openColumnProfile(1)

		return *opened
	})
	if view == nil {
		t.Fatal("no profile")
	}

	editorUIValue(func() bool { view.key(keyOf('t')); return true })

	waitFor(t, func() bool { return editorUIValue(func() bool { return view.Whole() == wholeDone }) })

	text := editorUIValue(view.String)
	for _, want := range []string{"The whole table", "Rows       4", "Not NULL   3", "Different  3", "Smallest   9", "Largest    100"} {
		if !strings.Contains(text, want) {
			t.Errorf("lacks %q:\n%s", want, text)
		}
	}

	editorUIValue(func() bool { view.Close(); return true })
}

func TestClosingTheProfileStopsTheQuestionsThatAreStillRunning(t *testing.T) {
	driver := newProfileDriver()
	driver.block = make(chan struct{})

	table, opened, editor, pages := profileTable(driver, "")
	appDone := startEditorPipeline(t, table, editor, pages)

	defer stopEditorPipeline(t, appDone, table)

	view := editorUIValue(func() *ColumnProfileView {
		table.openColumnProfile(1)

		return *opened
	})

	editorUIValue(func() bool { view.key(keyOf('t')); return true })
	waitFor(t, func() bool { return driver.askedCount() == 1 })

	editorUIValue(func() bool { view.Close(); return true })
	// The database answers the first question late; nothing may be asked after it.
	close(driver.block)
	time.Sleep(80 * time.Millisecond)

	if driver.askedCount() != 1 {
		t.Errorf("a question was asked after the window was closed: %d", driver.askedCount())
	}

	if editorUIValue(view.Closed) != true || editorUIValue(func() wholeState { return view.Whole() }) != wholeLoading {
		t.Error("the late answer was not taken")
	}
}

func TestAOnAColumnOpensTheProfileAndEscapeClosesIt(t *testing.T) {
	table, opened, editor, pages := profileTable(newProfileDriver(), "")
	appDone := startEditorPipeline(t, table, editor, pages)

	defer stopEditorPipeline(t, appDone, table)

	editorUIValue(func() bool {
		table.Select(1, 1)
		table.tableInputCapture(keyOf('A'))

		return true
	})

	if *opened == nil {
		t.Fatal("A opens the profile")
	}

	editorUIValue(func() bool { (*opened).key(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)); return true })

	if !editorUIValue((*opened).Closed) {
		t.Error("Esc closes it")
	}
}
