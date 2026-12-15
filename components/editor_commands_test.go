package components

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/vimedit"
	"github.com/jorgerojas26/lazysql/models"
)

// commandEditor is an editor in Normal mode holding text.
func commandEditor(text string) *SQLEditor {
	editor := NewSQLEditor("")
	editor.SetText(text, false)
	editor.EnterNormalMode()
	pressEditor(editor, editorRune('g'), editorRune('g'))

	return editor
}

// typeCommand types a command line and confirms it with Enter.
func typeCommand(editor *SQLEditor, command string) {
	pressEditor(editor, editorRune(':'))
	typeEditor(editor, command)
	pressEditor(editor, editorKey(tcell.KeyEnter))
}

func nextChange(t *testing.T, changes <-chan models.StateChange) (string, string) {
	t.Helper()

	select {
	case change := <-changes:
		return change.Key, change.Value.(string)
	case <-time.After(time.Second):
		t.Fatal("nothing was published")
	}

	return "", ""
}

func TestColonSubstitutesInTheEditorText(t *testing.T) {
	editor := commandEditor("select * from users\nselect * from users")

	typeCommand(editor, "%s/users/orders/")

	if got := editor.GetText(); got != "select * from orders\nselect * from orders" {
		t.Fatalf("%q", got)
	}

	if editor.notice != "2 substitutions on 2 lines" || editor.noticeError {
		t.Errorf("notice %q error %v", editor.notice, editor.noticeError)
	}

	screen := newRecordingScreen()
	editor.SetRect(0, 0, 60, 6)
	editor.Draw(screen)

	if status := screen.row(4, 60); !strings.Contains(status, "2 substitutions on 2 lines") {
		t.Errorf("the status bar says what happened: %q", status)
	}

	// The next key clears the notice.
	pressEditor(editor, editorRune('j'))

	if editor.notice != "" {
		t.Error("the notice goes at the next key")
	}
}

func TestAFailedCommandIsShownAsAnError(t *testing.T) {
	editor := commandEditor("abc")

	typeCommand(editor, "s/zzz/y/")

	if !editor.noticeError || !strings.Contains(editor.notice, "Pattern not found") {
		t.Errorf("notice %q error %v", editor.notice, editor.noticeError)
	}

	if editor.GetText() != "abc" {
		t.Error("the text is as it was")
	}
}

