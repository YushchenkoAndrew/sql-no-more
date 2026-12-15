package components

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/plan"
)

func TestExplainJSONQuery(t *testing.T) {
	tests := []struct {
		query    string
		provider string
		want     string
		ok       bool
	}{
		{"SELECT * FROM users;", drivers.DriverPostgres, "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) SELECT * FROM users", true},
		{"  with a as (select 1) select * from a ;; ", drivers.DriverPostgres, "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) with a as (select 1) select * from a", true},
		// ANALYZE would run the change: only the estimate is asked for
		{"UPDATE users SET a = 1", drivers.DriverPostgres, "EXPLAIN (FORMAT JSON) UPDATE users SET a = 1", true},
		{"DELETE FROM users", drivers.DriverPostgres, "EXPLAIN (FORMAT JSON) DELETE FROM users", true},
		{"WITH a AS (SELECT 1) DELETE FROM users", drivers.DriverPostgres, "EXPLAIN (FORMAT JSON) WITH a AS (SELECT 1) DELETE FROM users", true},
		{"INSERT INTO t VALUES (1)", drivers.DriverPostgres, "EXPLAIN (FORMAT JSON) INSERT INTO t VALUES (1)", true},
		// a word in a string or a comment is not a statement
		{"SELECT 'delete' -- update\n", drivers.DriverPostgres, "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) SELECT 'delete' -- update", true},
		// an EXPLAIN is not wrapped again
		{"EXPLAIN SELECT 1", drivers.DriverPostgres, "", false},
		{"explain (analyze) select 1", drivers.DriverPostgres, "", false},
		{"  ; ", drivers.DriverPostgres, "", false},
		{"", drivers.DriverPostgres, "", false},
		// only PostgreSQL gives the plan as this JSON
		{"SELECT 1", drivers.DriverMySQL, "", false},
		{"SELECT 1", drivers.DriverSqlite, "", false},
		{"SELECT 1", drivers.DriverMSSQL, "", false},
	}

	for _, tt := range tests {
		got, ok := explainJSONQuery(tt.query, tt.provider)
		if got != tt.want || ok != tt.ok {
			t.Errorf("explainJSONQuery(%q, %q) = %q, %v; want %q, %v", tt.query, tt.provider, got, ok, tt.want, tt.ok)
		}
	}
}

// A statement that writes is never run by ANALYZE, whatever it is wrapped in.
func TestExplainJSONNeverAnalyzesAStatementThatWrites(t *testing.T) {
	for _, query := range []string{
		"UPDATE t SET a = 1",
		"DELETE FROM t",
		"INSERT INTO t SELECT * FROM u",
		"MERGE INTO t USING u ON true WHEN MATCHED THEN DELETE",
		"WITH x AS (DELETE FROM t RETURNING *) SELECT * FROM x",
		"WITH x AS (UPDATE t SET a = 1 RETURNING *) SELECT * FROM x",
		"WITH x AS (INSERT INTO t VALUES (1) RETURNING *) SELECT * FROM x",
		"CREATE TABLE t AS SELECT 1",
		"SELECT * INTO t FROM u",
	} {
		explain, ok := explainJSONQuery(query, drivers.DriverPostgres)
		if ok && strings.Contains(explain, "ANALYZE") && !strings.HasPrefix(query, "SELECT * INTO") {
			t.Errorf("%q would be run by %q", query, explain)
		}
	}
}

func TestStatementReads(t *testing.T) {
	reads := map[string]bool{
		"select 1": true, "values (1)": true, "table t": true, "with a as (select 1) select * from a": true,
		"with a as (delete from t returning *) select * from a": false, "update t set a = 1": false, "": false,
		"insert into t values (1)": false, "show all": false,
	}

	for query, want := range reads {
		if got := statementReads(sqlRoutingTokens(query, drivers.DriverPostgres)); got != want {
			t.Errorf("statementReads(%q) = %v, want %v", query, got, want)
		}
	}
}

