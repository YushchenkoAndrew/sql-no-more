# Network-performance contract

LazySQL measures the network-performance behavior as a contract, not as a
subjective "feels faster" claim. The contract has two layers:

1. deterministic tests assert database-operation and rendering invariants;
2. a local instrumented harness runs production paths against a credential-free
   database connector and records wall-clock observations at controlled RTTs.

## Run the benchmark matrix

The harness has no database dependency and never needs credentials:

```console
go run ./cmd/lazysql-benchmark
```

The default matrix runs every scenario at `0ms`, `50ms`, and `100ms` artificial
RTT. Use JSON for machine-readable output or select a smaller RTT matrix:

```console
go run ./cmd/lazysql-benchmark -format json
go run ./cmd/lazysql-benchmark -rtt 0ms,50ms
```

Each record reports:

| Field | Meaning |
| --- | --- |
| `ttfur_ms` | Time to the first useful result (TTFUR) |
| `blocking_round_trips` | Database operations required before that result |
| `total_db_operations` | Blocking plus background operations |
| `background_completion_ms` | Time for background enrichment after first paint |
| `rows_consumed` | Rows read, including page/cap lookahead where applicable |
| `rows_rendered` | Rows made visible to the user |
| `bytes_consumed` | Approximate bytes observed at the instrumented database boundary |

The harness injects RTT at the database/sql boundary and derives operation,
row, and byte metrics from executed production driver calls. It records timings
for comparison. CI gates deterministic counts, not a fragile millisecond
threshold.

### Scenarios

The matrix covers:

- small Records tables;
- a large table with a slow exact count;
- a large MySQL catalog matching the issue-#340 foreign-key shape;
- pagination, filtered Records, and sorting;
- autocomplete schemas with 100, 500, and 2,000 tables;
- SQL results beyond `max_query_rows`;
- slowly produced streamed rows; and
- full CSV export.

## Local debug logging

Use `--loglevel debug --logfile /path/to/lazysql.jsonl` to write local JSONL
records. Performance records contain an operation, duration, stable database
identity where available, row/byte counts, and outcome fields such as
`canceled`, `error`, `cache_hit`, or `fallback`.

The first-paint events are explicit:

```json
{"message":"first_useful_result","additional_info":{"event":"first_useful_result","surface":"records","duration":"..."}}
{"message":"first_useful_result","additional_info":{"event":"first_useful_result","surface":"query_editor","duration":"..."}}
```

These are local diagnostics only. SQL text, arguments, row values, credentials,
and connection URLs are not written to performance logs, and LazySQL sends no
telemetry.

## Acceptance matrix

The following matrix is the review checklist for this initiative. Test names are
stable seams; synchronization timeouts in UI tests only prevent a hung test and
are not performance thresholds.

