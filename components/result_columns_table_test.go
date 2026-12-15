package components

import (
	"testing"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/coltype"
)

func newInfoTable() *ResultsTable {
	table := newSizedTable()
	table.state = &ResultsTableState{}

	return table
}

func TestNumbersAreDrawnToTheRightWhenTheDriverSaysSo(t *testing.T) {
	table := newInfoTable()
	rows := [][]string{{"id", "name"}, {"1", "ann"}, {"22", "bob"}}

	table.setColumnInfo(infoOf("id", "int8", "name", "text"))
	table.addRowsFrom(rows, 0)

	if got := table.GetCell(1, 0).Align; got != tview.AlignRight {
		t.Errorf("a number is drawn to the right: %d", got)
	}

	if got := table.GetCell(1, 1).Align; got != tview.AlignLeft {
		t.Errorf("text is drawn to the left: %d", got)
	}

	if got := table.GetCell(0, 0).Align; got != tview.AlignLeft {
		t.Errorf("the header stays on the left: %d", got)
	}
}

func TestInfoOfAnotherResultIsNotBelieved(t *testing.T) {
	table := newInfoTable()

	// The info is for a result with other columns: nothing is aligned by it.
	table.setColumnInfo(infoOf("id", "int8", "title", "text"))
	table.addRowsFrom([][]string{{"id", "name"}, {"1", "ann"}}, 0)

	if got := table.GetCell(1, 0).Align; got != tview.AlignLeft {
		t.Errorf("stale info decided the alignment: %d", got)
	}

	table.state.records = [][]string{{"id", "name"}, {"1", "ann"}}

	if got := table.columnKind(0); got != coltype.KindUnknown {
		t.Errorf("stale info decided the kind: %v", got)
	}
}

func TestColumnKindFollowsTheRecords(t *testing.T) {
	table := newInfoTable()
	table.setColumnInfo(infoOf("id", "uuid", "n", "int4"))
	table.state.records = [][]string{{"id", "n"}, {"x", "1"}}

	if table.columnKind(0) != coltype.KindUUID || table.columnKind(1) != coltype.KindInt {
		t.Errorf("kinds = %v, %v", table.columnKind(0), table.columnKind(1))
	}

	// The records are replaced by others (a new query): the old info is gone
	// with the header it was for.
	table.state.records = [][]string{{"other"}, {"1"}}

	if got := table.columnKind(0); got != coltype.KindUnknown {
		t.Errorf("the info of the previous result is still used: %v", got)
	}

	table.state.records = nil

	if got := table.columnKind(0); got != coltype.KindUnknown {
		t.Errorf("no rows, no kind: %v", got)
	}
}

func TestDeclaredTypesSizeAColumnOfAQueryResult(t *testing.T) {
	table := newInfoTable()
	rows := [][]string{{"id", "created"}, {"1", "2024-01-02 03:04:05"}}

	table.setColumnInfo(infoOf("id", "uuid", "created", "timestamptz"))
	table.addRowsFrom(rows, 0)

	// The value is shorter than a uuid, but the column is one: it gets the
	// width that a uuid needs, so the width does not change when a real one
	// arrives.
	if got := table.sizer.width(0); got != uuidWidth {
		t.Errorf("a uuid column is %d wide, want %d", got, uuidWidth)
	}
}
