# 0005. A transaction on a connection of its own

Status: accepted. Implemented as roadmap item R16.

## Context

`database/sql` hands every statement to whichever connection of the pool is free.
A `BEGIN` typed in the editor therefore began a transaction on one connection,
and the statements after it ran on others: nothing was in the transaction, and
the `COMMIT` committed nothing. The editor could not be used for what people
use a transaction for (try an `UPDATE`, look at the result, roll it back).

A transaction that works has to be seen, because what it holds is lost when it
is rolled back or the connection drops, and because an idle one keeps locks.

## Decision

- **Pin a connection.** `drivers.Transaction` takes one `*sql.Conn` out of the
  pool and begins on it. The statements of the tab run on it (`Stream` for rows,
  `Exec` for the others) until `Commit`, `Rollback` or `Close`. The pool is not
  touched; the rest of the program keeps its connections.
- **Its own lifetime.** The transaction is begun with a context of its own, not
  the one of the statement that begins it, because the standard library rolls a
  transaction back when the context it was begun with ends. Canceling a statement
  (`Esc`) cancels that statement only.
- **Capabilities are the driver's.** A driver offers a transaction by implementing
  `drivers.TransactionBeginner` and says what its database does with it:
  `AbortsOnError` (PostgreSQL: one failed statement fails the rest) and
  `ImplicitCommit` (MySQL, MariaDB: a statement that changes the schema commits).
  PostgreSQL, MySQL and SQL Server implement it. SQLite does not: its pool has one
  connection, so a transaction would block every other tab, and a pool of one is
  refused (`ErrSingleConnection`) in any case. ClickHouse has no transactions that
  behave as one. A feature that cannot work is hidden or disabled with its
  reason, not offered and then failed. Read-only connections do not get it.
- **A model with no I/O.** `internal/txn` holds the state (none, active, failed),
  the log (500 entries, 2 KB each), the idle time, and `Decide`: what to do with a
  statement in the state it is in (run it plain, run it in the transaction, begin,
  commit, roll back, or refuse and say why). It takes what `internal/sqlstmt`
  says a statement is (`Classify`: read, insert, update, delete, schema, begin,
  commit, rollback, savepoint...), never a regular expression over the text.
- **BEGIN, COMMIT and ROLLBACK are the workspace's.** Typed in the editor they are
  not sent as text: a `COMMIT` sent over the pinned connection would end the
  transaction behind the workspace's back. A script that mixes them with other
  statements is refused, because it cannot be run half in and half out. `BEGIN`
  with options (`ISOLATION LEVEL ...`) is refused, because the workspace begins
  the transaction itself and has no place to put them; `SET TRANSACTION` as the
  first statement does it.
- **The workspace is the table's, once.** The tab holds one pointer
  (`ResultsTable.txw`), made when it is first wanted. All of its state is behind
  one mutex that is never held while calling out (the redraw callback is called
  after unlocking and run on its own goroutine, because a redraw waits for the
  screen and the screen may be waiting for the mutex).
- **Shown, and not lost by accident.** The bar starts with the transaction while
  one is open, the tab has a mark, `F6` opens the panel with the log, and the
  panel's commit and rollback ask for a second press. Closing the tab and quitting
  ask first; a tab that is dropped any other way rolls back what it had.
- **Idle is a warning.** After `transaction_idle_warning_seconds` the bar turns
  red. Nothing is rolled back on a timer: ending a transaction is the person's
  decision.
- **The decision is made twice.** `routeThroughTransaction` decides when the
  statement is typed (so that a refused statement does not open the values prompt);
  `dispatchEditorQuery` decides again when it starts, because the transaction can
  have ended in between, and a statement that was meant to be in it must never
  quietly run on the pool.
- **Schema changes wait for the commit.** The tree and the caches are rebuilt when
  a transaction that changed the schema is committed, not when each statement ran,
  except on MySQL, where the statement did commit.

## Consequences

- Other tabs, the tree and tables opened from it do not see the transaction's
  changes, and it is said wherever the transaction is shown.
- A transaction holds one connection of the pool for as long as it is open.
  `max_open_connections` of 1 makes it unavailable (the reason is shown).
- Canceling a statement on MySQL can close the connection (the driver does that),
  which ends the transaction as a lost connection.
- The database, not the program, rolls back a transaction whose connection is lost;
  the program says so and does not retry.
- A result of a table (not the editor) is never read inside the transaction.
