# 0001. One SQL scanner, with the dialect

Status: accepted. Roadmap item R1.

## Context

Four pieces of code each had their own idea of where a string, a comment or a
quoted name ends: the statement finder (`sqlstmt.Bounds`), the table finder
(`sqlstmt.Tables`), the editor highlighter (`components/sql_lexer.go`) and the
check that decides whether a query may be replayed for Export All Results
(`components/csv_export_query.go`). The read-only check (`drivers/validation.go`)
had none: it matched prefixes and regular expressions on the text.

They disagreed, and none of them knew the dialect:

- `$$ ... ; ... $$` (PostgreSQL) was cut at the inner semicolon.
- `'C:\'` swallowed the following statements (the backslash is no escape in
  PostgreSQL) while MySQL needs the backslash to escape.
- `[a;b]` (SQL Server, SQLite) was cut.
- Read-only mode accepted `SELECT 1; DELETE FROM t`: only the start of the
  text was looked at. It also accepted `EXPLAIN ANALYZE DELETE ...`, which runs
  the delete.

## Decision

`internal/sqlstmt` owns one scanner, `Scan(dialect, text) []Token`. It depends
on the standard library only, so the editor, the drivers and the export may all
use it.

- A `Dialect` (from `DialectOf(provider)`) decides the rules: backslash escapes
  (MySQL, ClickHouse, and PostgreSQL `E'..'`), `"..."` as string or name,
  `#` comments, `--` needing a blank (MySQL), nested block comments
  (PostgreSQL, SQL Server), bracket names (SQL Server, SQLite), dollar quoting
  (PostgreSQL) and named parameters.
- `Generic` is for text of unknown dialect. It reads standard SQL and sets the
  `Ambiguous` flag on every token whose meaning depends on the dialect. Callers
  that must be sure refuse such tokens: the export replay check does.
- Tokens carry byte offsets and cover the text without gaps; an unclosed
  string or comment runs to the end and has `Unterminated`.
- `Split` gives the statements of a script with their significant tokens. The
  read-only check classifies each statement from those tokens.

The editor lexer keeps its own job (colours, keyword lists) on top of the
scanner. The offsets of its tokens are now byte offsets (they were rune offsets
that some callers used as byte offsets).

## Consequences

- Statement boundaries, highlighting, replay safety and the read-only check
  agree by construction.
- The read-only check now refuses a script when any statement changes data. It
  still cannot know what a function or `CALL` does; only a read-only session on
  the server protects against that.
- `Bounds`, `Text` and `Tables` take a `Dialect`. A table without a driver uses
  `Generic`.
- A server setting can still change the meaning of text (for example
  `NO_BACKSLASH_ESCAPES` in MySQL, `ANSI_QUOTES`, `standard_conforming_strings`
  off in PostgreSQL). The scanner follows the defaults.
- Later work builds on this: parameter detection (R13) and statement
  classification for the write guard (R18).
