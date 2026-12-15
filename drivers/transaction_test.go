package drivers

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// txDriver is a database/sql driver that remembers, for each connection it opens,
// what ran on it and how its transactions ended.
type txDriver struct {
	mu     sync.Mutex
	conns  []*txConn
	failOn string
}

func (d *txDriver) Open(string) (driver.Conn, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	c := &txConn{d: d, id: len(d.conns) + 1}
	d.conns = append(d.conns, c)

	return c, nil
}

func (d *txDriver) open() []*txConn {
	d.mu.Lock()
	defer d.mu.Unlock()

	return append([]*txConn(nil), d.conns...)
}

type txConn struct {
	d      *txDriver
	id     int
	mu     sync.Mutex
	events []string
	closed bool
}

func (c *txConn) log(e string) {
	c.mu.Lock()
	c.events = append(c.events, e)
	c.mu.Unlock()
}

func (c *txConn) history() []string {
	c.mu.Lock()
	defer c.mu.Unlock()

	return append([]string(nil), c.events...)
}

func (c *txConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (c *txConn) Close() error                        { c.log("close"); c.closed = true; return nil }
func (c *txConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

func (c *txConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	c.log("begin")

	return &txTx{c}, nil
}

func (c *txConn) QueryContext(_ context.Context, q string, _ []driver.NamedValue) (driver.Rows, error) {
	c.log("query " + q)

	if c.d.failOn != "" && strings.Contains(q, c.d.failOn) {
		return nil, errors.New("boom")
	}

	return &txRow{}, nil
}

func (c *txConn) ExecContext(_ context.Context, q string, _ []driver.NamedValue) (driver.Result, error) {
	c.log("exec " + q)

	if c.d.failOn != "" && strings.Contains(q, c.d.failOn) {
		return nil, fmt.Errorf("write %w", driver.ErrBadConn)
	}

	return driver.RowsAffected(3), nil
}

type txTx struct{ c *txConn }

func (t *txTx) Commit() error   { t.c.log("commit"); return nil }
func (t *txTx) Rollback() error { t.c.log("rollback"); return nil }

type txRow struct{ done bool }

func (r *txRow) Columns() []string { return []string{"v"} }
func (r *txRow) Close() error      { return nil }
func (r *txRow) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}

	r.done = true
	dest[0] = []byte("x")

	return nil
}

var txDriverSerial atomic.Int64

func openTx(t *testing.T) (*sql.DB, *txDriver) {
	t.Helper()

	d := &txDriver{}
	name := fmt.Sprintf("txdriver-%s-%d", t.Name(), txDriverSerial.Add(1))
	sql.Register(name, d)

	db, err := sql.Open(name, "")
	if err != nil {
		t.Fatal(err)
	}

	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })

	return db, d
}

func begin(t *testing.T, db *sql.DB) (*Transaction, *int) {
	t.Helper()

	released := new(int)

	tx, err := beginTransaction(context.Background(), db, func() { *released++ }, TransactionCaps{AbortsOnError: true})
	if err != nil {
		t.Fatal(err)
	}

	return tx, released
}

func countRows(b QueryBatch) error { return nil }

func TestEveryStatementOfATransactionRunsOnTheOneConnection(t *testing.T) {
	db, d := openTx(t)
	tx, released := begin(t, db)

	for i := 0; i < 5; i++ {
		if _, err := tx.Stream(context.Background(), fmt.Sprintf("select %d", i), nil, 10, countRows); err != nil {
			t.Fatal(err)
		}

		if msg, err := tx.Exec(context.Background(), fmt.Sprintf("update t set a = %d", i), nil); err != nil || msg != "3 rows affected" {
			t.Fatalf("exec: %q %v", msg, err)
		}
	}

	// Meanwhile the rest of the program uses the pool, on other connections.
	if _, err := db.ExecContext(context.Background(), "select 'elsewhere'"); err != nil {
		t.Fatal(err)
	}

	conns := d.open()
	if len(conns) != 2 {
		t.Fatalf("%d connections: the transaction holds one, the pool opened another", len(conns))
	}

	inTx := 0

	for _, c := range conns {
		h := c.history()
		if len(h) > 0 && h[0] == "begin" {
			inTx++

			if len(h) != 11 {
				t.Errorf("the transaction's connection saw %d events: %v", len(h), h)
			}
		} else if len(h) != 1 || h[0] != "exec select 'elsewhere'" {
			t.Errorf("the other connection saw %v", h)
		}
	}

	if inTx != 1 {
		t.Fatalf("%d connections began", inTx)
	}

	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	if *released != 1 {
		t.Fatalf("released %d times", *released)
	}
}

func TestCommitAndRollbackEndItOnceAndGiveTheConnectionBack(t *testing.T) {
	for _, end := range []string{"commit", "rollback"} {
		db, d := openTx(t)
		tx, released := begin(t, db)

		var err error
		if end == "commit" {
			err = tx.Commit()
		} else {
			err = tx.Rollback()
		}

		if err != nil || *released != 1 {
			t.Fatalf("%s: %v, released %d", end, err, *released)
		}

		if err := tx.Commit(); !errors.Is(err, ErrTransactionDone) {
			t.Errorf("%s: a second end is %v", end, err)
		}

		if _, err := tx.Exec(context.Background(), "update t set a = 1", nil); !errors.Is(err, ErrTransactionDone) {
			t.Errorf("%s: a statement after the end is %v", end, err)
		}

		if _, err := tx.Stream(context.Background(), "select 1", nil, 1, countRows); !errors.Is(err, ErrTransactionDone) {
			t.Errorf("%s: a query after the end is %v", end, err)
		}

		tx.Close()

		if *released != 1 {
			t.Errorf("%s: Close after the end released again", end)
		}

		if h := d.open()[0].history(); h[len(h)-1] != end {
			t.Errorf("%s: the database saw %v", end, h)
		}

		// The connection is back in the pool: the pool does not need a new one.
		if _, err := db.ExecContext(context.Background(), "select 1"); err != nil {
			t.Fatal(err)
		}

		if n := len(d.open()); n != 1 {
			t.Errorf("%s: %d connections opened, the one that was pinned is not free", end, n)
		}
	}
}

