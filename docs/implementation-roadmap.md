# Implementation roadmap

Status of the items of the architecture and product audit, in dependency order.
The audit itself is not repeated here. Statuses: NOT STARTED, IN PROGRESS,
IMPLEMENTED (code written, its own tests pass where they could run), VERIFIED
(the full suite, including `go test -race ./...`, passes and the behaviour was
checked in a real terminal), BLOCKED.

## How the checks were run so far

The environment this work is done in cannot download modules (the proxy is not
reachable), so the database drivers and several other dependencies are not
available. Two set-ups were used:

1. Scratch modules that hold the packages involved (standard library, tcell and
   tview) under the real import paths, with `go vet` and `go test -race`. All
   items up to R18 were tested this way first.
2. From R19 on, the **whole repository** is built and tested with the missing
   third-party modules replaced by small stubs (TOML, SQL drivers, clipboard,
   fuzzy search, semver, UUID and a few others). `go build ./...`, `go vet` of
   every package except `drivers`, and `go test -race` of `components`, `app`,
   `models`, `helpers`, `keymap`, `lib` and `internal/...` run there. The stubs
   cannot do what the real modules do, so some tests cannot pass there: the
   ones that read or write TOML (the `app` config tests, the column visibility
   and telemetry tests, `internal/telemetry`), that open a real SQLite
   database (`TestQueryReturnsRowsSQLite`, `TestEditorRoutingUsesSQLiteCommentRules`),
   that use the semver module (`internal/updater`), and
   `helpers` `TestCSVWriter/Invalid_path` (the check that writes into a path that is not
   writable passes only for a user who is not root). **The same tests fail the
   same way on the original upload** with the same stubs, so they say nothing
   about the changes. The `drivers` package was not built or tested there.
   Last run: `components` passes under `-race` three times in a row apart from
   those five tests; `models`, `keymap` and every `internal` package that does
   not need the stubs pass.

Running the whole suite (not the scratch modules) found defects that the scratch
modules could not, and they are fixed (see "Found by the whole-repository run"
below). **No item is VERIFIED**: `go test -race ./...` on a machine with the real
dependencies, the `drivers` suite, a real database and a real terminal are
still to be run. Do that before relying on any item below.

| Item | Status |
| --- | --- |
| R1 Dialect-aware statement splitting, one scanner | IMPLEMENTED |
| R2 NULL handling | IMPLEMENTED |
| R3 JSON viewer | IMPLEMENTED |
| R4 Foreign Key Jump quoting, composite keys | IMPLEMENTED |
| R5 Sorting | IMPLEMENTED |
| R6 Memory budget | IMPLEMENTED |
| R7 Documentation | IMPLEMENTED |
| R8 Typed Result Set model | Stage 1 IMPLEMENTED; Stage 2 BLOCKED (see below) |
| R9 Data Inspector | IMPLEMENTED |
| R10 Foreign Key Jump Trail | IMPLEMENTED |
| R11 ResultsTable decomposition | IMPLEMENTED |
| R12 Query plan visualization | IMPLEMENTED (PostgreSQL) |
| R13 SQL parameter binding | IMPLEMENTED |
| R14 Result comparison | IMPLEMENTED |
| R15 Schema change awareness | IMPLEMENTED |
| R16 Transaction Workspace | IMPLEMENTED (PostgreSQL, MySQL/MariaDB, SQL Server; not SQLite or ClickHouse) |
| R17 Recent and favorite objects | IMPLEMENTED (tables and views) |
| R18 Write guard and environment tags | IMPLEMENTED |
| R19 Performance and regression protection | IMPLEMENTED |
| R20-A FK Peek | IMPLEMENTED |
| R20-B Column profiling | IMPLEMENTED |
| R20-C Vim macros | IMPLEMENTED |
| R20-D Vim command line | IMPLEMENTED |
| R20-E Result snapshots | IMPLEMENTED (R14 built the per-tab history, restore, comparison and limits; R20-E checked it against the item and added the automatic keep as an option) |
| R20-F Session restore | IMPLEMENTED (opt-in `restore_session`; not run with a real terminal or database) |

Dependencies: R2 before R8 Stage 2; R3 and R8 Stage 1 before R9; R1 before R13
and R18; R8 Stage 1 before R14; R19 benchmarks before R11.

## R1. Dialect-aware statement splitting and one scanner: IMPLEMENTED

Decision: [ADR 0001](adr/0001-shared-sql-scanner.md).

What was implemented

- `internal/sqlstmt.Scan(dialect, text)`: one scanner for PostgreSQL, MySQL,
  SQLite, SQL Server, ClickHouse and `Generic`. PostgreSQL dollar quotes and
  `E'..'` strings, per-dialect backslash rules, `"` as string (MySQL) or name,
  bracket names (SQL Server, SQLite), `#` comments (MySQL, ClickHouse), `--`
  needing a blank (MySQL), nested block comments (PostgreSQL, SQL Server),
  MySQL executable comments, parameters (`$1`, `?`, `?1`, `:name`, SQLite
  `$name`). `Generic` marks dialect-dependent tokens `Ambiguous`.
- `Bounds`, `Text` and `Split` (statements with their significant tokens) on
  top of it; `Tables` takes the dialect.
- The editor lexer (`sql_lexer.go`) is built on the scanner. Its token offsets
  are bytes now (they were rune offsets used as byte offsets by
  `sql_context.go`, which was wrong after any non-ASCII text).
- The Export All replay check (`csv_export_query.go`) is built on the scanner in
  `Generic` mode and refuses every `Ambiguous` or `Unterminated` token.
- The editor knows its dialect (`SQLEditor.SetDialect`, set from the driver).
- Found on the way, not in the audit: the read-only check accepted
  `SELECT 1; DELETE FROM t` (only the start of the text was inspected) and
  `EXPLAIN ANALYZE DELETE ...` (which runs the delete). `drivers/validation.go`
  now classifies every statement from tokens, looks into WITH and EXPLAIN
  ANALYZE, and reads MySQL executable comments as SQL.
- Correction to the audit (C1): the editor runs the whole buffer, so the
  statement finder only decided which statement the completion looked at. The
  wrong cuts gave wrong completion context, not half-run statements.

Files changed

`internal/sqlstmt/lex.go` (new), `sqlstmt.go`, `table.go`, `lex_test.go` (new),
`sqlstmt_test.go`, `table_test.go`; `components/sql_lexer.go`, `sql_context.go`,
`sql_completer.go`, `sql_editor.go`, `csv_export_query.go`, `results_table.go`,
`plan.go`, `sql_dialect.go` (new), `sql_lexer_test.go` (new),
`csv_export_query_test.go` (new); `drivers/validation.go`,
`validation_test.go`; `docs/adr/`.

Tests added

Scanner: coverage without gaps, no cut inside a character, 25 dialect cases for
`Split`, the three audit inputs, token kinds per dialect, ambiguity only in
`Generic`, unterminated flags, a 3,000-text randomised check of the invariants,
two benchmarks. Lexer: byte offsets, one style per rune, dialect rules.
Replay: 19 cases (the existing classification cases are unchanged and still pass). Read-only check: 23 new
cases including scripts, EXPLAIN ANALYZE, data-modifying CTEs and MySQL
executable comments.

Tests actually executed

`go vet` and `go test -race` on `internal/sqlstmt`; on the replay check with
its existing and new tests; on the lexer, context and completer tests; on the
read-only validation tests. All passed. Benchmark: `Bounds` on a 1 MB script
takes about 1.5 ms with no allocations.

Known limitations

- Server settings that change how text is read (`NO_BACKSLASH_ESCAPES`,
  `ANSI_QUOTES`, PostgreSQL `standard_conforming_strings = off`) are not seen.
- The read-only check does not know what functions or `CALL` do.
- `components` as a whole was not compiled or tested here (see above).

Remaining work

Run the whole suite and check the editor highlighting and completion in a
terminal. `Tables` and `scanSQLContext` still read single statements; the
parameter finder (R13) and statement classifier (R18) are to be built on the
scanner.

## R2. NULL handling: IMPLEMENTED

What was implemented

- One definition of the in-band cell markers, `internal/cellmark`: `Null`
  (`NULL&`), `Empty` (`EMPTY&`), `Default` (`DEFAULT&`). `Text(value)` escapes
  text that looks like a marker by adding one `&`, so a real string `NULL&` can
  no longer be mistaken for SQL NULL; `Decode`, `Is` and `Plain` read it back.
  This is the seam R8 Stage 2 replaces with a real flag.
- Every driver emits `cellmark.Null` for NULL and `cellmark.Text(...)` for
  values, on table pages (`GetRecords`) and on all five editor stream paths
  (`streamCell`), and in the ClickHouse stream.
- The table treats a cell as a marker only through `cellParts` and
  `isMarkerReference`, and never in the header row. The text `NULL` is text.
- CSV export writes markers as nothing on every path. Before, the editor result
  path (`WriteBatch`) kept the marker, so `NULL&` ended up in exported files.
  Escaped lookalikes are unescaped on the way out (`NULL&&` becomes `NULL&`).
- The ClickHouse stream scanner returned a value after a scan error; it now
  stops.

Files changed

`internal/cellmark/*` (new); `drivers/{postgres,mysql,sqlite,mssqql,clickhouse,query_stream}.go`;
`drivers/cell_stream_test.go` (new); `drivers/clickhouse_integration_test.go`;
`components/cell_marker.go` (new), `results_table.go`, `column_sizing.go`,
`row_copy.go`; `helpers/csv.go`; tests `components/cell_marker_test.go`,
`components/cell_marker_table_test.go` (new), `helpers/csv_test.go`,
`components/csv_export_test.go`.

Tests added

`cellmark` round trips and the escape rules; `streamCell` marks NULL and never
makes a marker from text; `cellParts`, `markerLabel`, `isMarkerReference`; a
table that shows NULL as a marker but keeps the text `NULL` and `NULL&&` as
text; CSV cleaning keeps lookalike text; batch writing drops markers.
Changed on purpose, same intent: `TestQueryExportsPreserveLiteralCellMarkers`
now feeds the escaped form, and the ClickHouse integration test expects the
marker from the stream.

Tests actually executed

`go vet` and `go test -race` in scratch modules on `internal/cellmark`,
`streamCell` and its tests, `components/cell_marker_test.go` (the pure tests),
and the `helpers` CSV cleaning tests. All passed. `cell_marker_table_test.go`
was not run (it needs the whole `components` package). `helpers`
`TestCSVWriter/Invalid_path` fails in this environment on the **original** code
too (the sandbox runs as root, so a file can be created under `/`); it is not
related to this change. A type check with a stricter checker was clean for
`components`, `drivers` and `helpers` including their tests, apart from
packages that are not available here.

Known limitations

- `database/sql` can hand an empty string as a nil `RawBytes` when the driver
  returns a Go string, so an empty string may still show as NULL on the editor
  stream. Fixing it needs the driver value itself (R8).
- SQL Server `GetRecords` shows an empty value in a nullable column as NULL for
  the same reason.
- `EMPTY&` is only produced on table pages; the editor stream keeps `""`.
- `isNavigableForeignKeyValue` still matches the words `NULL`, `EMPTY`,
  `DEFAULT`; it is replaced in R4.
- Code that reads `state.records` directly gets the escaped text (`NULL&&`);
  the foreign key jump and the JSON viewer are moved to the helpers in R3/R4.

Remaining work

R3 and R4 move the last readers of cell text to `cellParts`. R8 Stage 2 removes
the marker strings.

## R3. JSON viewer: IMPLEMENTED

What was implemented

- The viewer gets rows as `jsonRecord`, a list of `jsonField{name, text, null}`
  in column order, instead of `map[string]string`. Column order is kept, and a
  column name that is there twice (`SELECT 1 AS a, 2 AS a`) is shown twice.
- SQL NULL is `null`; the text `NULL` is a string (`cellValue` reads the marker
  of the cell, see R2).
- No type guessing: only a cell whose text is a JSON object or array, and is
  one whole valid document, is read as JSON. `123`, `true`, `null` and `"x"`
  stay strings. Before, any cell that parsed (a text column holding `1`, `true`)
  turned into a number or a boolean.
- An embedded document is read with the token decoder, so its members stay in
  the order written, a repeated name is kept, and numbers are kept as written.
  Before, it went through `map[string]any`, which sorted the keys and dropped
  duplicates. Nesting deeper than 256 stays a string (memory and stack bound).
- The text to copy (`y`) is made from the same tree, never folded.
- Folding of long arrays is unchanged; the value shown on its own is not folded.
- `json_model.go` holds the data (no screen); `json_viewer.go` the popup.

Files changed

`components/json_model.go` (new), `json_tree.go`, `json_viewer.go`,
`cell_marker.go` (`cellValue`), `results_table.go` (`handleShowJSONViewer`);
tests `json_model_test.go` (new), `json_viewer_test.go`, `cell_marker_test.go`.

Tests added

NULL vs the text `NULL`/`null`/`true`/`123`/quoted text; order and duplicates of
a column and of a document; large and exact numbers; text that is not a whole
document; the depth limit; a single-cell array not folded; copy of a folded
tree is whole; `cellValue`.
Changed on purpose: `TestJSONViewerShowsBracketValuesLiterally` now expects
document order (it had pinned sorted keys, not the bracket behaviour it is
about); the old `TestFormatJSONRows` expectations that showed text `1` as the
number `1` now show `"1"`.

Tests actually executed

`go vet` and `go test -race` in a scratch module: `json_tree_test.go`,
`json_model_test.go`, `cell_marker_test.go` (incl. `cellValue`). All passed.
**Not run:** `json_viewer_test.go` (the popup needs `app`, `commands` and the
rest of the package): its two new tests are type-checked only.

Known limitations

- Without column types (R8) a JSON column holding a scalar (`123`) is shown as
  a string. R8 can parse by column type.
- `ShowRows(map)` and `Show(map)` were removed; the only caller was the table.

Remaining work

Check the popup in a terminal (order, null colouring, copy).

