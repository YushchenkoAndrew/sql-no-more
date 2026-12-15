package components

import (
	"sync"

	"github.com/jorgerojas26/lazysql/internal/jumptrail"
)

// jumpTrail is the Jump Trail of a Home: the places Foreign Key Jumps went
// through, with Ctrl-O back and Tab (Ctrl-I) forward. The places are tabs, so a
// jump to a tab that is already open is not a second place, and nothing here
// opens a tab. It is behind a lock because a jump can be asked for from a
// goroutine that is not the one of the UI.
type jumpTrail struct {
	mu    sync.Mutex
	trail *jumptrail.Trail[*Tab, tablePosition]
}

// jumps is the Jump Trail of the Home, made the first time it is needed.
func (home *Home) jumps() *jumpTrail {
	home.trailMu.Lock()
	defer home.trailMu.Unlock()

	if home.trail == nil {
		home.trail = &jumpTrail{trail: jumptrail.New[*Tab, tablePosition](0)}
	}

	return home.trail
}

// tabOf is the tab that shows the table, nil when it is not in a tab (any more).
func (home *Home) tabOf(table *ResultsTable) *Tab {
	if table == nil || home.TabbedPane == nil {
		return nil
	}

	for tab := home.TabbedPane.state.FirstTab; tab != nil; tab = tab.NextTab {
		if tab.Content == TabContent(table) {
			return tab
		}
	}

	return nil
}

// recordJump keeps in the Jump Trail that the person went from the table origin
// to the tab target. A jump from nothing (nil origin), or from a table that has
// no tab, is not recorded: there is nowhere to come back to.
func (home *Home) recordJump(origin *ResultsTable, target *Tab) {
	from := home.tabOf(origin)
	if from == nil || target == nil {
		return
	}

	jumps := home.jumps()

	jumps.mu.Lock()
	defer jumps.mu.Unlock()

	jumps.trail.Jump(from, origin.trailPosition(), target)
}

// forgetTab drops a tab that is being closed from the trail, so the trail does
// not hold on to its rows and a table opened later is not taken for it.
func (home *Home) forgetTab(tab *Tab) {
	if tab != nil {
		if table, ok := tab.Content.(*ResultsTable); ok {
			home.snapshots.forget(table)

			// What a tab that is going away has open is rolled back.
			if w := table.txw.Load(); w != nil {
				w.Abandon()
			}
		}
	}

	jumps := home.jumps()

	jumps.mu.Lock()
	defer jumps.mu.Unlock()

	jumps.trail.Forget(tab)
}

// stepTrail goes back (or forward) in the Jump Trail and gives the keyboard to
// the results of the place it arrives at.
func (home *Home) stepTrail(back bool) {
	if home.moveTrail(back) {
		home.focusRightWrapper()
	}
}

// moveTrail goes back (or forward) to the place before (after) the current one,
// restoring the table as it was left, and says what it did, or why it did not,
// in the status of the table the person is at. It reports whether it moved.
func (home *Home) moveTrail(back bool) bool {
	current := home.TabbedPane.GetCurrentTab()
	if current == nil {
		return false
	}

	here, ok := current.Content.(*ResultsTable)
	if !ok {
		return false
	}

	jumps := home.jumps()
	position := here.trailPosition()

	jumps.mu.Lock()

	var (
		entry   jumptrail.Entry[*Tab, tablePosition]
		skipped int
		found   bool
	)

	if back {
		entry, skipped, found = jumps.trail.Back(current, position, home.TabbedPane.Contains)
	} else {
		entry, skipped, found = jumps.trail.Forward(current, position, home.TabbedPane.Contains)
	}

	jumps.mu.Unlock()

	if !found {
		here.SetQueryStatus(trailEndMessage(back, skipped))

		return false
	}

	home.TabbedPane.SwitchToTabByReference(entry.Key.Reference)

	there, ok := entry.Key.Content.(*ResultsTable)
	if !ok {
		return true
	}

	restored := ""
	if entry.Saved {
		restored = there.restoreTrailPosition(entry.Pos)
	}

	there.SetQueryStatus(trailStepMessage(back, entry.Key.Name, skipped, restored))

	return true
}
