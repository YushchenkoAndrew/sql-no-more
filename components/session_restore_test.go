package components

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/session"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// sessionDriver answers the pages of a table and counts the queries it is asked
// to run: restoring a session must never run one.
type sessionDriver struct {
	*refreshCallDriver

	qmu     sync.Mutex
	queries int
}

func (d *sessionDriver) GetProvider() string { return drivers.DriverPostgres }

func (d *sessionDriver) ExecuteQuery(context.Context, string, string) ([][]string, int, error) {
	d.qmu.Lock()
	d.queries++
	d.qmu.Unlock()

	return [][]string{{"x"}, {"1"}}, 1, nil
}

func (d *sessionDriver) GetRecords(ctx context.Context, db, table, where, sort string, offset, limit int) (drivers.PageResult, error) {
	_, _ = d.refreshCallDriver.GetRecords(ctx, db, table, where, sort, offset, limit)

	return drivers.PageResult{Rows: [][]string{{"id", "name"}, {"1", "ann"}}}, nil
}

func (d *sessionDriver) queryCount() int {
	d.qmu.Lock()
	defer d.qmu.Unlock()

	return d.queries
}

func sessionHome(t *testing.T) (*Home, *sessionDriver) {
	t.Helper()

	driver := &sessionDriver{refreshCallDriver: newRefreshCallDriver()}
	home := &Home{
		TabbedPane:           NewTabbedPane(),
		Tree:                 NewTree("shop", driver, nil),
		DBDriver:             driver,
		ConnectionIdentifier: "test",
		metadataCache:        newMetadataCache(),
	}
	home.RightWrapper = tview.NewFlex()

	return home, driver
}

var (
	sessionAppMu sync.Mutex
	// sessionApplication is the application that onLoop runs; it is nil when
	// there is none running.
	sessionApplication *tview.Application
	sessionAppDone     chan struct{}
)

// retireSessionApp stops the application that onLoop made, if it runs. The
// tests that start an application of their own call it first: two loops cannot
// run in the application that the tests share.
func retireSessionApp() {
	sessionAppMu.Lock()
	defer sessionAppMu.Unlock()

	if sessionApplication == nil {
		return
	}

	sessionApplication.Stop()
	<-sessionAppDone
	sessionApplication = nil

	// An application does not start well after it was stopped.
	App.Application = tview.NewApplication()
}

// onLoop calls fn on the event loop of an application that runs on a simulated
// screen. The application is made once for all the tests of the session: the
// reading of the metadata of a table ends on a goroutine of its own, which looks
// at the application, and another application made by the next test would be
// written under it.
func onLoop(t *testing.T, home *Home, fn func()) {
	t.Helper()

	sessionAppMu.Lock()
	if sessionApplication == nil {
		screen := tcell.NewSimulationScreen("UTF-8")
		if err := screen.Init(); err != nil {
			sessionAppMu.Unlock()
			t.Fatalf("init simulation screen: %v", err)
		}

		application := tview.NewApplication()
		App.Application = application
		App.SetScreen(screen)

		done := make(chan struct{})
		sessionApplication, sessionAppDone = application, done

		go func() {
			defer close(done)
			_ = App.Run(tview.NewPages(), "")
		}()

		App.QueueUpdate(func() {})
	}
	sessionAppMu.Unlock()

	finished := make(chan struct{})

	App.QueueUpdate(func() {
		fn()
		close(finished)
	})

	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("the event loop did not run the function")
	}

	t.Cleanup(func() {
		cancelled := make(chan struct{})

		App.QueueUpdate(func() {
			for tab := home.TabbedPane.state.FirstTab; tab != nil; tab = tab.NextTab {
				if table, ok := tab.Content.(*ResultsTable); ok {
					table.CancelLoading()
				}
			}

			close(cancelled)
		})
		<-cancelled
	})
}

func waitForSession(t *testing.T, what string, ok func() bool) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}

		time.Sleep(5 * time.Millisecond)
	}
}

