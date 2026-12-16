package components

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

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

// The menu of formats takes the keys while it is open, wherever the keyboard is, so it
// can always be closed and used.
func TestTheMenuOfFormatsTakesTheKeysAndClosesWithEscape(t *testing.T) {
	table, copied := yankTable(t)
	table.Page = tview.NewPages()
	*copied = "before"

	table.beginYank()
	table.finishYank(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))

	if !table.Page.HasPage(pageNameCopyRowsAs) || table.state.copyMenu == nil {
		t.Fatal("y Enter did not open the menu")
	}

	// A key that moves in the menu does not reach the table.
	row, _ := table.GetSelection()

	if got := table.tableInputCapture(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone)); got != nil {
		t.Fatal("a key for the menu was passed on to the table")
	}

	if after, _ := table.GetSelection(); after != row {
		t.Fatal("the key moved the cursor of the table under the menu")
	}

	if table.state.copyMenu.GetCurrentItem() != 1 {
		t.Fatalf("Down moved the menu to item %d, want 1", table.state.copyMenu.GetCurrentItem())
	}

	// Esc closes it.
	if got := table.tableInputCapture(tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)); got != nil {
		t.Fatal("Esc was passed on")
	}

	if table.Page.HasPage(pageNameCopyRowsAs) || table.state.copyMenu != nil {
		t.Fatal("Esc did not close the menu")
	}

	if *copied != "before" {
		t.Fatalf("closing the menu copied %q", *copied)
	}

	// And the keys belong to the table again.
	if got := table.tableInputCapture(tcell.NewEventKey(tcell.KeyDown, 0, tcell.ModNone)); got == nil {
		t.Fatal("the table does not get its keys after the menu closed")
	}
}

// The keys of the menu are the ones after y: w for the cell, y for the row as text.
func TestTheMenuKeysAreTheKeysAfterY(t *testing.T) {
	for key, want := range map[rune]string{'w': "Alice", 'y': "1\tAlice\t"} {
		table, copied := yankTable(t)
		table.Page = tview.NewPages()

		table.beginYank()
		table.finishYank(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone))
		table.tableInputCapture(rune_(key))

		if *copied != want {
			t.Errorf("%c in the menu copied %q, want %q", key, *copied, want)
		}

		if table.Page.HasPage(pageNameCopyRowsAs) {
			t.Errorf("%c did not close the menu", key)
		}
	}
}

// y s, y m, y j and y c copy the row in that format at once, with no menu, and each
// goes through the input capture of the table like a key of the terminal.
func TestYAndAFormatKeyCopiesTheRowAtOnce(t *testing.T) {
	for key, contains := range map[rune]string{
		's': "('1', 'Alice', '')",
		'm': "| Alice |",
		'j': `"name": "Alice"`,
		'c': "Alice",
	} {
		table, copied := yankTable(t)
		table.Page = tview.NewPages()

		table.tableInputCapture(rune_('y'))
		table.tableInputCapture(rune_(key))

		if !strings.Contains(*copied, contains) {
			t.Errorf("y %c copied %q, want it to hold %q", key, *copied, contains)
		}

		if table.Page.HasPage(pageNameCopyRowsAs) {
			t.Errorf("y %c opened the menu", key)
		}

		if table.state.yankPending {
			t.Errorf("y %c left the copy waiting", key)
		}
	}
}

// The bar after y lists every key that works there.
func TestTheBarAfterYListsTheFormatKeys(t *testing.T) {
	table, _ := yankTable(t)
	table.Home = &Home{HelpStatus: NewHelpStatus()}
	table.beginYank()

	text := table.Home.HelpStatus.GetText(true)
	for _, want := range []string{"SQL", "Markdown", "JSON", "CSV", "Menu"} {
		if !strings.Contains(text, want) {
			t.Errorf("the bar after y does not show %q: %q", want, text)
		}
	}
}
