package components

import (
	"strings"
	"testing"
	"time"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/writeguard"
)

// guardedEditor is an editor tab whose connection has the settings, and a double
// for the question that records what it was asked and lets the test answer.
func guardedEditor(t *testing.T, settings writeGuardSettings) (*editorDMLNoRefreshDriver, *ResultsTable, *SQLEditor, chan guardSource, func()) {
	t.Helper()

	driver := &editorDMLNoRefreshDriver{dmlDone: make(chan struct{})}
	table, editor, pages := newEditorPipelineTable(driver)
	table.SetDatabaseName("database")
	table.SetTableName("orders")
	table.ResultsInfo = tview.NewTextView()

	asked := make(chan guardSource, 4)
	table.Home = &Home{guard: settings, guardAsk: func(src guardSource) { asked <- src }}

	appDone := startEditorPipeline(t, table, editor, pages)

	return driver, table, editor, asked, func() { stopEditorPipeline(t, appDone, table) }
}

func notRunWithin(driver *editorDMLNoRefreshDriver, wait time.Duration) bool {
	select {
	case <-driver.dmlDone:
		return false
	case <-time.After(wait):
		return true
	}
}

func TestEditorAsksBeforeADeleteWithoutWhereAndRunsItOnYes(t *testing.T) {
	driver, _, editor, asked, stop := guardedEditor(t, writeGuardSettings{})
	defer stop()

	editor.Publish(eventSQLEditorQuery, "DELETE FROM orders")

	var src guardSource

	select {
	case src = <-asked:
	case <-time.After(3 * time.Second):
		t.Fatal("it was not asked")
	}

	if src.verdict.Action != writeguard.Confirm || len(src.verdict.Reasons) != 1 {
		t.Fatalf("%+v", src.verdict)
	}

	if !notRunWithin(driver, 200*time.Millisecond) {
		t.Fatal("it ran before the answer")
	}

	src.run()

	select {
	case <-driver.dmlDone:
	case <-time.After(3 * time.Second):
		t.Fatal("it did not run after yes")
	}
}

func TestEditorDoesNotRunAScriptThatIsNotConfirmed(t *testing.T) {
	driver, table, editor, asked, stop := guardedEditor(t, writeGuardSettings{})
	defer stop()

	editor.Publish(eventSQLEditorQuery, "DROP TABLE orders")

	select {
	case src := <-asked:
		src.cancel()
	case <-time.After(3 * time.Second):
		t.Fatal("it was not asked")
	}

	if !notRunWithin(driver, 300*time.Millisecond) {
		t.Fatal("a script that was not confirmed ran")
	}

	statusHas := func() bool {
		var got string

		App.QueueUpdateDraw(func() { got = table.GetQueryStatus() })

		return strings.Contains(got, "you did not confirm")
	}

	waitFor(t, statusHas)

	if table.IsQueryActive() {
		t.Fatal("nothing is running")
	}
}

func TestEditorDoesNotAskAboutWhatIsSafe(t *testing.T) {
	driver, _, editor, asked, stop := guardedEditor(t, writeGuardSettings{})
	defer stop()

	editor.Publish(eventSQLEditorQuery, "UPDATE orders SET id = 2 WHERE id = 1")

	select {
	case <-driver.dmlDone:
	case <-time.After(3 * time.Second):
		t.Fatal("a change with a WHERE runs without a question")
	}

	select {
	case src := <-asked:
		t.Fatalf("it asked: %+v", src.verdict)
	default:
	}
}

func TestEditorOnProductionAsksAboutEveryChange(t *testing.T) {
	driver, _, editor, asked, stop := guardedEditor(t, writeGuardSettings{Env: writeguard.ParseEnv("prod"), Name: "shop"})
	defer stop()

	editor.Publish(eventSQLEditorQuery, "UPDATE orders SET id = 2 WHERE id = 1")

	select {
	case src := <-asked:
		if src.verdict.Action != writeguard.Confirm {
			t.Fatalf("%+v", src.verdict)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("production asks about every change")
	}

	if !notRunWithin(driver, 200*time.Millisecond) {
		t.Fatal("it ran before the answer")
	}
}

func TestEditorWithTheGuardOffNeverAsks(t *testing.T) {
	driver, _, editor, asked, stop := guardedEditor(t, writeGuardSettings{Env: writeguard.ParseEnv("prod"), Level: writeguard.Off})
	defer stop()

	editor.Publish(eventSQLEditorQuery, "DELETE FROM orders")

	select {
	case <-driver.dmlDone:
	case <-time.After(3 * time.Second):
		t.Fatal("off runs it")
	}

	select {
	case <-asked:
		t.Fatal("off never asks")
	default:
	}
}
