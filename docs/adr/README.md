# Architecture decision records

An ADR records one decision that shapes the code: what was decided, why, and
what it costs. Write one before a change that is hard to undo, such as a new
data model, a new driver capability or a rule that other code must follow.

- Name the file `NNNN-short-title.md` with the next number.
- Keep it short: Context, Decision, Consequences. A later ADR may supersede an
  earlier one; say so in both.
- Use the words of `CONTEXT.md` (Foreign Key Jump, Non-blocking Loading,
  Load Cancellation, Stale Data, ...). When a decision needs a new word, add it
  to `CONTEXT.md` in the same change.

| ADR | Title | Status |
| --- | --- | --- |
| [0001](0001-shared-sql-scanner.md) | One SQL scanner, with the dialect | Accepted |
| [0002](0002-cell-markers.md) | Cell markers: one definition, text escaped | Accepted (replaced by R8 Stage 2) |
| [0003](0003-result-memory-budget.md) | A memory budget for interactive results | Accepted |
| [0004](0004-typed-result-set.md) | A typed Result Set, in two stages | Accepted (Stage 1 done) |
| [0005](0005-transaction-workspace.md) | A transaction on a connection of its own | Accepted |
| [0006](0006-write-guard.md) | Asking before a statement that can do damage | Accepted |
