package components

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
	"github.com/jorgerojas26/lazysql/internal/txn"
)

// wsDriver is a database/sql driver that says what each connection was asked.
type wsDriver struct {
	mu       sync.Mutex
	conns    []*wsConn
	failExec string
	badExec  string
}

func (d *wsDriver) Open(string) (driver.Conn, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	c := &wsConn{d: d}
	d.conns = append(d.conns, c)

	return c, nil
}

func (d *wsDriver) history() [][]string {
	d.mu.Lock()
	defer d.mu.Unlock()

	var out [][]string
	for _, c := range d.conns {
		c.mu.Lock()
		out = append(out, append([]string(nil), c.events...))
		c.mu.Unlock()
	}

	return out
}

type wsConn struct {
	d      *wsDriver
	mu     sync.Mutex
	events []string
	// args are the arguments of each exec and query, in the order they came, in the
	// same order as the "exec" and "query" events.
	args [][]driver.NamedValue
}

func (c *wsConn) argsSnapshot() [][]driver.NamedValue {
	c.mu.Lock()
	defer c.mu.Unlock()

	return append([][]driver.NamedValue(nil), c.args...)
}

func (c *wsConn) eventsSnapshot() []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	return append([]string(nil), c.events...)
}

func (c *wsConn) argsOf(values []driver.NamedValue) {
	c.mu.Lock()
	c.args = append(c.args, append([]driver.NamedValue(nil), values...))
	c.mu.Unlock()
}

func (c *wsConn) log(e string) { c.mu.Lock(); c.events = append(c.events, e); c.mu.Unlock() }

func (c *wsConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (c *wsConn) Close() error                        { return nil }
func (c *wsConn) Begin() (driver.Tx, error)           { c.log("begin"); return &wsTx{c}, nil }
func (c *wsConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	c.log("begin")

	return &wsTx{c}, nil
}

func (c *wsConn) ExecContext(_ context.Context, q string, values []driver.NamedValue) (driver.Result, error) {
	c.log("exec " + q)
	c.argsOf(values)

	switch {
	case c.d.badExec != "" && strings.Contains(q, c.d.badExec):
		return nil, fmt.Errorf("write: %w", driver.ErrBadConn)
	case c.d.failExec != "" && strings.Contains(q, c.d.failExec):
		return nil, errors.New("syntax error")
	}

	return driver.RowsAffected(2), nil
}

func (c *wsConn) QueryContext(_ context.Context, q string, values []driver.NamedValue) (driver.Rows, error) {
	c.log("query " + q)
	c.argsOf(values)

	return &wsRows{}, nil
}

type wsTx struct{ c *wsConn }

func (t *wsTx) Commit() error   { t.c.log("commit"); return nil }
func (t *wsTx) Rollback() error { t.c.log("rollback"); return nil }

type wsRows struct{ done bool }

func (r *wsRows) Columns() []string { return []string{"v"} }
func (r *wsRows) Close() error      { return nil }
func (r *wsRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}

	r.done = true
	dest[0] = []byte("x")

	return nil
}

var wsSerial atomic.Int64

type wsHarness struct {
	t       *testing.T
	d       *wsDriver
	db      *sql.DB
	w       *txWorkspace
	changed atomic.Int64
	now     time.Time
	mu      sync.Mutex
}

func newWsHarness(t *testing.T, caps txn.Caps) *wsHarness {
	t.Helper()

	d := &wsDriver{}
	name := fmt.Sprintf("wsdriver-%d", wsSerial.Add(1))
	sql.Register(name, d)

	db, err := sql.Open(name, "")
	if err != nil {
		t.Fatal(err)
	}

	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })

	h := &wsHarness{t: t, d: d, db: db, now: time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)}
	h.w = newTxWorkspace(caps, func(ctx context.Context, _ string) (*drivers.Transaction, error) {
		return drivers.BeginTransactionOn(ctx, db, drivers.TransactionCaps{AbortsOnError: caps.AbortsOnError, ImplicitCommit: caps.ImplicitCommit})
	}, func() { h.changed.Add(1) }, func() time.Duration { return 5 * time.Minute })
	h.w.now = func() time.Time { h.mu.Lock(); defer h.mu.Unlock(); return h.now }

	return h
}

