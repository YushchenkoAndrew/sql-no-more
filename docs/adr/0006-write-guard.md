# 0006. Asking before a statement that can do damage

Status: accepted. Implemented as roadmap item R18.

## Context

The editor ran whatever it was given. A `DELETE FROM orders` typed without its
`WHERE`, a `DROP TABLE` in the wrong tab, or a statement run on production when
staging was meant could not be told from a harmless one until it had run. The
connection list had a read-only flag and nothing between "everything is allowed"
and "nothing may change".

## Decision

- **Read the statement, do not match its text.** `internal/sqlstmt/review.go`
  reads the tokens of each statement of a script (the shared scanner of ADR 0001
  and the classifier of ADR 0005) and says what is wrong with it: an `UPDATE` or
  `DELETE` with no `WHERE` at its own level, or one whose `WHERE` is always true
  (`1 = 1`, `TRUE`, `... OR 1 = 1`); `DROP`, `TRUNCATE`, `ALTER TABLE ... DROP`;
  and, less severe, a change of the type of a column, a rename, `CREATE OR
  REPLACE`. A word in a string, a comment or a quoted name is never a keyword.
  The steps of a `WITH`, `EXPLAIN ANALYZE`, `ON CONFLICT DO UPDATE`, `FOR UPDATE`,
  `ON DUPLICATE KEY UPDATE`, `MERGE ... THEN DELETE` and statements that SQL Server
  does not separate by a semicolon are read as what they are. A `WHERE` inside
  parentheses (a subquery) is not the `WHERE` of the statement.
- **Policy is a pure function.** `internal/writeguard.Decide` takes the script,
  the tag of the connection, the level and whether a transaction is open, and
  returns Allow, Confirm (yes or no) or ConfirmTyped, with the statements that are
  the reason, worst first. No screen, no database.
- **Tag and level are the connection's.** `environment` is development, testing,
  staging, production (or dev, test, stage, prod) or any label, which is
  protected as an untagged connection. `write_protection` is `standard` (the
  default), `strict` or `off`, in `[application]` and per connection. Standard
  asks before what is dangerous, and on production before every change, and for
  the dangerous ones asks for the name of the connection to be typed. Strict asks
  before every change everywhere. Off never asks. A level that is misspelled is
  standard and is logged: a typo never turns the protection off.
- **A transaction is a protection, up to a point.** In an open transaction a
  plain change is not asked about, the typed question becomes a yes or no, and
  the question says the transaction can undo it. Not for a schema change on a
  database that commits it by itself (MySQL).
- **Production is seen.** The bar has ` PROD ` in reverse video in the error
  color, never dropped for lack of room; the tree and the main window are titled
  with it; the connection list marks it.
- **The question is the person's.** `y` runs, `n` and `Esc` do not. Nothing
  answers by default: not `Enter`, not a timeout. The typed question takes
  letters in its field, `Enter` only when the name is exact. A script that is not
  confirmed is not run and not put in the history.
- **Affected rows** are what the driver said (`12 rows affected`): shown as
  before, and now also in the history and in the log of a transaction.

## Consequences

- The guard is a safety net for mistakes, not a security boundary: anyone who
  can run SQL can change the setting, and a stored procedure (`CALL`, `EXEC`) is
  opaque to it, so on production it is a plain change that is asked about.
- It sees one script at a time. A function that does damage inside is not seen.
- A statement that is rewritten by the person to escape it (a `WHERE` that is
  true in a way the reader cannot see) is not caught. The checks are about the
  mistakes people make, not the ones they make on purpose.
- Changes made in the table (`Ctrl-S`) keep their own preview and question, which
  now names the environment: they are rows changed by their key.
