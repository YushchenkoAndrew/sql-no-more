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
counts the text and the headers and not these cells; the ADR says that the real use
is "a few times" the estimate. It is **seven times** for these results: the 128 MB
that the default allows can be about 900 MB of memory when the cells are short. The
budget was not changed here: it is the meaning of a documented setting, and
changing it would change which rows a result keeps. It is the first thing to look at
if the memory of a very large result matters (see below).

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
cells in the budget (a decision about the setting, not about speed), then the lazy
content behind `GetCell`, one reader of the cells at a time.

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