func (h *wsHarness) advance(d time.Duration) { h.mu.Lock(); h.now = h.now.Add(d); h.mu.Unlock() }

// settled waits for what the workspace hands to a goroutine (the release of the
// pinned connection).
func settled(t *testing.T, cond func() bool) {
	t.Helper()

	for i := 0; i < 200; i++ {
		if cond() {
			return
		}

		time.Sleep(5 * time.Millisecond)
	}

	t.Fatal("did not settle")
}

func info(sql string) sqlstmt.Info { return sqlstmt.Classify(sqlstmt.Postgres, sql) }

func TestWorkspaceBeginsRunsAndCommits(t *testing.T) {
	h := newWsHarness(t, txn.Caps{AbortsOnError: true})

	if h.w.Open() || h.w.Transaction() != nil || h.w.Summary().State != txn.None {
		t.Fatal("a new workspace has nothing open")
	}

	if err := h.w.Begin(context.Background(), "shop"); err != nil {
		t.Fatal(err)
	}

	if err := h.w.Begin(context.Background(), "shop"); !errors.Is(err, errTxOpen) {
		t.Fatalf("a second begin: %v", err)
	}

	tx := h.w.Transaction()
	if tx == nil || !h.w.Open() {
		t.Fatal("the transaction is open")
	}

	if _, err := tx.Exec(context.Background(), "update t set a = 1", nil); err != nil {
		t.Fatal(err)
	}

	h.advance(90 * time.Second)
	out := h.w.Record("update t set a = 1", info("update t set a = 1"), nil, false, 2, time.Millisecond)

	if out != (txOutcome{}) {
		t.Fatalf("outcome = %+v", out)
	}

	s := h.w.Summary()
	if s.State != txn.Active || s.Database != "shop" || s.Statements != 1 || s.Writes != 1 || s.Idle || s.IdleFor != 0 {
		t.Fatalf("summary = %+v", s)
	}

	h.advance(6 * time.Minute)

	if s := h.w.Summary(); !s.Idle || s.IdleFor != 6*time.Minute {
		t.Fatalf("idle: %+v", s)
	}

	end, err := h.w.Commit()
	if err != nil || end.Reason != txn.Committed || end.Statements != 1 || end.Writes != 1 || end.Schema {
		t.Fatalf("end = %+v, %v", end, err)
	}

	if h.w.Open() || h.w.Transaction() != nil || h.w.Summary().Last.Reason != txn.Committed {
		t.Fatal("it is over")
	}

	if _, err := h.w.Commit(); err == nil {
		t.Fatal("nothing to commit")
	}

	hist := h.d.history()
	if len(hist) != 1 || len(hist[0]) != 3 || hist[0][0] != "begin" || hist[0][2] != "commit" {
		t.Fatalf("the database saw %v", hist)
	}

	if h.changed.Load() < 4 {
		t.Fatalf("the bar was told %d times", h.changed.Load())
	}

	entries, dropped := h.w.Entries()
	if len(entries) != 1 || dropped != 0 || !strings.Contains(h.w.Text(), "update t set a = 1") {
		t.Fatalf("the log stays: %v", entries)
	}
}