func TestOnlyOneExpressionIsRestoredAsAFilter(t *testing.T) {
	cases := map[string]bool{
		"WHERE id > 3":                 true,
		"name = 'a;b'":                 true,
		"name = 'it''s -- not a note'": true,
		"id > 1; DROP TABLE users":     false,
		"id > 1;":                      false,
		"id > 1 -- and the rest":       false,
		"id > 1 /* note */":            false,
		"name = 'never closed":         false,
		"/* open comment":              false,
		"":                             true,
	}

	for where, want := range cases {
		if got := restorableFilter(sqlstmt.Postgres, where); got != want {
			t.Errorf("%q: restorable=%v, want %v", where, got, want)
		}
	}
}

func TestTheFileOfASessionIsPerConnectionAndInsideTheConfigFolder(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())

	a, err := sessionFilePath("prod db/1")
	if err != nil {
		t.Fatal(err)
	}

	b, _ := sessionFilePath("staging")

	if a == b || filepath.Base(a) == "prod db/1.json" || filepath.Base(filepath.Dir(a)) != "sessions" {
		t.Errorf("%s %s", a, b)
	}

	if filepath.Dir(a) != filepath.Dir(b) {
		t.Error("one folder for the sessions")
	}
}

func TestASessionIsRestoredWithoutRunningAnything(t *testing.T) {
	home, driver := sessionHome(t)

	saved := session.Session{
		Current: 2,
		Tabs: []session.Tab{
			{Kind: session.KindEditor, Name: "Editor", Database: "shop", Text: "delete from users;\nselect 1", Row: 1, Col: 3},
			{Kind: session.KindTable, Name: "users", Database: "shop", Table: "users", Where: "WHERE id > 3", SortColumn: "name", SortDirection: "DESC"},
			{Kind: session.KindTable, Name: "orders", Database: "shop", Table: "orders"},
		},
	}

	var opened int

	onLoop(t, home, func() { opened = home.restoreSession(saved) })

	if opened != 3 {
		t.Fatalf("%d tabs opened", opened)
	}

	// The tabs are in order, and the one that was in front is in front.
	var names []string

	home.TabbedPane.state.FirstTab.walk(func(tab *Tab) { names = append(names, tab.Name) })

	if len(names) != 3 || names[0] != "Editor" || names[1] != "users" || names[2] != "orders" {
		t.Errorf("tabs: %v", names)
	}

	if got := home.TabbedPane.GetCurrentTab().Name; got != "orders" {
		t.Errorf("the tab in front: %s", got)
	}

	// The editor has its text and its cursor, and nothing was run.
	editorTab := home.TabbedPane.state.FirstTab
	editor := editorTab.Content.(*ResultsTable).Editor

	if editor.GetText() != "delete from users;\nselect 1" {
		t.Errorf("editor text %q", editor.GetText())
	}

	if row, col := editor.Cursor(); row != 1 || col != 3 {
		t.Errorf("cursor %d,%d", row, col)
	}

	// The tables are read again, with the filter, and then with the sort.
	waitForSession(t, "the sort", func() bool {
		_, where, sort, _, _ := driver.pageArgs()

		return where == "WHERE id > 3" && sort != ""
	})

	time.Sleep(50 * time.Millisecond)

	if n := driver.queryCount(); n != 0 {
		t.Errorf("%d queries were run while restoring", n)
	}

	var collected session.Session

	onLoop2 := make(chan struct{})

	App.QueueUpdate(func() {
		collected = home.collectSession()
		close(onLoop2)
	})
	<-onLoop2

	if len(collected.Tabs) != 3 || collected.Current != 2 {
		t.Fatalf("%+v", collected)
	}

	users := collected.Tabs[1]
	if users.Table != "users" || users.Where != "WHERE id > 3" || users.SortColumn != "name" || users.SortDirection != "DESC" || users.Database != "shop" {
		t.Errorf("the table tab came back as %+v", users)
	}

	if e := collected.Tabs[0]; e.Kind != session.KindEditor || e.Text != "delete from users;\nselect 1" || e.Row != 1 || e.Col != 3 {
		t.Errorf("the editor tab came back as %+v", e)
	}
}

func (tab *Tab) walk(fn func(*Tab)) {
	for t := tab; t != nil; t = t.NextTab {
		fn(t)
	}
}

