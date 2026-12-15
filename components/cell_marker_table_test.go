package components

import (
	"testing"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/cellmark"
)

// Rows of an editor result and rows of a table page carry NULL the same way,
// and text that looks like a marker stays text.
func TestAddRowsShowsMarkersAndKeepsLookalikesAsText(t *testing.T) {
	table := newMarkTestTable(nil)
	table.DBDriver = &drivers.MySQL{}
	table.AddRows([][]string{
		{"NULL&", "b", "c"},
		{cellmark.Null, "NULL", "NULL&&"},
	})

	if got := table.GetCell(0, 0).Text; got != "NULL&" {
		t.Errorf("header = %q, want the name of the column as it is", got)
	}
	if table.GetCell(0, 0).GetReference() != nil {
		t.Error("a header is no marker")
	}

	null := table.GetCell(1, 0)
	if null.Text != "NULL" || null.GetReference() != cellmark.Null {
		t.Errorf("NULL cell = %q (ref %v), want NULL with its marker", null.Text, null.GetReference())
	}

	word := table.GetCell(1, 1)
	if word.Text != "NULL" || word.GetReference() != nil {
		t.Errorf("the text NULL = %q (ref %v), want text without a marker", word.Text, word.GetReference())
	}

	lookalike := table.GetCell(1, 2)
	if got := table.getRawCellValue(1, 2); got != "NULL&" || lookalike.GetReference() != nil {
		t.Errorf("escaped marker = %q (ref %v), want the text NULL& without a marker", got, lookalike.GetReference())
	}
}
