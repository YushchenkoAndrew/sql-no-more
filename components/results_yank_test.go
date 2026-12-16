package components

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/lib"
)

// yankTable is a table with rows, its cursor on a cell, and a clipboard that
// is the text it was last given.
func yankTable(t *testing.T) (*ResultsTable, *string) {
	t.Helper()

	table := resultsWith([][]string{
		{"id", "name", "note"},
		{"1", "Alice", ""},
		{"2", "Bob", "NULL&"},
	})
	table.Page = nil
	table.Menu = NewResultsTableMenu()
	table.Select(1, 1)

	var copied string

	old := lib.TerminalCopy
	lib.TerminalCopy = func(text string) bool { copied = text; return true }

	t.Cleanup(func() { lib.TerminalCopy = old })

	return table, &copied
}

func rune_(r rune) *tcell.EventKey { return tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone) }

func TestYankKeysAreInTheKeymap(t *testing.T) {
	group := app.Keymaps.Group(app.YankGroup)

	for key, want := range map[*tcell.EventKey]commands.Command{
		rune_('w'): commands.YankCell,
		rune_('y'): commands.YankRows,
		rune_('s'): commands.YankSQL,
		rune_('m'): commands.YankMarkdown,
		rune_('j'): commands.YankJSON,
		rune_('c'): commands.YankCSV,
		tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone):  commands.YankChoose,
		tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone): commands.YankCancel,
	} {
		if got := group.Resolve(key); got != want {
			t.Errorf("%v resolves to %s, want %s", key.Name(), got, want)
		}
	}

	if got := app.Keymaps.Group(app.TableGroup).Resolve(rune_('y')); got != commands.Copy {
		t.Errorf("y in the table is %s", got)
	}
}

func TestYWCopiesTheValueOfTheCell(t *testing.T) {
	table, copied := yankTable(t)

	table.beginYank()
	table.finishYank(rune_('w'))

	if *copied != "Alice" || table.state.yankPending {
		t.Fatalf("y w copied %q (pending %v)", *copied, table.state.yankPending)
	}
}

func TestYWOnAnEmptyStringCopiesNothingNotTheMark(t *testing.T) {
	table, copied := yankTable(t)
	*copied = "before"

	table.Select(1, 2)
	table.beginYank()
	table.finishYank(rune_('w'))

	if *copied != "" {
		t.Fatalf("y w on an empty string copied %q", *copied)
	}
}

func TestYWOnNullCopiesNULLAsBefore(t *testing.T) {
	table, copied := yankTable(t)

	table.Select(2, 2)
	table.beginYank()
	table.finishYank(rune_('w'))

	if *copied != "NULL" {
		t.Fatalf("y w on NULL copied %q", *copied)
	}
}

func TestYYCopiesTheRowAsText(t *testing.T) {
	table, copied := yankTable(t)

	table.beginYank()
	table.finishYank(rune_('y'))

	if *copied != "1\tAlice\t" {
		t.Fatalf("y y copied %q", *copied)
	}

	table.toggleRowMark(1)
	table.toggleRowMark(2)
	table.beginYank()
	table.finishYank(rune_('y'))

	if *copied != "1\tAlice\t\n2\tBob\tNULL" {
		t.Fatalf("y y with marked rows copied %q", *copied)
	}
}

func TestAnotherKeyAfterYCancelsTheCopyAndIsNotUsed(t *testing.T) {
	table, copied := yankTable(t)
	*copied = "before"

	table.beginYank()

	if got := table.tableInputCapture(rune_('x')); got != nil {
		t.Fatal("the key after y was passed on")
	}

	if *copied != "before" || table.state.yankPending {
		t.Fatalf("copied %q, pending %v", *copied, table.state.yankPending)
	}

	if row, _ := table.GetSelection(); row != 1 {
		t.Fatalf("the cancelling key moved the cursor to row %d", row)
	}

	table.beginYank()
	table.finishYank(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))

	if *copied != "before" || table.state.yankPending {
		t.Fatalf("Esc copied %q", *copied)
	}
}

func TestYWaitsForTheSecondKeyThroughTheInputCapture(t *testing.T) {
	table, copied := yankTable(t)
	table.Page = nil

	// y goes to the picker or the chord only where a page is there to show it,
	// so the table is asked for the chord directly.
	table.beginYank()

	if !table.state.yankPending {
		t.Fatal("y does not wait")
	}

	if got := table.tableInputCapture(rune_('w')); got != nil || *copied != "Alice" {
		t.Fatalf("w after y: result %v, copied %q", got, *copied)
	}

	if table.state.yankPending {
		t.Fatal("still waiting")
	}
}

// The formats that were in the menu are one key after y, and give what the menu gave.
func TestYThenAFormatKeyCopiesTheRowsInThatFormat(t *testing.T) {
	for key, want := range map[rune]string{
		's': "VALUES",
		'm': "| id | name | note |",
		'j': `"name": "Alice"`,
		'c': "id,name,note\n1,Alice,",
	} {
		table, copied := yankTable(t)
		table.beginYank()

		if got := table.tableInputCapture(rune_(key)); got != nil {
			t.Fatalf("y %c was passed on", key)
		}

		if !strings.Contains(*copied, want) {
			t.Errorf("y %c copied %q, want it to hold %q", key, *copied, want)
		}

		menu, err := table.formatCopyRows(1, map[rune]string{'s': "SQL", 'm': "Markdown", 'j': "JSON", 'c': "CSV"}[key])
		if err != nil || menu != *copied {
			t.Errorf("y %c copied %q, the menu gives %q (%v)", key, *copied, menu, err)
		}
	}
}
