package components

import (
	"strings"
	"testing"

	"github.com/rivo/tview"
)

// trailHome is a Home with the tabs users, orders and items, each with rows.
func trailHome(t *testing.T) (*Home, map[string]*ResultsTable) {
	t.Helper()

	home := &Home{TabbedPane: NewTabbedPane(), metadataCache: newMetadataCache()}
	tables := map[string]*ResultsTable{}

	for _, name := range []string{"users", "orders", "items"} {
		table := newRefreshCallTable(newRefreshCallDriver())
		table.Home = home
		table.Page = tview.NewPages()
		table.SetTableName(name)

		for row := 0; row < 40; row++ {
			for column := 0; column < 4; column++ {
				table.SetCellSimple(row, column, "x")
			}
		}

		table.state.resultSerial = 1
		home.TabbedPane.AppendTab(name, table, "database."+name)
		tables[name] = table
	}

	return home, tables
}

func (home *Home) currentName() string { return home.TabbedPane.GetCurrentTab().Name }

// jumpTo does what a Foreign Key Jump does to the trail: the target is opened in
// its tab, and the origin is remembered.
func (home *Home) jumpTo(origin *ResultsTable, name string) {
	home.recordJump(origin, home.TabbedPane.GetTabByReference("database."+name))
	home.TabbedPane.SwitchToTabByReference("database." + name)
}

func TestJumpTrailBackAndForwardRestoreTheCursor(t *testing.T) {
	home, tables := trailHome(t)

	home.TabbedPane.SwitchToTabByReference("database.users")
	tables["users"].Select(12, 2)
	tables["users"].SetOffset(8, 0)
	tables["users"].scrollX = 5

	home.jumpTo(tables["users"], "orders")
	tables["orders"].Select(3, 1)

	if !home.moveTrail(true) {
		t.Fatal("Back did not move")
	}

	row, column := tables["users"].GetSelection()
	first, _ := tables["users"].GetOffset()

	if home.currentName() != "users" || row != 12 || column != 2 || first != 8 || tables["users"].scrollX != 5 {
		t.Errorf("at %s, %d,%d first %d scroll %d", home.currentName(), row, column, first, tables["users"].scrollX)
	}

	if status := tables["users"].GetQueryStatus(); !strings.Contains(status, "Back to users") || !strings.Contains(status, "row 12") {
		t.Errorf("status %q", status)
	}

	if !home.moveTrail(false) {
		t.Fatal("Forward did not move")
	}

	if row, column := tables["orders"].GetSelection(); home.currentName() != "orders" || row != 3 || column != 1 {
		t.Errorf("at %s, %d,%d", home.currentName(), row, column)
	}
}

func TestJumpTrailChainedJumpsAndNoNewTabs(t *testing.T) {
	home, tables := trailHome(t)

	home.TabbedPane.SwitchToTabByReference("database.users")
	tables["users"].Select(4, 0)
	home.jumpTo(tables["users"], "orders")
	tables["orders"].Select(6, 1)
	home.jumpTo(tables["orders"], "items")

	length := home.TabbedPane.GetLength()

	home.moveTrail(true)

	if home.currentName() != "orders" {
		t.Fatalf("at %s", home.currentName())
	}

	home.moveTrail(true)

	if row, _ := tables["users"].GetSelection(); home.currentName() != "users" || row != 4 {
		t.Fatalf("at %s row %d", home.currentName(), row)
	}

	if home.moveTrail(true) {
		t.Error("there is nothing before the first place")
	}

	if status := tables["users"].GetQueryStatus(); !strings.Contains(status, "No earlier place") {
		t.Errorf("status %q", status)
	}

	home.moveTrail(false)
	home.moveTrail(false)

	if home.currentName() != "items" || home.TabbedPane.GetLength() != length {
		t.Errorf("at %s with %d tabs, there were %d", home.currentName(), home.TabbedPane.GetLength(), length)
	}
}

func TestJumpTrailSkipsClosedTabs(t *testing.T) {
	home, tables := trailHome(t)

	home.TabbedPane.SwitchToTabByReference("database.users")
	home.jumpTo(tables["users"], "orders")
	home.jumpTo(tables["orders"], "items")

	// orders is closed on purpose
	home.TabbedPane.SwitchToTabByReference("database.orders")
	closing := home.TabbedPane.GetCurrentTab()
	home.forgetTab(closing)
	home.TabbedPane.RemoveCurrentTab()

	home.TabbedPane.SwitchToTabByReference("database.items")

	if !home.moveTrail(true) || home.currentName() != "users" {
		t.Errorf("back from items goes to users, at %s", home.currentName())
	}

	// a tab closed some other way is skipped and told
	home.jumpTo(tables["users"], "items")
	home.TabbedPane.SwitchToTabByReference("database.users")
	home.TabbedPane.RemoveCurrentTab()
	home.TabbedPane.SwitchToTabByReference("database.items")

	if home.moveTrail(true) {
		t.Errorf("there is no tab left to go back to, at %s", home.currentName())
	}

	if status := tables["items"].GetQueryStatus(); !strings.Contains(status, "closed") {
		t.Errorf("status %q", status)
	}
}

func TestJumpTrailAfterTheResultWasLoadedAgain(t *testing.T) {
	home, tables := trailHome(t)

	home.TabbedPane.SwitchToTabByReference("database.users")
	tables["users"].Select(30, 1)
	home.jumpTo(tables["users"], "orders")

	// users is refreshed while the person is in orders: a new result
	tables["users"].state.resultSerial++

	home.moveTrail(true)

	if status := tables["users"].GetQueryStatus(); !strings.Contains(status, "loaded again") {
		t.Errorf("status %q", status)
	}
}

func TestJumpFromNothingIsNotRecorded(t *testing.T) {
	home, tables := trailHome(t)

	home.recordJump(nil, home.TabbedPane.GetTabByReference("database.orders"))

	stray := newRefreshCallTable(newRefreshCallDriver()) // a table that is in no tab
	home.recordJump(stray, home.TabbedPane.GetTabByReference("database.orders"))

	home.TabbedPane.SwitchToTabByReference("database.orders")

	if home.moveTrail(true) {
		t.Error("nothing was recorded")
	}

	_ = tables
}
