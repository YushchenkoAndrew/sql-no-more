package components

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/saved"
)

// savedQueriesOnDisk points the configuration at an empty directory and
// returns the file of the saved queries of the connection.
func savedQueriesOnDisk(t *testing.T) string {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	path, err := saved.GetSavedQueriesFilePath("test")
	if err != nil {
		t.Fatal(err)
	}

	pages := mainPages
	mainPages = tview.NewPages()
	t.Cleanup(func() { mainPages = pages })

	return path
}

func errorShown() bool { return mainPages.HasPage(pageNameSavedQueryError) }

func TestSavingAQueryReportsWhyItFailed(t *testing.T) {
	path := savedQueriesOnDisk(t)

	save := func(name string) *SaveQueryModal {
		mainPages.RemovePage(pageNameSavedQueryError)
		modal := NewSaveQueryModal("test", "SELECT 1", nil)
		mainPages.AddPage(pageNameSaveQuery, modal, true, true)
		modal.form.GetFormItem(0).(*tview.InputField).SetText(name)
		modal.save()

		return modal
	}

	save("")
	if !errorShown() || !mainPages.HasPage(pageNameSaveQuery) {
		t.Fatal("an empty name: no message, or the form was closed")
	}

	save("one")
	if errorShown() || mainPages.HasPage(pageNameSaveQuery) {
		t.Fatal("a good save shows a message or keeps the form open")
	}

	save("one")
	if !errorShown() || !mainPages.HasPage(pageNameSaveQuery) {
		t.Fatal("a name that is taken: no message, or the form was closed")
	}

	if queries, err := saved.ReadSavedQueries("test"); err != nil || len(queries) != 1 {
		t.Fatalf("queries = %v, %v", queries, err)
	}

	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode of the file: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 1 {
		t.Fatalf("temporary files are left: %v %v", entries, err)
	}
}

func TestAnUnreadableListOfQueriesSaysSo(t *testing.T) {
	path := savedQueriesOnDisk(t)
	if err := os.WriteFile(path, []byte("[[queries]\nname ="), 0o600); err != nil {
		t.Fatal(err)
	}

	list := NewSavedQueriesComponent("test", nil)

	text := func() string { return list.table.GetCell(0, 0).Text }
	if !strings.Contains(text(), "Could not read the saved queries") {
		t.Fatalf("shown: %q", text())
	}

	// Searching does not take the message away.
	list.filterTable("x")
	if !strings.Contains(text(), "Could not read the saved queries") {
		t.Fatalf("after a search: %q", text())
	}

	// The file that cannot be read is not written over.
	modal := NewSaveQueryModal("test", "SELECT 1", nil)
	modal.form.GetFormItem(0).(*tview.InputField).SetText("one")
	modal.save()

	if data, err := os.ReadFile(path); err != nil || string(data) != "[[queries]\nname =" {
		t.Fatalf("file = %q, %v", data, err)
	}
	if !errorShown() {
		t.Fatal("no message")
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	list.Refresh()
	if text() != "Name" {
		t.Fatalf("after the file is gone: %q", text())
	}
}