| Contract | CI evidence |
| --- | --- |
| Records first paint uses one page fetch and no count/metadata prerequisite | `components/results_table_test.go`: `TestFetchRecordsRendersBeforeMetadata`, `TestFetchRecordsRendersBeforeSlowForeignKeys` |
| Pagination uses page fetches and cached structural metadata | `components/performance_contract_test.go`: `TestPaginationUsesPageFetchOnlyAfterMetadataIsCached`; `components/refresh_test.go` |
| Count timeout/cancellation and manual cancellation | `components/row_count_test.go`: `TestAutomaticCountTimeoutCancelsDriverWithoutTouchingRecords`, `TestManualExactCountIgnoresAutomaticTimeoutAndTogglesCancellation` |
| Metadata reuse, in-flight deduplication, and stale-result protection | `components/table_metadata_test.go`: `TestMetadataCacheReusesReadyResult`, `TestMetadataCacheDeduplicatesInFlightRequests`, `TestStaleMetadataResultCannotUpdateNewerView`, `TestStaleMetadataIdentityCannotUpdateRevisitedTable` |
| SQL cap and streaming cancellation | `components/sql_editor_pipeline_test.go`, `components/sql_editor_stream_test.go`, `drivers/query_stream_test.go` |
| Export visibility, cap bypass, cancellation, replay safety, and atomicity | `components/csv_export_test.go`, `helpers/csv_test.go` |
| Context-aware driver cancellation and row caps | `drivers/row_count_test.go`, `drivers/sqlite_test.go`, `drivers/query_stream_test.go` |
| Pool defaults, overrides, validation, and SQLite 1/1 | `app/config_test.go`, `drivers/pool_test.go` |
| Allocations, memory kept and growth of the UI workloads; answers that come late | `components/performance_budget_test.go`, `components/stale_data_test.go` (see [UI workloads](#ui-workloads-allocation-and-memory-checks)) |
| RTT/scenario coverage and machine-readable metrics | `internal/benchmarks/harness_test.go` |
| Structured operation and first-useful-result logging | `helpers/logger/logger_test.go` plus the operation seams in `components/` |
| User-facing result/count/cancellation/export/config/keymap contract | README sections [Result and network semantics](../README.md#result-and-network-semantics), [Application settings](../README.md#application-settings), and [Default Keybindings](../README.md#default-keybindings) |

The pull-request workflow runs the regular suite and a named network-performance
contract step so regressions are visible separately from benchmark observations.

## UI workloads: allocation and memory checks

The network contract above says how many round trips a screen costs. These
checks say what the UI itself costs once the rows are here: rendering, streaming,
sorting, filtering, the sidebar, the JSON tree, highlighting and splitting.

Measure them (no database needed; `-benchtime 3x` is enough to see the shape):

```console
go test ./components -run '^$' -bench Perf -benchmem
go test ./internal/sqlstmt -run '^$' -bench . -benchmem
```

Each benchmark reports time, bytes and allocations per run; the ones that build
a table also report `retained-B`, the memory that stays alive afterwards (the
growth of the live heap after a collection).

The regression checks (`components/performance_budget_test.go`) do **not** look
at the clock. They count allocations (`testing.AllocsPerRun`) and the memory that
stays alive, and they check how both grow with the size of the work: twice the
rows must cost about twice, not four times. A limit is the measured number with
room, and says so next to it. With `-race` the runtime allocates more for the same
work, so under the race detector the limits on absolute counts are skipped and
the growth checks (ratios) still run. If a change has to raise a limit, the
change says why.

Baseline when they were written (Go 1.24, one run of `-benchtime 3x`; times
are indicative only, the counts are what the tests keep):

| Workload | Allocations | Bytes | Kept alive | Time |
| --- | --- | --- | --- | --- |
| Build 1,000 rows × 30 columns | 36,108 | 7.8 MB | 7.0 MB (233 B per cell) | 7 ms |
| Draw one 200×50 frame of it | 37,839 (tcell/tview; 16,800 since phase 2, below) | 0.8 MB | | 11 ms |
| Stream 10,000 rows × 30 in batches of 200 | 360,185 | 79 MB | | 61 ms |
| Stream 50,000 rows × 10 in batches of 500 | 750,203 | 146 MB | 128 MB (256 B per cell) | 121 ms |
| Sort 10,000 rows by number / text / decimal | 6 / 5 / 5 | 1.3 MB | | 1–5 ms |
| Sort 10,000 rows by instant | 120,007 | 4.6 MB | | 10 ms |
| Filter 50,000 rows × 10 (search) | 8 (was 931,180) | 1.2 MB (was 48 MB) | | 7–75 ms |
| Sidebar of a row of 120 columns | 2,021 | 0.2 MB | | 0.7 ms |
| JSON tree of 3,000 objects (about 48,000 nodes) | 765,079 | 41 MB | | 72 ms |
| Highlight a script of 2,000 statements (440 KB) | 40,639 | 52 MB | | 98 ms |
| Split the same script | 15,017 | 6.5 MB | | 4 ms |

What the checks keep (all of them are in `components/performance_budget_test.go`):

- Rendering allocates per cell and no more, and a frame does not depend on the
  rows that are loaded (only on the ones shown).
- A later batch of a stream costs its own rows: the rows already shown are not
  built again.
- A cell of a result keeps a bounded number of bytes alive (320 for a built
  table, 350 for a streamed one).
- Sorting by a number, text or decimal does not allocate per row; sorting by an
  instant does (12 per row, because each layout that does not fit allocates its
  error): known, and kept from growing.
- Filtering does not allocate per cell.
- The sidebar, the JSON tree, highlighting and splitting grow linearly.

Not covered by a limit: the allocations of `tcell` and `tview` when they draw
(they are not ours), and the clock.

The answers that come late have their own regression tests
(`components/stale_data_test.go`): the rows that an old query sends after a new
one is on the screen, a search that was typed over, and the columns of an old
schema. Together with the tests of pages, metadata and counts in the contract
table above they are the checks of the Stale Data rule for work on another
goroutine.

## Results table: Ctrl-K, selection, loading, scrolling

What was slow, where, and what was measured before and after. The "before" is the
original upload, run with benchmarks of the same shape (30 columns, rows of 100,
1,000 and 10,000; `-benchtime 3x`, two cores, Go 1.24, a non-foreign-key driver so the
foreign-key checks cost nothing in either). The "after" is this tree
(`BenchmarkSel*`, `BenchmarkReal*`). Times are indicative; the growth with the
number of rows is what to read.

```console
go test ./components -run '^$' -bench 'Sel|Real|PerfRender|PerfFaceOf' -benchmem
```

| What | Where it was slow | Before (10,000 rows) | After (10,000 rows) |
| --- | --- | --- | --- |
| Ctrl-K (focus leaves the results and comes back: the colours follow the focus) | `UpdateRowsColor` in `results_table.go` visited every cell of the table, and asked for each cell's foreign-key state, on every focus change | 101 ms, 1.8 million allocations (100 rows: 0.7 ms; 1,000 rows: 9.3 ms, so linear in the rows) | 0.08 ms, 2 allocations (100 rows: 0.07 ms): the cells shown are restyled at once, the others when they come into view (`TestAChangeOfFocusRestylesWhatIsShownAndTheRestWhenItComes`) |
| The same with every row marked | the same | 104 ms | 0.09 ms |
| Ctrl-K through the home page (the real key path) | | not measured: no benchmark of the key path on the original | 0.5 ms at 100, 1,000 and 10,000 rows (`BenchmarkRealCtrlK`) |
| Building the cells of the result (the first 1,000 rows, or 10,000) | one `tview.TableCell` plus its text and style per cell, and a second pass for the foreign-key markers | 1,000 rows: 10.4 ms, 126,066 allocs, 9.2 MB; 10,000 rows: 97 ms, 1.26 million allocs, 92 MB | 1,000 rows: 5.7 ms, 36,106 allocs, 7.8 MB; 10,000 rows: 52 ms, 360,113 allocs, 78 MB |
| Marking every row, then none (`markRowRange`, `toggleRowMark`) | | 15.4 ms | 24.6 ms: not changed by this work, a little slower in these runs (three runs each; the allocations are the same). Linear in the rows marked |
| One key that moves the cursor and draws a 200×50 window | tview and tcell, not the table: drawing does not depend on the rows loaded | 11.3–12.3 ms at 100, 1,000 and 10,000 rows | 9.5–10.1 ms at the same sizes: flat in both, the small difference is within what these runs vary |

What the "after" does, in short: a change of focus restyles the cells in view and
leaves a plan for the rest (a cell that is made or scrolled into view is made in the
style of the focus); widths are decided once per result and widened by the rows
that arrive, not recalculated at every draw (`column_sizing.go`; a new result,
other column settings or `DisableAutoColumnWidth` invalidate them); a marked row
is an entry in a set, so one more mark costs the same with 10 or 10,000 marked.

Also measured with this work, to be read against the table of workloads above:

| Workload | Time | Allocations |
| --- | --- | --- |
| Build 50,000 rows × 10 columns (`BenchmarkPerfRenderFiftyThousand`) | 124 ms | 750,082 |
| Text of one cell by kind (`BenchmarkPerfFaceOfByKind`, 20,000 runs): number, text, uuid, unicode, empty | 6–19 ns | 0 |
| NULL, DEFAULT | 34–35 ns | 1 (8 B) |
| JSON, a text with something to escape | 0.5–0.7 µs | 4–7 |

Not changed, and what is left: building the cells is still one object per cell, so
loading is linear in rows × columns (the retained memory is in the table above);
marking a very large range is linear in its rows; and tview itself allocates about
37,000 times to draw one frame.

## Allocations of a frame, and the cost of building a result (phase 2)

Measured with the benchmarks of `components/results_cells_bench_test.go`, one
machine (two cores, Go 1.24), `-benchtime 20x`. "Before" is the same tree with the
one change below switched off, on the same data; times vary by a few percent from
run to run, allocations do not.

```console
go test ./components -run '^$' -bench 'PerfFrameLikeTheApplication|PerfMoveAndScroll|PerfSelectionChange|PerfBuildMatrix' -benchmem -benchtime 20x
go test ./components -run '^$' -bench 'PerfFrameLikeTheApplication/10000x30' -benchtime 200x -memprofile mem.out -memprofilerate=1 -o c.test
go tool pprof -sample_index=alloc_objects -focus='ResultsTable..Draw' -top c.test mem.out
```

(A benchmark that draws the same frame again and again without clearing the screen,
like `BenchmarkPerfDrawThousandByThirty`, is not a frame of the application: the
application clears the screen before every frame. `BenchmarkPerfFrameLikeTheApplication`
does the same.)

### Where the allocations of a frame were

Allocation profile of one frame of a 10,000 × 30 result in a 200 × 50 window, as
`alloc_objects` inside `ResultsTable.Draw` (the profile is a sample of the objects
that were allocated; the counts per frame above come from `-benchmem`):

| Source | Before | After | Whose |
| --- | --- | --- | --- |
| `tcell.(*CellBuffer).SetContent` (`reflect.DeepEqual` of two slices, which allocates, for every character written over the same character) | 70.5 % | 10.0 % | tcell |
| `tview.printWithStyle` (`[]rune(c)` for every character) | 14.5 % | 44.3 % | tview |
| `uniseg` (`transitionLineBreakState` closures, one per step) | 9.3 % | 28.2 % | tview's dependency |
| `tview.step` (a state for every string) | 3.7 % | 11.3 % | tview |
| `tview.(*Table).Draw` (a record for every cell with a background) | 1.9 % | 5.8 % | tview |
| **sql-no-more** (`tableSurface`, `ResultsTable.Draw`) | 0 | 0 | — |

The code of this repository did not allocate in a frame. What it could do was to
stop causing the allocations of tcell: `tableSurface` is the screen the table
draws on, and the table writes a character for every cell of its window, most of
them a space over a space. `tableSurface.put` now looks at what the screen shows
and writes only when it is different (the same character, no combining ones, the
same style; anything else is written as before). The screen sends what changed
by comparing with what it sent, so a write of the same thing changes nothing; the
test `TestAScreenDrawnAgainHoldsWhatAFreshOneHolds` checks, after a number of steps
(cursor, far jump, a changed cell, a smaller and a bigger window), that the screen
holds exactly what a fresh screen holds, with a cleared screen and over the last
frame.

What is left (about 16,500 per frame) is tview and its text segmentation, which
allocate for every character that is drawn: `[]rune` per character, a state per
string, a closure per step. They cannot be removed from here without drawing the
text of the cells in another way than tview's `Table` does, which is a rewrite of
the drawing and is not proposed.

### Before and after

| Frame (clear + draw) | Allocations before → after | Bytes before → after | Time before → after |
| --- | --- | --- | --- |
| 1000 × 30 | 36,474 → 16,548 | 793,950 → 315,721 | 11.7 → 11.6 ms |
| 10000 × 30 | 36,710 → 16,784 | 795,830 → 317,604 | 12.9 → 12.3 ms |
| 50000 × 10 | 35,712 → 16,386 | 763,236 → 299,413 | 12.2 → 12.2 ms |
| 10000 × 100 | 36,710 → 16,784 | 795,828 → 317,603 | 11.9 → 11.9 ms |

| Key and its frame | Allocations before → after | Time before → after |
| --- | --- | --- |
| 1000 × 30, row | 36,169 → 16,191 | 11.0 → 10.2 ms |
| 1000 × 30, page | 36,418 → 16,440 | 10.1 → 10.6 ms |
| 1000 × 30, column | 36,718 → 16,754 | 11.1 → 11.5 ms |
| 10000 × 30, row | 36,169 → 16,191 | 11.6 → 10.7 ms |
| 10000 × 30, page | 36,418 → 16,440 | 11.1 → 11.0 ms |
| 10000 × 30, column | 36,718 → 16,754 | 12.5 → 10.7 ms |
| 50000 × 10, row | 35,126 → 15,748 | 11.3 → 10.6 ms |
| 50000 × 10, page | 35,327 → 15,949 | 13.8 → 11.0 ms |
| 50000 × 10, column | 35,126 → 15,765 | 10.3 → 10.1 ms |
| 10000 × 100, row | 36,169 → 16,191 | 13.3 → 11.2 ms |
| 10000 × 100, page | 36,418 → 16,440 | 13.4 → 12.6 ms |
| 10000 × 100, column | 36,718 → 16,754 | 12.9 → 13.6 ms |

| Mark a row and draw | Allocations before → after | Time before → after |
| --- | --- | --- |
| 1000 × 30 | 36,179 → 20,379 | 11.8 → 11.3 ms |
| 10000 × 30 | 36,179 → 20,379 | 11.5 → 11.6 ms |
| 50000 × 10 | 35,136 → 19,810 | 11.0 → 11.9 ms |
| 10000 × 100 | 36,179 → 20,379 | 13.7 → 13.2 ms |

| Build the cells (not changed) | Time | Allocations | Bytes allocated | Kept alive | What the budget counts |
| --- | --- | --- | --- | --- | --- |
| 1000 × 30 | 6.4 ms | 36,108 | 7.8 MB | 7.0 MB | 1.0 MB (7.2× the estimate) |
| 10000 × 30 | 55.8 ms | 360,115 | 78.0 MB | 69.8 MB | 9.9 MB (7.1× the estimate) |
| 50000 × 10 | 105.2 ms | 750,080 | 138.7 MB | 118.6 MB | 17.6 MB (6.8× the estimate) |
| 10000 × 100 | 188.3 ms | 1,080,259 | 262.7 MB | 233.7 MB | 32.4 MB (7.2× the estimate) |

Reading it:

- **Allocations** of a frame went from about 36,000 to about 16,500 (-55 %), and
  the bytes from 794 KB to 316 KB (-60 %). That is the same for a result of 1,000
  and of 50,000 rows, and for 30 and for 100 columns: a frame depends on the
  window, not on the result.
- **Time** of a frame did not change in a way that these runs can tell (10–13 ms
  before and after; the differences in the table are inside the variation). A CPU
  profile of the frame says why: 60 % of it is tview and uniseg cutting the text
  into characters (`tview.step`, `uniseg.StepString`), and the check of `put` itself
  is 16 % (`GetContent` takes the screen's lock), about what the reflection cost.
  The change is for the memory manager, not for the clock. No improvement in the
  time of a key is claimed.
- A frame in which a row is marked allocates about 4,000 more (20,379) than one
  that is not; those are in tview's handling of cells that have a background of
  their own. I did not profile that separately.
- **Building** the cells is not changed: one `tview.TableCell` (about 250 bytes)
  for every value, 1.2 allocations for every cell, which is what the 6–190 ms
  above are. That is linear in rows × columns, as the report said.

### Tried and not kept

- **The cells of a row in one allocation** (a `[]tview.TableCell` for the row, so
  that a result of 10,000 × 30 makes 70,000 objects and not 360,000). Allocations
  dropped by 80 %, but the time of building grew from 6.0–7.0 to 7.2–7.5 ms for
  1,000 rows and the bytes by 13 % (the rows are cut in size classes of the memory
  manager), so it was reverted. A pool of cells is not proposed for the same reason:
  nothing measured says it would help.

### Does a result keep too much per cell?

Yes, and this can be measured: a cell of the table is about 250 bytes (the
`TableCell` of tview, with two styles, a reference, an alignment and the
bookkeeping), whatever the text in it. The raw text of the result (`[][]string`)
is kept next to the cells. Taking 10,000 × 30 as the example, the cells are 70 MB
and the text of the rows about 10 MB (the table above, "kept alive").

The memory budget (`max_result_memory_mb`, [ADR 0003](adr/0003-result-memory-budget.md))
used to count the text and the headers and not these cells, and its real use was
**seven times** the estimate for these results (the "What the budget counts" column
of the table above is that old estimate). That was the original bug of the budget,
and it is corrected in [the next section](#an-accurate-result-memory-budget-phase-3):
the budget now counts the cells, and the 128 MB of the default is 128 MB of retained
memory.

Separating the data (the rows as text), the metadata and the look of a cell is
possible in this program, because the table already draws through a
`TableContent` (`visibleColumnContent`, which answers `GetCell(row, column)`).
A content that makes the `TableCell` of a row when it is asked for, from the rows,
and keeps those that are drawn (a window and a margin), would take the 70 MB to
about the size of the window, and the time of building to the time of sizing the
columns (1.5 ms for 10,000 rows × 30, `BenchmarkSelColumnWidths`). It was not done:

- about forty calls of `GetCell` and `SetCell` read or change the cells of the table
  directly (the sidebar, the search, the restyle, the marks, the changed, inserted
  and deleted rows, the yank, the foreign-key jump, the menu), and every one would
  have to ask the rows instead;
- what a person can see is not slower for it: the batches of a query arrive 100
  rows at a time (about 0.6 ms each to build), a page of a table is 300 rows by
  default (about 2 ms), and 10,000 rows × 30 in one piece is 56 ms, once;
- the gain is memory and the time of very large results (the 10,000-row editor
  limit or `max_query_rows = 0`), which the budget bounds already.

So it is recorded as the architectural change to consider if results of more than
about 10,000 rows have to be kept, with the order to do it in: first count the
cells in the budget (done in phase 3), then the lazy content behind `GetCell`, one
reader of the cells at a time. Its feasibility is analysed in
[Lazy and compact storage](#lazy-and-compact-storage-feasibility-analysis-only); it
is not implemented.

### Incremental loading

It is there already, so nothing was added:

- the drivers read the result in batches of 100 rows (`drivers/query_stream.go`,
  `queryStreamBatchSize`) and the table draws each batch as it arrives
  (`renderEditorQueryBatch`, on the screen's goroutine through `QueueUpdateDraw`);
  the first batch is shown before the query has finished;
- cancellation is the context of the query: a batch that arrives after the query was
  cancelled or replaced is dropped (`isCurrentEditorQuery`), and the stream stops;
- there are two bounds, `max_query_rows` (one row more is read to know whether the
  result was cut, and the status says so) and `max_result_memory_mb` (the stream
  stops when the rows do not fit, the rows that fit stay, the status says so);
  neither truncates without saying;
- a driver that cannot stream falls back to reading the whole result, still with a
  cancellable context (`ExecuteQuery`), and then shows it in one piece.

What is not there: a limit on the size of one cell (the ADR notes it), and a
download of the next rows of the same query while the person scrolls (a cursor, not
a stream: it is a change of what a result is, and not proposed).

## An accurate result memory budget (phase 3)

### The original bug

`max_result_memory_mb` promises that a result will not take more than that much
memory. The estimate behind it (`resultbudget.RowSize`) was the length of the text
of each cell plus 16 bytes, plus 24 bytes a row, counted for the rows of each batch
before they were added. It did not count the header of the result, and it did not
count the table that shows the rows. The budget was enforced in the right place (the
rows of a batch are counted one by one before they are appended, the stream stops at
the first row that does not fit, and nothing is dropped without the status saying
so); it was the **number** that was wrong, because the result keeps much more than
its text:

| What a result keeps | Counted before |
| --- | --- |
| the text of each cell, in a block of the allocator's size class (16 bytes for a short value, 112 for 100 characters, 40,960 for 40,000) | the length |
| a string header for each cell, in the rows of the driver | 16 bytes |
| a `tview.TableCell` for each cell (`unsafe.Sizeof` 232 bytes, 240 in its size class), whatever its text | nothing |
| a pointer for each cell in the list of cells of the row (built one append at a time, so with spare capacity), and a second list of rows in the table | nothing |
| a boxed reference for each NULL, empty and DEFAULT cell (16 bytes) and a label for NULL and DEFAULT (8) | nothing |
| a second copy of the text of a cell that holds both `[` and `]` (the table escapes it) | nothing |
| for each column, a histogram of widths for the sizing of columns (about 160 bytes with the default `MaxCellWidth`, 4 KB with `0`), and its counters | nothing |
| the header row | nothing |

For 10,000 rows of 30 columns of mixed values, the budget counted 9.9 MB and the heap
kept 86.7 MB (8.8×). For short numbers it is 12×, for NULL 13×, for a result of one
row of 3,000 columns 17×. The default of 128 MB could be 1 GB or more of memory.

### What the lifecycle is, and where memory is not the program's

```
driver rows ──batches of 100──► renderEditorQueryBatch ──► budget.Account (header, once)
 (database/sql, one string             │                     budget.Admit   (row by row, before the append)
  allocated per cell)                  ▼
                              QueueUpdateDraw ──► appendEditorQueryBatch
                                                    records = append(records, rows...)   ← retained: strings
                                                    addRowsFrom → one TableCell per cell  ← retained: cells
                                                    column sizer (histograms)             ← retained: per column
```

- **Retained, and counted:** the rows as the driver made them (strings and their
  headers), the `TableCell` and the pointer slices of the table, the boxed
  references, the escaped copies, the header row and the sizing of the columns.
- **Temporary, not counted:** the batch while it travels (100 rows, dropped when its
  rows are appended; the rows of a batch that do not fit are dropped), the strings
  that `faceOf` makes for a frame, the garbage that the collector has not yet freed.
- **Cached, not counted:** the colors of NULL and empty cells (a handful of entries).
- **Driver and framework memory, not counted:** the buffers of `database/sql`, of
  the protocol and of the connection; the screen's cell buffer (a window, not a
  result); the memory that tview and tcell keep for themselves.
- **Not the budget's:** snapshots for the result diff (`internal/resultdiff`) are
  text-only copies of their own with their own limit (`snapshot_memory_mb`, 32 MB); the
  count was not changed for them (see the limits below).

Where it is enforced: before the append, per row (`Admit`), on the driver's
goroutine, so a batch never goes into the table past the limit. The header is
counted first and never refused, and the first row is always kept, so a result is
never empty because of the budget. After a refusal no later row is taken. A batch
that crosses the limit is cut at the row that does not fit, not at the batch.

### The model

`internal/resultbudget/model.go` estimates the retained size from the structure
of a result and not from a multiplier. For a row of `n` cells:

```
row  = 2 × 24 B                      the rows in the driver's list and in the table's list
     + 2 × 24 B ÷ 4                  spare capacity of those lists
     + sizeclass(16 B × n)           the string headers of the row
     + grown(n, 8 B)                 the pointers to the cells, built by appends
     + n × sizeclass(sizeof TableCell)
     + Σ cell                        by what the cell is:
         NULL or DEFAULT   16 B boxed reference + 8 B label
         empty string      16 B boxed reference
         text              sizeclass(len), 16 B at least, 0 for 0 and 1 byte,
                           twice if it holds both [ and ]
header = the row above + for each column: the histogram (4 B × the widest width
         that is told apart, in its size class) + the counters of the sizer
```

`sizeclass` is the allocator's table (and whole 8 KiB pages above 32 KiB), checked
against the heap by a test. The size of a `TableCell` comes from `unsafe.Sizeof`, so
another version of tview is measured as it is. Sums saturate at the largest number,
nothing is converted without a check, and a size of memory that does not fit in bytes
(`max_result_memory_mb` of the order of 2^43) is the largest budget, not a negative
one. Text is not counted twice when the cell shares the string of the row (it does,
except when it is escaped).

The cost is about 10 ns for a cell (300 ns for a row of 30 columns), 2–3 % of what
it takes to build the same row; the text-only count it replaces was about 1.4 ns a
cell.

### Measurements

The heap is `runtime.MemStats.HeapAlloc` after two collections, before and after the
result is built in a table by the same path as the stream (batches of 100,
`appendEditorQueryBatch`): the rows as the driver makes them, and the table. It is
independent of the model, which never sees it. One run; the differences between runs
are about half a percent.

| Result | Heap, MB | Estimate now | Estimate before (text) |
| --- | --- | --- | --- |
| mixed text and numbers, 1,000 × 30 | 8.69 | 8.73 (+0.5 %) | 0.97 (-89 %, 9.0×) |
| mixed, 10,000 × 30 | 86.66 | 87.18 (+0.6 %) | 9.88 (-89 %, 8.8×) |
| mixed, 50,000 × 10 | 150.45 | 149.81 (-0.4 %) | 17.55 (-88 %, 8.6×) |
| mixed, 10,000 × 100 (wide) | 292.88 | 292.89 (+0.0 %) | 32.40 (-89 %, 9.0×) |
| short numbers, 20,000 × 6 | 35.45 | 35.12 (-0.9 %) | 2.93 (-92 %, 12.1×) |
| long text (200 characters), 5,000 × 10 | 24.25 | 24.15 (-0.4 %) | 11.11 (-54 %, 2.2×) |
| long text (5,000 characters), 300 × 10 | 16.93 | 16.96 (+0.2 %) | 15.06 (-11 %, 1.1×) |
| all NULL, 10,000 × 30 | 87.31 | 87.18 (-0.1 %) | 6.54 (-93 %, 13.4×) |
| all empty strings, 10,000 × 30 | 84.91 | 84.78 (-0.2 %) | 5.04 (-94 %, 16.8×) |
| Unicode, 10,000 × 10 | 30.02 | 29.88 (-0.5 %) | 3.73 (-88 %, 8.0×) |
| JSON, 10,000 × 10 | 34.10 | 33.89 (-0.6 %) | 4.93 (-86 %, 6.9×) |
| many columns, few rows, 100 × 400 | 11.58 | 11.52 (-0.5 %) | 0.89 (-92 %, 13.0×) |
| one row of 3,000 columns | 2.52 | 2.46 (-2.4 %) | 0.15 (-94 %, 16.8×) |
| three rows of 1,000 columns | 1.38 | 1.39 (+0.7 %) | 0.09 (-93 %, 15.3×) |
| few columns, many rows, 100,000 × 3 | 92.64 | 90.80 (-2.0 %) | 8.95 (-90 %, 10.4×) |
| mixed types, 20,000 × 8 | 48.17 | 47.44 (-1.5 %) | 4.89 (-90 %, 9.9×) |

The tolerance of the test is 5 %; none of these needs it. The four sizes of the brief
(`go test ./components -run XXX -bench 'BenchmarkBudget'`):

| Size | Heap | Estimate | Error now | Error before | Counting, ns/row (before) | Rows under 128 MB, now (before) |
| --- | --- | --- | --- | --- | --- | --- |
| Small, 1,000 × 30 | 8.73 MB | 8.73 MB | +0.1 % | -89 % | 289 (39) | 15,397 (133,333) |
| Medium, 10,000 × 30 | 86.7 MB | 87.2 MB | +0.6 % | -89 % | 302 (33) | 15,397 (133,333) |
| Wide, 10,000 × 100 | 292.9 MB | 292.9 MB | 0.0 % | -89 % | 952 (135) | 4,581 (40,000) |
| Tall, 50,000 × 10 | 150.5 MB | 149.8 MB | -0.5 % | -88 % | 111 (14) | 44,797 (379,393) |

"Rows under 128 MB" is how many rows of that shape the default budget takes: with
the old count a result of 30 columns stopped at 133,333 rows, which are about 1.1 GB
of heap (133,333 × 8.7 KB); now it stops at 15,397, which is 128 MB.

What the budget does, measured on the heap, for results that are bigger than it (a
budget of 24 MB, `TestAResultStoppedByTheBudgetIsTheSizeOfTheBudget`): the rows that
were taken keep 100.1 %, 101.3 %, 100.5 %, 100.5 % and 100.7 % of it for mixed rows,
short numbers, long text, a wide result and Unicode with JSON; they go over by the
last row, as the estimate allows. Through the whole path (driver, batches, editor,
table; `TestAStreamOfManyBatchesIsKeptWithinTheBudget`) a result of 2,798 rows kept
9.06 MB of heap for a budget of 8.39 MB (+8 %), and a result canceled at 2,400 rows
(90 % of the budget) kept 7.84 MB for an estimate of 7.20 MB (+9 %). In both the
difference is 0.6–0.7 MB; I did not isolate what it is (the editor, the pages and
the screen of the test are in that heap), and the test tolerance is 15 %.

### What the setting means now

`max_result_memory_mb` (default 128, not lowered) is the **estimated memory that one
interactive result retains**, with the rows and the table that shows them, not the
text. The default is the same number and a different amount of data: a result stops
at about a ninth of the rows it used to for 30 short columns (15,397 against 133,333). With the default
`max_query_rows` of 1,000 and 30 columns a result is 8.7 MB, so nothing changes for
it; the budget is what bounds a result when `max_query_rows = 0`, or when rows are
very wide or have large cells. `max_query_rows` is not changed. The ways a result
ends are told apart in the status (`TestTheWaysAResultStopsAreToldApart`):

| Ends because | Status |
| --- | --- |
| all the rows arrived | none |
| `max_query_rows` | `N rows shown — result truncated (maximum M)` |
| `max_result_memory_mb` | `N rows shown — result capped at M MB of memory (max_result_memory_mb); narrow the query or export it to get all rows` |
| the query was canceled | `N rows — partial result: query canceled` (or `Query canceled` with no rows) |
| the query failed | `N rows — partial result: <error>` |

### Limits of the estimate

- It models the allocator of the Go version that was tested (size classes) and the
  tview of the repository (`TableCell`, the way cells are appended). Another version
  can move it by a few percent; the tests that compare it with the heap are what
  would notice, and `TestSizeClassesAgreeWithTheHeap` says which assumption moved.
- It assumes one allocation for each text, which is what the drivers do. A driver that
  made all the cells of a batch from one buffer would keep less, and the estimate
  would be high (the safe side).
- The sizing of columns is counted by the width of its histogram, which follows
  `MaxCellWidth` (a column is about 250 bytes with the default 32, about 4 KB with
  `0`); the estimate reads the setting, so it follows it. A different sizer would
  need a different term.
- Not counted: the memory of the driver and the connection, the batch that is in
  flight (about 100 rows), the garbage of the collector (`GOGC` lets the heap grow
  by 100 % over what is live, so the memory of the process can be twice the
  estimate), the memory of tview and tcell, and what the history and the plan keep.
- A cell that is larger than the whole budget is read whole before it can be counted
  (a limit on the size of a cell would need the driver; unchanged).
- The first row is always kept, so one row that is larger than the budget is shown.
- The result diff snapshots still use the text-only count (`RowSize`). They keep
  text and no cells, but the count is about half of the heap for short values
  because of the allocator's rounding. Their limit (`snapshot_memory_mb`, 32 MB) is that count, so the heap
  they keep can be up to about twice that; it was not changed in this phase.

### Found along the way

Measuring a result of NULLs showed that every NULL and empty cell worked out its
color from scratch (contrast against four backgrounds, a power for each channel):
40 µs a cell, so 10,000 rows of 30 NULL columns took 11 s to build. The colors are
now remembered for the theme that made them (`semanticColor`, `selectedSemanticStyle`),
and the same result builds in 0.3 s. Results with ordinary values were not affected.

## Lazy and compact storage: feasibility (analysis only)

This is a study and was **not** implemented; the numbers are from the model and from
the measurements above, not from a prototype.

**Where the memory is.** In a result of 10,000 × 30 mixed values (87 MB), 300,000
cell objects are 72 MB (83 %), the pointer lists and the second list of rows about
3 MB, and the rows as the driver made them (string headers and text) about 10 MB.
What the person looks at is a window of about 50 rows × 20 columns.

**The idea.** Keep the raw rows (`[][]string`), build a `tview.TableCell` only for
the rows that are drawn, and keep the state that is not in the text (marks, changed,
inserted and deleted rows, the cell of the cursor) in maps keyed by row. The table
already draws through a `TableContent` (`visibleColumnContent`), so `GetCell` can
make the cell when asked.

| | |
| --- | --- |
| Benefit in memory | about 8× less for short cells: 87 MB → about 12 MB for the example; the budget would hold about 7× more rows. A further step, one buffer for the text of a batch with offsets instead of a string per cell, would remove the 16-byte header and the allocator's rounding (another 20–30 % of the rest), at the price of keeping a whole batch alive for any of its rows. |
| Benefit in time | building a result of 10,000 × 30 drops from 56 ms to the time of sizing the columns (1.5 ms); the first batch and the batches after it are 0.6 ms each already. |
| Visible to the person | little at the default (1,000 rows: 8.7 MB, 6 ms). It matters for `max_query_rows = 0` and results of 100,000 rows or more, which today stop at the budget. |
| Sorting | sort an index of rows (`[]int32`) instead of permuting rows and rebuilding the table; cheaper than today. Marks and changes must follow their rows (keyed by row identity, not position). |
| Filtering and search | a view over the row index (`[]int32` of matches); the sizing of columns is over all rows or the visible ones, which is a choice to make. |
| Copy, export, yank | already read raw values from the records in most paths; the ones that read `cell.Text` and unescape it (`cellText`) must read the row instead. |
| Selection and the cursor | the style of the selected cell is made when the cell is made; a range selection and marks are state outside the cell. |
| Complexity | about forty places read or change cells (`GetCell`/`SetCell`: the sidebar, the search, the restyle, marks, changes, inserts, deletes, the yank, the foreign-key jump, the menu). Each must ask the rows and the state. This is the cost, not the content itself. |
| Risks | a cell made on each frame allocates (about 1,000 cells a frame, against the 16,500 allocations that phase 2 left), so a small cache of the window is needed, and then there are two copies of the truth to keep in step; edits of a cell in a page of a table must be written to the row and to the state, or they are lost on scroll; the tests that read tview cells directly (many) would have to be rewritten, which is where regressions are likely. |
| Verdict | feasible, and the memory gain is large, but it is a change of what a result is, not an optimisation: not worth it for the default workloads. Worth it only if results of 100,000 rows or more must be shown. Order: keep the budget accurate (done), put every reader of cells behind one accessor, then make the content lazy. |

## Checking against a real database and terminal

Nothing in the tests above runs a real PostgreSQL or a terminal. This is the
procedure to do it, and what was and was not done when it was written.

### 1. A table of known content

```console
psql "$URL" -v rows=200000 -f scripts/large-result-fixture.sql
```

It makes `lazysql_large` (200,000 rows by default, 37 columns): `id`, `n` (every 7th
row NULL), `note` (every 5th NULL, every 5th+1 the empty string), `label` (over 100
characters every 100th row), `payload` (JSON), `amount`, `created`, and
`wide_00`..`wide_29`. The last lines print the counts the program has to agree
with: 200,000 rows, 28,571 NULL in `n`, 40,000 NULL and 40,000 empty in `note`, and a
checksum of the `id` and `note` of every row.

### 2. What to check in the program

Start it on that database (`lazysql connect "$URL"`, or the fixture of
`./scripts/manual-databases.sh up`), open the editor and run each query; write down
the result and what you see.

| Check | Do | Expected |
| --- | --- | --- |
| Large result | `SELECT * FROM lazysql_large` | the first rows are shown at once, the status says `1000 rows shown` (the default `max_query_rows`) and that the result was cut, never a silent 1000 |
| No row limit, memory budget | set `max_query_rows = 0` and run it again | rows keep arriving until `max_result_memory_mb` is reached, and the status says `result capped at N MB`; the interface answers keys while it loads |
| Cancellation | `SELECT pg_sleep(60), * FROM lazysql_large`, then `Esc` | the query stops within a second or two, the status says it was cancelled; in `psql`, `SELECT pid, state FROM pg_stat_activity` shows no backend still running it |
| NULL and empty | `SELECT id, n, note FROM lazysql_large WHERE id <= 12` | rows 5 and 10 have `NULL` in `note` and rows 1 and 6 have the empty string, shown differently (italic, quiet colour); `y w` on each copies `NULL` for the NULL and nothing for the empty string |
| Selection and scrolling | in the result, with the keys of the results table in the README's Default Keybindings: the cursor and page keys to the last row and back, the column keys through all the columns of `SELECT *`, `v` and the cursor over 500 rows, `Ctrl-K` and back | the cursor and the marks stay where they were, keys never feel slow |
| Terminal resize | resize the window while a result is shown and while one is loading, and make it very small and big again | no crash, columns and the cursor stay in view, the layout follows |
| Copy | mark 500 rows with `v`, `y y` (rows as text) and `y c` (CSV) and paste into a file | 500 lines, NULL and empty as above, no value changed |
| Export | open `lazysql_large` from the tree, or run `SELECT * FROM lazysql_large ORDER BY id`, and use Export All (it has neither the row limit nor the memory budget), then in a shell `wc -l file.csv` | 200,001 lines (the header and the rows), and `cut -d, -f1` is `1..200000` in order; compare it with `psql -c "\copy (select * from lazysql_large order by id) to 'expected.csv' csv header"` using `cmp` |

### 3. What was done

When this section was written, on the machine that did the work (no terminal, no
network, no Docker):

- **Done:** a real PostgreSQL 16 server was started and `large-result-fixture.sql`
  was run on it with 200,000 rows. It printed 28,571 NULL in `n`, 40,000 NULL and
  40,000 empty in `note` and a longest label of 112 characters, as the comments say.
  A `psql` `\copy` of the whole table wrote 200,001 lines, and a `pg_sleep` query was
  stopped by `pg_cancel_backend` ("canceling statement due to user request"). That
  checks the fixture and the server side of the procedure.
- **Not done:** the program itself was not run against that database or in any
  terminal. The real PostgreSQL driver (`lib/pq`) is not available there, so
  the program (and `go test ./drivers`) could not be built. Every row of the
  table above is a check for a person with a terminal, and none of it is reported
  as validated. The automated versions are `TestManualFixtures` (see "Live fixture
  verification" below) for the drivers, and the tests of the table in
  `components/` (a fake driver, a simulated screen) for the rest.

## Live fixture verification

In addition to mocks, validate page lookahead, bulk/single metadata parity,
row counts, foreign-key discovery, and capped streaming on the four local
fixtures. PostgreSQL also verifies pending edits target the selected database
using disposable schemas in the fixture databases.

```console
./scripts/manual-databases.sh init
./scripts/manual-databases.sh up
LAZYSQL_MANUAL_FIXTURES=1 go test -race ./drivers -run TestManualFixtures -v
./scripts/manual-databases.sh down
```

Credentials are generated locally and git-ignored. ClickHouse's separate live
suite is enabled with `LAZYSQL_CLICKHOUSE_URL`; see
`drivers/clickhouse_integration_test.go`. The regular CI suite includes the
race detector, blocked-stream cleanup and export replay/data-preservation
regressions without requiring any database credentials.
