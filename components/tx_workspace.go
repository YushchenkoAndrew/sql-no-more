package components

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
	"github.com/jorgerojas26/lazysql/internal/txn"
)

// txWorkspace is the transaction of one editor tab: the pinned connection
// (drivers.Transaction) and the model of it (internal/txn). It is shared by the
// goroutine that runs a statement, the goroutine of the screen that draws the
// bar, and a timer that wakes the bar while the transaction idles, so everything
// is behind one mutex, and the callback that redraws is never called with it held:
// a redraw waits for the screen, and the screen may be waiting for the mutex.
//
// It knows nothing of the table or of tview: what to say to the person, and
// where, is the table's (tx_table.go).
type txWorkspace struct {
	mu      sync.Mutex
	session *txn.Session
	tx      *drivers.Transaction
	// busy is a begin, a commit or a rollback that is on its way to the database.
	busy bool
	// schema is true when a statement that changes the schema ran in it: the tree
	// and the caches are out of date when it is committed.
	schema bool
	stop   chan struct{}

	now       func() time.Time
	begin     func(ctx context.Context, database string) (*drivers.Transaction, error)
	changed   func()
	idleAfter func() time.Duration
	tick      time.Duration
}

// newTxWorkspace makes the workspace of a tab. begin opens the pinned
// transaction; changed is called, with no lock held, whenever what the person sees
// of the transaction changed or may have (it is how the bar is redrawn).
func newTxWorkspace(caps txn.Caps, begin func(context.Context, string) (*drivers.Transaction, error), changed func(), idleAfter func() time.Duration) *txWorkspace {
	return &txWorkspace{
		session:   txn.New(caps),
		now:       time.Now,
		begin:     begin,
		changed:   changed,
		idleAfter: idleAfter,
		tick:      15 * time.Second,
	}
}

func (w *txWorkspace) notify() {
	if w.changed != nil {
		w.changed()
	}
}

// Summary is what the bar and the panel show.
type txSummary struct {
	State      txn.State
	Busy       bool
	Database   string
	Began      time.Time
	Statements int
	Writes     int
	IdleFor    time.Duration
	Idle       bool
	Last       txn.End
}

func (w *txWorkspace) Summary() txSummary {
	w.mu.Lock()
	defer w.mu.Unlock()

	now := w.now()

	return txSummary{
		State:      w.session.State(),
		Busy:       w.busy,
		Database:   w.session.Database(),
		Began:      w.session.Began(),
		Statements: w.session.Statements(),
		Writes:     w.session.Writes(),
		IdleFor:    w.session.IdleFor(now),
		Idle:       w.session.Idle(now, w.limit()),
		Last:       w.session.LastEnd(),
	}
}

func (w *txWorkspace) limit() time.Duration {
	if w.idleAfter == nil {
		return 0
	}

	return w.idleAfter()
}

// Open reports whether a transaction is open, failed or not.
func (w *txWorkspace) Open() bool {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.session.Open()
}

// Entries is a copy of the log, oldest first.
func (w *txWorkspace) Entries() (entries []txn.Entry, dropped int) {
	w.mu.Lock()
	defer w.mu.Unlock()

	return append([]txn.Entry(nil), w.session.Log()...), w.session.Dropped()
}

// Text is the log for the clipboard.
func (w *txWorkspace) Text() string {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.session.Text()
}

// Decide says what to do with a statement of the editor.
func (w *txWorkspace) Decide(info sqlstmt.Info) txn.Decision {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.busy {
		return txn.Decision{Action: txn.Refuse, Why: "The transaction is being begun or ended: wait for it"}
	}

	return w.session.Decide(info)
}

// Transaction is the pinned transaction that a statement runs on, nil when none
// is open.
func (w *txWorkspace) Transaction() *drivers.Transaction {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.tx
}

var (
	errTxOpen = errors.New("a transaction is already open")
	errTxBusy = errors.New("the transaction is being begun or ended: wait for it")
)

// Begin opens a transaction in the database. It blocks until the database has
// answered, so it must not be called on the goroutine of the screen.
func (w *txWorkspace) Begin(ctx context.Context, database string) error {
	w.mu.Lock()

	switch {
	case w.busy:
		w.mu.Unlock()

		return errTxBusy
	case w.session.Open():
		w.mu.Unlock()

		return errTxOpen
	}

	w.busy = true
	w.mu.Unlock()
	w.notify()

	tx, err := w.begin(ctx, database)

	w.mu.Lock()
	w.busy = false

	if err == nil {
		err = w.session.Begin(w.now(), database)
		if err != nil {
			tx.Close()
		}
	}

	if err == nil {
		w.tx, w.schema = tx, false
		w.stop = make(chan struct{})
		go w.watch(w.stop)
	}

	w.mu.Unlock()
	w.notify()

	return err
}

