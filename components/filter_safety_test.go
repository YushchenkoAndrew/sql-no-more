package components

import (
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
	"github.com/jorgerojas26/lazysql/internal/writeguard"
)

// A refused filter is neither published nor kept, so the count, the export and
// the profile cannot read it either.
func TestARefusedFilterIsNotKept(t *testing.T) {
	filter := NewResultsFilter()
	var asked []string
	filter.accept = func(where string) bool {
		asked = append(asked, where)
		return writeguard.CheckFilter(sqlstmt.Postgres, where) == nil
	}
	changes := filter.Subscribe()

	enter := func(text string) {
		filter.Input.SetText(text)
		filter.Input.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), func(tview.Primitive) {})
	}

	// Nothing reads the channel here: publishing a refused filter would block.
	enter("1=1; DELETE FROM t")
	if got := filter.GetCurrentFilter(); got != "" || len(asked) != 1 {
		t.Fatalf("current filter = %q after %v", got, asked)
	}

	done := make(chan string, 1)
	go func() { change := <-changes; done <- change.Value.(string) }()
	enter("id > 1")
	if got := <-done; got != "WHERE id > 1" || filter.GetCurrentFilter() != got {
		t.Fatalf("published %q, current %q", got, filter.GetCurrentFilter())
	}
}