## R4. Foreign Key Jump: quoting, NULL, composite keys: IMPLEMENTED

What was implemented

- The filter is built with the dialect: `sqlstmt.QuoteString` for the value
  (quote doubled; backslash doubled for MySQL/ClickHouse/Generic; NUL dropped)
  and `sqlstmt.QuoteIdent` for names. Before, the value went through
  `'%s'` with only `'` doubled: for MySQL a stored value ending in a backslash
  or `\' OR 1=1 --` broke out of the literal. SQL Server gets a national
  literal (`N'...'`) so characters outside the code page are not lost.
  `internal/sqlstmt/quote.go` has the two functions.
- NULL is known by the marker of the cell, not by the words NULL/EMPTY/DEFAULT:
  a text value `NULL` can be followed; a NULL cell, an empty cell and a blank
  value cannot (`foreignKeyValueNavigable`).
- Composite keys: the rows of a constraint make one key. Every column of it is
  marked as a link, and a jump from any of them filters by all columns, with
  the values of the same row (`WHERE "a" = '1' AND "b" = '2'`). If a column of
  the key is not in the result or has no value the jump says so. The reverse
  jump (`entry.Composite`) does the same and the picker shows `(a, b) → (c, d)`.
- A column in several keys goes by the first.
- `buildForeignKeyTargets` and `buildReferencingEntries` are pure.

Files changed

`internal/sqlstmt/quote.go`, `quote_test.go` (new); `components/fk_jump.go`
(new), `referencing_entries.go` (new, moved out of `referencing_tables_list.go`),
`results_table.go`, `referencing_tables_list.go`; tests `fk_jump_test.go`,
`referencing_entries_test.go` (new; `TestBuildReferencingEntries` moved there),
`referencing_tables_list_test.go`, `results_table_test.go`.

Tests added

Quoting per dialect; hostile values (`\' OR 1=1 --`, `'; DROP TABLE ...`, NUL)
scan as exactly one string token with no semicolon or comment, in all six
dialects; a literal and an identifier from the quoting functions are one token
for every dialect; navigability; composite targets (incl. incomplete and
missing-schema cases); composite reverse entries; picker label.
Changed on purpose, because they pinned the old decision: two tests that said
composite keys are skipped, and the FK marker test that used the word `NULL`.

Tests actually executed

`go vet` and `go test -race` in scratch modules for `internal/sqlstmt` (the
quoting tests) and for `fk_jump*`, `referencing_entries*`. Passed. (The quoting
tests were first run after R5; writing them to the wrong folder had kept them
out of the scratch run, and running them found that ClickHouse needs the
backslash of an identifier doubled: fixed in `QuoteIdent`.)
**Not run:** the `ResultsTable` tests (`results_table_test.go`,
`referencing_tables_list_test.go`): type-checked only.

Known limitations

- PostgreSQL with `standard_conforming_strings = off` reads backslashes as
  escapes; not handled (the default is on).
- The filter is still text that the filter box shows and runs; parameter
  binding is R13.
- An empty string key is not followed (it would mark every empty cell).
- A composite key underlines each member cell by its own value only.

Remaining work

Try a composite key and a MySQL-style value in a real database (MySQL jump is
not offered by `IsForeignKeyJumpSupportedProvider`, so only the dialect-neutral
parts matter today).

## R5. Sorting: IMPLEMENTED

What was implemented

- Table pages (`J`/`K`, `-`/`=`): the ORDER BY is built by `orderByClause` with
  quoted names and the primary key after the sorted column. Before, it was
  `column DIRECTION` with the name as it was: a column called `order`, `Name`
  (PostgreSQL folds it), or with a space failed, and a name made to break out
  went straight into the query. Without the key, pages of a sort by a column
  with equal values could show a row twice and skip another.
- The default order of a page and of Export All (`GetPrimaryKeySort`, and the
  first column when there is no key) quotes the names and uses every column of
  the key, not only the first.
- Query results (in memory, `sortRowsByColumn`): the way to compare is decided
  once for the column. All plain decimals: exact, with no float (ids above 2^53
  are in the right order). All numbers in any other form: float. All dates or
  timestamps (ISO forms of PostgreSQL, MySQL, SQL Server, with a `T` or a space,
  fractions of a second, a zone as `Z`, `+02`, `+02:00`, `+0200` or ` +02:00`,
  all with a zone or all without): by the instant, so `10:00+02` is before
  `09:00Z`. Else text, byte by byte. Before, each pair chose, which is not an order: `"10" < "1a" <
  "9" < "10"`. `Inf`, `NaN` and hexadecimal were numbers before; they are text.
  The keys are made once, not on every comparison.
- NULL (by marker, not by the word) goes where the dialect's ORDER BY puts it:
  first when ascending for MySQL/SQLite/SQL Server/generic, last for PostgreSQL,
  always last for ClickHouse. EMPTY is `""`.
- A result that is still streaming is not sorted: the rows that come later would
  be out of order. The status says to wait. A query that was cancelled counts
  as finished (`editorQueryActive` checks the load generation, because Esc does
  not drop the run).
- `QuoteIdent` for ClickHouse doubles the backslash (found by a test).

Files changed

`components/sort_order.go` (new), `results_sort.go`, `results_table.go`
(`SetSortedBy`, `GetPrimaryKeySort`, the sort key handler, export default,
`editorQueryActive`); `internal/sqlstmt/quote.go`; tests `sort_order_test.go`
(new), `results_sort_test.go`, `internal/sqlstmt/quote_test.go`.

Tests added

Per-column kinds (mixed numbers and text, exact big integers, signs, `.5`,
exponents, `NaN`/`Inf`/hex as text, spaces); NULL placement for every dialect
and direction; the text `NULL` and marker lookalikes; EMPTY; short rows; the
rotation test (same sequence from every starting order); 200 random columns of
decimals checked against `math/big` Rat; `orderByClause` with keys, odd names,
and a hostile name that scans as names only; `keyOrderBy`.
The three existing tests call `sortRowsByColumn` with a dialect argument now;
their expectations are unchanged.

Tests actually executed

`go vet` and `go test -race` of the pure parts (`results_sort.go` without the
table method, `sort_order.go` and their tests) and of `internal/sqlstmt`.
Passed. **Not run:** `sortResults` and `SetSortedBy` themselves, and the
streaming guard (they need the whole `ResultsTable`).

Known limitations

- Text sorts by byte, not by the collation of the database: `B` before `a`.
- Dates are recognised by their text; with the column types of R8 they will be
  known. Other date formats, BC years, and times without a date are text.
- The cursor stays on the same row number after a sort, not on the same record.
- Sort by one column at a time; a second sort replaces the first.
- A primary key that is not loaded yet gives a sort without the tie-break.
- `ORDER BY a, key` can stop an index from giving the order for the sorted
  column on very large tables; the key is only added after the column.

Remaining work

Check in a terminal: sort of a table page, of a query result, and the message
while a query streams.

## R6. Memory budget: IMPLEMENTED

What was implemented

- `max_result_memory_mb` (default 128; `0` is the default and never "off";
  negative is a configuration error) bounds the memory of the rows of one
  interactive result, whatever `max_query_rows` is. Before, `max_query_rows = 0`
  left a result unbounded.
- `internal/resultbudget` estimates a row (text plus the slice and string
  headers) and says how many rows of a batch fit. The first row is always kept;
  after a row was refused no later row is taken.
- It is checked where batches arrive (`renderEditorQueryBatch`), so the drivers
  and the interface are unchanged and the fallback path for drivers without
  streaming is covered too. At the limit the handler returns `errResultBudget`;
  the stream stops through the normal consumer-error path (reader stopped,
  connection released), so cancellation and backpressure are as before.
- It is shown as a result, not an error: `N rows shown — result capped at X MB of
  memory (max_result_memory_mb); narrow the query or export it to get all rows`.
  The history records it as worked and the log marks `memory_budgeted`.
- ADR 0003 and the vocabulary (Result Budget) record the decision.

Files changed

`internal/resultbudget/*` (new), `models/models.go`, `app/config.go`,
`components/results_table.go`, `components/result_budget_status.go` (new);
tests `internal/resultbudget/resultbudget_test.go`, `models/result_memory_test.go`,
`app/config_test.go`, `components/result_budget_pipeline_test.go`.

Tests added

Row sizes; stop at the limit and never take a later row; batches; first row
always taken; exact fit; no limit; the config default, `0`, negative; loading a
config with and without the key; a pipeline test with a stream that never ends,
`max_query_rows = 0`, 1 MB, 300 KB rows: three rows shown, the fourth stops the
stream, the status text, the unlimited row cap passed to the driver.

Tests actually executed

`go vet` and `go test -race` for `internal/resultbudget` and for
`models.ResultMemoryBudget` (scratch). Passed. **Not run:** the pipeline test
(it needs the whole `components` package and a running tview application) and
the `app` config tests (type-checked only).

Known limitations

- The estimate counts the text and the headers; the table that draws the rows
  uses a few times more. 128 MB of text is a few hundred MB of process memory.
- A single huge cell is read whole before it can be counted; a cap on the size
  of one cell would need the driver to stop reading it.
- Only the rows of the editor are budgeted. A page of a table is bounded by the
  page size.

Remaining work

Try a large `SELECT *` with `max_query_rows = 0` in a terminal and check the
status and that `Esc` and sorting behave.

## R7. Documentation: IMPLEMENTED

What was implemented

- Broken README anchors fixed: `docs/performance.md` links to `README.md`
  sections that the rewritten README no longer had (`Result and network
  semantics`, `Application settings`, `Default Keybindings`). The sections exist
  again (the keys section was renamed; the other two were written).
- `docs/configuration.md` documents every option: application settings, result
  limits, the connection pool, `[[database]]`, the theme, and the environment
  variables. Written against the code: for example that a `[[database]]` in the
  local file *replaces* the global list (a comment in `app/config.go` said it
  was appended; it was corrected), that `${env:NAME}` is expanded, and what `0`
  does for each count and threshold option.
- `docs/adr/` has an index and ADRs 0001 (scanner), 0002 (cell markers), 0003
  (result budget). `CONTEXT.md` has the new words.
- `internal/doccheck` is a test that every link in the Markdown files points at
  a file and a heading that exist (it fails when the heading is renamed: checked
  on a copy).
- `docs/implementation-roadmap.md` is this file.

Tests actually executed

`internal/doccheck` on a copy of the docs (pass; and fails when a heading is
renamed). Not run in the repository itself.

- `models/config_docs_test.go` fails when an option of `AppConfig`,
  `Connection` or `Command` is not named in `docs/configuration.md`. (It found
  that `Commands` was missing from the first version.) Run in a scratch module:
  passed.

Known limitations

- The test checks that an option is named, not that what the file says about it
  is right.

## R8. Typed Result Set: Stage 1 IMPLEMENTED, Stage 2 BLOCKED

What was implemented (Stage 1: what the columns are)

- `internal/coltype`: one classifier of database types (kind, nullability,
  declared precision, scale, length), standard library only. It reads the
  words of a type name (`INT4`, `numeric(10,2)`, `Nullable(UUID)`, `datetime2`,
  `UNSIGNED BIGINT`), and what `database/sql` reports wins over the name.
- `PageResult.Columns`, `QueryBatch.ColumnInfo` and `QueryStreamResult.ColumnInfo`,
  all additive: no signature changed, nil means "the driver did not say".
  Filled by PostgreSQL, MySQL, SQLite, SQL Server and ClickHouse for table pages
  and by the shared stream for every driver's editor results. The types are read
  once before the first row, so streaming and cancellation are as they were.
  (SQL Server also used to call `ColumnTypes()` for every row; it is read once
  now.)
- The table keeps it (`ResultsTableState.columnInfo`) and only believes it for
  the header it was made for (`columnInfoFor`), so a result that replaced it, or
  a path that forgot to clear it, can never use stale types.
- Readers that use it: sorting (`sortRowsByKind`: a text column is ordered as
  text even when its values look like numbers; a number column as numbers; a
  date as an instant; unknown as before), the column sizer by position (a query,
  a join with two `id` columns), alignment (numbers to the right) and the JSON
  viewer (numbers and booleans of typed columns are JSON numbers and booleans;
  a JSON column may hold a scalar; `007` and `NaN` stay strings).
- The old parser of the sizer was moved, not copied: `parseColumnType` maps
  `coltype.Parse`, and its table of tests passes unchanged.
- ADR 0004 records both stages. It was written before Stage 2, as asked.

Files changed

`internal/coltype/*` (new), `drivers/{driver,query_stream,result_columns,
postgres,mysql,sqlite,mssqql,clickhouse}.go`, `components/{result_columns,
result_columns_table,column_sizing,column_sizing_table,results_sort,json_model,
json_tree,results_table}.go`, `docs/adr/0004-typed-result-set.md`, `CONTEXT.md`.

Tests added

`internal/coltype` (the whole table of type names of five databases, driver
sizes beat names, unbounded lengths, huge numbers, kind groups);
`drivers/column_info_test.go` (a fake `database/sql` driver that reports types:
the stream's result and every batch carry them, an empty result still has
columns, a driver that says nothing, closed rows);
`components/result_columns_test.go` (stale info is not believed, duplicate
names, alignment, sizer types, one classifier for both ways),
`components/results_sort_test.go` (declared text/number/date kinds, NaN falls
back to text), `components/json_model_test.go` (typed scalars; an exhaustive
check, 1.1 million strings, that `isJSONNumber` says what `encoding/json` says),
`components/result_columns_table_test.go` (alignment and sizing on a table, stale info).

Tests actually executed

`go vet` and `go test -race` for `internal/coltype`, `drivers/column_info_test.go`
against the real `query_stream.go` (a scratch module), and the pure `components`
tests including the unchanged sizer tests and the new sort and JSON tests. All
passed. **Not run:** `components/result_columns_table_test.go` (needs the full
package), anything that needs the real drivers (`go test ./drivers` as a whole),
`go test -race ./...`. The strict type check of the whole tree is clean.

