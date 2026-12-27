package components

import (
	"testing"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/models"
)

// pageTable is a table of records with id as its key, as a page shows them.
func pageTable(changes *[]models.DBDMLChange, records [][]string) *ResultsTable {
	table := &ResultsTable{
		Table: tview.NewTable(),
		state: &ResultsTableState{listOfDBChanges: changes, markedRows: map[int]bool{}, fkRawCellValues: map[string]string{}},
	}
	table.state.primaryKeyColumnNames = []string{"id"}
	showPage(table, records)
	return table
}

func showPage(table *ResultsTable, records [][]string) {
	table.state.records = records
	table.Clear()
	for r, row := range records {
		for c, cell := range row {
			face := faceOf(cell, r == 0)
			drawn := tview.NewTableCell(face.text)
			if face.reference != "" {
				drawn.SetReference(face.reference)
			}
			table.SetCell(r, c, drawn)
		}
	}
}

func edit(t *testing.T, table *ResultsTable, row int, value string) {
	t.Helper()
	table.GetCell(row, 1).SetText(value)
	err := table.AppendNewChange(models.DMLUpdateType, row, 1, models.CellValue{Type: models.String, Column: "name", Value: value, TableRowIndex: row, TableColumnIndex: 1})
	if err != nil {
		t.Fatal(err)
	}
}

// An edit made after the page changed belongs to the row that is on the screen,
// not to the row that was in the same place before.
func TestAnEditOnAnotherPageIsAnotherChange(t *testing.T) {
	changes := []models.DBDMLChange{}
	table := pageTable(&changes, [][]string{{"id", "name"}, {"1", "alice"}})
	edit(t, table, 1, "first")

	showPage(table, [][]string{{"id", "name"}, {"2", "bob"}})
	edit(t, table, 1, "second")

	if len(changes) != 2 {
		t.Fatalf("changes = %+v, want one for each row", changes)
	}
	for i, want := range []struct{ id, name string }{{"1", "first"}, {"2", "second"}} {
		change := changes[i]
		if change.PrimaryKeyInfo[0].Value != want.id || len(change.Values) != 1 || change.Values[0].Value != want.name {
			t.Errorf("change %d = %+v, want id %s name %s", i, change, want.id, want.name)
		}
	}
}

// The edits of one row are one UPDATE: a second UPDATE would look for the row by
// values that the first one has changed.
func TestTheEditsOfARowAreOneChange(t *testing.T) {
	changes := []models.DBDMLChange{}
	table := pageTable(&changes, [][]string{{"id", "name", "note"}, {"1", "alice", "NULL&"}})
	table.state.primaryKeyColumnNames = nil

	edit(t, table, 1, "Alice")
	err := table.AppendNewChange(models.DMLUpdateType, 1, 2, models.CellValue{Type: models.String, Column: "note", Value: "hi", TableRowIndex: 1, TableColumnIndex: 2})
	if err != nil {
		t.Fatal(err)
	}

	if len(changes) != 1 || len(changes[0].Values) != 2 {
		t.Fatalf("changes = %+v, want one with two values", changes)
	}
	if got := changes[0].PrimaryKeyInfo; got[1].Value != "alice" || got[2].Value != nil {
		t.Fatalf("the row is looked for by %+v, want the values as read and nil for NULL", got)
	}
}

// Deleting a row drops the edits that waited for it.
func TestDeletingARowDropsItsEdits(t *testing.T) {
	changes := []models.DBDMLChange{}
	table := pageTable(&changes, [][]string{{"id", "name"}, {"1", "alice"}})
	edit(t, table, 1, "Alice")

	if err := table.AppendNewChange(models.DMLDeleteType, 1, -1, models.CellValue{TableRowIndex: 1, TableColumnIndex: -1}); err != nil {
		t.Fatal(err)
	}

	if len(changes) != 1 || changes[0].Type != models.DMLDeleteType {
		t.Fatalf("changes = %+v, want only the delete", changes)
	}
	if got := table.GetCell(1, 1).Text; got != "alice" {
		t.Errorf("cell = %q, want the value of the database again", got)
	}
}

// Without a key, two rows that are the same cannot be told apart.
func TestARowThatCannotBeToldApartIsNotEdited(t *testing.T) {
	changes := []models.DBDMLChange{}
	table := pageTable(&changes, [][]string{{"name"}, {"same"}, {"same"}})
	table.state.primaryKeyColumnNames = nil

	err := table.AppendNewChange(models.DMLDeleteType, 2, -1, models.CellValue{TableRowIndex: 2, TableColumnIndex: -1})
	if err == nil || len(changes) != 0 {
		t.Fatalf("err = %v, changes = %+v", err, changes)
	}
}

// A duplicated row goes to the end, so the rows below the one it was made from
// are still the rows of their records.
func TestDuplicatingARowDoesNotMoveTheOthers(t *testing.T) {
	changes := []models.DBDMLChange{}
	table := pageTable(&changes, [][]string{{"id", "name"}, {"1", "NULL&"}, {"2", "bob"}, {"3", "carol"}})
	table.state.columns = [][]string{{"Field"}, {"id"}, {"name"}}
	table.Page = tview.NewPages()
	table.Select(1, 0)

	table.duplicateRow()

	if len(changes) != 1 || changes[0].Values[1].Type != models.Null {
		t.Fatalf("the copy of a NULL is %+v, want NULL and not the text", changes)
	}
	if inserted, _ := table.isAnInsertedRow(4); !inserted {
		t.Fatal("the copy is not the last row")
	}

	if err := table.AppendNewChange(models.DMLDeleteType, 2, -1, models.CellValue{TableRowIndex: 2, TableColumnIndex: -1}); err != nil {
		t.Fatal(err)
	}
	if got := changes[1].PrimaryKeyInfo[0].Value; got != "2" || table.GetCell(2, 0).Text != "2" {
		t.Fatalf("deleting the row that shows 2 asks for id %v", got)
	}
}

// The colors and the sidebar follow the row to its new place after a sort.
func TestPendingEditsFollowTheirRow(t *testing.T) {
	changes := []models.DBDMLChange{}
	table := pageTable(&changes, [][]string{{"id", "name"}, {"1", "alice"}, {"2", "bob"}})
	edit(t, table, 1, "Alice")

	showPage(table, [][]string{{"id", "name"}, {"2", "bob"}, {"1", "alice"}})

	if got := table.pendingEditsOfRow(1); len(got) != 0 {
		t.Errorf("the row of bob has edits %+v", got)
	}
	if got := table.pendingEditsOfRow(2); len(got) != 1 || got[0].Value != "Alice" {
		t.Errorf("edits of the row of alice = %+v", got)
	}
}
