// Package txn is the model of the transaction workspace: the state of one open
// transaction, the log of the statements that ran in it, how long it has been idle,
// and what to do with a statement the person runs while it is open. It does not
// touch a database or the terminal; the pinned connection is the driver's
// (drivers.Transaction) and the screen is the component's.
package txn

import (
	"fmt"
	"strings"
	"time"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// State is what the session is in.
type State uint8

const (
	// None: no transaction is open.
	None State = iota
	// Active: a transaction is open and statements run in it.
	Active
	// Failed: a statement failed and the database will refuse everything but a
	// rollback (PostgreSQL does that; the others let the transaction go on).
	Failed
)

func (s State) String() string {
	switch s {
	case Active:
		return "open"
	case Failed:
		return "failed"
	}

	return "none"
}

// Caps are what the database does with transactions.
type Caps struct {
	// AbortsOnError: an error in a statement fails the whole transaction.
	AbortsOnError bool
	// ImplicitCommit: a statement that changes the schema commits the transaction
	// by itself (MySQL, MariaDB).
	ImplicitCommit bool
}

// EndReason says how a transaction ended.
type EndReason uint8

const (
	Committed EndReason = iota + 1
	RolledBack
	// Lost: the connection was lost; the database rolls back what it had.
	Lost
	// ImplicitlyCommitted: the database committed it because of a statement.
	ImplicitlyCommitted
)

func (r EndReason) String() string {
	switch r {
	case Committed:
		return "committed"
	case RolledBack:
		return "rolled back"
	case Lost:
		return "lost with the connection (the database rolls back what was not committed)"
	case ImplicitlyCommitted:
		return "committed by the database because of a statement that changes the schema"
	}

	return ""
}

// Entry is one statement in the log.
type Entry struct {
	Seq int
	At  time.Time
	// SQL is the statement, cut to MaxSQLBytes.
	SQL    string
	Class  sqlstmt.Class
	Writes bool
	OK     bool
	// Rows is the rows returned or affected, -1 when it is not known.
	Rows    int64
	Elapsed time.Duration
	// Err is the message of the error, when it failed.
	Err string
	// Note is something the person should know about the statement.
	Note string
}

// Limits keep the log from growing without end.
const (
	MaxEntries  = 500
	MaxSQLBytes = 2048
)

// End is how the last transaction ended.
type End struct {
	Reason     EndReason
	At         time.Time
	Statements int
	Writes     int
}

// Session is one transaction at a time.
type Session struct {
	caps Caps

	state    State
	began    time.Time
	database string
	last     time.Time

	entries    []Entry
	seq        int
	statements int
	writes     int
	dropped    int

	ended End
}

// New makes a session with no transaction.
func New(caps Caps) *Session { return &Session{caps: caps} }

// Caps are the capabilities the session was made with.
func (s *Session) Caps() Caps { return s.caps }

// State is the state now.
func (s *Session) State() State { return s.state }

// Open reports that there is a transaction, failed or not.
func (s *Session) Open() bool { return s.state != None }

// Began is when the transaction began, zero when none is open.
func (s *Session) Began() time.Time { return s.began }

// Database is the database it was begun in.
func (s *Session) Database() string { return s.database }

// Statements is how many statements ran in it, and Writes how many of them may
// have changed something.
func (s *Session) Statements() int { return s.statements }
func (s *Session) Writes() int     { return s.writes }

// LastEnd is how the previous transaction ended; its Reason is zero when none did.
func (s *Session) LastEnd() End { return s.ended }

// Begin starts a transaction. It is an error when one is open.
func (s *Session) Begin(now time.Time, database string) error {
	if s.state != None {
		return fmt.Errorf("a transaction is already open")
	}

	*s = Session{caps: s.caps, ended: s.ended, state: Active, began: now, last: now, database: database}

	return nil
}

// Record adds a statement that ran, and moves the state: a failed statement fails
// the transaction where the database does that, and a ROLLBACK TO SAVEPOINT that
// worked puts it right again.
func (s *Session) Record(now time.Time, e Entry) {
	if s.state == None {
		return
	}

	s.seq++
	e.Seq = s.seq
	e.At = now
	s.last = now

	if len(e.SQL) > MaxSQLBytes {
		e.SQL = strings.ToValidUTF8(e.SQL[:MaxSQLBytes], "") + "…"
	}

	if !e.Class.Control() || e.Class == sqlstmt.ClassRollbackTo || e.Class == sqlstmt.ClassSavepoint || e.Class == sqlstmt.ClassRelease {
		s.statements++

		if e.Writes {
			s.writes++
		}
	}

	switch {
	case !e.OK && s.caps.AbortsOnError:
		s.state = Failed
	case e.OK && e.Class == sqlstmt.ClassRollbackTo && s.state == Failed:
		s.state = Active
	}

	if len(s.entries) == MaxEntries {
		copy(s.entries, s.entries[1:])
		s.entries = s.entries[:MaxEntries-1]
		s.dropped++
	}

	s.entries = append(s.entries, e)
}

// Finish ends the transaction. The log stays until the next Begin so that the
// person can read what happened.
func (s *Session) Finish(now time.Time, reason EndReason) {
	if s.state == None {
		return
	}

	s.ended = End{Reason: reason, At: now, Statements: s.statements, Writes: s.writes}
	s.state = None
}

// Log is the statements that ran, oldest first. Dropped says how many older ones
// were left out for the limit.
func (s *Session) Log() []Entry { return s.entries }
func (s *Session) Dropped() int { return s.dropped }

// IdleFor is how long nothing ran in the transaction.
func (s *Session) IdleFor(now time.Time) time.Duration {
	if s.state == None {
		return 0
	}

	return max(now.Sub(s.last), 0)
}

// Idle reports that the transaction has been open and unused for longer than the
// limit (zero or less: never).
func (s *Session) Idle(now time.Time, limit time.Duration) bool {
	return limit > 0 && s.state != None && s.IdleFor(now) >= limit
}

// Action is what to do with a statement run from the editor.
type Action uint8

const (
	// RunPlain: run it as before, on the pool, with no transaction.
	RunPlain Action = iota
	// RunInTransaction: run it on the pinned connection.
	RunInTransaction
	// DoBegin, DoCommit, DoRollback: the statement is the workspace's own.
	DoBegin
	DoCommit
	DoRollback
	// Refuse: do not run it; Decision.Why says why.
	Refuse
)

// Decision is Decide's answer.
type Decision struct {
	Action Action
	Why    string
}

// Decide says what to do with one statement of a script. A BEGIN, COMMIT or
// ROLLBACK is the workspace's: it is not sent to the database as text, because a
// COMMIT typed over a pinned connection would end the transaction without the
// workspace knowing.
func (s *Session) Decide(info sqlstmt.Info) Decision {
	switch s.state {
	case None:
		switch info.Class {
		case sqlstmt.ClassBegin:
			if info.Options {
				return Decision{Refuse, "BEGIN with options is not run here: begin with the transaction panel, and set the options with SET TRANSACTION as the first statement"}
			}

			return Decision{Action: DoBegin}
		case sqlstmt.ClassCommit, sqlstmt.ClassRollback, sqlstmt.ClassRollbackTo, sqlstmt.ClassSavepoint, sqlstmt.ClassRelease:
			return Decision{Refuse, "There is no open transaction: begin one first"}
		}

		return Decision{Action: RunPlain}
	case Failed:
		switch info.Class {
		case sqlstmt.ClassRollback:
			return Decision{Action: DoRollback}
		case sqlstmt.ClassRollbackTo:
			return Decision{Action: RunInTransaction}
		case sqlstmt.ClassBegin:
			return Decision{Refuse, "A transaction is open and has failed: roll it back first"}
		}

		return Decision{Refuse, "The transaction has failed, so the database refuses everything until it is rolled back: ROLLBACK, or ROLLBACK TO SAVEPOINT"}
	}

	switch info.Class {
	case sqlstmt.ClassBegin:
		return Decision{Refuse, "A transaction is already open: commit or roll it back first"}
	case sqlstmt.ClassCommit:
		return Decision{Action: DoCommit}
	case sqlstmt.ClassRollback:
		return Decision{Action: DoRollback}
	}

	return Decision{Action: RunInTransaction}
}

// CommitsImplicitly says whether the database commits the transaction because of
// this statement.
func (s *Session) CommitsImplicitly(info sqlstmt.Info) bool {
	return s.caps.ImplicitCommit && info.Class == sqlstmt.ClassSchema
}

// Text is the log as plain text for the clipboard.
func (s *Session) Text() string {
	var b strings.Builder

	if s.state != None {
		fmt.Fprintf(&b, "transaction %s since %s in %s, %d statements (%d may change data)\n",
			s.state, s.began.Format("15:04:05"), s.database, s.statements, s.writes)
	} else if s.ended.Reason != 0 {
		fmt.Fprintf(&b, "last transaction: %s at %s, %d statements (%d may change data)\n",
			s.ended.Reason, s.ended.At.Format("15:04:05"), s.ended.Statements, s.ended.Writes)
	}

	if s.dropped > 0 {
		fmt.Fprintf(&b, "(%d older statements are not in the log)\n", s.dropped)
	}

	for _, e := range s.entries {
		status := "ok"
		if !e.OK {
			status = "ERROR " + e.Err
		}

		fmt.Fprintf(&b, "%d  %s  %s  %s\n    %s\n", e.Seq, e.At.Format("15:04:05"), status, rowsText(e.Rows), strings.Join(strings.Fields(e.SQL), " "))

		if e.Note != "" {
			fmt.Fprintf(&b, "    note: %s\n", e.Note)
		}
	}

	return b.String()
}

func rowsText(rows int64) string {
	if rows < 0 {
		return ""
	}

	return fmt.Sprintf("%d rows", rows)
}
