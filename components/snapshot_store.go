package components

import (
	"sync"

	"github.com/jorgerojas26/lazysql/internal/resultdiff"
)

// snapshotStore holds the snapshots of results that were kept, a history for
// each tab. It lives on the Home, not in a global, and a tab's snapshots go
// when the tab is closed. The map is guarded; a history itself is used only on
// the goroutine of the screen, like the table it belongs to.
type snapshotStore struct {
	mu        sync.Mutex
	histories map[*ResultsTable]*resultdiff.History
}

// history is the history of a tab, made the first time it is asked for, with
// the limits that are set now (they can change while the program runs).
func (s *snapshotStore) history(table *ResultsTable, limits resultdiff.Limits) *resultdiff.History {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.histories == nil {
		s.histories = map[*ResultsTable]*resultdiff.History{}
	}

	h := s.histories[table]
	if h == nil {
		h = resultdiff.NewHistory(limits)
		s.histories[table] = h
	} else {
		h.SetLimits(limits)
	}

	return h
}

// peek is the history of a tab, or nil when it has none.
func (s *snapshotStore) peek(table *ResultsTable) *resultdiff.History {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.histories[table]
}

// forget drops the snapshots of a tab that was closed.
func (s *snapshotStore) forget(table *ResultsTable) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.histories, table)
}

// tabs is how many tabs have snapshots (for the tests).
func (s *snapshotStore) tabs() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return len(s.histories)
}
