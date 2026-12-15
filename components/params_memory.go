package components

import (
	"strings"
	"sync"

	"github.com/jorgerojas26/lazysql/internal/params"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
	"github.com/jorgerojas26/lazysql/models"
)

// paramMemoryLimit is how many queries keep the values that were typed for them
// during the run.
const paramMemoryLimit = 100

// paramMemory keeps, for the run of the program, the values that were typed for
// a query, so that running it again does not ask for them from the start. The
// values of a saved query are kept in a file as well (params.Store); the others
// are never written anywhere. The zero value is ready to use and safe for
// concurrent use.
type paramMemory struct {
	mu      sync.Mutex
	entries map[string]map[string]params.Value
	order   []string
}

func (m *paramMemory) get(query string) map[string]params.Value {
	m.mu.Lock()
	defer m.mu.Unlock()

	got := m.entries[queryIdentity(query)]
	if got == nil {
		return nil
	}

	out := make(map[string]params.Value, len(got))
	for k, v := range got {
		out[k] = v
	}

	return out
}

func (m *paramMemory) put(query string, values map[string]params.Value) {
	m.mu.Lock()
	defer m.mu.Unlock()

	key := queryIdentity(query)
	if m.entries == nil {
		m.entries = map[string]map[string]params.Value{}
	}

	if _, known := m.entries[key]; !known {
		m.order = append(m.order, key)
		for len(m.order) > paramMemoryLimit {
			delete(m.entries, m.order[0])
			m.order = m.order[1:]
		}
	}

	copied := make(map[string]params.Value, len(values))
	for k, v := range values {
		copied[k] = v
	}
	m.entries[key] = copied
}

// queryIdentity is what makes two texts the same query: the words, with the
// blanks between them as one and no semicolon at the end.
func queryIdentity(query string) string {
	text := strings.Join(strings.Fields(query), " ")

	return strings.TrimSpace(strings.TrimRight(text, "; "))
}

// savedNameOf is the name of the saved query whose text is the query, or one of
// whose statements is. The first one that matches wins.
func savedNameOf(d sqlstmt.Dialect, query string, queries []models.SavedQuery) string {
	want := queryIdentity(query)
	if want == "" {
		return ""
	}

	for _, s := range queries {
		if queryIdentity(s.Query) == want {
			return s.Name
		}

		for _, statement := range sqlstmt.Split(d, s.Query) {
			if queryIdentity(s.Query[statement.Start:statement.End]) == want {
				return s.Name
			}
		}
	}

	return ""
}
