package sqlstmt

import (
	"math/rand"
	"strings"
	"testing"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		d       Dialect
		sql     string
		class   Class
		writes  bool
		options bool
	}{
		{Postgres, "select 1", ClassRead, false, false},
		{Postgres, "  -- hello\n /* c */ SELECT * from t", ClassRead, false, false},
		{Postgres, "select * into backup from t", ClassRead, true, false},
		{Postgres, "select (select 1) as x from t", ClassRead, false, false},
		{Postgres, "select * from t for update", ClassRead, false, false},
		{Postgres, "values (1), (2)", ClassRead, false, false},
		{MySQL, "show tables", ClassRead, false, false},
		{MySQL, "describe t", ClassRead, false, false},
		{Postgres, "explain select 1", ClassRead, false, false},
		{Postgres, "explain analyze select 1", ClassRead, false, false},
		{Postgres, "explain (analyze, buffers) delete from t", ClassRead, true, false},
		{Postgres, "explain delete from t", ClassRead, false, false},
		{Postgres, "insert into t values (1)", ClassInsert, true, false},
		{MySQL, "replace into t values (1)", ClassInsert, true, false},
		{Postgres, "update t set a = 1", ClassUpdate, true, false},
		{Postgres, "delete from t", ClassDelete, true, false},
		{Postgres, "merge into t using s on true when matched then delete", ClassMerge, true, false},
		{Postgres, "create table t (a int)", ClassSchema, true, false},
		{Postgres, "drop table t", ClassSchema, true, false},
		{MySQL, "truncate t", ClassSchema, true, false},
		{Postgres, "grant select on t to u", ClassSchema, true, false},
		{Postgres, "with x as (select 1) select * from x", ClassRead, false, false},
		{Postgres, "with recursive x(n) as (select 1 union all select n+1 from x where n < 3) select * from x", ClassRead, false, false},
		{Postgres, "with x as (select 1) delete from t where id in (select * from x)", ClassDelete, true, false},
		{Postgres, "with x as (select 1) update t set a = 1", ClassUpdate, true, false},
		{Postgres, "with x as (select 1) insert into t select * from x", ClassInsert, true, false},
		// A step of the WITH that changes data, with a SELECT in front.
		{Postgres, "with gone as (delete from t returning *) select * from gone", ClassRead, true, false},
		{Postgres, "with moved as (update t set a = 1 returning *) select count(*) from moved", ClassRead, true, false},
		{Postgres, "with x as (select * from t for update) select * from x", ClassRead, false, false},
		{Postgres, "with delete_log as (select 1) select * from delete_log", ClassRead, false, false},
		{Postgres, `with "delete" as (select 1) select * from "delete"`, ClassRead, false, false},
		// Words in strings and comments are not keywords.
		{Postgres, "select 'delete from t; update x'", ClassRead, false, false},
		{Postgres, "select 1 /* delete from t */", ClassRead, false, false},
		{Postgres, "select $$ update t $$", ClassRead, false, false},
		// Transactions.
		{Postgres, "begin", ClassBegin, false, false},
		{Postgres, "BEGIN;", ClassBegin, false, false},
		{Postgres, "begin transaction", ClassBegin, false, false},
		{Postgres, "begin work", ClassBegin, false, false},
		{Postgres, "begin isolation level serializable", ClassBegin, false, true},
		{Postgres, "begin read only", ClassBegin, false, true},
		{MySQL, "start transaction", ClassBegin, false, false},
		{MySQL, "start transaction read only", ClassBegin, false, true},
		{SQLite, "begin immediate", ClassBegin, false, false},
		{SQLite, "begin exclusive transaction", ClassBegin, false, false},
		{SQLServer, "begin tran", ClassBegin, false, false},
		{SQLServer, "begin try select 1 end try", ClassOther, true, false},
		{SQLServer, "begin catch select 1 end catch", ClassOther, true, false},
		{MySQL, "begin select 1; end", ClassOther, true, false},
		{Postgres, "commit", ClassCommit, false, false},
		{Postgres, "commit work", ClassCommit, false, false},
		{Postgres, "end", ClassCommit, false, false},
		{Postgres, "end transaction", ClassCommit, false, false},
		{SQLServer, "end", ClassUnknown, true, false},
		{MySQL, "end", ClassUnknown, true, false},
		{Postgres, "rollback", ClassRollback, false, false},
		{Postgres, "abort", ClassRollback, false, false},
		{MySQL, "abort", ClassUnknown, true, false},
		{SQLServer, "rollback tran", ClassRollback, false, false},
		{Postgres, "rollback to savepoint a", ClassRollbackTo, false, false},
		{Postgres, "rollback to a", ClassRollbackTo, false, false},
		{SQLServer, "rollback transaction a", ClassRollback, false, false},
		{Postgres, "savepoint a", ClassSavepoint, false, false},
		{SQLServer, "save transaction a", ClassSavepoint, false, false},
		{Postgres, "release savepoint a", ClassRelease, false, false},
		// Others.
		{Postgres, "set search_path to x", ClassOther, false, false},
		{MySQL, "use db", ClassOther, false, false},
		{SQLite, "pragma table_info(t)", ClassOther, false, false},
		{SQLite, "pragma foreign_keys = on", ClassOther, true, false},
		{Postgres, "call p()", ClassOther, true, false},
		{Postgres, "do $$ begin delete from t; end $$", ClassOther, true, false},
		{SQLServer, "exec sp_who", ClassOther, true, false},
		{Postgres, "copy t from stdin", ClassOther, true, false},
		{Postgres, "frobnicate", ClassUnknown, true, false},
		{Postgres, "(select 1)", ClassRead, false, false},
		{Postgres, "(select 1) union (select 2)", ClassRead, false, false},
		{Postgres, "(select 1 into x)", ClassRead, true, false},
		{Postgres, "with a as (select 1) select * into x from a", ClassRead, true, false},
		{Postgres, "explain analyze create table x as select 1", ClassRead, true, false},
		{Postgres, "explain analyze select * into x from t", ClassRead, true, false},
		{Postgres, "explain (analyze, buffers) execute p", ClassRead, true, false},
		{Postgres, "explain (analyze) refresh materialized view m", ClassRead, true, false},
		{Postgres, "explain analyze select * from t", ClassRead, false, false},
		{MySQL, "desc analyze delete from t", ClassRead, true, false},
		{MySQL, "analyze delete from t", ClassOther, true, false},
		{MySQL, "analyze table t", ClassOther, false, false},
		{Postgres, "", ClassUnknown, false, false},
		{Postgres, "  -- only a comment", ClassUnknown, false, false},
		{Postgres, ";;", ClassUnknown, false, false},
	}

	for _, c := range cases {
		got := Classify(c.d, c.sql)
		if got.Class != c.class || got.Writes != c.writes || got.Options != c.options {
			t.Errorf("%s %q: %v writes=%v options=%v, want %v writes=%v options=%v",
				c.d, c.sql, got.Class, got.Writes, got.Options, c.class, c.writes, c.options)
		}
	}
}