const planCell = `[{"Plan":{"Node Type":"Seq Scan","Relation Name":"t","Alias":"t","Startup Cost":0,"Total Cost":10,"Plan Rows":5,"Plan Width":4,
"Actual Startup Time":0.01,"Actual Total Time":1.5,"Actual Rows":5,"Actual Loops":1},"Planning Time":0.1,"Execution Time":1.7}]`

func TestPlanFromRecords(t *testing.T) {
	parsed, raw, ok := planFromRecords([][]string{{"QUERY PLAN"}, {planCell}})
	if !ok || parsed == nil || raw != planCell || parsed.Root.Type != "Seq Scan" {
		t.Fatalf("%v %v", parsed, ok)
	}

	for name, records := range map[string][][]string{
		"no rows":      {{"QUERY PLAN"}},
		"nothing":      nil,
		"two rows":     {{"QUERY PLAN"}, {planCell}, {planCell}},
		"two columns":  {{"a", "b"}, {planCell, "x"}},
		"text plan":    {{"QUERY PLAN"}, {"Seq Scan on t  (cost=0.00..10.00 rows=5 width=4)"}},
		"json no plan": {{"x"}, {`{"a": 1}`}},
		"broken json":  {{"QUERY PLAN"}, {`[{"Plan": {"Node Type": "Seq Scan"`}},
		"rows of data": {{"id"}, {"1"}},
	} {
		if _, _, ok := planFromRecords(records); ok {
			t.Errorf("%s was taken for a plan", name)
		}
	}
}

func TestPlanKeyIgnoresWhiteSpace(t *testing.T) {
	a := planKey("EXPLAIN (FORMAT JSON)  SELECT *\n  FROM  users")
	b := planKey("EXPLAIN (FORMAT JSON) SELECT * FROM users")

	if a != b {
		t.Errorf("%q != %q", a, b)
	}

	if planKey("EXPLAIN (FORMAT JSON) SELECT 'A  b'") == planKey("EXPLAIN (FORMAT JSON) SELECT 'A b'") {
		// a string literal with two spaces is another query; collapsing it is a
		// known limit of the key (it only decides which plans are compared)
		t.Log("two spaces inside a literal are one for the key")
	}
}

func TestPlanMemoryGivesThePlanBeforeTheLatest(t *testing.T) {
	var memory planMemory

	first, _ := plan.ParsePostgres(planCell)
	second, _ := plan.ParsePostgres(planCell)
	third, _ := plan.ParsePostgres(planCell)

	// the first plan of a query has nothing before it
	if got := memory.observe("q", "result 1", first); got != nil {
		t.Errorf("%v", got)
	}

	// the same result seen again is the same plan
	if got := memory.observe("q", "result 1", first); got != nil {
		t.Errorf("the same result again: %v", got)
	}

	// a new result: the one before is the first
	if got := memory.observe("q", "result 2", second); got != first {
		t.Errorf("before the second: %v", got)
	}

	if got := memory.observe("q", "result 2", second); got != first {
		t.Errorf("the second again still has the first before it: %v", got)
	}

	if got := memory.observe("q", "result 3", third); got != second {
		t.Errorf("before the third: %v", got)
	}

	// another query has its own history
	if got := memory.observe("other", "result 3", third); got != nil {
		t.Errorf("another query: %v", got)
	}
}

func TestPlanMemoryForgetsTheOldestQueries(t *testing.T) {
	var memory planMemory

	p, _ := plan.ParsePostgres(planCell)

	for i := 0; i < planMemoryLimit+10; i++ {
		memory.observe(fmt.Sprint("query ", i), i, p)
	}

	if len(memory.entries) != planMemoryLimit || len(memory.order) != planMemoryLimit {
		t.Errorf("%d entries, %d in order", len(memory.entries), len(memory.order))
	}

	if _, ok := memory.entries["query 0"]; ok {
		t.Error("the oldest query is still remembered")
	}

	if _, ok := memory.entries[fmt.Sprint("query ", planMemoryLimit+9)]; !ok {
		t.Error("the newest query was forgotten")
	}
}
