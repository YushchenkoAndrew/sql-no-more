package components

import (
	"slices"
	"testing"

	"github.com/jorgerojas26/lazysql/drivers"
)

func TestExplainQuery(t *testing.T) {
	tests := []struct {
		query    string
		provider string
		want     string
		ok       bool
	}{
		{"SELECT * FROM users;", drivers.DriverPostgres, "EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM users", true},
		{"  select 1 ;; ", drivers.DriverPostgres, "EXPLAIN (ANALYZE, BUFFERS) select 1", true},
		{"-- all\nSELECT 1", drivers.DriverMySQL, "EXPLAIN ANALYZE -- all\nSELECT 1", true},
		{"WITH a AS (SELECT 1) SELECT * FROM a", drivers.DriverPostgres, "EXPLAIN (ANALYZE, BUFFERS) WITH a AS (SELECT 1) SELECT * FROM a", true},
		// ANALYZE would run the change.
		{"UPDATE users SET a = 1", drivers.DriverPostgres, "EXPLAIN UPDATE users SET a = 1", true},
		{"DELETE FROM users", drivers.DriverMySQL, "EXPLAIN DELETE FROM users", true},
		{"WITH a AS (SELECT 1) DELETE FROM users", drivers.DriverPostgres, "EXPLAIN WITH a AS (SELECT 1) DELETE FROM users", true},
		{"SELECT 1", drivers.DriverSqlite, "EXPLAIN QUERY PLAN SELECT 1", true},
		{"EXPLAIN SELECT 1", drivers.DriverPostgres, "EXPLAIN SELECT 1", true},
		{"SELECT 1", drivers.DriverMSSQL, "", false},
		{"  ; ", drivers.DriverPostgres, "", false},
	}

	for _, tt := range tests {
		got, ok := explainQuery(tt.query, tt.provider)
		if got != tt.want || ok != tt.ok {
			t.Errorf("explainQuery(%q, %q) = %q, %v; want %q, %v", tt.query, tt.provider, got, ok, tt.want, tt.ok)
		}
	}
}

func TestPlanLineKind(t *testing.T) {
	tests := []struct {
		line string
		want planKind
	}{
		{"Sort  (cost=1.2..3.4 rows=10 width=4) (actual time=0.1..0.2 rows=10 loops=1)", planNode},
		{"  ->  Seq Scan on users  (cost=0.00..35.50 rows=2550 width=4)", planSlow},
		{"        ->  Index Scan using users_pkey on users  (cost=0.15..8.17 rows=1 width=4)", planFast},
		{"  ->  Bitmap Heap Scan on users  (cost=4.2..12.1 rows=3 width=4)", planFast},
		{"        Filter: (age > 30)", planDetail},
		{"        Rows Removed by Filter: 5", planDetail},
		{"        Index Cond: (id = 1)", planDetail},
		{"Planning Time: 0.120 ms", planSummary},
		{"Execution Time: 0.345 ms", planSummary},
		{"-> Table scan on users  (cost=1.25 rows=10)", planSlow},
		{"-> Filter: (users.age > 30)  (cost=1.25 rows=3)", planNode},
		{"-> Index lookup on orders using user_id (user_id=1)  (cost=0.35 rows=2)", planFast},
		{"SCAN users", planDetail},
	}

	for _, tt := range tests {
		if got := planLineKind(tt.line); got != tt.want {
			t.Errorf("planLineKind(%q) = %v, want %v", tt.line, got, tt.want)
		}
	}
}

func TestSqlitePlanDepths(t *testing.T) {
	rows := [][]string{
		{"id", "parent", "notused", "detail"},
		{"2", "0", "0", "MERGE (UNION ALL)"},
		{"3", "2", "0", "LEFT"},
		{"5", "3", "0", "SCAN users"},
		{"9", "2", "0", "RIGHT"},
	}

	if got, want := sqlitePlanDepths(rows), []int{0, 0, 1, 2, 1}; !slices.Equal(got, want) {
		t.Errorf("depths = %v, want %v", got, want)
	}
}