func TestWorkspaceRollbackAndAbandon(t *testing.T) {
	h := newWsHarness(t, txn.Caps{})

	_ = h.w.Begin(context.Background(), "d")

	end, err := h.w.Rollback()
	if err != nil || end.Reason != txn.RolledBack {
		t.Fatalf("%+v %v", end, err)
	}

	_ = h.w.Begin(context.Background(), "d")
	h.w.Abandon()

	if h.w.Open() || h.w.Summary().Last.Reason != txn.RolledBack {
		t.Fatal("abandoned is rolled back")
	}

	settled(t, func() bool {
		hist := h.d.history()

		for _, c := range hist {
			if len(c) >= 2 && c[len(c)-1] == "rollback" && strings.Count(strings.Join(c, " "), "begin") == strings.Count(strings.Join(c, " "), "rollback") {
				continue
			}

			return false
		}

		return len(hist) >= 1
	})

	h.w.Abandon() // nothing open: nothing happens
}

func TestWorkspaceFailedStatementInPostgresFailsTheTransaction(t *testing.T) {
	h := newWsHarness(t, txn.Caps{AbortsOnError: true})
	_ = h.w.Begin(context.Background(), "d")

	out := h.w.Record("select nope", info("select nope"), errors.New("relation does not exist"), false, -1, 0)
	if !out.TransactionFail || h.w.Summary().State != txn.Failed {
		t.Fatalf("%+v %v", out, h.w.Summary().State)
	}

	if d := h.w.Decide(info("select 1")); d.Action != txn.Refuse {
		t.Fatalf("a failed transaction refuses statements: %+v", d)
	}

	if d := h.w.Decide(info("rollback")); d.Action != txn.DoRollback {
		t.Fatalf("but not a rollback: %+v", d)
	}

	if _, err := h.w.Rollback(); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceACanceledStatementIsLoggedAsCanceled(t *testing.T) {
	h := newWsHarness(t, txn.Caps{})
	_ = h.w.Begin(context.Background(), "d")

	h.w.Record("select pg_sleep(100)", info("select pg_sleep(100)"), context.Canceled, true, -1, time.Second)

	entries, _ := h.w.Entries()
	if len(entries) != 1 || entries[0].Err != "canceled" || h.w.Summary().State != txn.Active {
		t.Fatalf("%+v %v", entries, h.w.Summary().State)
	}
}

func TestWorkspaceALostConnectionEndsTheTransaction(t *testing.T) {
	h := newWsHarness(t, txn.Caps{AbortsOnError: true})
	_ = h.w.Begin(context.Background(), "d")

	out := h.w.Record("update t set a = 1", info("update t set a = 1"), fmt.Errorf("write: %w", driver.ErrBadConn), false, -1, 0)

	if !out.Lost || h.w.Open() || h.w.Transaction() != nil {
		t.Fatalf("%+v", out)
	}

	last := h.w.Summary().Last
	if last.Reason != txn.Lost || last.Statements != 1 {
		t.Fatalf("last = %+v", last)
	}

	entries, _ := h.w.Entries()
	if len(entries) != 1 || entries[0].Note != "the connection was lost" {
		t.Fatalf("%+v", entries)
	}

	// A new one can be begun at once.
	if err := h.w.Begin(context.Background(), "d"); err != nil {
		t.Fatal(err)
	}

	h.w.Abandon()
}

func TestWorkspaceAStatementThatChangesTheSchemaCommitsInMySQL(t *testing.T) {
	h := newWsHarness(t, txn.Caps{ImplicitCommit: true})
	_ = h.w.Begin(context.Background(), "d")

	_ = h.w.Record("update t set a = 1", sqlstmt.Classify(sqlstmt.MySQL, "update t set a = 1"), nil, false, 1, 0)

	if !h.w.Open() {
		t.Fatal("DML does not end it")
	}

	out := h.w.Record("alter table t add b int", sqlstmt.Classify(sqlstmt.MySQL, "alter table t add b int"), nil, false, 0, 0)

	if !out.ImplicitCommit || h.w.Open() || h.w.Summary().Last.Reason != txn.ImplicitlyCommitted {
		t.Fatalf("%+v %+v", out, h.w.Summary().Last)
	}

	entries, _ := h.w.Entries()
	if len(entries) != 2 || !strings.Contains(entries[1].Note, "committed the transaction") {
		t.Fatalf("%+v", entries)
	}

	// Elsewhere the same statement is part of the transaction.
	pg := newWsHarness(t, txn.Caps{})
	_ = pg.w.Begin(context.Background(), "d")
	_ = pg.w.Record("alter table t add b int", info("alter table t add b int"), nil, false, 0, 0)

	if !pg.w.Open() || !pg.w.Schema() {
		t.Fatal("it stays open, and the schema is known to have changed")
	}

	end, _ := pg.w.Commit()
	if !end.Schema {
		t.Fatal("the commit says the schema changed")
	}

	pg.w.Abandon()
}

func TestWorkspaceBeginThatFailsLeavesNothingOpen(t *testing.T) {
	w := newTxWorkspace(txn.Caps{}, func(context.Context, string) (*drivers.Transaction, error) {
		return nil, errors.New("too many connections")
	}, nil, nil)

	if err := w.Begin(context.Background(), "d"); err == nil || w.Open() || w.Summary().Busy {
		t.Fatalf("err %v open %v", err, w.Open())
	}

	if w.Summary().Idle {
		t.Fatal("no limit: never idle")
	}
}

func TestWorkspaceRefusesWhileItIsBeingBegunOrEnded(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})

	d := &wsDriver{}
	name := fmt.Sprintf("wsdriver-%d", wsSerial.Add(1))
	sql.Register(name, d)

	db, _ := sql.Open(name, "")
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })

	w := newTxWorkspace(txn.Caps{}, func(ctx context.Context, _ string) (*drivers.Transaction, error) {
		close(started)
		<-release

		return drivers.BeginTransactionOn(ctx, db, drivers.TransactionCaps{})
	}, nil, nil)

	done := make(chan error)

	go func() { done <- w.Begin(context.Background(), "d") }()

	<-started

	if !w.Summary().Busy || w.Decide(info("select 1")).Action != txn.Refuse {
		t.Fatal("busy while it is being begun")
	}

	if err := w.Begin(context.Background(), "d"); !errors.Is(err, errTxBusy) {
		t.Fatalf("a second begin meanwhile: %v", err)
	}

	if _, err := w.Commit(); !errors.Is(err, errTxBusy) {
		t.Fatalf("a commit meanwhile: %v", err)
	}

	close(release)

	if err := <-done; err != nil {
		t.Fatal(err)
	}

	w.Abandon()
}