Known limitations

- Right-aligned numbers and typed JSON are visible changes that were not looked at
  in a terminal.
- A numeric column that holds `NaN` or `Infinity` is ordered as text.
- Rows from the non-streaming fallback (`ExecuteQuery`) have names only.
- Stage 2 (a real NULL flag; retire `NULL&` and `EMPTY&`) is not started; ADR 0004
  has the four steps and the condition to start (step 1 needs a test per driver
  that tells `''` from NULL).
- The `Nullable` fact is carried but nothing reads it yet (R9 will).

Stage 2: BLOCKED, deliberately not started

ADR 0004 sets the condition: Stage 2 must not start before step 1 has a test on each driver that tells `''` from NULL, and every step needs the whole `go test -race ./...` on a machine that can build the repository. Neither can be met where this work was done: the `drivers` package (and the real database client libraries it imports) cannot be built or tested here, and there is no database to run a test against. Step 1 changes how every driver reads a value; making that change without compiling it, and without a test that a real server answers `''` and NULL differently, is how a silent data bug (an empty string saved as NULL, or the reverse) would be shipped. Writing the bitmap type without a driver that fills it would be dead code. So nothing of Stage 2 was written, and the markers `NULL&` and `EMPTY&` are unchanged.

What is ready for whoever can build the repository

- The reader seam is one place: `internal/cellmark` (`Decode`), used by every reader since R2; step 3 moves the readers one at a time.
- Step 1, per driver (PostgreSQL, MySQL/MariaDB, SQLite, SQL Server, ClickHouse): scan into `sql.RawBytes`/`any` and keep the null flag; add a test per driver that inserts `''` and NULL into a `text` column and checks that the two are different at the source (needs a live database, or a container in CI).
- Step 2: a per-row `[]uint64` bitmap next to the markers on a batch and a page, with a test that the two agree for every cell.
- Steps 3 and 4 as in ADR 0004. `DEFAULT&` stays.

Remaining work

Stage 2 steps 1 to 4 (see ADR 0004), on a machine that builds `drivers` and has a database for each driver.

## R9. Data Inspector: IMPLEMENTED

What was implemented

- `internal/inspector` (standard library plus `coltype` and `sqlstmt`; no
  tview): the model. `Field` (name, value, NULL flag, column type, primary
  key, foreign key), `State` (value, empty string, NULL: never the same),
  `Raw`, `Formatted` (indented JSON in the order written, numbers as written,
  never lossy), `Display`, `SQLLiteral` (per dialect, numbers only when the
  column is numeric and the text is a JSON number, `N'..'` for SQL Server, a
  value is always one string token), `Copy`; `Layout` (lines as offsets, so a
  value of megabytes costs a few numbers per line; wrapping by display width,
  CRLF, never cuts a character), `Find` (case folded, byte offsets of the
  original, bounded at 10 000 matches), `LineAt`; `JSONPath` and
  `PostgresPath`; `Inspector` (one row at a time from a `Source`, filter by field
  name, cursor kept on the same field by name and occurrence when the row
  changes, a virtual `Window`).
- One place builds the fields of a row (`components/inspector_fields*.go`): the
  JSON viewer reads them (`jsonRecordOf`), the sidebar takes its types from them
  (so a query result now has types in the titles), and the Inspector reads them.
  The JSON viewer's tree nodes know their parent, so a line has a path.
- `components/inspector_value.go`: the data of the value pane (modes raw, tree,
  wrap; search and steps; folds; the path of the line); `inspector_view.go`: the
  full-screen view. `I` opens it from the results; `Esc`, `I` close it. Keys are in
  the `inspector` keymap group, shown in the help and remappable like any other
  group; the README lists them.
- Stale Data: the view remembers the result it was made from
  (`ResultsTableState.resultSerial`) and closes on the next key if the rows were
  replaced, saying so; nothing is read from rows that are gone.
- `sqlstmt.StringLiteral` (the national literal of SQL Server) is now shared by
  the Foreign Key Jump and the Inspector; `coltype.IsJSONNumber` too.

Files changed

`internal/inspector/*` (new), `internal/coltype/number.go`,
`internal/sqlstmt/quote.go`, `commands/commands.go` (11 commands),
`app/keymap.go` (group and `I`), `components/{inspector_fields,inspector_fields_table,
inspector_value,inspector_view,inspector_open,inspector_binds,json_tree,json_model,
results_table,help_modal,fk_jump}.go`, `README.md`.

Tests added

`internal/inspector` (state of NULL and empty, formatting, SQL literals for six
dialects and an injection test that every literal is one string token, layout,
wrap, wide characters, search, bounds, JSON paths, row navigation, filter,
window, one row read at a time); `components/inspector_value_test.go`;
`components/inspector_fields_test.go` (types of columns, referenced-by); `components/inspector_view_test.go` (the real view on a simulation screen: draws
fields and value, moves, steps rows, filter and `Esc` order, search, copies,
tree paths, foreign key jump, a stale view closes, a 2000 column row, long text);
`components/json_tree_test.go` (paths).

Tests actually executed

All of the above with `-race` in scratch modules, including the view on a
`tcell` simulation screen against the real tview source and the real keymap.
All passed. **Not run:** with the real `ResultsTable` (`openInspector`,
`inspectorFieldsTable`, the sidebar change) and in a terminal.

Known limitations

- The preview viewer still builds its rows itself (it shows the raw value of a
  foreign key cell, which the shared fields do not).
- "Referenced by" is shown in the footer only when the table's referencing
  tables are already loaded (they load in the background after the table opens);
  a query result has none, because it has no table metadata.
- Row navigation is by rows of the loaded page or result.
- The Inspector is read only; editing is in the table and the sidebar.

## R10. Jump Trail: IMPLEMENTED

What was implemented

- `internal/jumptrail` (standard library only, generic over the place key and the
  position): the places a Foreign Key Jump went through and the one the person is
  at. `Jump`, `Back`, `Forward`, `Forget`. Rules: a jump adds the target after
  the current place and drops what was ahead; leaving a place saves its position,
  so coming back finds it; places that are gone are skipped and removed (and
  counted, so the status can say so); a tab is never two places in a row; the
  trail is bounded (64 places) and forgets the oldest; going somewhere without a
  jump (another tab, the tree) and then jumping or going back adds that place
  instead of rewriting the old ones.
- In Home: the trail is keyed by the `*Tab`, so nothing opens a tab when going
  back or forward and a jump into a tab that is already open is not a second
  place. `ShowTableWithFilterFrom(origin, ...)` records the jump (the old
  `ShowTableWithFilter` is kept and records nothing). The Foreign Key Jump and the
  reverse jump (the one from the Inspector goes through the first) use it.
  Closing a tab on purpose forgets it; a tab closed any other way is skipped.
- A place's position is `tablePosition`: row, column, first row on screen,
  sideways scroll and the serial of the result (`resultSerial`, from R8). Restoring
  puts the cursor back as far as the rows that are there allow: a row that is gone
  ends on the last row, a reloaded result is said to be reloaded, a result that
  is still loading is said to be, and a load that brought no rows leaves the
  cursor alone.
- Keys (table group, remappable as `JumpBack` and `JumpForward`): `Ctrl-O` back,
  `Tab` forward. Ctrl-I and Tab are the same key in a terminal, so the forward key
  is `Tab`. Both are ignored while text is typed (the editor, a filter field) and
  do nothing in the Inspector, which has its own keys. They are shown in the help.

Files changed

`internal/jumptrail/*` (new), `commands/commands.go`, `app/keymap.go`,
`components/{jump_trail,jump_trail_pure,jump_trail_table,home,results_table}.go`,
`README.md`, `CONTEXT.md` (term **Jump Trail**).

Tests added

`internal/jumptrail/trail_test.go` (empty trail; position kept and restored both
ways; chained jumps; a jump after going back drops the forward places; closed tabs
skipped on Back and on Forward; Forget joins neighbours; a tab is one place;
leaving the trail without a jump; the bound; Entries is a copy; 300 random runs of
80 operations checking that the trail stays within its limit, never repeats a tab
in a row, never goes to a closed tab and keeps its position in range);
`components/jump_trail_pure_test.go` (clamping to fewer rows and columns, header
only, negative values; applying a position to a real `tview.Table`; messages);
`components/jump_trail_home_test.go` (Home with three real tabs: back and forward
restore row, column, scroll and offset; chained jumps and no new tabs; closed
tabs; reloaded result; a jump from nothing is not recorded);
`app/keymap_jump_test.go` (keys, resolve, remapping, no key bound twice in the
table and inspector groups, every command named and described).

Tests actually executed

`internal/jumptrail`, `components/jump_trail_pure_test.go` (against the real tview)
and `app` keymap tests, all with `-race` in scratch modules: passed.
**Not run:** `components/jump_trail_home_test.go` (needs `ResultsTable`, which
cannot be built here: it only passed the strict type check), and the keys in a
terminal.

Known limitations

- The trail is in memory for the run: it is not saved, and it is per connection
  (per `Home`).
- When a result is reloaded while the person is away, the cursor goes to the same
  row number, not to the same row: the status says "loaded again".
- A position is restored on the rows that are loaded; if the target is still
  loading it is clamped and not re-applied when the rows arrive.
- `Ctrl-I` cannot be told from `Tab`.

## R11. ResultsTable decomposition: IMPLEMENTED

What was done

`components/results_table.go` went from 4693 to 531 lines. Nothing was rewritten:
the declarations were moved, one responsibility at a time, into files of the same
package, in the order the roadmap gave. The type, its state, the constructors, the
drawing of rows and the highlights stay in `results_table.go`.

| File | Responsibility |
| --- | --- |
| `results_export.go` | CSV export: modal, cancellable runs, writing the rows |
| `results_fk_jump.go` | the table side of the Foreign Key Jump and the markers |
| `results_keys.go` | what each key of the table group does; the previews |
| `results_filter_sort.go` | the WHERE filter, the search, the sorted column |
| `results_query.go` | editor queries: runs, batches, memory budget, history |
| `results_load.go` | loading the page of a table, cancellation, metadata |
| `results_selection.go` | cell ranges and marked rows |
| `results_pending.go` | edited, inserted, duplicated, deleted rows |
| `results_sql_actions.go` | UPDATE and DELETE queries in a new tab |
| `results_state.go` | records, metadata, names and flags: getters and setters |
| `results_sidebar.go` | the sidebar |
| `results_editor_schema.go` | the schema the editor completes from |

How it was checked that nothing changed

- A script moved the declarations by name (parsed with `go/parser`, so a doc
  comment travels with its declaration). Afterwards every one of the 195
  declarations of the original file was compared, byte for byte, with the one in
  the new files: 195 found, none missing, none twice, **0 changed**.
- The imports of each file are the ones it uses; the type check of every package
  (including tests) is clean.
- `TestResultsTableFileStaysSmall` fails when `results_table.go` grows past 650
  lines, so new code goes to the file of its responsibility.

Files changed

`components/results_table.go` and the twelve new `components/results_*.go` files
above; `components/results_table_size_test.go` (new).

Tests executed

The size guard (passed, on the real file), the byte comparison (passed) and the
type check of all packages. **Not run:** the existing tests of `components` that
need the real `ResultsTable` (they cannot be built here); since no declaration
changed, they are expected to pass, but that has not been seen.

Known limitations

- `results_query.go` (706 lines) and `results_export.go` (563 lines) are still
  large; they could be split further (the editor query run from the streaming of
  batches, the modal from the writing) in a later step.
- The `ResultsTableState` struct still holds the state of every responsibility
  in one place; moving the fields next to their methods changes more than text and
  was left out on purpose.
- Earlier in this session, the type check of the packages `components`, `app` and
  others was run on the wrong directory (the root), so the "clean" results of R9
  and R10 before this point checked less than was said. It was run again on every
  package after R10 and found one real error in a test (a helper that only
  existed in a scratch module), which was fixed (the Inspector now has a `write`
  field for the clipboard).

## R12. Query plan visualization: IMPLEMENTED (PostgreSQL)

What was implemented

- `internal/plan` (standard library only): a dialect-neutral `Plan` / `Node` model
  (operation, relation, index, estimated and actual rows, loops, startup and total
  time, cost, buffers, filters, rows removed, workers, sort and hash details) and
  `ParsePostgres`, which reads the `EXPLAIN (FORMAT JSON)` document (a one
  element array, a bare object, or the text of a result cell). It is bounded:
  32 MiB, depth 400, 200 000 nodes, numbers clamped to ±1e15, so a hostile or
  absurd plan cannot hang or overflow it. `ParserFor(provider)` is the place where
  another dialect plugs in; only PostgreSQL is there.
- `Analyze`: the time of a step itself (its total minus its children, times its
  loops, divided by the workers under a Gather), the share of the whole, and the
  flags `Hottest`, `Hot` (share of 25% or more), `SeqScan`, `Index`, `Under` /
  `Over` (estimate off by 10× or more; an overestimate below a `Limit` is not
  reported, because a limit stops early), `Wasted` (a scan that removed 1000 rows
  and 10× more than it kept), `Spill` (sort or hash on disk) and `Loops` (1000 or
  more). A plan that was not run has no times: the cost is used as the basis and
  the tree says so. All thresholds are in `plan.Options`.
- `Compare(previous, current)`: execution, planning and cost change, and per step
  the time and rows delta, matched by operation, relation and index, in order;
  steps only in one of the two are reported as added or removed; plans of a
  different basis (one run, one not) are compared on cost and say so.
- The view (`PlanView`, key group `plan`, `[keymap.plan]` in the config): a tree
  with the prefixes of a tree, the time, the share and the marks, and a details
  pane for the step under the cursor with the reason of each mark written out.
  `j k g G` move, `c`/`Enter` fold (a fold hides the steps below, and `n` opens it
  when the next problem is inside), `n N` go to the next and previous step with a
  mark, `d` compares with the previous plan of the same query, `y` copies the plan
  as text, `Y` the step. Nothing in it can change the database.
