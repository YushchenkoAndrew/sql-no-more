# Implementation roadmap

## Phase 1: data safety, SQL execution correctness, run under cursor

Statuses: NOT STARTED, IN PROGRESS, IMPLEMENTED (code and fake-driver tests only), VERIFIED (tests executed against the real thing they describe), BLOCKED.

| # | Task | Status |
| --- | --- | --- |
| 1 | Read-only enforcement | VERIFIED on PostgreSQL, MariaDB, SQLite; IMPLEMENTED on SQL Server, ClickHouse |
| 2 | Typed filter injection | VERIFIED on PostgreSQL, MariaDB, SQLite; IMPLEMENTED on SQL Server, ClickHouse |
| 3 | Editing and deleting without a primary key | VERIFIED on PostgreSQL, MariaDB, SQLite; IMPLEMENTED on SQL Server, ClickHouse |
| 4 | Single-statement EXPLAIN | VERIFIED (component tests) |
| 5 | Scripts returning only the first result | VERIFIED on PostgreSQL, MariaDB, SQLite; IMPLEMENTED on SQL Server |
| 6 | EXEC and TABLE | TABLE and CALL VERIFIED on PostgreSQL; EXEC IMPLEMENTED (no SQL Server) |
| 7 | Run under cursor | VERIFIED (parser and component tests) |
| 8 | Atomic config writes | VERIFIED (real file system) |
| 9 | Saved-query error reporting | VERIFIED (component tests) |

## Per task

### 1. Read-only enforcement
- **Root cause:** classification looked at too little of the text, and the database session was not read-only.
- **Files:** `internal/sqlstmt/classify.go`, `internal/writeguard/readonly.go`, `drivers/validation.go`, `drivers/readonly.go`, the five drivers.
- **Tests added:** `internal/writeguard/readonly_test.go`, `drivers/readonly_test.go`, `drivers/safety_integration_test.go`.
- **Behaviour change:** `CREATE TEMP` is refused on a read-only connection.
- **Limits:** functions written by users are not known to the check. SQL Server and ClickHouse have no read-only session. Only a `SELECT`-only account is complete protection.

### 2. Typed filter injection
- **Root cause:** the text of the filter box was pasted into the query.
- **Files:** `internal/writeguard/filter.go`, the five drivers, `components/result_table_filter.go`, `results_table.go`, `session_restore.go`, `column_profile_table.go`.
- **Tests added:** `internal/writeguard/filter_test.go`, `components/filter_safety_test.go`, integration.
- **Limits:** the filter is still SQL. Sub-queries in parentheses and functions can read whatever the account can read.

### 3. Row changes without a primary key
- **Root causes:** pending changes were matched by table position, so after a page change or sort an edit could land on another row; each edited cell was its own `UPDATE`; delete kept pending edits; duplicate rows were inserted in the middle of the table; nothing checked the number of rows hit.
- **Files:** `components/row_identity.go`, `results_pending.go`, `row_query.go`, `models/models.go`, `drivers/rowsafety.go`, `drivers/utils.go`, `drivers/clickhouse.go`.
- **Tests added:** `components/row_identity_test.go`, `drivers/rowsafety_test.go`, integration.
- **Behaviour change:** ClickHouse no longer applies updates or deletes made in the table.
- **Limits:** identical rows in a table without a key cannot be changed. The SQL Server row count check is not tested against a server.

### 4. EXPLAIN
- **Root cause:** `EXPLAIN` was put in front of the whole script, so later statements ran for real.
- **Files:** `components/plan_text.go`, `plan_json.go`, `plan.go`.

