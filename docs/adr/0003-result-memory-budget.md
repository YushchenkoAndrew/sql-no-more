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

- `internal/resultbudget` estimates what a row takes and says how many rows of a
  batch fit (what it counts is in the amendment below).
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

- The estimate was meant to be a lower bound of the real use, and it was a bad one
  (see the amendment). One cell larger than the
  budget is read whole before it can be counted; a limit on the size of a cell
  would need the driver to stop reading it and is not part of this decision.
- A person who needs more raises `max_result_memory_mb`, or exports.

## Amendment (phase 3): the estimate counts what is retained

The first estimate counted the text of each cell, 16 bytes a cell and 24 a row. The
rows are kept as text, but the table that shows them makes a `tview.TableCell`
(240 bytes in its size class) for every cell, with pointer lists, boxed references
for NULL and empty cells, escaped copies and a width histogram for each column; the
measured use was 7–17× the estimate, so the default of 128 MB could be about 1 GB.

The setting is the same (name, default 128, never unlimited, enforced before the
rows are appended, one row more than the limit is never shown, the first row is
always kept, no silent truncation). What it counts is now the memory that the result
retains: `Measure` in `internal/resultbudget` is built from the allocator's size
classes and the layout of the table (`unsafe.Sizeof(tview.TableCell{})`, the sizer's
per-column arrays) and it is checked against the heap by tests (within 3 % on the
shapes tested; the stream stops at 100–101 % of the budget). The header is counted,
once. The consequence for a person is that the same 128 MB holds about a ninth of the
rows of 30 short columns that it used to; it changes nothing for the default
`max_query_rows` of 1,000. The details, the measurements and the limits are in
[performance.md](../performance.md#an-accurate-result-memory-budget-phase-3).
