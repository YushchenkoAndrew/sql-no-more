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
| Draw one 200×50 frame of it | 37,839 (tcell/tview) | 0.8 MB | | 11 ms |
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