### 5. Multiple results
- **Root cause:** one result set was read, and a script starting with a change dropped every result.
- **Fix:** PostgreSQL and SQLite scripts run statement by statement, one result each, `(` `)` to move between them. PostgreSQL keeps all-or-nothing through a transaction. SQL Server and MySQL scripts are sent whole, and the status says that only the first result is shown; errors of later statements are reported.
- **Files:** `components/results_script.go`, `results_editor_run.go`, `results_query.go`, `drivers/query_stream.go`, `drivers/transaction.go`, `drivers/mssqql.go`, `internal/sqlstmt/unit.go`.
- **Tests added:** `components/results_script_test.go`, `drivers/multiresult_integration_test.go`.
- **Found on the way:** `NextResultSet` of go-sql-driver/mysql waits for ever after a later statement fails, so it is not used for MySQL. Seen with the driver copy of the test environment; the 1.8.1 source has the same code path.
- **Limits:** results of one `CALL` or `EXEC` that returns several sets are not all shown. With SQLite, a script with its own `BEGIN` is sent whole.

### 6. EXEC and TABLE
- **Root cause:** routing knew a short list of first words.
- **Files:** `components/query_routing.go`.
- **Tests added:** `TestRowReturningForms`, `TestAProcedureWithoutRowsSaysThatItRan`, PostgreSQL integration.
- **Behaviour change:** `EXEC` and `CALL` show rows, or "it returned no rows", instead of a count of affected rows.

### 7. Run under cursor
- **Files:** `internal/sqlstmt/unit.go`, `internal/vimedit/editor.go`, `components/sql_editor.go`, `commands/commands.go`, `app/keymap.go`.
- **Tests added:** `internal/sqlstmt/unit_test.go`, `components/statement_run_test.go`.
- **Keys:** `Ctrl-R`/`F5`/`Enter` as before (or the selection); `F8` runs one statement.
- **Limits:** SQL Server control flow and MySQL `DELIMITER` are refused.

### 8. Atomic writes
- **Root cause:** `os.Create` emptied the file before writing it, with mode 0644 under the usual umask.
- **Files:** `internal/atomicfile/`, `app/config.go`, `internal/saved/manager.go`, `internal/history/manager.go`.
- **Tests added:** `internal/atomicfile/atomicfile_test.go`, `app/config_save_test.go`.
- **Behaviour change:** saved files become 0600. Symbolic links are kept.
- **Limits:** two running programs that save at the same time: the last one wins.

### 9. Saved-query errors
- **Files:** `components/saved_query_error.go`, `save_query_modal.go`, `saved_queries_component.go`.
- **Tests added:** `components/saved_query_error_test.go`.
- **Also fixed:** copying from an empty saved-query list would have crashed (unchecked type assertion; found by reading the code).

## Tests executed

Run with real PostgreSQL 16, MariaDB 10.11 and SQLite. In the build sandbox, SQLite ran through a shim over `mattn/go-sqlite3` instead of `modernc.org/sqlite`, the SQL Server and ClickHouse libraries were stubs, and the MySQL library was a local copy rather than the pinned 1.8.1.

- `go vet ./...` and `gofmt -l .`: clean.
- `go test -race ./components`: pass.
- `go test -race ./drivers`: pass with database URLs naming the database `original` (required by `TestEditorDatabaseIntegration`).
- `go test -race ./app ./internal/...`: pass.
- `go test ./helpers`: `TestCSVWriter/Invalid_path` fails as root and passes as an ordinary user.
- Skipped: ClickHouse integration, SQL Server integration, manual fixtures.

To repeat, with disposable databases (the tests create and drop tables and databases):

```sh
export LAZYSQL_TEST_POSTGRES_URL='postgres://USER:PASSWORD@HOST:5432/original?sslmode=disable'
export LAZYSQL_TEST_MYSQL_URL='mysql://USER:PASSWORD@HOST:3306/original'
go test -race -count=1 ./...
# Not run here:
LAZYSQL_TEST_MSSQL_URL=... go test -count=1 ./drivers
LAZYSQL_CLICKHOUSE_URL=... go test -count=1 ./drivers
```

## Next phase

1. Run the integration tests against SQL Server and ClickHouse.
2. Run the suite once with the pinned dependencies (`modernc.org/sqlite`, go-sql-driver 1.8.1).
3. Show every result of one `CALL` or `EXEC` on SQL Server.
4. A lock around config read-modify-write across running programs.