- Opening it, `P` in the table group: a result that is a JSON plan opens at once
  (`p` and `Ctrl-V` on such a result open it too); the result of an editor query
  (PostgreSQL only) opens a new editor tab that runs
  `EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) <query>` for a reading statement, and
  `EXPLAIN (FORMAT JSON) <query>` for one that writes, which is never run (decided
  with the shared tokenizer, `statementReads`, also used by `Ctrl-A`). The tree
  opens when that query finishes (`openPlanWhenReady`, `maybeOpenPlan`). Other
  dialects are told that the plan tree is not available for them.
- The previous plan of a query is kept in `planMemory` on `Home` (the last 24
  queries, keyed by the query text with its whitespace normalised), so a second
  run is compared with the first.
- Help: the table hint line has a `Plan` entry, the help modal has a "Plan"
  group, and every command is named and described.

Key. The first choice was `E`; the keymap test found it is already Export CSV in
the table group, so the key is `P` (`p` is the preview and was left alone).

Files changed

`internal/plan/*` (new), `commands/commands.go` (`OpenPlan`, `PlanFold`,
`PlanCompare`, `PlanCopyNode`), `app/keymap.go` (`PlanGroup`, `P` in the table
group), `components/{plan_json,plan_nav,plan_view,plan_open}.go` (new),
`components/{plan_text,help_modal,help_status,results_keys,results_query,
results_table,home}.go`, `README.md`, `CONTEXT.md` (term **Plan tree**).

Tests added

`internal/plan/plan_test.go` and `compare_test.go`: what the parser reads from a
plan (tree, relations, indexes); the time of each step alone; the flags of a join;
the reasons written in words; parallel steps measured by the wall clock; a step
that never ran; no overestimate below a `Limit`; spills and loops; a plan that was
not run (costs, no times); summary and text; rows of the tree and folding;
formatting; what is not a plan is refused; every prefix of a plan is refused
without panicking; a plan too deep or too large; absurd numbers; the choice of
parser; analysing again with other limits; comparing a faster plan, a plan with
itself, a plan that was run with one that was not, fewer than two plans, and
different roots. `components/plan_json_test.go` (`explainJSONQuery`, never
`ANALYZE` for a statement that writes, a plan in a cell, the key ignores white
space, the plan before the latest, the oldest query forgotten), `plan_nav_test.go`
(starts on the slowest step, moves stay inside, fold, `n` reveals a hidden step
and goes round, a plan with none, the window follows), `plan_view_test.go` on a
tcell simulation screen (tree and details drawn, moves, fold and finding what
needs a look, copies through the `write` seam, compare with and without a previous
plan, `Esc` and the opening key close, a plan that was not run, a tiny window, a
very large plan draws only what is shown), `plan_text_test.go` (`statementReads`
through `TestExplainQuery`), `app/keymap_jump_test.go` (no key bound twice in the
plan group, every command named and described).

Tests actually executed

With `-race`, in scratch modules: all of `internal/plan`; the plan tests of
`components` (the files above, with the real tview and tcell, on a simulation
screen); the `app` keymap tests; the strict type check of every package
directory. **Not run:** `plan_open.go` (`openPlanTree`, `showPlan`,
`maybeOpenPlan`) and the hooks in `results_keys.go` and `results_query.go`: they
need the real `ResultsTable` and `Home`, which only passed the type check here.
The key in a terminal and a real `EXPLAIN` against PostgreSQL were not tried.

Known limitations

- PostgreSQL only. The model is shared, and `ParserFor` is where MySQL, SQLite
  and others go; nothing parses their formats yet.
- The details pane does not scroll; a step with a long filter is cut, and `Y`
  copies all of it.
- Steps are matched by operation, relation and index, in order; a plan that
  changed shape a lot shows many adds and removes rather than a guess.
- Only the plan before this one is compared, and it lives in memory for the run.
- The parallel time is an approximation (the divisor is the worker count plus the
  leader), as PostgreSQL itself reports per-worker averages.
- `EXPLAIN ANALYZE` of a reading statement does run it. A function that writes,
  called from a `SELECT`, would write; the same holds for `Ctrl-A`.

## R13. SQL parameter binding: IMPLEMENTED

What was implemented

- `internal/params` (standard library and `internal/sqlstmt` only):
  - `Find(dialect, sql)` reads the parameters with the shared scanner, so strings,
    quoted names, comments and dollar-quoted bodies are never searched. What a
    parameter is depends on the dialect: PostgreSQL `$n` (a `?` is a `jsonb`
    operator, `:x` a slice); MySQL and ClickHouse `?` and `:name` (not `?1`, not
    `{x:Type}`); SQLite `?`, `?N`, `:name`, `@name`, `$name`; SQL Server `@name` (not
    `@@name`, not `name@host`, nothing in a text that has `DECLARE` or `SET @x`).
    A bare `?` is numbered the way SQLite numbers it. Each statement of a text is
    judged by its first word: `CREATE`, `ALTER`, `DROP`, `TRUNCATE`, `GRANT`,
    `REVOKE`, `COMMENT`, `RENAME` (and `EXEC`/`EXECUTE` on SQL Server) have no
    parameters. An unknown dialect has none.
  - `Value{Kind, Text}` and `Convert()`: `auto` (a canonical integer becomes
    `int64`; `007`, `+5`, `-0`, `1.5` and 19-digit numbers stay text, so codes are
    never changed), `text`, `integer`, `float` (no NaN or infinity), `decimal`
    (checked, sent as typed), `boolean`, `timestamp` (checked, sent as typed: no
    time zone is applied), `json` (checked), `null`. A value over 1 MiB is
    refused.
  - `Bind(sql, found, values, format)` rewrites the statement into the
    placeholders of the driver (`Driver.FormatPlaceholder`): numbered ones
    (`$1`, `@p1`) get each parameter once, renumbered from 1 in the order of first
    use (so `$3` alone is `$1`), and `?` gets an argument for each use. The new
    text is built from the text around the parameters and the placeholders only. A
    missing value or one that does not fit is an error that names the parameter.
  - `Form`: the model of the prompt (rows, active row, `CycleKind`, `ToggleNull`,
    validation as it is typed, `FirstInvalid`).
  - `Store`: the values of saved queries in a JSON file (0600 in a 0700
    directory, replaced atomically, at most 500 queries, 64 values of 4 KB each;
    an entry that is wrong is dropped on reading, the rest is kept).
- Drivers: `drivers.BoundQueryStreamer` (`StreamBoundQuery`) and
  `drivers.BoundStatementExecutor` (`ExecuteBoundDMLStatement`), optional
  interfaces implemented by the five drivers, with `SupportsParameters`. The
  existing `StreamQuery`, `ExecuteDMLStatement` and `Driver` interface are
  unchanged and call the new ones with no arguments. The arguments go to
  `database/sql` (`QueryContext(ctx, query, args...)`); no value is formatted
  into a query.
- The editor: `ParamsView` (a popup, key group `params`, `[keymap.params]`) shows
  a line for each parameter with its type and value; `Enter` runs only when every
  value fits, `Esc` runs nothing. The case of the editor query event was split into
  `refusedByReadOnly` (checked before the prompt is shown), `askForParameters`
  and `dispatchEditorQuery` (the old body, moved), in
  `components/results_editor_run.go` and `params_run.go`; the run carries
  `bound`, `sql` and `args`. The history, `lastEditorQuery`, the plan and the
  `Ctrl-A` analysis keep the text as written (placeholders), so running them again
  asks again.
- Memory: values typed for a query are kept for the session in `Home.typedValues`
  (100 queries). When the query is a saved query, or a statement of one, they are
  also kept in `saved_queries/<connection>.params.json`. A query that is not saved
  is never written to disk.
- Export All is not offered for a query with parameters (it would run the query
  again without the values), and says why.
- `query_parameters = false` in `[application]` turns it off.

Files changed

`internal/params/*` (new), `drivers/{bound.go (new),query_stream.go,postgres.go,
mysql.go,mssqql.go,sqlite.go,clickhouse.go}`, `commands/commands.go`
(`ParamNext`, `ParamPrev`, `ParamKind`, `ParamNull`, `ParamRun`), `app/keymap.go`
(`ParamsGroup`), `models/models.go` and `app/config.go` (`QueryParameters`),
`components/{params_view,params_run,params_memory,results_editor_run}.go` (new),
`components/{results_query,results_export,home,help_modal}.go`, `README.md`,
`docs/configuration.md`, `.lazysql.example.toml`, `CONTEXT.md` (term **Query
parameter**).

Tests added

`internal/params`: `find_test.go` (a table of 37 cases over the five dialects,
strings, comments, dollar quotes, quoted names, `jsonb` operators, casts, slices,
`@@`, `DECLARE`, `EXEC`, DDL, later statements; every prefix of a statement
without a panic and with places in range; 20 001 parameters), `value_test.go`
(every kind, valid and not; the traps of `auto`; the size limit; names),
`bind_test.go` (renumbering, one argument per use or per parameter, text around
the places untouched, **hostile values never reach the SQL** in four dialects,
errors name the parameter, wrong places refused, 400 random statements),
`form_test.go`, `store_test.go` (round trip, modes, entries dropped, files that
are not one, limits, concurrency). `components/params_view_test.go` (simulation
screen: drawing, typing and running, moving, a value that does not fit blocks the
run and says why, NULL, `Esc`, starting from remembered values, 40 values scroll,
paste is one line, tiny windows, focus follows the active value),
`params_memory_test.go` (identity, copies, the limit, concurrency, matching a saved
query or one of its statements, the case matters), `drivers/bound_args_test.go`
(a recording `database/sql` driver: no arguments unless given, the arguments reach
the driver and the query text is untouched), `app/keymap_jump_test.go` (the params
group: no key twice, named and described, resolved, no letter bound),
`app/config_params_test.go`.

Tests actually executed

With `-race` in scratch modules: all of `internal/params`; the params view and
memory tests in `components`; the `app` keymap tests; `drivers/bound_args_test.go`
against a copy of `query_stream.go`, `editor_connection.go` and `result_columns.go`;
the strict type check of every package directory (it includes the five drivers
and the edited `results_query.go`, `results_export.go` and `home.go`).
**Not run:** the `drivers` package as a whole and any real database (the five
`...Bound...` methods were type-checked, and what they pass on was tested in the
recording driver, but no PostgreSQL, MySQL, SQL Server, SQLite or ClickHouse
received a query); `app/config_params_test.go` (needs the TOML library);
`askForParameters`, `showParamsPrompt`, `runWithValues` and `dispatchEditorQuery`
(they need the real `ResultsTable`); the keys in a terminal.

Known limitations

- PostgreSQL sends a query with values as one statement, so a selection of
  several statements with parameters fails there; run them one at a time.
- A value with no type to take from the query (`SELECT $1`) needs a cast in
  PostgreSQL; the error is the database's.
- The `Auto` and `Text` kinds send a string to the database, which converts it by
  the context; `timestamp` and `decimal` also go as text, so the database does the
  conversion (and the time zone) by its own rules.
- ClickHouse server-side `{name:Type}` parameters are not asked for (they are
  not bound by this program), and its ternary `a ? b : c` is read as a
  parameter (`query_parameters = false` sends such a query as it is).
- SQL Server texts that declare or set variables are sent as they are; which `@x`
  are values cannot be told there.
- A parameter inside an object definition (a function body in a quoted string) is
  not seen, by design.
- Values of saved queries stay in their file when the saved query is deleted or
  renamed; they are only used when a query with the same text is found again.
- Export All, and anything else that runs the query again, is off for a query
  with parameters.

## R14. Result comparison: IMPLEMENTED

What was implemented

- `internal/resultdiff` (standard library, `internal/resultbudget`; no tview):
  - `Snapshot` (deep copy of a result: columns, rows with their NULL and empty
    markers, the primary key when known, `Partial`, an estimate of its bytes)
    and `History`: a per-tab list with `Limits{PerTab, Bytes}` (5 and 32 MB by
    default). Adding drops the oldest until it fits; a snapshot larger than the
    byte limit by itself is refused (`TooLargeError`, which names
    `snapshot_memory_mb`) and nothing is dropped for it. IDs count up and are not
    reused; `SetLimits`, `Get`, `List` (newest first), `Remove`.
  - `Compare(snapshot, records, Options{Key, Prefer, MaxRows})`: columns are
    paired by name; the key is the columns that were chosen, else `Prefer` (the
    primary key) when both results have all of it, else none (whole rows). Rows
    with a NULL in the key and all rows without a key are compared as whole rows;
    a key that more than one row has is matched by whole rows and the leftovers
    are marked `Ambiguous` and listed in `Duplicates`; a chosen key that is not in
    both results is a `KeyMissingError`; no common column is `ErrNoCommon`; over
    400 000 rows together is `ErrTooLarge`. The order of the result is
    deterministic. `Entries`, `Row`, `Old`, `Text` give the view and the
    clipboard what they need.
- `components`: `DiffView` (popup, key group `diff`, `[keymap.diff]`): the changed
  rows with `+`, `-`, `~` (and `?` for a key that is not unique), cells that
  changed in reverse video, what a changed cell was in the line below, the rows of
  the snapshot (`Tab`), older and newer snapshots (`[` `]`), the key chooser (`K`),
  restore (`r`), drop (`x`), copy (`y`), sideways scrolling. A comparison of more
  than 20 000 rows runs on a goroutine and the view says "Comparing…" meanwhile;
  only the last comparison is applied. Notes (partial results, duplicate and NULL
  keys, columns in one result only) are wrapped over up to three lines.
  `snapshotStore` on `Home` keeps a history for each tab and drops it when the tab
  closes (`forgetTab`). `m` and `M` in the table keys (`takeSnapshot`,
  `openComparison`); a result that is still loading is not kept or compared.
  `restoreSnapshot` puts a snapshot back in an editor tab: the status says it is a
  snapshot kept at a time, `lastEditorQueryReplaySafe` is false (so Export All,
  which would run the query again, is not offered) and a snapshot taken of it
  keeps the original time.