func TestTheCommandLineIsInTheStatusBarAndEnterDoesNotRunTheQuery(t *testing.T) {
	editor := commandEditor("SELECT 1")
	changes := editor.Subscribe()

	pressEditor(editor, editorRune(':'))
	typeEditor(editor, "sort")

	screen := newRecordingScreen()
	editor.SetRect(0, 0, 60, 6)
	editor.Draw(screen)

	if status := screen.row(4, 60); !strings.Contains(status, ":sort") {
		t.Fatalf("the line is shown: %q", status)
	}

	pressEditor(editor, editorKey(tcell.KeyEnter))

	select {
	case change := <-changes:
		t.Fatalf("Enter on the command line ran something: %#v", change)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestColonRunPublishesTheQueryThroughTheNormalPath(t *testing.T) {
	editor := commandEditor("SELECT 1;\nSELECT 2;")
	changes := editor.Subscribe()

	typeCommand(editor, "2run")

	if key, value := nextChange(t, changes); key != eventSQLEditorQuery || value != "SELECT 2;" {
		t.Fatalf("%q %q", key, value)
	}

	typeCommand(editor, "run")

	if _, value := nextChange(t, changes); value != "SELECT 1;\nSELECT 2;" {
		t.Fatalf("%q", value)
	}
}

func TestColonRunInAMacroRunsOnceForTheKeyThatPlaysIt(t *testing.T) {
	editor := commandEditor("DELETE FROM t;")
	changes := editor.Subscribe()

	pressEditor(editor, editorRune('q'), editorRune('a'))
	typeCommand(editor, "run")
	pressEditor(editor, editorRune('q'))

	nextChange(t, changes)

	pressEditor(editor, editorRune('5'), editorRune('@'), editorRune('a'))

	nextChange(t, changes)

	select {
	case change := <-changes:
		t.Fatalf("a macro ran the query more than once: %#v", change)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestColonQLeavesTheEditorEvenWhenEscapeStays(t *testing.T) {
	editor := commandEditor("x")
	left := 0
	editor.SetOnLeave(func() { left++ })

	typeCommand(editor, "q")

	if left != 1 {
		t.Errorf("left %d times", left)
	}
}

func TestColonHelpListsTheCommands(t *testing.T) {
	editor := commandEditor("x")

	typeCommand(editor, "help")

	if !strings.Contains(editor.notice, ":rsort") || !strings.Contains(editor.notice, ":export") {
		t.Errorf("%q", editor.notice)
	}
}

func TestResultCommandsWithNoResultsAreRefused(t *testing.T) {
	editor := commandEditor("x")

	typeCommand(editor, "rsort a")

	if !editor.noticeError || !strings.Contains(editor.notice, "no results") {
		t.Errorf("%q", editor.notice)
	}
}

func TestEffectsOfTheCommandLineReachTheCallback(t *testing.T) {
	editor := commandEditor("x")

	var got []vimedit.Effect

	editor.SetOnEffect(func(effect vimedit.Effect) string {
		got = append(got, effect)

		if effect.Kind == vimedit.EffectSearchResults {
			return "no such rows"
		}

		return ""
	})

	typeCommand(editor, "rsort total desc")
	typeCommand(editor, "export /tmp/a.csv")
	typeCommand(editor, "rsearch ann")

	if len(got) != 3 || got[0].Column != "total" || !got[0].Desc || got[1].Text != "/tmp/a.csv" {
		t.Fatalf("%+v", got)
	}

	if editor.notice != "no such rows" || !editor.noticeError {
		t.Errorf("what the callback says is shown: %q", editor.notice)
	}
}

func resultTable(rows ...[]string) *ResultsTable {
	table, _, _ := newEditorPipelineTable(newProfileDriver())
	table.state.records = append([][]string{{"id", "name"}}, rows...)
	table.UpdateRows(table.state.records)

	return table
}

func TestRsortSortsTheResultsLikeTheSortKeys(t *testing.T) {
	table := resultTable([]string{"1", "bob"}, []string{"3", "ann"}, []string{"2", "cy"})

	if problem := table.carryOutEditorEffect(vimedit.Effect{Kind: vimedit.EffectSortResults, Column: "ID", Desc: true}); problem != "" {
		t.Fatal(problem)
	}

	var ids []string
	for _, row := range table.GetRecords()[1:] {
		ids = append(ids, row[0])
	}

	if strings.Join(ids, ",") != "3,2,1" {
		t.Errorf("sorted as numbers, descending, the name of the column matched without case: %v", ids)
	}

	if problem := table.carryOutEditorEffect(vimedit.Effect{Kind: vimedit.EffectSortResults, Column: "nope"}); !strings.Contains(problem, "no column named nope") {
		t.Errorf("%q", problem)
	}

	empty := resultTable()
	if problem := empty.carryOutEditorEffect(vimedit.Effect{Kind: vimedit.EffectSortResults, Column: "id"}); problem == "" {
		t.Error("no rows, nothing to sort")
	}
}

func TestRsearchNarrowsTheRowsAndAnEmptyOneBringsThemBack(t *testing.T) {
	table := resultTable([]string{"1", "bob"}, []string{"3", "ann"}, []string{"2", "cy"})

	if problem := table.carryOutEditorEffect(vimedit.Effect{Kind: vimedit.EffectSearchResults, Text: "ann"}); problem != "" {
		t.Fatal(problem)
	}

	if rows := table.GetRecords(); len(rows) != 2 || rows[1][1] != "ann" {
		t.Fatalf("%v", rows)
	}

	// A new search starts from all the rows, not from the ones that are left.
	table.carryOutEditorEffect(vimedit.Effect{Kind: vimedit.EffectSearchResults, Text: "bob"})

	if rows := table.GetRecords(); len(rows) != 2 || rows[1][1] != "bob" {
		t.Fatalf("%v", rows)
	}

	table.carryOutEditorEffect(vimedit.Effect{Kind: vimedit.EffectSearchResults})

	if rows := table.GetRecords(); len(rows) != 4 {
		t.Fatalf("every row is back: %v", rows)
	}

	if problem := resultTable().carryOutEditorEffect(vimedit.Effect{Kind: vimedit.EffectSearchResults, Text: "x"}); problem == "" {
		t.Error("no rows, nothing to search")
	}
}

func TestExportWithNoResultsIsRefusedAndThePathStartsTheWindow(t *testing.T) {
	if problem := resultTable().carryOutEditorEffect(vimedit.Effect{Kind: vimedit.EffectExport}); !strings.Contains(problem, "no results") {
		t.Errorf("%q", problem)
	}

	modal := NewCSVExportModal(CSVExportOptions{DatabaseName: "d", TableName: "t", InitialPath: "/tmp/mine.csv"}, nil)

	path := modal.form.GetFormItemByLabel("File Path").(*tview.InputField).GetText()
	if path != "/tmp/mine.csv" {
		t.Errorf("the path of the command is in the window, and nothing is written yet: %q", path)
	}

	modal = NewCSVExportModal(CSVExportOptions{DatabaseName: "d", TableName: "t"}, nil)

	if path = modal.form.GetFormItemByLabel("File Path").(*tview.InputField).GetText(); !strings.HasSuffix(path, ".csv") || path == "/tmp/mine.csv" {
		t.Errorf("without a path the default stays: %q", path)
	}
}