func TestClassifyAllReadsEveryStatementOfAScript(t *testing.T) {
	got := ClassifyAll(Postgres, "select 1; -- note\n update t set a = 1;;\n 'string'; commit")

	want := []Class{ClassRead, ClassUpdate, ClassUnknown, ClassCommit}
	if len(got) != len(want) {
		t.Fatalf("got %d statements: %+v", len(got), got)
	}

	for i := range want {
		if got[i].Class != want[i] {
			t.Errorf("statement %d is %v, want %v", i, got[i].Class, want[i])
		}
	}

	if len(ClassifyAll(Postgres, "  ")) != 0 {
		t.Error("a text with nothing in it has no statements")
	}
}

func TestControlClasses(t *testing.T) {
	for c := ClassUnknown; c <= ClassRelease; c++ {
		if c.String() == "" || c.String() == "unknown" && c != ClassUnknown {
			t.Errorf("class %d has no name", c)
		}

		want := c >= ClassBegin
		if c.Control() != want {
			t.Errorf("%v control = %v", c, c.Control())
		}
	}
}

// Whatever it is given, Classify does not panic, and a statement that is not a
// plain read is never said to be one that cannot write.
func TestClassifyNeverPanicsAndNeverCallsAWriteAReadOnly(t *testing.T) {
	rnd := rand.New(rand.NewSource(7))
	pieces := []string{"select", "delete", "update", "insert", "with", "(", ")", "from", "t", "'x'", "--", "\n", "/*", "*/", ";", "$$", "into", "for", "explain", "analyze", "begin", "end", "set", "returning", "\"", "`", "[", "]", "1", " "}

	for i := 0; i < 3000; i++ {
		var b strings.Builder

		for n := rnd.Intn(14); n >= 0; n-- {
			b.WriteString(pieces[rnd.Intn(len(pieces))])
			b.WriteByte(' ')
		}

		for _, d := range []Dialect{Generic, Postgres, MySQL, SQLite, SQLServer, ClickHouse} {
			_ = ClassifyAll(d, b.String())
		}
	}

	// Every statement that starts with a verb that changes data says it writes,
	// whatever follows.
	for _, verb := range []string{"insert", "update", "delete", "merge", "create", "drop", "alter", "truncate"} {
		for _, tail := range []string{"", " x", " ( ( (", " 'unterminated", " /* open", " $$ open"} {
			if !Classify(Postgres, verb+tail).Writes {
				t.Errorf("%q does not say it writes", verb+tail)
			}
		}
	}
}
