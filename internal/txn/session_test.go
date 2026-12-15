package txn

import (
	"strings"
	"testing"
	"time"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

var t0 = time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

func ok(sql string, class sqlstmt.Class, writes bool) Entry {
	return Entry{SQL: sql, Class: class, Writes: writes, OK: true, Rows: 1}
}

func bad(sql string, class sqlstmt.Class) Entry {
	return Entry{SQL: sql, Class: class, Writes: true, Err: "boom"}
}

func TestASessionCountsWhatRanAndSaysHowItEnded(t *testing.T) {
	s := New(Caps{})

	if s.Open() || s.State() != None || s.IdleFor(t0) != 0 {
		t.Fatal("a new session has no transaction")
	}

	s.Record(t0, ok("select 1", sqlstmt.ClassRead, false))

	if len(s.Log()) != 0 {
		t.Fatal("nothing is recorded outside a transaction")
	}

	if err := s.Begin(t0, "shop"); err != nil {
		t.Fatal(err)
	}

	if s.Begin(t0, "shop") == nil {
		t.Fatal("a second BEGIN is an error")
	}

	s.Record(t0.Add(time.Second), ok("select 1", sqlstmt.ClassRead, false))
	s.Record(t0.Add(2*time.Second), ok("update t set a = 1", sqlstmt.ClassUpdate, true))
	s.Record(t0.Add(3*time.Second), bad("insert into nope values (1)", sqlstmt.ClassInsert))

	if s.State() != Active || s.Statements() != 3 || s.Writes() != 2 || s.Database() != "shop" || !s.Began().Equal(t0) {
		t.Fatalf("state %v, %d statements, %d writes", s.State(), s.Statements(), s.Writes())
	}

	if log := s.Log(); len(log) != 3 || log[0].Seq != 1 || log[2].Seq != 3 || log[2].OK {
		t.Fatalf("log = %+v", log)
	}

	s.Finish(t0.Add(time.Minute), RolledBack)

	if s.Open() || s.LastEnd().Reason != RolledBack || s.LastEnd().Statements != 3 || s.LastEnd().Writes != 2 {
		t.Fatalf("end = %+v", s.LastEnd())
	}

	// The log stays for reading, and a new transaction starts a new one.
	if len(s.Log()) != 3 {
		t.Fatal("the log stays after the end")
	}

	if err := s.Begin(t0.Add(time.Hour), "shop"); err != nil || len(s.Log()) != 0 || s.Statements() != 0 {
		t.Fatalf("a new transaction starts clean: %v %d", err, len(s.Log()))
	}

	if s.LastEnd().Reason != RolledBack {
		t.Fatal("how the last one ended is not forgotten at once")
	}
}

func TestAFailedStatementFailsTheTransactionWhereTheDatabaseDoesThat(t *testing.T) {
	pg := New(Caps{AbortsOnError: true})
	_ = pg.Begin(t0, "d")

	pg.Record(t0, bad("select 1/0", sqlstmt.ClassRead))

	if pg.State() != Failed || !pg.Open() {
		t.Fatalf("state = %v", pg.State())
	}

	pg.Record(t0, ok("rollback to savepoint a", sqlstmt.ClassRollbackTo, false))

	if pg.State() != Active {
		t.Fatalf("a rollback to a savepoint recovers it: %v", pg.State())
	}

	my := New(Caps{})
	_ = my.Begin(t0, "d")
	my.Record(t0, bad("select 1/0", sqlstmt.ClassRead))

	if my.State() != Active {
		t.Fatalf("the others go on: %v", my.State())
	}
}

func TestTheLogIsBounded(t *testing.T) {
	s := New(Caps{})
	_ = s.Begin(t0, "d")

	long := "select '" + strings.Repeat("é", 5000) + "'"

	for i := 0; i < MaxEntries+25; i++ {
		s.Record(t0, ok(long, sqlstmt.ClassRead, false))
	}

	log := s.Log()
	if len(log) != MaxEntries || s.Dropped() != 25 || log[0].Seq != 26 || log[len(log)-1].Seq != MaxEntries+25 {
		t.Fatalf("len %d dropped %d first %d last %d", len(log), s.Dropped(), log[0].Seq, log[len(log)-1].Seq)
	}

	if len(log[0].SQL) > MaxSQLBytes+len("…") || !strings.HasSuffix(log[0].SQL, "…") {
		t.Fatalf("a long statement is cut: %d bytes", len(log[0].SQL))
	}

	if s.Statements() != MaxEntries+25 {
		t.Fatalf("the count is not cut with the log: %d", s.Statements())
	}
}

func TestIdle(t *testing.T) {
	s := New(Caps{})

	if s.Idle(t0.Add(time.Hour), time.Minute) {
		t.Fatal("no transaction is not idle")
	}

	_ = s.Begin(t0, "d")

	if s.Idle(t0.Add(59*time.Second), time.Minute) || !s.Idle(t0.Add(time.Minute), time.Minute) {
		t.Fatal("idle from the limit")
	}

	s.Record(t0.Add(2*time.Minute), ok("select 1", sqlstmt.ClassRead, false))

	if s.IdleFor(t0.Add(2*time.Minute+10*time.Second)) != 10*time.Second || s.Idle(t0.Add(2*time.Minute+10*time.Second), time.Minute) {
		t.Fatal("a statement ends the idling")
	}

	if s.Idle(t0.Add(time.Hour), 0) || s.Idle(t0.Add(time.Hour), -time.Second) {
		t.Fatal("no limit is never idle")
	}

	if s.IdleFor(t0) != 0 {
		t.Fatal("a clock that went back is not a negative time")
	}
}

func TestDecide(t *testing.T) {
	type c struct {
		sql    string
		d      sqlstmt.Dialect
		state  State
		action Action
	}

	cases := []c{
		// No transaction.
		{"select 1", sqlstmt.Postgres, None, RunPlain},
		{"update t set a = 1", sqlstmt.Postgres, None, RunPlain},
		{"begin", sqlstmt.Postgres, None, DoBegin},
		{"start transaction", sqlstmt.MySQL, None, DoBegin},
		{"begin isolation level serializable", sqlstmt.Postgres, None, Refuse},
		{"commit", sqlstmt.Postgres, None, Refuse},
		{"rollback", sqlstmt.Postgres, None, Refuse},
		{"savepoint a", sqlstmt.Postgres, None, Refuse},
		{"begin try select 1 end try", sqlstmt.SQLServer, None, RunPlain},
		// Open.
		{"select 1", sqlstmt.Postgres, Active, RunInTransaction},
		{"create table t (a int)", sqlstmt.Postgres, Active, RunInTransaction},
		{"savepoint a", sqlstmt.Postgres, Active, RunInTransaction},
		{"rollback to a", sqlstmt.Postgres, Active, RunInTransaction},
		{"commit", sqlstmt.Postgres, Active, DoCommit},
		{"end", sqlstmt.Postgres, Active, DoCommit},
		{"rollback", sqlstmt.Postgres, Active, DoRollback},
		{"begin", sqlstmt.Postgres, Active, Refuse},
		// Failed.
		{"select 1", sqlstmt.Postgres, Failed, Refuse},
		{"commit", sqlstmt.Postgres, Failed, Refuse},
		{"begin", sqlstmt.Postgres, Failed, Refuse},
		{"rollback", sqlstmt.Postgres, Failed, DoRollback},
		{"rollback to savepoint a", sqlstmt.Postgres, Failed, RunInTransaction},
	}

	for _, tc := range cases {
		s := New(Caps{AbortsOnError: true})

		switch tc.state {
		case Active:
			_ = s.Begin(t0, "d")
		case Failed:
			_ = s.Begin(t0, "d")
			s.Record(t0, bad("x", sqlstmt.ClassRead))
		}

		got := s.Decide(sqlstmt.Classify(tc.d, tc.sql))
		if got.Action != tc.action {
			t.Errorf("%q while %v: %v, want %v (%s)", tc.sql, tc.state, got.Action, tc.action, got.Why)
		}

		if got.Action == Refuse && got.Why == "" {
			t.Errorf("%q is refused without a reason", tc.sql)
		}
	}
}

func TestSchemaChangesCommitImplicitlyOnlyWhereTheDatabaseDoesThat(t *testing.T) {
	mysql, pg := New(Caps{ImplicitCommit: true}), New(Caps{})
	ddl, dml := sqlstmt.Classify(sqlstmt.MySQL, "alter table t add b int"), sqlstmt.Classify(sqlstmt.MySQL, "update t set a = 1")

	if !mysql.CommitsImplicitly(ddl) || mysql.CommitsImplicitly(dml) || pg.CommitsImplicitly(ddl) {
		t.Fatal("implicit commit")
	}
}

func TestTextIsTheLogForTheClipboard(t *testing.T) {
	s := New(Caps{})
	_ = s.Begin(t0, "shop")

	e := ok("update  t\n set a = 1", sqlstmt.ClassUpdate, true)
	e.Rows, e.Note = 3, "locks the table"
	s.Record(t0, e)
	s.Record(t0, bad("insert into nope values (1)", sqlstmt.ClassInsert))

	text := s.Text()
	for _, want := range []string{"transaction open since 10:00:00 in shop, 2 statements (2 may change data)", "update t set a = 1", "3 rows", "ERROR boom", "note: locks the table"} {
		if !strings.Contains(text, want) {
			t.Errorf("the text lacks %q:\n%s", want, text)
		}
	}

	s.Finish(t0.Add(time.Minute), ImplicitlyCommitted)

	if text := s.Text(); !strings.Contains(text, "last transaction: committed by the database") {
		t.Errorf("after the end:\n%s", text)
	}

	for _, r := range []EndReason{Committed, RolledBack, Lost, ImplicitlyCommitted} {
		if r.String() == "" {
			t.Errorf("reason %d has no words", r)
		}
	}

	if Active.String() != "open" || Failed.String() != "failed" || None.String() != "none" {
		t.Error("state names")
	}
}
