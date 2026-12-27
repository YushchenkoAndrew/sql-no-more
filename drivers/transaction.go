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
)

// A Transaction is an open transaction on one connection of its own, taken from the
// pool and kept until the transaction ends. Every statement of it runs on that
// connection, so they see each other's changes and nothing else does until it is
// committed. It is what the transaction workspace of the editor runs on.
//
// The context that the transaction is begun with is the one of the transaction, not of
// the statement that began it: database/sql rolls a transaction back when the
// context it was begun with is cancelled, so a transaction begun with the context
// of a statement would be rolled back by cancelling that statement. The
// statements get their own contexts, and cancelling one leaves the transaction as
// the database leaves it.
type Transaction struct {
	conn    *sql.Conn
	tx      *sql.Tx
	cancel  context.CancelFunc
	release func()
	caps    TransactionCaps
	// drain is set where later result sets must be read one by one (see
	// resultSetDrainer).
	drain bool

	mu   sync.Mutex
	done bool
}

// TransactionCaps are what the database does with transactions that the
// workspace must know.
type TransactionCaps struct {
	// AbortsOnError: a failed statement fails the transaction until it is rolled
	// back (PostgreSQL).
	AbortsOnError bool
	// ImplicitCommit: a statement that changes the schema commits the
	// transaction (MySQL, MariaDB).
	ImplicitCommit bool
}

// TransactionBeginner is a driver that can open a Transaction. A driver without
// it is not offered the workspace.
type TransactionBeginner interface {
	BeginTransaction(ctx context.Context, database string) (*Transaction, error)
	TransactionCaps() TransactionCaps
}

// TransactionSupport tells whether the driver can open a transaction, and what
// the database does with it; when it cannot, why not.
func TransactionSupport(d Driver) (caps TransactionCaps, reason string) {
	beginner, ok := d.(TransactionBeginner)
	if !ok {
		return TransactionCaps{}, "this database is not offered transactions here: its connection is not one that can be kept for a transaction"
	}

	return beginner.TransactionCaps(), ""
}

// ErrSingleConnection is for a pool that has one connection only: a transaction
// would hold it, and everything else would wait for the transaction to end.
var ErrSingleConnection = errors.New("the connection pool has a single connection, which a transaction would hold: every other tab would wait until it ended")

// ErrTransactionDone is for a statement run after the transaction ended.
var ErrTransactionDone = errors.New("the transaction has ended")

// beginTransaction pins a connection of the pool and begins on it. release is
// called when the transaction ends, after the connection was given back.
func beginTransaction(ctx context.Context, conn editorConnection, release func(), caps TransactionCaps) (*Transaction, error) {
	ctx = contextOrBackground(ctx)

	var (
		pinned *sql.Conn
		free   = func() {}
	)

	switch c := conn.(type) {
	case *sql.Conn:
		pinned = c
	case *sql.DB:
		if c.Stats().MaxOpenConnections == 1 {
			release()

			return nil, ErrSingleConnection
		}

		var err error

		pinned, err = c.Conn(ctx)
		if err != nil {
			release()

			return nil, err
		}

		free = func() { _ = pinned.Close() }
	default:
		release()

		return nil, fmt.Errorf("cannot begin a transaction on a %T", conn)
	}

	txCtx, cancel := context.WithCancel(context.Background())

	tx, err := pinned.BeginTx(txCtx, nil)
	if err != nil {
		cancel()
		free()
		release()

		return nil, err
	}

	return &Transaction{
		conn: pinned,
		tx:   tx,
		caps: caps,
		cancel: func() {
			cancel()
		},
		release: func() {
			free()
			release()
		},
	}, nil
}

// BeginTransactionOn opens a transaction on a connection of the pool, which must
// have more than one connection.
func BeginTransactionOn(ctx context.Context, pool *sql.DB, caps TransactionCaps) (*Transaction, error) {
	return beginTransaction(ctx, pool, func() {}, caps)
}

// Caps are the capabilities of the database it is open on.
func (t *Transaction) Caps() TransactionCaps { return t.caps }

func (t *Transaction) finished() bool {
	t.mu.Lock()
	defer t.mu.Unlock()

	return t.done
}

// Stream runs a query that gives rows, in the transaction, the way StreamQuery
// does outside one.
func (t *Transaction) Stream(ctx context.Context, query string, args []any, maxRows int, onBatch func(QueryBatch) error) (QueryStreamResult, error) {
	if t.finished() {
		return QueryStreamResult{}, ErrTransactionDone
	}

	var conn editorConnection = t.tx
	if t.drain {
		conn = resultSetDrainer{t.tx}
	}

	return streamBoundQueryWithScanner(ctx, conn, query, args, maxRows, onBatch, newQueryRowScanner())
}

// Exec runs a statement that gives no rows, and says how many it changed.
func (t *Transaction) Exec(ctx context.Context, query string, args []any) (string, error) {
	if t.finished() {
		return "", ErrTransactionDone
	}

	res, err := t.tx.ExecContext(contextOrBackground(ctx), query, args...)
	if err != nil {
		return "", err
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("%d rows affected", affected), nil
}

// Commit ends the transaction and keeps what it did.
func (t *Transaction) Commit() error {
	return t.end(func() error { return t.tx.Commit() })
}

// Rollback ends the transaction and undoes what it did.
func (t *Transaction) Rollback() error {
	return t.end(func() error { return t.tx.Rollback() })
}

func (t *Transaction) end(how func() error) error {
	t.mu.Lock()
	if t.done {
		t.mu.Unlock()

		return ErrTransactionDone
	}

	t.done = true
	t.mu.Unlock()

	err := how()

	// The connection goes back to the pool (or is dropped, if it is broken), and
	// whoever pinned it for the database is told.
	t.cancel()
	t.release()

	return err
}

// Close ends a transaction that is still open by rolling it back. It is safe to
// call after the transaction ended.
func (t *Transaction) Close() {
	if err := t.Rollback(); err != nil && !errors.Is(err, ErrTransactionDone) {
		_ = err // the connection is dropped by release in any case
	}
}

// IsConnectionLost reports whether an error says that the connection to the
// database is gone, as opposed to an error of a statement. A transaction on a
// lost connection is gone as well: the database rolls it back.
func IsConnectionLost(err error) bool {
	if err == nil {
		return false
	}

	switch {
	case errors.Is(err, driver.ErrBadConn), errors.Is(err, sql.ErrConnDone), errors.Is(err, io.EOF),
		errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, net.ErrClosed):
		return true
	}

	var netErr net.Error
	if errors.As(err, &netErr) && !netErr.Timeout() {
		return true
	}

	text := strings.ToLower(err.Error())
	for _, sign := range []string{
		"bad connection", "broken pipe", "connection reset", "connection refused", "connection closed",
		"server closed the connection", "terminating connection", "unexpected eof",
		"driver: bad connection", "connection is already closed", "use of closed network connection",
		"lost connection", "server has gone away", "connection timed out",
	} {
		if strings.Contains(text, sign) {
			return true
		}
	}

	return false
}
