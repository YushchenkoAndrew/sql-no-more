package components

import (
	"strings"
	"sync"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/plan"
)

// explainJSONQuery wraps the query in the EXPLAIN of the database that gives the
// plan as JSON, which the plan tree reads. ANALYZE runs the statement, so it is
// only asked for from a query that reads. The second result is false when the
// database has no such plan yet or the query is an EXPLAIN already.
func explainJSONQuery(query, provider string) (string, bool) {
	if provider != drivers.DriverPostgres {
		return "", false
	}

	query = strings.TrimSpace(query)
	for strings.HasSuffix(query, ";") {
		query = strings.TrimSpace(strings.TrimSuffix(query, ";"))
	}

	tokens := sqlRoutingTokens(query, provider)
	if len(tokens) == 0 || tokens[0] == "explain" {
		return "", false
	}

	if statementReads(tokens) {
		return "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) " + query, true
	}

	return "EXPLAIN (FORMAT JSON) " + query, true
}

// planFromRecords reads the plan out of the rows of a result: the one cell that
// PostgreSQL gives for EXPLAIN (FORMAT JSON). The text is what was read, for the
// clipboard.
func planFromRecords(records [][]string) (*plan.Plan, string, bool) {
	if len(records) != 2 || len(records[0]) != 1 || len(records[1]) != 1 {
		return nil, "", false
	}

	text := records[1][0]
	if !plan.LooksLikePostgres(text) {
		return nil, "", false
	}

	parsed, err := plan.ParsePostgres(text)
	if err != nil {
		return nil, "", false
	}

	return parsed, text, true
}

// planKey is what makes two runs of EXPLAIN the same query: its text with the
// spaces and line breaks made one.
func planKey(explain string) string {
	return strings.Join(strings.Fields(explain), " ")
}

// planMemory keeps, for each query that was explained, the plan that came before
// the latest one, so that a plan can be set against it. It holds a few queries
// and forgets the oldest. It is safe for concurrent use.
type planMemory struct {
	mu      sync.Mutex
	entries map[string]*planEntry
	order   []string
}

type planEntry struct {
	// source says which result the latest plan came from: opening the same result
	// again is not a new plan.
	source           any
	latest, previous *plan.Plan
}

// planMemoryLimit is how many queries are remembered.
const planMemoryLimit = 24

// observe records that the plan came out of the result source for the query, and
// says the plan before it: the latest one of another result, or nil when there is
// none. Seeing the same source twice changes nothing.
func (m *planMemory) observe(key string, source any, current *plan.Plan) *plan.Plan {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.entries == nil {
		m.entries = map[string]*planEntry{}
	}

	entry := m.entries[key]

	switch {
	case entry == nil:
		m.entries[key] = &planEntry{source: source, latest: current}
		m.order = append(m.order, key)

		for len(m.order) > planMemoryLimit {
			delete(m.entries, m.order[0])
			m.order = m.order[1:]
		}

		return nil
	case entry.source == source:
		return entry.previous
	}

	entry.previous, entry.latest, entry.source = entry.latest, current, source

	return entry.previous
}