// watch wakes the bar now and then while the transaction is open, so that the time
// it has idled keeps counting on a screen nobody touches.
func (w *txWorkspace) watch(stop <-chan struct{}) {
	ticker := time.NewTicker(w.tick)
	defer ticker.Stop()

	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			w.notify()
		}
	}
}

// End is how a transaction was ended by the person.
type txEnd struct {
	Reason txn.EndReason
	// Schema: a statement that changes the schema was in it.
	Schema     bool
	Statements int
	Writes     int
}

// Commit keeps what the transaction did and ends it. The transaction is over
// whatever the database answers: a COMMIT that failed leaves nothing open to try
// again on.
func (w *txWorkspace) Commit() (txEnd, error) { return w.finish(txn.Committed) }

// Rollback undoes what the transaction did and ends it.
func (w *txWorkspace) Rollback() (txEnd, error) { return w.finish(txn.RolledBack) }

func (w *txWorkspace) finish(reason txn.EndReason) (txEnd, error) {
	w.mu.Lock()

	if w.busy {
		w.mu.Unlock()

		return txEnd{}, errTxBusy
	}

	tx := w.tx
	if tx == nil || !w.session.Open() {
		w.mu.Unlock()

		return txEnd{}, errors.New("there is no open transaction")
	}

	w.busy = true
	w.mu.Unlock()
	w.notify()

	var err error

	switch reason {
	case txn.Committed:
		err = tx.Commit()
	default:
		err = tx.Rollback()
	}

	w.mu.Lock()
	w.busy = false

	end := txEnd{Reason: reason, Schema: w.schema, Statements: w.session.Statements(), Writes: w.session.Writes()}

	switch {
	case err != nil && drivers.IsConnectionLost(err):
		end.Reason = txn.Lost
	case err != nil && reason == txn.Committed:
		// The database refused the commit (a deferred constraint, a serialization
		// failure): what the transaction did is not kept.
		end.Reason = txn.RolledBack
	}

	w.endLocked(end.Reason)
	w.mu.Unlock()
	w.notify()

	return end, err
}

// endLocked closes the session and the pinned connection.
func (w *txWorkspace) endLocked(reason txn.EndReason) {
	w.session.Finish(w.now(), reason)

	if w.stop != nil {
		close(w.stop)
		w.stop = nil
	}

	// The rollback of a transaction that is not over yet (or the release of one
	// that is) goes to the database and may take a while; nothing waits for it
	// here, with the lock held.
	if tx := w.tx; tx != nil {
		w.tx = nil

		go tx.Close()
	}
}

// Record adds a statement that ran in the transaction to the log. It returns what
// the workspace made of it: the connection was lost (the transaction is gone), or
// the database committed the transaction because of the statement.
type txOutcome struct {
	Lost            bool
	ImplicitCommit  bool
	TransactionFail bool
}

func (w *txWorkspace) Record(sql string, info sqlstmt.Info, err error, canceled bool, rows int64, elapsed time.Duration) txOutcome {
	w.mu.Lock()

	var out txOutcome

	if !w.session.Open() {
		w.mu.Unlock()

		return out
	}

	entry := txn.Entry{SQL: sql, Class: info.Class, Writes: info.Writes, OK: err == nil, Rows: rows, Elapsed: elapsed}

	switch {
	case err != nil && drivers.IsConnectionLost(err):
		entry.Err = err.Error()
		entry.Note = "the connection was lost"
		out.Lost = true
	case err != nil && canceled:
		entry.Err = "canceled"
	case err != nil:
		entry.Err = err.Error()
	}

	if err == nil && info.Class == sqlstmt.ClassSchema {
		w.schema = true
	}

	if err == nil && w.session.CommitsImplicitly(info) {
		entry.Note = "the database committed the transaction when it ran this statement"
		out.ImplicitCommit = true
	}

	w.session.Record(w.now(), entry)

	if err != nil && w.session.State() == txn.Failed {
		out.TransactionFail = true
	}

	switch {
	case out.Lost:
		w.endLocked(txn.Lost)
	case out.ImplicitCommit:
		w.endLocked(txn.ImplicitlyCommitted)
	}

	w.mu.Unlock()
	w.notify()

	return out
}

// Schema reports that a statement that changes the schema ran in the current
// transaction.
func (w *txWorkspace) Schema() bool {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.schema
}

// Abandon rolls back whatever is open without asking: the tab or the program is
// going away. It does not wait on a rollback that is already on its way.
func (w *txWorkspace) Abandon() {
	w.mu.Lock()

	if w.session.Open() {
		w.endLocked(txn.RolledBack)
	}

	w.mu.Unlock()
	w.notify()
}

// text for what ended a transaction, for the status line.
func (e txEnd) String() string {
	return fmt.Sprintf("%s (%d statements, %d that may change data)", e.Reason, e.Statements, e.Writes)
}