- Config: `snapshots_per_tab`, `snapshot_memory_mb` in `[application]`
  (`models.AppConfig.SnapshotLimits`; negative values are refused at load, zero is
  the default).
- The exception to the Stale Data rule is written in `CONTEXT.md` (term
  **Snapshot** and the Stale Data entry).
- `Theme` was not changed: the colors that mean pending edits are not reused for
  differences, so changed cells use reverse video, added rows the string color
  and removed rows the error color.

Files changed

`internal/resultdiff/*` (new), `commands/commands.go` (`SnapshotTake`,
`SnapshotCompare`, `DiffKey`, `DiffMode`, `DiffOlder`, `DiffNewer`,
`DiffRestore`, `DiffDrop`, `DiffPick`, `DiffApply`), `app/keymap.go`
(`DiffGroup`, `m`, `M`), `models/models.go`, `app/config.go`,
`components/{diff_view,diff_nav,snapshot_store,snapshot_open,snapshot_text}.go`
(new), `components/{results_table,results_query,results_editor_run,results_keys,
home,jump_trail,help_modal,help_status}.go`, `README.md`,
`docs/configuration.md`, `.lazysql.example.toml`, `CONTEXT.md`.

Tests added

`internal/resultdiff`: `compare_test.go` (primary key diff, no change, NULL versus
empty text, no key, chosen key wins and an incomplete primary key is not used,
key missing, duplicate keys, NULL keys, columns in one result only, same-named
columns, key collisions, short rows, too many rows, a two-column key, and 300
random pairs where applying the diff to the snapshot gives the new result and the
answer is the same every time), `snapshot_test.go` (copies, the per-tab limit, the
byte limit, a snapshot too large for the limit, `SetLimits`, `Remove`, the books
stay right over 200 operations), `entries_test.go`. `components`:
`diff_view_test.go` (added, removed and changed rows and their details, no
difference, the rows of the snapshot, sideways scroll, the key chooser, `Esc` and
`M`, older and newer snapshots, drop, restore where it is and is not possible,
copy as text without markers, the warnings, the errors, tiny windows and very long
texts, cell text, clipping, `ago`, wrapping, the store), `diff_nav_test.go`.
`models/snapshot_limits_test.go`. `app/keymap_jump_test.go` (the group has no key
twice and every command is named and described; `m`, `M` and the keys of the view
resolve; `K` in the table does not open the chooser).

Tests actually executed

With `-race` in scratch modules: all of `internal/resultdiff`; the view, cursor
and store tests in `components` (real tview and tcell simulation screen); the `app`
keymap tests; the `models` limits test; the strict type check of every package
directory (it includes `snapshot_open.go` and the edits in `results_*.go`).
**Not run:** `takeSnapshot`, `openComparison` and `restoreSnapshot` (they need
the real `ResultsTable`), the new case in `results_keys.go`, the comparison on a
goroutine for results over 20 000 rows (it needs a running application), the
config check at load (`app/config.go` needs the TOML library), the whole
`components` package in the real repository, a real terminal.

Known limitations

- A snapshot is a copy of the rows on the screen: for a table that is the page,
  sort and filter shown, and pending edits are not in it. Nothing is read again
  from the database, and no snapshot is written to disk.
- Cells are compared as the text the table holds; `1` and `1.0` differ, and a
  result sorted differently is the same result (rows are matched by key, or as
  a multiset when there is none).
- Without a key a changed row shows as a removed row and an added row.
- The comparison holds on to the rows of the two results while the view is
  open.
- Restore is for the results of the editor; a table is always the database's.
- Taken is when the snapshot was kept, not when the query ran.

## R15. Schema change awareness: IMPLEMENTED

What was implemented

- Detection costs no query. The rows of a page of a table come from `SELECT *`
  in all five drivers, so the header of the page (and the column types the driver
  reports with it) is the table as it is now; the cache of the columns
  (`MetadataColumns`) is the table as it was when it was read. They are set against
  each other every time either one arrives.
- `internal/schemadrift` (standard library and `internal/coltype`): `Columns`
  reads the cached description of any of the five drivers by the names of its
  header (`column_name`/`Field`/`name`, `data_type`/`Type`/`type`) and says false for
  a header it does not know; `Compare` gives `Drift{Added, Removed, Changed}`.
  Columns are paired by name; the order is not a change. A type changed only when
  both sides parse to a known kind and the kinds differ (`varchar` and `text`
  count as one). With no cached columns, or no columns in the rows, it says nothing.
- `components/schema_watch.go` keeps the two descriptions each with the table it
  is of (`database`, `table`), and compares them only when they are of the same
  table, so opening another table in the same tab cannot compare the two.
  `schema_drift.go` calls it when a page arrives (`fetchRecords`) and when the
  columns arrive (`applyMetadataResultValue`), on the goroutine of the screen.
  Editor results never take part (`table.Editor != nil`).
- The notification: the bar at the bottom says `schema changed +1 -1 ~1 · R` for
  as long as it is so, and the status line names the columns once when it is new.
  Nothing is modal and nothing is queried.
- The refresh: `R` on the records of a table whose schema is known to have
  changed calls `RefreshSchema` (invalidates the columns, keys, constraints,
  indexes and referencing tables of the table in the cache, and reads the page; the
  old description stays until the new one arrives). Otherwise `R` does what it did.
  `R` on the Columns tab reads only the columns, as before, and clears the note when
  the columns agree again.

Files changed

`internal/schemadrift/*` (new), `components/{schema_watch,schema_drift}.go` (new),
`components/{results_table,results_load,table_metadata,row_count,status_home}.go`,
`app/keymap.go` (description of `R`), `README.md`, `CONTEXT.md` (term **Schema
drift**).

Tests added

`internal/schemadrift/drift_test.go` (the descriptions of the five drivers, a
header that is not known, added/removed/changed, 22 spellings of the same type
that are not a change, six real changes of kind, no cached columns, order,
repeated names, the shortened text). `components/schema_watch_test.go` (a column
came and then the cache was read again; two tables are never compared;
a description that is empty or of another shape; no types from the driver;
the text of the bar).

Tests actually executed

With `-race` in scratch modules: all of `internal/schemadrift` and the
`schemaWatch` tests; the strict type check of every package directory (it includes
the edited `results_load.go`, `table_metadata.go`, `row_count.go`, `status_home.go`).
**Not run:** the hooks themselves (`noteLiveColumns`, `noteCachedColumns`,
`RefreshSchema`, the `R` path) and the existing `refresh_test.go`,
`refresh_cache_test.go` and `performance_contract_test.go`, which need the real
`ResultsTable`; any real database (so the claim that the five drivers' headers are
the ones listed was made from reading their queries); a terminal.

Known limitations

- Drift is only seen when a page of the table is read or its columns are
  loaded; a table left open on the screen is not polled, by design (no needless
  queries).
- Only the columns are compared: a changed primary key, foreign key or index is
  not seen until the schema is read again. Types are compared by kind, so
  `varchar(20)` made `varchar(50)`, or `integer` made `bigint`, is not reported.
- A renamed column is a removed and an added one.
- The tree's own cache and the completion of the editor are not read again by
  this `R`.
- A view is treated like a table when the database lists its columns; when it does
  not (a materialized view in PostgreSQL), nothing is compared.

## R16. Transaction Workspace: IMPLEMENTED

What was implemented

- `internal/sqlstmt/classify.go`: one classifier of statements on the shared
  scanner (`Classify`, `ClassifyAll`): read, insert, update, delete, merge, schema,
  other, and the transaction statements (begin, commit, rollback, rollback to,
  savepoint, release), per dialect. It sees through comments, a CTE with a
  data-changing step, `EXPLAIN ANALYZE` of one, `SELECT ... INTO`, `BEGIN` forms
  (`START TRANSACTION`, `BEGIN TRAN`, `BEGIN WORK`) and `END` as a commit only
  where it is one. R18 reuses it.
- `internal/txn`: the model (state, log, idle, `Decide`), no I/O.
- `drivers/transaction.go`: `Transaction` on a pinned `*sql.Conn`, begun with a
  lifetime of its own; `TransactionBeginner`; `TransactionSupport` (the reason when
  a driver is not offered it); `IsConnectionLost`. PostgreSQL, MySQL and SQL Server
  implement it. SQLite (single connection) and ClickHouse do not; the panel says so.
- `components/tx_workspace.go`: the workspace (one mutex, no call-outs under it:
  begin, commit, rollback, record, abandon, an idle ticker that only redraws);
  `tx_plan.go` (what to do with a statement: pure); `tx_table.go` (the table's
  side: routing, the pinned run, messages, closing); `tx_view.go` (the `F6` panel);
  `tx_guard.go` (asking before a tab is closed or the program left).
- The editor: `BEGIN`/`COMMIT`/`ROLLBACK` are the workspace's, other statements run
  on the pinned connection (`editorStreamer`, `executeEditorStatement`), every one
  is logged, a failed statement fails the transaction where the database does,
  a lost connection ends it with a message, a MySQL statement that commits ends it
  with a message, a schema change inside one rebuilds the tree at commit.
- Shown: a `◆ TX open · N statements` chip first on the bar (red when failed or
  idle), a `◆` on the tab, the panel; `transaction_idle_warning_seconds`.
- Keys: `F6` (`HomeGroup`, works in the editor), `[keymap.tx]`: `b c r j k g G y`,
  `Esc`/`F6` close. Commit and roll back in the panel need the key twice. Help
  title "Transaction"; the editor's key hints list it.
- ADR `docs/adr/0005-transaction-workspace.md`; README "Transactions in the
  editor"; `CONTEXT.md` term **Transaction Workspace**; `docs/configuration.md`.

Files changed

`internal/sqlstmt/classify.go`, `internal/txn/*`, `drivers/{transaction,
transaction_assert}.go`, `drivers/{postgres,mysql,mssqql}.go` (two methods each),
`components/{tx_workspace,tx_plan,tx_table,tx_view,tx_guard}.go` (new),
`components/{results_table,results_query,results_editor_run,tab_badge,status_home,
home,jump_trail,help_status,focus_guard,help_modal}.go`, `commands/commands.go`,
`app/keymap.go`, `app/config.go`, `models/models.go`, `README.md`, `CONTEXT.md`,
`docs/configuration.md`, `.lazysql.example.toml`.

Tests added

`internal/sqlstmt/classify_test.go`; `internal/txn/session_test.go`;
`drivers/transaction_test.go` (a fake `database/sql` driver: the statements are on
one connection, commit and rollback happen once, canceling a statement does not end
the transaction, a pool of one is refused, connection loss);
`components/tx_workspace_test.go` (begin/run/commit, rollback and abandon, a failed
statement in PostgreSQL, a canceled one, a lost connection, MySQL's implicit commit,
a begin that fails, refusing while busy, eight goroutines, the idle ticker);
`components/tx_view_test.go` (the panel: states, log and cursor, the second press,
notes, ended, not offered, copy, close, tiny window, 100 statements; `planRoute`
over the three states and the dialects' spellings; `pickTransaction`; texts; the
tab mark); `app/keymap_jump_test.go` (the group, F6 not shadowed);
`models/snapshot_limits_test.go` (the idle setting).

Tests actually executed

With `-race` in scratch modules: all of `internal/sqlstmt`, `internal/txn`,
`drivers` (the fake-driver tests), the workspace and panel tests in `components`
(with the rest of the scratch components suite), `app` keymap tests, `models`
including the test that every option is in `docs/configuration.md`, and the docs
link test; the strict type
check of every package directory, which includes the edited `results_query.go`,
`results_editor_run.go`, `home.go`, `status_home.go`, `jump_trail.go`.
**Not run:** the table's side (`routeThroughTransaction`, `beginTransaction`,
`endTransaction`, the pinned run through `dispatchEditorQuery`, `announceTransaction`),
the close and quit questions, and the status chip, all of which need the real
`ResultsTable` and `Home`; the existing `components` and `drivers` suites as a whole;
the `app/config_*` tests (the TOML library is not available here); any real
PostgreSQL, MySQL or SQL Server (the drivers' `BeginTransaction` methods were type
checked and the pinning was tested against a fake driver only); a terminal.

Update, from the whole-repository run (see "Found by the whole-repository run"): the
table-side tests of this item (`routeThroughTransaction`, `beginTransaction`, the pinned run, the close and quit questions and the chip) were then built and run with the real
`ResultsTable` and `Home` under `-race`, and pass. They are not yet run with the
real third-party modules, a real database or a real terminal.

Known limitations

- Other tabs, the tree and the tables opened from it use other connections and do
  not see what the transaction changed until it is committed. After a commit they
  are not reloaded by themselves (`R`).
- Only the SQL editor has a transaction, one per tab.
- On MySQL a canceled statement can close the connection, which ends the
  transaction as a lost connection.
- `BEGIN` with options is refused; `SET TRANSACTION` first does the same.
- A transaction holds one connection of the pool; with `max_open_connections = 1`
  it is not offered.
- A tab or program that is closed some other way than the keys (a signal) leaves
  the rollback to the database when the connection drops.
- The idle warning is visual only; nothing is rolled back on a timer.
- The table-editor's own pending changes (`Ctrl-S`) do not go through the
  workspace.

## R17. Recent and favorite database objects: IMPLEMENTED

What was implemented

- `internal/objnav` (no tview, no database): `Object` (database, schema, name,
  view; the key does not include the kind), `Match` (fuzzy: characters in order,
  words AND, smart case, bonuses for the start, word boundaries, camel case and
  runs, gap penalties, positions for highlighting, O(m·n)), `Store` (JSON per
  connection, atomic write, 0600, tolerant load, 1000 entries and 200 favorites),
  `Rank` (favorites, recent, frequent, all; matches when typing; dropped objects
  marked missing only for a database that is known to be loaded), `Rows` (headings
  and stepping).
