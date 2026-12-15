# 0003. A memory budget for interactive results

Status: accepted. Roadmap item R6.

## Context

The rows of a query of the editor stay in memory, as text, for as long as the
result is shown, and the table makes more copies to draw them. The only limit
was `max_query_rows`, and `0` meant no limit: one `SELECT *` on a large table
could take all of the memory of the machine. A row limit does not bound memory
anyway: a thousand rows with a large text column can be gigabytes.

## Decision

An interactive result has a **Result Budget**, a number of bytes, from
`max_result_memory_mb` (default 128, never unlimited; `0` is the default, a
negative number is a configuration error).

- `internal/resultbudget` estimates what a row takes (text plus slice and string
  headers) and says how many rows of a batch fit.
- The budget is checked where batches are received (`renderEditorQueryBatch`),
  not in the drivers, so every driver and the fallback that reads the whole
  result are covered the same way and the driver interface does not change.
- When a row does not fit, the rows that fit are drawn, the handler returns
  `errResultBudget`, and the stream stops through the same path as any
  consumer error (the reader is stopped, the connection is released). It is
  shown as a result, not as a failure: the status says
  `N rows shown — result capped at X MB of memory (max_result_memory_mb)`, and the
  history records the query as having worked.
- The first row is always kept, so a result is never empty because of the budget.
- Export All and the other streams to a file do not use the budget: they do
  not keep the rows.
- A result that was capped is sorted on the rows that were kept; sorting waits
  until a result has stopped arriving (R5).

## Consequences

- The estimate is a lower bound of the real use. One cell larger than the
  budget is read whole before it can be counted; a limit on the size of a cell
  would need the driver to stop reading it and is not part of this decision.
- A person who needs more raises `max_result_memory_mb`, or exports.