func TestCloseRollsBackATransactionThatIsStillOpen(t *testing.T) {
	db, d := openTx(t)
	tx, released := begin(t, db)

	tx.Close()
	tx.Close()

	if h := d.open()[0].history(); h[len(h)-1] != "rollback" || *released != 1 {
		t.Fatalf("history %v, released %d", h, *released)
	}
}

// Cancelling a statement must not roll the transaction back.
func TestCancellingAStatementDoesNotEndTheTransaction(t *testing.T) {
	db, d := openTx(t)

	ctx, cancel := context.WithCancel(context.Background())
	tx, err := beginTransaction(ctx, db, func() {}, TransactionCaps{})
	if err != nil {
		t.Fatal(err)
	}

	// The context that opened it is gone, as the context of a statement is.
	cancel()
	time.Sleep(50 * time.Millisecond)

	if _, err := tx.Exec(context.Background(), "update t set a = 1", nil); err != nil {
		t.Fatalf("the transaction was ended by the context it was begun with: %v", err)
	}

	for _, e := range d.open()[0].history() {
		if e == "rollback" {
			t.Fatal("rolled back by a cancelled context")
		}
	}

	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func TestAStatementThatFailsLeavesTheTransactionToTheCaller(t *testing.T) {
	db, d := openTx(t)
	d.failOn = "nope"

	tx, _ := begin(t, db)

	if _, err := tx.Stream(context.Background(), "select nope", nil, 1, countRows); err == nil || err.Error() != "boom" {
		t.Fatalf("err = %v", err)
	}

	if _, err := tx.Exec(context.Background(), "delete from nope", nil); !IsConnectionLost(err) {
		t.Fatalf("a write that fails with a bad connection says so: %v", err)
	}

	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
}

func TestAPoolWithOneConnectionIsRefused(t *testing.T) {
	db, d := openTx(t)
	db.SetMaxOpenConns(1)

	released := 0

	_, err := beginTransaction(context.Background(), db, func() { released++ }, TransactionCaps{})
	if !errors.Is(err, ErrSingleConnection) || released != 1 || len(d.open()) != 0 {
		t.Fatalf("err %v, released %d, opened %d", err, released, len(d.open()))
	}

	if _, err := beginTransaction(context.Background(), struct{ editorConnection }{}, func() { released++ }, TransactionCaps{}); err == nil || released != 2 {
		t.Fatalf("a connection that cannot be pinned: %v, released %d", err, released)
	}
}

func TestTransactionsOnTheSamePoolDoNotShareAConnection(t *testing.T) {
	db, d := openTx(t)

	a, _ := begin(t, db)
	b, _ := begin(t, db)

	_, _ = a.Exec(context.Background(), "update a set x = 1", nil)
	_, _ = b.Exec(context.Background(), "update b set x = 1", nil)

	if err := a.Rollback(); err != nil {
		t.Fatal(err)
	}

	if err := b.Commit(); err != nil {
		t.Fatal(err)
	}

	conns := d.open()
	if len(conns) != 2 {
		t.Fatalf("%d connections", len(conns))
	}

	ends := map[string]bool{}

	for _, c := range conns {
		h := c.history()
		ends[h[len(h)-1]] = true

		if strings.Contains(strings.Join(h, " "), "update a") && strings.Contains(strings.Join(h, " "), "update b") {
			t.Fatal("two transactions on one connection")
		}
	}

	if !ends["rollback"] || !ends["commit"] {
		t.Fatalf("ends = %v", ends)
	}
}

func TestIsConnectionLost(t *testing.T) {
	timeout := &net.DNSError{IsTimeout: true}

	for _, lost := range []error{
		driver.ErrBadConn, sql.ErrConnDone, io.EOF, io.ErrUnexpectedEOF, net.ErrClosed,
		fmt.Errorf("write tcp 1.2.3.4:5432: write: broken pipe"),
		errors.New("read tcp: connection reset by peer"),
		errors.New("FATAL: terminating connection due to administrator command"),
		errors.New("driver: bad connection"),
		errors.New("Error 2006: MySQL server has gone away"),
		fmt.Errorf("wrapped: %w", driver.ErrBadConn),
		&net.OpError{Op: "read", Err: errors.New("x")},
	} {
		if !IsConnectionLost(lost) {
			t.Errorf("%v is a lost connection", lost)
		}
	}

	for _, fine := range []error{
		nil, errors.New("syntax error at or near \"selec\""),
		errors.New("duplicate key value violates unique constraint"),
		errors.New("current transaction is aborted"),
		context.Canceled, context.DeadlineExceeded, timeout,
		errors.New("canceling statement due to user request"),
	} {
		if IsConnectionLost(fine) {
			t.Errorf("%v is an error of a statement", fine)
		}
	}
}