func TestAFilterThatIsNotOneExpressionIsNotPutBack(t *testing.T) {
	home, driver := sessionHome(t)

	onLoop(t, home, func() {
		home.restoreSession(session.Session{Tabs: []session.Tab{
			{Kind: session.KindTable, Database: "shop", Table: "users", Where: "id > 1; DROP TABLE users"},
		}})
	})

	waitForSession(t, "the first page", func() bool {
		n, _, _, _, _ := driver.pageArgs()

		return n > 0
	})

	if _, where, _, _, _ := driver.pageArgs(); where != "" {
		t.Errorf("the page was asked for with %q", where)
	}
}

func TestASortOnAColumnThatIsGoneIsLeftAlone(t *testing.T) {
	home, driver := sessionHome(t)

	onLoop(t, home, func() {
		home.restoreSession(session.Session{Tabs: []session.Tab{
			{Kind: session.KindTable, Database: "shop", Table: "users", SortColumn: "dropped_column", SortDirection: "ASC"},
		}})
	})

	waitForSession(t, "the first page", func() bool {
		n, _, _, _, _ := driver.pageArgs()

		return n > 0
	})

	time.Sleep(100 * time.Millisecond)

	if n, _, sort, _, _ := driver.pageArgs(); n != 1 || sort != "" {
		t.Errorf("%d page reads, sort %q", n, sort)
	}
}

func TestNothingIsRestoredOverTabsThatAreOpen(t *testing.T) {
	home, _ := sessionHome(t)

	var first, second int

	onLoop(t, home, func() {
		first = home.restoreSession(session.Session{Tabs: []session.Tab{{Kind: session.KindEditor, Text: "select 1"}}})
		second = home.restoreSession(session.Session{Tabs: []session.Tab{{Kind: session.KindEditor, Text: "select 2"}}})
	})

	if first != 1 || second != 0 || home.TabbedPane.GetLength() != 1 {
		t.Errorf("%d then %d, %d tabs", first, second, home.TabbedPane.GetLength())
	}
}

func TestAnEditorWhoseTextWasTooLongSaysSo(t *testing.T) {
	home, _ := sessionHome(t)

	onLoop(t, home, func() {
		home.restoreSession(session.Session{Tabs: []session.Tab{{Kind: session.KindEditor, TextDropped: true}}})
	})

	editor := home.TabbedPane.GetCurrentTab().Content.(*ResultsTable).Editor
	if text := editor.GetText(); text == "" || len(text) > 200 {
		t.Errorf("%q", text)
	}
}

func TestTheSessionIsNotWrittenBeforeTheOldOneIsRestored(t *testing.T) {
	home, _ := sessionHome(t)
	path := filepath.Join(t.TempDir(), "sessions", "x.json")

	if err := session.Save(path, session.Session{Tabs: []session.Tab{{Kind: session.KindTable, Table: "users"}}}); err != nil {
		t.Fatal(err)
	}

	home.keeper.path = path

	// Nothing is open yet, and the keeper is not ready: the saved session stays.
	if err := home.saveSession(session.Session{}); err != nil {
		t.Fatal(err)
	}

	home.beforeQuitForTest()

	got, err := session.Load(path)
	if err != nil || len(got.Tabs) != 1 {
		t.Errorf("the saved session was replaced: %+v %v", got, err)
	}
}

func (home *Home) beforeQuitForTest() { home.saveSessionOnQuit() }

func TestASessionThatDidNotChangeIsNotWrittenAgain(t *testing.T) {
	home, _ := sessionHome(t)
	path := filepath.Join(t.TempDir(), "sessions", "x.json")

	home.keeper.path = path
	home.keeper.ready = true

	current := session.Session{Tabs: []session.Tab{{Kind: session.KindEditor, Text: "select 1"}}}

	if err := home.saveSession(current); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the first save wrote nothing: %v", err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	if err := home.saveSession(current); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(path); err == nil {
		t.Error("the same session was written again")
	}

	current.Tabs[0].Text = "select 2"

	if err := home.saveSession(current); err != nil {
		t.Fatal(err)
	}

	got, err := session.Load(path)
	if err != nil || got.Tabs[0].Text != "select 2" {
		t.Errorf("a change was not written: %+v %v", got, err)
	}
}

func TestAnEmptyKeeperWithoutAPathWritesNothing(t *testing.T) {
	home, _ := sessionHome(t)
	home.keeper.ready = true

	if err := home.saveSession(session.Session{Tabs: []session.Tab{{Kind: session.KindEditor}}}); err != nil {
		t.Errorf("%v", err)
	}
}