- `components/object_palette.go`: the `F3` popup on the main pages (a search
  field, the list with highlighted matches, the pin mark, the count and age, a
  status line). `object_collect.go`: the objects from the tree, closed nodes
  included, deduplicated. `object_open.go`: the store of the connection, counting
  (`showTable`, foreign key jumps), opening a table through the tree selection as
  before and a view or `Ctrl-L` through `openQueryTab`.
- Keys: `F3` (`HomeGroup`), `[keymap.objects]`: `Enter`, `Ctrl-L`, `Ctrl-F`,
  `Ctrl-X`, `Down`/`Ctrl-N`/`Tab`, `Up`/`Ctrl-P`/`Backtab`, `PgDn`, `PgUp`, `F3`.
  Printable keys are never bound so the field gets them. Help title "Object
  palette"; hints "Go to" in the tree and "Go to table" in the editor.
- README "Going to a table by name"; `CONTEXT.md` term **Object palette**.
  No new setting.

Files changed

`internal/objnav/*` (new), `components/{object_palette,object_collect,object_open}.go`
(new), `components/{home,help_status,help_modal,focus_guard}.go`,
`commands/commands.go`, `app/keymap.go`, `README.md`, `CONTEXT.md`.

Tests added

`internal/objnav/{fuzzy,rank,list,store}_test.go` (matching and ranking cases,
a benchmark, persistence, limits, damaged file); `components/object_palette_test.go`
(groups and headings, typing, empty result, favorites first, moving over
headings, Enter and Ctrl-L, closing, pin and unpin with a failing store, forget,
a dropped object not opened, a database not loaded not called gone, empty
schema, 300 objects scrolling, a tiny window, `collectObjects`);
`app/keymap_jump_test.go` (the group, no printable key, F3 not shadowed).

Tests actually executed

With `-race` in scratch modules: all of `internal/objnav`, the palette tests and
the rest of the scratch `components` suite, the `app` keymap tests, `go vet` of
the scratch module, and the strict type check of every package directory (which
includes `object_open.go`, `home.go`, `help_status.go`).
**Not run:** `showObjects`, `openObject`, `treeObjects`, `noteObjectOpened` and the
`home.go` wiring (they need the real `Home` and tree); the existing `components`
suite as a whole; any real database or terminal.

Update, from the whole-repository run (see "Found by the whole-repository run"): the
table-side tests of this item (`showObjects`, `openObject`, `treeObjects` and `noteObjectOpened`) were then built and run with the real
`ResultsTable` and `Home` under `-race`, and pass. They are not yet run with the
real third-party modules, a real database or a real terminal.

Known limitations

- Tables and views only; functions and procedures are not listed.
- Objects are known only once the tree has loaded their database. Nothing is
  called missing for a database that has not been read.
- A view opens a `SELECT * FROM` tab, not its definition (the tree shows that).
- A rename is a missing object plus a new one; the count does not move.
- The store is a file per connection; two running instances overwrite each
  other's last write (the later one wins).

## R18. Write guard and environment tags: IMPLEMENTED

What was implemented

- `internal/sqlstmt/review.go` (on the shared scanner and `classify.go`): `Review`
  reads each statement of a script and its dangers: `UPDATE`/`DELETE` with no
  `WHERE` at their own level, with a `WHERE` that is always true (`TRUE`, `1 = 1`,
  `'a' = 'a'`, a non-zero number, any `OR` branch of these), `DROP`, `TRUNCATE`,
  `ALTER TABLE ... DROP` (not `DROP NOT NULL`/`DEFAULT`), and, as cautions, a
  column type change (`MODIFY`, `CHANGE`, `TYPE`, T-SQL `ALTER COLUMN`), renames and
  `CREATE OR REPLACE`. It sees the steps of a `WITH`, `EXPLAIN ANALYZE` (not plain
  `EXPLAIN`), and statements that SQL Server does not separate; it does not take
  `FOR UPDATE`, `ON CONFLICT DO UPDATE`, `ON DUPLICATE KEY UPDATE`,
  `THEN UPDATE|DELETE`, `ON DELETE|UPDATE` or a `x.update` for a statement.
- `internal/writeguard`: `Env` (`ParseEnv`: the four kinds with their short forms,
  or a custom label that is protected like no tag), `Level` (`standard`, `strict`,
  `off`; a typo is `standard`), `Decide` (Allow, Confirm, ConfirmTyped, with the
  statements that are the reason, worst first, at most 6 and a count of the
  rest). Production asks about every change and asks the connection's name to be
  typed for what is destructive; an open transaction lowers it, except for a
  schema change that the database commits (MySQL).
- Config: `[application] write_protection`, `[[database]] environment` and
  `write_protection` (documented in `docs/configuration.md`, in the example file).
