package components

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/models"
)

// pressAndCollect sends keys to the editor and returns what it published.
func pressAndCollect(t *testing.T, editor *SQLEditor, events ...*tcell.EventKey) (published []models.StateChange) {
	t.Helper()

	changes := editor.Subscribe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, event := range events {
			editor.handleKey(event)
		}
	}()

	for {
		select {
		case change := <-changes:
			published = append(published, change)
		case <-done:
			// A publish may still be on its way.
			select {
			case change := <-changes:
				published = append(published, change)
				continue
			case <-time.After(50 * time.Millisecond):
				return published
			}
		}
	}
}

func codeKey(code tcell.Key) *tcell.EventKey { return tcell.NewEventKey(code, 0, tcell.ModNone) }

func runeKey(r rune) *tcell.EventKey { return tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone) }

const script = "select 1;\ndelete from t;\nselect 3;"

func editorWith(text string, row int) *SQLEditor {
	editor := NewSQLEditor("postgres://localhost/db")
	editor.ed.SetText(text, false)
	editor.ed.SetCursor(row, 0)
	editor.ed.EnterNormal()
	return editor
}

func TestRunKeys(t *testing.T) {
	cases := []struct {
		name  string
		row   int
		keys  []*tcell.EventKey
		key   string
		query string
	}{
		{"F8 runs the statement of the cursor", 2, []*tcell.EventKey{codeKey(tcell.KeyF8)}, eventSQLEditorQuery, "select 3;"},
		{"Ctrl-R runs the whole buffer as before", 2, []*tcell.EventKey{codeKey(tcell.KeyCtrlR)}, eventSQLEditorQuery, script},
		{"Ctrl-R runs a selection of lines", 2, []*tcell.EventKey{runeKey('V'), codeKey(tcell.KeyCtrlR)}, eventSQLEditorQuery, "select 3;"},
		{"F8 runs a selection", 0, []*tcell.EventKey{runeKey('v'), runeKey('e'), codeKey(tcell.KeyF8)}, eventSQLEditorQuery, "select"},
		{"Ctrl-A explains the statement of the cursor", 0, []*tcell.EventKey{codeKey(tcell.KeyCtrlA)}, eventSQLEditorAnalyze, "select 1;"},
	}

	for _, c := range cases {
		got := pressAndCollect(t, editorWith(script, c.row), c.keys...)
		if len(got) != 1 || got[0].Key != c.key || strings.TrimSpace(got[0].Value.(string)) != c.query {
			t.Errorf("%s: published %+v, want %q", c.name, got, c.query)
		}
	}
}

func TestExplainIsOfExactlyOneStatement(t *testing.T) {
	for _, provider := range []string{drivers.DriverPostgres, drivers.DriverMySQL, drivers.DriverSqlite} {
		for _, script := range []string{
			"select 1; delete from t",
			"delete from t; delete from u;",
			"update t set a = 1;\ninsert into t values (1)",
			"select 1;;drop table t",
		} {
			if got, ok := explainQuery(script, provider); ok {
				t.Errorf("%s %q became %q", provider, script, got)
			}
			if got, ok := explainJSONQuery(script, provider); ok {
				t.Errorf("%s %q became %q", provider, script, got)
			}
		}
	}
}

// ANALYZE runs what it explains.
func TestExplainDoesNotAnalyzeWhatWrites(t *testing.T) {
	for _, query := range []string{
		"select * into copy from t",
		"with d as (delete from t returning *) select * from d",
		"select setval('s', 1)",
		"select pg_terminate_backend(1);",
		"delete from t;",
	} {
		got, ok := explainQuery(query, drivers.DriverPostgres)
		if !ok || strings.Contains(got, "ANALYZE") || strings.HasSuffix(got, ";") {
			t.Errorf("%q: %q %v", query, got, ok)
		}
	}
}