func TestWorkspaceIsSafeToUseFromManyGoroutines(t *testing.T) {
	h := newWsHarness(t, txn.Caps{})
	_ = h.w.Begin(context.Background(), "d")

	var wg sync.WaitGroup

	for g := 0; g < 8; g++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			for i := 0; i < 100; i++ {
				h.w.Record("select 1", info("select 1"), nil, false, 1, 0)
				_ = h.w.Summary()
				_, _ = h.w.Entries()
				_ = h.w.Decide(info("select 1"))
				_ = h.w.Text()
			}
		}()
	}

	wg.Wait()

	if h.w.Summary().Statements != 800 {
		t.Fatalf("statements = %d", h.w.Summary().Statements)
	}

	h.w.Abandon()
}

func TestWorkspaceWakesTheBarWhileItIdles(t *testing.T) {
	h := newWsHarness(t, txn.Caps{})
	h.w.tick = 10 * time.Millisecond

	_ = h.w.Begin(context.Background(), "d")
	before := h.changed.Load()

	settled(t, func() bool { return h.changed.Load() >= before+3 })

	h.w.Abandon()
	after := h.changed.Load()
	time.Sleep(60 * time.Millisecond)

	if h.changed.Load() != after {
		t.Fatal("the timer goes on after the end")
	}
}

func TestTxEndString(t *testing.T) {
	if got := (txEnd{Reason: txn.RolledBack, Statements: 3, Writes: 2}).String(); got != "rolled back (3 statements, 2 that may change data)" {
		t.Fatal(got)
	}
}