- `components/write_guard_view.go` (the question: `y`/`n`/`Esc`, or the typed
  name with `Enter`; no default answer), `write_guard_settings.go` (settings of a
  connection, titles, list prefix, the question of the table's own changes),
  `write_guard_table.go` (the table's side: `guardEditorQuery` between the
  transaction routing and the parameters prompt; a script that is not confirmed is
  not run and not put in the history), `affected_rows.go`.
- Shown: ` PROD ` in reverse video in the error color first among the words of the
  bar chip (kept when there is no room, with the link state when that is lost),
  quieter words for the other kinds and custom labels; `[PROD]` and
  `PRODUCTION` on the tree and the main window; a prefix in the list of
  connections; an Environment field in the connection form (existing fields of a
  connection are kept when it is edited).
- Affected rows: the driver's `N rows affected` is now also in the history and
  in the log of a transaction (it was shown in the status before).
- `Ctrl-S` changes of the table keep their preview and question; it names the
  environment.
- Keys: `[keymap.guard]` (`y`, `n`, `Esc`); help title "Write guard".
- ADR `docs/adr/0006-write-guard.md`; README "Write protection and environment
  tags"; `CONTEXT.md` terms **Write guard** and **Environment tag**.
- A test double that was already wrong is fixed: `connection_state_test.go` had
  a `waitFor` that clashed with the one of `row_count_test.go` (a compile error of the
  test package, found now that the checker reports redeclarations); it is
  `waitUntil`.

Files changed

`internal/sqlstmt/review.go`, `internal/writeguard/*` (new);
`components/{write_guard_view,write_guard_settings,write_guard_table,affected_rows}.go`
(new); `components/{results_query,home,status_bar,status_home,connection_info,
connections_table,connection_form,query_preview_modal,help_modal}.go`;
`components/connection_state_test.go` (rename); `commands/commands.go`,
`app/keymap.go`, `app/config.go`, `models/models.go`, `README.md`, `CONTEXT.md`,
`docs/configuration.md`, `docs/adr/*`, `.lazysql.example.toml`.

Tests added

`internal/sqlstmt/review_test.go` (about 70 statements across the dialects: where
in subqueries, strings and comments, always true forms, CTE steps, upserts, locks,
MERGE, EXPLAIN, SQL Server without semicolons, DDL forms; scripts; excerpts; a fuzz
test); `internal/writeguard/writeguard_test.go` (tags, levels, the table of
decisions, the typed name, reasons order and cap, transactions, titles);
`components/write_guard_view_test.go` (the question: `y`, `n`, `Esc`, nothing else
answers, typed name exact, letters go to the field, brackets in names, 6 and
"more", transaction line, tiny window); `components/write_guard_chip_test.go` (the
chip with the tag at every width, other kinds, label with a bracket, settings of a
connection, titles, list prefix, the table's question, affected rows);
`components/write_guard_pipeline_test.go` (editor: asks before a `DELETE` without
`WHERE` and runs on yes, does not run when not confirmed, does not ask about a safe
change, production asks about every change, off never asks);
`app/keymap_jump_test.go` (the group; only `y` runs).

Tests actually executed

With `-race` in scratch modules: `internal/sqlstmt` (with 20 s of fuzzing),
`internal/writeguard`, the question and chip/settings tests in `components` (with
the rest of the scratch suite), `app` keymap tests, `models` (including the test that
every option is in `docs/configuration.md`), the docs link test, `go vet`, and
the strict type check of every package directory, including test files.
**Not run:** `components/write_guard_pipeline_test.go` and everything that needs the
real `ResultsTable` or `Home` (`guardEditorQuery`, `startEditorQuery`, the
`home.go` titles, the connection form field, the table's question, the bar with
the tag inside the real `statusRow`), the existing `components` suite as a whole,
`app/config_*` tests, any real database or terminal.

Update, from the whole-repository run (see "Found by the whole-repository run"): the
table-side tests of this item (`write_guard_pipeline_test.go`, `guardEditorQuery` and the status bar chip) were then built and run with the real
`ResultsTable` and `Home` under `-race`, and pass. They are not yet run with the
real third-party modules, a real database or a real terminal.

Known limitations

- A net for mistakes, not security: `CALL`/`EXEC` and functions are opaque
  (asked about as a change on production only); someone who can edit the
  configuration can turn it off.
- A `WHERE` that is true in a way the reader cannot see (`WHERE id = id`,
  `WHERE x IS NOT NULL` on a column that never is) is not caught.
- A script is asked about as a whole, once; the person cannot run part of it from
  the question.
- A custom label is protected like no tag; there is no "production-like" custom.
- The affected row count is known after the statement ran. It is not counted
  beforehand (that would be a second query on a database that may be busy).
- The environment is not on the tab.

Remaining work

None for the item. Verification: run the pipeline tests and the whole `components`
suite in the real repository.

## Found by the whole-repository run

Defects of earlier items that only showed when the real `components` package was
built and its tests were run. All are fixed; each has a test or was caught by one.

- `connection_state_test.go` declared `waitFor`, which `row_count_test.go` already
  declares: the test package of `components` did not compile (R15 tests).
- `tabBadge` in `results_query.go` redeclared its named result with `:=` (R16): the
  package did not compile.
- `app.Application.Run` turned on the extended keyboard protocol by opening the
  terminal itself, which replaced the simulation screen of a test with the real
  terminal (a panic here, and it would take over the terminal of a person who runs
  the tests). It now does it only for a screen it made (`ownScreen`).
- `IsForeignKeyJumpSupportedProvider` read the driver of a table that has none
  (nil pointer) when a table was filled with rows before it had a driver.
- The Inspector laid a long value out for the width of the whole view in the
  keys (`G`, search) and for the width of the value pane when drawing, so `G` on a
  long wrapped value stopped short of the end. It uses the width of the pane now.
- Which-key timers called the global application when they fired, long after the
  editor that armed them was gone (a data race with the tests that replace the
  application). The timer takes the application when it is armed.
- Stale tests: the row range test read the colour of the wrong field of a styled
  cell (and passed only because the theme colour was the default), the Visual line
  key test used `v` for what is `V` now, and the editor drawing tests did not know
  the editor has a border.

## R19. Performance and regression protection: IMPLEMENTED

What was implemented

- Benchmarks (`components/performance_bench_test.go`, `go test ./components -run '^$'
  -bench Perf -benchmem`) for: building 1,000 × 30 cells; drawing a frame of it;
  streaming batches; streaming a large fake result (50,000 × 10); sorting 10,000
  rows (number, text, instant, decimal); filtering 50,000 rows; the sidebar of a row
  of 120 columns; a JSON tree of about 48,000 nodes; highlighting, tokenizing and
  splitting a script of 2,000 statements. Each reports allocations and bytes, the
  ones that build a table also report the bytes that stay alive (`retained-B`),
  and the clock (not checked). The scanner benchmarks of `internal/sqlstmt` and
  `internal/cellmark`, `internal/objnav` and the column sizing already existed.
- Regression checks that do not read the clock
  (`components/performance_budget_test.go`): allocation counts
  (`testing.AllocsPerRun`) with limits taken from the measured numbers and the room
  said next to each; bytes kept alive per cell; **growth checks** (twice the work
  must cost about twice the allocations; a frame must not depend on the rows that
  are not shown; a later batch must cost only its own rows). Under `-race`
  the absolute limits are skipped (the runtime allocates more) and the ratios are
  still checked (`race_on_test.go`, `race_off_test.go`).
- Stale-data regression tests for work on other goroutines
  (`components/stale_data_test.go`): the late rows of an old query are not put
  with the new one, a search that was typed over is not applied, the columns of
  an old schema do not reach the editor. They sit with the existing ones for
  pages, metadata, counts and exports (listed in `docs/performance.md`).
- One optimization, found by the measure: the search of a result allocated twice
  for every cell it read (931,180 allocations and 48 MB for 50,000 rows × 10
  columns, on the UI goroutine at every key). `fuzzyMatcher` answers yes or no
  without allocating (8 allocations and 1.2 MB for the same work). A test says it
  agrees with `fuzzyPositions` on 20,000 random cases.
- `docs/performance.md`: how to measure, the baseline table, what the checks keep.

Files changed

`components/performance_bench_test.go`, `performance_budget_test.go`,
`stale_data_test.go`, `race_on_test.go`, `race_off_test.go` (new), `fuzzy.go`,
`fuzzy_test.go`, `which_key.go`, `sql_editor_pipeline_test.go`,
`inspector_view.go`, `results_fk_jump.go`, row copy and editor draw tests (see
above), `docs/performance.md`.

Tests added

Eleven budget tests (render, kept memory, frame, later batches, streamed memory,
sorting, filtering, sidebar, JSON tree, highlighting and splitting), three stale
data tests, two fuzzy matcher tests. The budget and stale tests were each checked to
**fail** when the code was broken on purpose (a later batch that rebuilds every
row; an allocation in the matcher; a stream that does not drop the rows of a
superseded query).

Tests actually executed

In the whole-repository build with stubs (see the top): all the new tests, with
and without `-race`; the whole `components` suite three times under `-race`
(only the five stub-dependent tests fail, as on the original upload).

Known limitations

- The numbers are from one machine (two cores, Go 1.24). The limits are on
  allocation counts and bytes, which are stable; they are not on time. A change
  of Go version can move them a little: that is what the room is for.
- The allocations of `tcell` and `tview` when drawing (about 38,000 per frame of
  200 × 50 cells with the simulation screen) are not limited: they are not ours.
- Sorting by an instant allocates 12 per row (each layout that does not fit
  allocates its error). The limit keeps it from growing; making it cheaper is not
  done.
- A cell of a result keeps about 250 bytes alive (the tview cell, the text and
  the row of records). The Result Budget counts the text of the rows only.
- No benchmark runs against a real database or a real terminal.

Remaining work

None for the item. Verification: run the benchmarks on a machine of the team and
keep their numbers; run the checks in the CI that runs `go test -race ./...`.

## R20-A. FK Peek: IMPLEMENTED

What was implemented

- `K` on a cell of a foreign key that has a value (Records tab, supported provider) opens a small window with the row it points to. It opens at once ("Loading the row…") and the row is read on another goroutine with its own context (it does not use the load of the table, so it cancels nothing of it and shows no indicator on the table). `Esc` (and `K`, `q`) close it and cancel the query; an answer that arrives after it was closed is dropped. `Enter` goes to the row with the same call as the foreign key jump. `j` `k` `g` `G` scroll a wide row. NULL, empty strings, line breaks and tags typed in a value are shown as what they are. No row: "users has no row with id = 999."; a failure shows the error; more than one row: the first, and it says so.
- `K` stays "sort ascending": the table decides. On a column that is not a foreign key, the header, or a NULL/empty foreign key cell, `K` sorts as before; `=` and the other sort keys never peek. A composite key with a column that is not in the result says so (as `Enter` does) and does not sort.
- The row is found with the filter the jump uses (quoted names, values as literals of the dialect), `LIMIT 1` through `GetRecords`: no new SQL path.
- `foreignKeyReferenceAt` is now the one place that decides what a cell points to; the jump (`Enter`) uses it too, so the two cannot disagree.
- Keymap group `peek` (help title "Foreign key peek"), commands `PeekGo` and `PeekClose`; the table's `K` description says what it also does. README, CONTEXT.md (Foreign Key Peek).

Files changed

`components/fk_peek.go`, `fk_peek_view.go`, `fk_peek_table.go`, `fk_peek_test.go` (new); `results_fk_jump.go`, `results_keys.go`, `home.go` (test seam), `help_modal.go`, `commands/commands.go`, `app/keymap.go`, `app/keymap_jump_test.go`, README, CONTEXT.md.

Tests added

Fields (NULL, empty, line breaks, missing values), line cutting, name width, title; the window (loading, row, Enter once, Esc/q/K, none/failure/more rows, scrolling, tiny screens); the table with a real async fetch (what is asked: database, table, quoted filter, limit 1; row shown; value is a literal; missing row; error; closing cancels the query and nothing is shown late; no load of the table is started); where `K` does not peek; composite key; only `K` peeks; keymap test.

Tests actually executed

In the whole-repository build with stubs (see the top): the new tests under `-race`, three runs; the `app` keymap tests. Not run: against a real database, in a real terminal.

Known limitations

- The peek asks the database every time (no cache): a second `K` on the same value reads again.
- The window shows the values as the driver returned them (cut to the width of the window); to see a long value in full, go to the row and open the Inspector.
- `K` on a foreign key no longer sorts (use `=`); this follows the roadmap.

Remaining work

None for the item beyond verification with a real database.


## R20-B. Column profiling: IMPLEMENTED

What was implemented

- `internal/colprofile` (no tview): one pass over the cells of a column gives rows, NULLs, empty values, distinct count (a lower bound `Capped` after 100,000 different values, so memory is bounded), `Unique`, smallest and largest (the text of the original value), lengths, mean, the 5 most common values (ties by text) and a spread in 10 equal ranges for numbers and dates. The column is read as numbers only if every value that is not NULL or empty is one, else as dates, else as text. How a number or a date is read is given by the caller: the table passes the same readers as the sort (`parseFloatValue`, `parseInstant`), so "smallest" is what the sort puts first. A column that the driver declares as text is never read as numbers (a zip code of `9`, `10`, `100` has the text `9` as its largest), a numeric one is never read as dates, and so on.
- `A` (Records tab) opens a window for the column of the cursor, for the rows that are loaded; it says how many. NULL is the cell marker, so the text `NULL` is a value. Values are escaped (a value that looks like a colour tag is shown as it is).
- `t` in the window asks the database about the whole column, on request only: `SELECT COUNT(*), COUNT(c)`, `SELECT COUNT(DISTINCT c)`, `SELECT MIN(c), MAX(c)`, each by itself, so a type that cannot be compared (JSON has no DISTINCT in PostgreSQL) loses one figure and shows why, not all. The filter of the table applies and the window says so. The questions run on another goroutine under their own context (they are not a load of the table, so nothing of the table's load is touched). `Esc` closes the window, cancels the context and no further question is asked; an answer that comes after is dropped.
- Names go into the questions only when they can be quoted safely: at most `schema.table`, no quote, backtick, bracket, backslash, semicolon or line break in a name, no empty name; the parts are quoted with the driver's `FormatReference`. Otherwise the table is not offered `t`. The filter text is the one the table already uses for `GetRecords`.
- Keymap group `profile` (help title "Column profile"), commands `OpenProfile`, `ProfileClose`, `ProfileAskTable`; README, CONTEXT.md (Column Profile).
- Also fixed in this step: `TestEditorStreamHistoryRecordsPostDispatchError` was flaky (its temporary directory was removed while the outcome of the query was still being written); it now waits for the outcome.

Files changed

`internal/colprofile/colprofile.go`, `colprofile_test.go`; `components/column_profile_view.go`, `column_profile_table.go`, `column_profile_test.go` (new); `components/results_keys.go`, `home.go` (test seam), `help_modal.go`, `sql_editor_pipeline_test.go`; `commands/commands.go`; `app/keymap.go`, `app/keymap_jump_test.go`; README, CONTEXT.md.

Tests added

colprofile: counts and percentages, no values, numbers against text order, a column with a non-number, byte order of text, dates and their labels, one value, most common and ties, unique, the cap on distinct values, lengths in characters, the cells are not changed, a benchmark (100,000 values: 9 ms, 101 allocations). Table: markers and the header, declared text, quoting of every name, names that could break out, one failing question, all failing, an empty answer, cancellation of the questions, the window (text, no values, tags, Esc once, `t` once while asking, no `t` without a way to ask, late answers dropped), a real asynchronous ask, closing stops the questions (checked by letting the database answer late and seeing that no further question is asked; it fails when the cancel is removed), `A` through the key handler.

Tests actually executed

In the whole-repository build with stubs: the new tests under `-race` (count 2 to 3), `go vet`, the `app` keymap tests, the whole `components` package (only the five known stub failures). Not run: against a real database (so the SQL of the three questions is checked as text and not by a server; MySQL, SQLite, MSSQL and others not run), in a real terminal.

Known limitations

- The profile of the loaded rows is made on the screen's goroutine (about 10 ms for 100,000 values, measured by the benchmark), without a limit on rows other than the result budget.
- `MIN`/`MAX` and `COUNT(DISTINCT)` come from the database as it orders them (collation), which may differ from the byte order of the loaded profile.
- No profile of a column on the Columns/Constraints tabs.

Remaining work

Verification with a real database for each dialect.

## R20-C. Vim macros: IMPLEMENTED

What was implemented

- `internal/vimedit/macro.go` (no tview, no tcell): `qa` records the keys that follow into register `a`, `q` stops, `@a` plays it, `3@a` plays it three times, `@@` plays the last one, `qA` adds to `a`. Registers are `a`-`z` and `0`-`9`. `Recording()`, `Macro(name)`, `SetMacro(name, keys)` and `MacroAborted()` are the API; a program can fill the registers (a later session restore can use it).
- A macro is a list of `Key`s fed to `Handle`: it does exactly what typing them does, in any mode, and `.` repeats the last change a macro made. Nothing in it reads a clock, random numbers or the screen, so the same keys on the same text always give the same text, cursor and mode (a test runs 300 random key scripts twice and compares).
- Bounded so that it always ends: at most 100,000 keys per `@` (nested macros and repeats included), nesting at most 32 deep, recordings of at most 10,000 keys (a longer one is dropped and the register is left as it was). A pass that leaves the text, the cursor and the mode as they were ends the repeats (`1000000@a` on a macro that only moves down stops at the last line). When a run is cut, `MacroAborted()` says why.
- Esc in Normal mode inside a macro does not ask to leave the editor. Each change of a macro is its own undo step, as in vim.
- The editor shows `recording @a` in the status bar after the pending keys (`q`, `3@` show there too), and the which-key box says what can follow `q` and `@`. The keys are plain editor keys: no new global key, no table keymap changed.
- README.

Files changed

`internal/vimedit/macro.go`, `macro_test.go` (new); `internal/vimedit/editor.go` (Handle, Pending); `components/sql_editor.go` (status bar), `which_key.go`, `which_key_test.go`, `sql_editor_draw_test.go`; README.

Tests added

Record and play; counts and `@@`; the no-change stop; a macro that plays itself; the key budget; uppercase appends; empty/missing registers and bad names; Pending; `q` in Insert mode and after an operator; `.` after a macro; Esc inside a macro; the result of playing; undo steps; determinism (the same keys twice, and 300 random scripts); copies in `SetMacro`; too long recordings; nesting and its limit; a benchmark; the editor status bar and `@a` through the real key path; the which-key hints.

Tests actually executed

`go test -race` of `internal/vimedit` (all pass), `go vet`; in the whole-repository build the editor tests (only the known stub failure). Mutations: removing the key budget makes the budget and self-playing tests hang/fail; removing the no-change stop fails its test. Not run: in a real terminal.

Known limitations

- A failed motion does not abort a macro as in vim (the engine does not report failed commands); use a count, or rely on the no-change stop.
- Registers are not saved between sessions (`SetMacro` exists for it; R20-F did not use it: the session keeps tabs, not registers).
- `@:` (repeat the last command line) belongs to R20-D.
- Macros play in the SQL editor only, as the Vim engine is only used there.

Remaining work

Verification in a real terminal.

## R20-D. Vim command line: IMPLEMENTED

What was implemented

- `:` opens an ex-style command line in the Vim engine (`internal/vimedit/cmdline.go`, `excmd.go`). The line is part of the engine: editing keys, history (100 commands, repeated ones not added twice), Esc, Backspace on an empty line closes it. Its text shows in the status bar as pending keys, which also keeps Enter from running the query while it is open.
- Commands that change the text are done by the engine and are one step of undo: `:N` `:$` `:.+2` `:'<,'>` (ranges, with `%`, `,` and offsets; a range that is out of the buffer is an error), `:/pattern`, `:[range]s/pat/rep/[gi]` (Go `regexp`, which has no catastrophic backtracking; pattern and replacement are limited to 1,000 bytes; empty pattern means the last one), `:[range]sort[!] [i][n][u]` (stable), `:[range]normal keys` (budgeted with the macros, from the last line to the first, one undo for the whole command). `@:` repeats the last command, and the command line is recorded in macros. A command that fails ends the macro that runs it.
- Commands that need the program are an **effects-based API**: `Result.Effects []Effect` (`EffectRun`, `EffectLeave`, `EffectSortResults`, `EffectSearchResults`, `EffectExport`, `EffectHelp`), plus `Result.Message` and `Result.Error`. The engine only returns them; it does not know tview or the results. Effects of the keys of a macro come out with the key that played it; at most 16 per key press and only one `run`, so a macro cannot start many queries.
- `SQLEditor` carries them out: `:run` publishes the same event as Ctrl-R, so the write guard, transactions, parameters and read-only mode all apply; `:q` leaves the editor; `:rsort col [desc]` uses `sortResults` (the column is found without regard to case; it waits for a running query as the sort keys do); `:rsearch text` uses the search of the results (empty text brings every row back); `:export [path]` opens the existing export window with the path filled in (`CSVExportOptions.InitialPath`) and writes nothing until it is confirmed; `:help` shows the commands in the status bar. A message or an error is shown in the status bar until the next key.
- README, CONTEXT.md (Editor Effect).

Files changed

`internal/vimedit/cmdline.go`, `excmd.go`, `cmdline_test.go` (new); `internal/vimedit/editor.go`, `key.go`, `normal.go`, `visual.go`, `macro.go`; `components/editor_commands.go`, `editor_commands_test.go` (new); `components/sql_editor.go`, `results_table.go`, `results_export.go`, `csv_export_modal.go`; README, CONTEXT.md.

Tests added

Opening, editing, history and closing the line; Enter does not run the query; `q` and `@` typed in a command are text; ranges (numbers, `$`, `.`, offsets, Visual marks, the count prefill); substitution (groups, `&`, flags, line breaks, ranges, errors that leave the text alone, the last pattern, a pattern that would take forever in a backtracking engine); find with wrap; sort (stable, numeric, reverse, unique, ranges, no change when sorted); `normal` (each line, undo, macros over a range, lines added, bounded); the effects and their errors; one `run` per key press; effects of a macro; the cap of effects; `@:`; the command line inside a macro; `RunCommand`; `ParseKeys`; 300 random command scripts (no panic, cursor inside the buffer, same result twice); benchmark (10,000 lines substituted: 6 ms). Editor: substitution on the real key path with the status bar, errors in red, the line in the status bar, `:run` through the normal path (and once for a macro with a count), `:q`, `:help`, the effect callback; table: `:rsort`, `:rsearch`, `:export` and the export window with a path.

Tests actually executed

`go test -race` of `internal/vimedit` (3 runs) and of the new editor tests in the whole-repository build; `go vet`; the whole `components` package (only the five known stub failures). Not run: in a real terminal; an actual export through the window; against a real database.

Known limitations

- `:s` uses Go regular expressions, not vim's: `\(`, `\<`, `\{` and other vim syntax are not supported. `:g`, marks other than `'<` `'>`, registers in commands and file commands do not exist.
- `:normal` goes from the last line to the first (vim goes down).
- `:sort` is for the lines of the editor; `:rsort` is for the results.
- The cursor inside the command line is not drawn (the line is edited at the cursor all the same; `CommandCursor` is there for the view).
- `:help` is one line, not the help window.

Remaining work

Verification in a real terminal; drawing the cursor of the line.

## R20-E. Result snapshots: IMPLEMENTED

Checked against the item

- "Keep a small history of previous query results per editor tab": R14 (`resultdiff.History`, `snapshotStore` per tab, dropped when the tab closes; 5 snapshots by default). It was manual (`m`). R20-E adds the automatic keep, as an option.
- "Allow restoring and comparing previous results": R14 (`r` restores into the editor tab, `M` and the diff view compare, with `[` `]` between snapshots).
- "Respect configurable memory limits": R14 (`snapshots_per_tab`, `snapshot_memory_mb`; a result over the limit is refused and nothing is dropped for it).

What was implemented

- `snapshot_previous_results` in `[application]` (default `false`, documented in `docs/configuration.md`): when a query of an editor tab is about to replace the rows on the screen, they are kept as a snapshot first, with the limits of R14. It runs on the screen's goroutine, in the same update that clears the table and before the new load starts (`keepPreviousResult`), so it sees exactly the rows that are about to go. Not kept: a result with no rows, a plan, one still loading (it is partial), one that already is a snapshot that was put back, a tab of a table. A result over the limit is not kept and the query goes on; nothing is shown for it (the window of `m` still says why when asked by hand).
- README and the configuration table.

Files changed

`models/models.go`, `components/snapshot_open.go`, `results_editor_run.go`, `home.go` (test seam), `snapshot_previous_test.go` (new), `docs/configuration.md`, README.

Tests added

Off by default; kept before a new query (and it is a copy); not kept for no rows / nothing / loading / a plan / an already shown snapshot / no home / a table tab; the limit of five holds and the newest is first; a real query dispatch keeps the result that was on the screen. The config documentation test passes with the new option.

Tests actually executed

New tests under `-race` (count 2 to 3) and `models` in the whole-repository build; the `components` package as a whole (only the known stub failures). Not run: the TOML reading of the new option (stub), a real database or terminal. The size limit through the configuration is not tested here (the limits come from the global configuration, which a test cannot set); the limit itself is tested in `internal/resultdiff` since R14.

Known limitations

- Off by default, because keeping rows costs memory (up to 32 MB a tab with the defaults).
- The same result run again is kept again (no comparison of contents to avoid it).

Remaining work

None for the item beyond verification with a real terminal and database.

## R20-F. Session restore: IMPLEMENTED

What was implemented

- `internal/session` (no tview): `Session{Version, Saved, Current, Tabs}` and `Tab` (kind `table` or `editor`, name, database, table, filter, sort column and direction, editor text, cursor). `Clean` drops tabs of an unknown kind or without what they need, text that is not UTF-8 or has NUL, a sort whose direction is not ASC/DESC, a filter over 10,000 bytes; keeps at most 50 tabs and keeps `Current` on the same tab when earlier ones are dropped. A text over 1 MB is never cut (half a query is worse than none): it is dropped with a mark. `Encode` is deterministic and leaves out the time, so a program can tell that nothing changed. `Save` writes a temporary file in the same folder (0600, folder 0700), syncs and renames it, so a crash leaves the old session. `Load` returns an empty session for a missing file and an error for a damaged, too big (over 4 MB) or foreign-version one.
- Option `restore_session` (default `false`) in `[application]`, documented in `docs/configuration.md` and the README.
- `components/session_restore.go`: `collectSession` (on the event loop: walks the tabs; an editor gives its text and cursor, a table its database, table, current filter and the sort the person chose, which `ResultsTableState` now records in `sortedColumn`/`sortedDirection` when `SetSortedBy` runs); `restoreSession` (event loop; only when no tab is open; editors get their text and cursor and **are not run**; tables are opened like `showTable` and read with `FetchRecords`, and the sort is asked for only after the first page shows that the column still exists); `restorableFilter` (one expression: no `;`, no comment, no unterminated string, judged by `sqlstmt.Scan` for the dialect); `startSessionKeeper` (loads on a goroutine, restores on the event loop, then every 3 s collects on the event loop and writes only when the encoded bytes changed); `saveSessionOnQuit` through a single `beforeQuit` hook in `components/pages.go` `quit()`. Nothing is written before the old session has been restored (`keeper.ready`).
- Fixed on the way: `Tree.Subscribe` and `Publish` raced when several tables were made at once (each table subscribes from its own goroutine); both now take a mutex, and `Publish` sends to a copy of the list.

Files changed

`internal/session/session.go`, `session_test.go` (new); `components/session_restore.go`, `session_restore_test.go` (new); `components/home.go` (keeper field, start), `pages.go` (`beforeQuit`), `results_table.go`, `results_filter_sort.go` (sort fields), `tree.go` (mutex); `models/models.go`; `docs/configuration.md`; README; CONTEXT.md.

Tests added

session: round trip, owner-only permissions and no temporary file left, missing file, damaged/empty/foreign-version/truncated files, too big a file, what `Clean` drops, `Current` following dropped tabs, a text over the limit is dropped not cut, 50 tabs, a long filter, deterministic `Encode`, a session too large is refused and the old file stays, multibyte names, a fuzz test (10 s: 34,000 runs without a panic; it checks `Current` stays in range). Components: filters that are one expression and those that are not; the file path per connection; a session restored without any `ExecuteQuery` call (checked with a counting driver), with tabs in order, the front tab, editor text and cursor, the table's filter and sort read from the database; a filter with `;` is not put back; a sort on a dropped column is not asked for; nothing restored over open tabs; a dropped text says so; nothing written before the restore (so an early quit keeps the saved session); an unchanged session is not written again and a change is.

Tests actually executed

New tests under `-race` (count 4 for the components ones, count 1 for session) in the whole-repository build with stubs, and the session fuzz for 10 s. Mutations, each caught: the filter check removed, the `ready` gate removed, the column check removed. Whole `components`, `models`, `internal/session`, `internal/vimedit`, `internal/colprofile` under `-race`: see the report. Not run: a real terminal (quitting with the quit key, the 3 s timer through the real `startSessionKeeper` path, which needs the global config), TOML reading of the option, a real database.

Known limitations

- `startSessionKeeper` reads the global configuration, so the wiring from the option to the keeper is not exercised by a test; the parts it calls are.
- A table is reopened on its first page (the page number is not kept) with the sort applied after the first page, so the first read is unsorted.
- A tab that is only a view of a snapshot, the Columns/Constraints/Indexes sub-tabs, parameters of queries, the cursor in a table and open transactions are not kept.
- Tabs of a table that no longer exists open with an error shown in the tab, as when the table is opened by hand.
- A crash between two saves loses up to 3 s of changes.

Remaining work

Verification in a real terminal (quit key, a kill during use, a restart), and with a real database.

## UX-1. Editors, tree search, results look, copy, theme, command line: IMPLEMENTED (not VERIFIED)

This block follows the brief "UX Improvements, Editor Features, Result Rendering & CLI Refactoring".
Everything in it is IMPLEMENTED and has tests that ran in the whole-repository build with stubbed
third-party modules. None of it is VERIFIED: nothing was tried in a real terminal, with a real
database, or with the real TOML library.

### Stage 1. `Ctrl-L` from the tree, new tree search starts empty

- `commands.NewEditor`. In the tree `Ctrl-L` (`[keymap.tree]`) opens a **new** editor tab every time, with
  the focus; the editors that are open are not touched. On a table or view the tab holds
  `SELECT * FROM <it>;`, on any other node it is empty. `Ctrl-L` outside the tree and `Ctrl-K` still go to
  the editor in use. The tab is made by `openQueryTab`, the same function `Ctrl-E` uses.
- Every `/` in the tree calls `beginSearch`: the filter text is cleared (without running a search), the
  hidden nodes come back and the found nodes are forgotten; the cursor and what is expanded are not touched.

### Stage 2. Several words in the tree search

- `searchTerms` splits the query on any white space and drops repeated words; `matchTerms` requires every
  word to match, case-insensitively, anywhere: fuzzy in the name of the node, or as a part of the name of a
  node above it (so `pub users` finds `users` of the schema `public`). A word that matches only an ancestor
  does not make its children match. A query with a dot keeps its meaning (`matchPath`). An empty query brings
  back the whole tree. The text of the nodes is lowered once per search; ancestors are only looked at for nodes
  that match a word.
- Measured under `-race` on 50,000 nodes: one word 168 ms, three words 118 ms; a test fails if three words
  take more than 8 times one.

### Stage 3. Empty strings and NULL in the results

- `components/cell_style.go`. What a cell **holds** and how it is **drawn** are apart. An empty string is drawn
  as `''` and NULL as `NULL`, both in italic; `DEFAULT` of a row being inserted keeps its word. A cell of
  spaces is drawn as the spaces it is. The mark of an empty string is carried by the reference of the tview
  cell (`cellmark.Empty`), so `cellText` gives `""` for it: copying, the SQL, Markdown, JSON and CSV copies,
  the foreign key jump and the filters read the value, never the mark. The search highlight skips the mark.
  The editor stream still gives `""` for both an empty string and, for some drivers, NULL: that is the
  R8 Stage 2 limit, not changed here.
- Colors: NULL takes the color of the JSON viewer's null (`JSONNullColor`), the empty mark the text color,
  quieter. Neither is a new theme color (the `Theme` struct has no new field). `app.ReadableOn` moves a color
  by as little as it takes to have 4.5:1 of contrast against every background a row can have (plain, striped,
  the row of the cursor with and without the focus); if the text color of the theme cannot do it, it goes to a
  near white or near black.
- The cell under the cursor: tview paints it with the style of the table and nothing of the cell, so the
  cells carry their own `SelectedStyle` (the background of the cursor, the readable color, italic). It follows
  the focus: `HighlightTable` / `RemoveHighlightTable` and `UpdateRowsColor` set it for the focused and the
  quiet table.

### Stage 4. `Ctrl-T`, and the copy keys

- `Ctrl-T` opens a new editor tab from the tree, the results and the editor itself (`NewEditor` is allowed
  while typing). The theme picker moved from `Ctrl-T` to **`F9`**: this is a change of an existing binding,
  asked for by the new one; `[keymap.global]` can bind it again.
- `y` waits for a second key (`[keymap.yank]`): `y w` copies the value of the cell, `y y` the row (or the marked
  / selected rows) as tab separated text, `y Enter` the menu of formats, any other key cancels. While it waits
  the bar shows these keys. `Y` still opens the menu of formats. `v` followed by `y` copies the cells at once as
  before. An empty string is copied as nothing, NULL as `NULL`.

### Stage 5. Theme

- `--theme NAME` (`app.UseThemePreset`): the preset for this run, keeping the colors and transparency of the
  config, written to no file; an unknown name is an error that lists the presets. `[ui] theme` in a project
  file does the same with less strength. Found on the way, by a test that builds every preset: the `lazygit`
  preset had `TertiaryText = "cyan"`, which is not a color name, so choosing it failed. It is `aqua` now.

### Stage 6. The command line and the project file

- `internal/cli` (parsing, URL of each driver, precedence, password sources), `internal/projectcfg`
  (`[connection]`, `[connection.options]`, `[ui]`, checked, with no values in errors), `internal/secret`
  (masking). `app.LoadConfigWith` reads `.sql-no-more.toml` (and `.lazysql.toml`) from the current directory
  upwards to the repository root; `-c` / `--config PATH` loads only that file and fails when it is missing or
  wrong; `--no-config` turns off the search. `components.InitFromConnection` is the one way a connection is
  opened from the command line; `InitFromArg` (the URL) uses it, and its errors no longer have the password of
  the URL.
- There is no `--password VALUE`: it is refused, with a message that does not repeat the value. The password
  is asked for, or read by `--password-env`, `--password-file`, `--password-stdin`, or taken from the file.
- The `connect` command takes a driver or the name of a connection of the config.

### Files

`commands/commands.go`; `app/keymap.go`, `config.go`, `app.go`, `contrast.go`, `theme_presets.go`;
`components/cell_style.go`, `results_yank.go`, `arg_connection.go`, `home.go`, `tree.go`, `focus_guard.go`,
`help_modal.go`, `help_status.go`, `results_table.go`, `results_keys.go`, `results_search.go`,
`results_sidebar.go`; `internal/cli`, `internal/projectcfg`, `internal/secret` (new); `main.go`; README,
`docs/configuration.md`.

### Tests

New: `components/new_editor_test.go`, `tree_search_words_test.go`, `cell_style_test.go`,
`results_yank_test.go`; `app/contrast_test.go`, `config_project_test.go`; `internal/cli`, `internal/projectcfg`,
`internal/secret`. Changed: `app/theme_runtime_test.go` (the picker is `F9`), `session_restore_test.go` (the
shared test loop can be stopped, `retireSessionApp`, called by the tests that start a loop of their own).
Mutations caught: removing the `Ctrl-L` override, removing `beginSearch`, making `cellText` return the mark.

### Not run, and limits

- The real TOML library is not available here (stubbed): the 20 tests of `app` that decode TOML fail the same
  way on the original, and nothing that reads a `.sql-no-more.toml` through `LoadConfigWith` could be run.
  `projectcfg.FromTables` works on the decoded maps and is tested on maps; the discovery, the explicit-file
  error, the warning and the theme override are tested without decoding. A test of a whole file (a
  `[connection]` read from disk to a connection) is not run.
- The `drivers` package and a real connection were not built or run: `connect` was not run against a
  database; the URLs it makes are tested by parsing them back.
- The prompt (`term.ReadPassword`) and the keys were not tried in a terminal.
- The password warning goes to the standard error before the screen opens, so it shows again after quitting.
- A transparent theme can have a row tint in the middle of the scale where no single color reaches 4.5:1 on
  it and on the plain rows too; the best one is used (4.0 or more on every preset, tested).
- The keys after `y` are `w`, `y`, `Enter`, `Esc`; they can be changed in `[keymap.yank]`.
