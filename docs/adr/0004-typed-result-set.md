# 0004. A typed Result Set, in two stages

Status: accepted. Stage 1 is implemented (roadmap item R8); Stage 2 is not started and is blocked on the condition under "Consequences" (a test per driver, and a machine that builds the repository).

## Context

A result used to be `[][]string`: the first row the names, then the text of
every cell. Everything that needed to know more had to guess it from the text:

- the sorter looked at the values to decide whether a column is numbers
  (so a varchar column of `"10"`, `"9"` was sorted as numbers, unlike `ORDER BY`);
- the sizer got the types from the metadata of a *table* by column name, so a
  query result, or a join with two `id` columns, had none;
- nothing was aligned, because nothing knew a column was numeric;
- the JSON viewer could not tell the number `1` from the text `"1"`;
- NULL, an empty string and DEFAULT were words inside the cell (ADR 0002).

## Decision

A **Result Set** is the rows together with what the columns are. It is built in
two stages, because the second one touches every reader of a row and must not
be done in one go.

### Stage 1 (done): what the columns are

- `internal/coltype` (standard library only) is the one classifier of types:
  `Kind` (integer, decimal, float, bool, date, time, timestamp, uuid, json, text,
  string, binary, interval), `Nullability`, and the declared precision, scale
  and length. It reads a database type name by its words, and what
  `database/sql` reports (`DecimalSize`, `Length`, `Nullable`) wins over the name.
- `drivers.PageResult.Columns`, `QueryBatch.ColumnInfo` and
  `QueryStreamResult.ColumnInfo` carry it. They are additive: `Rows`, `Columns`
  (the names) and every signature stay, a driver or a test that does not fill the
  new field gives nil, and a reader then looks at the values as it always did.
  The types are read once, before the first row, so streaming is not delayed and
  each batch repeats the same slice.
- The table keeps it in `ResultsTableState.columnInfo` and reads it through
  `columnInfoFor(info, header)`, which gives it back only for the header it was
  made for. Information that was made for another result is never believed
  (Stale Data), even if a path forgets to clear it.
- Readers: sorting (a declared text kind is ordered as text, a declared number
  as a number, a date as an instant; an unknown kind is guessed from the values
  as before), the column sizer (by position, so it works for a query and for
  duplicate names), alignment (numbers to the right) and the JSON viewer
  (numbers and booleans of typed columns are JSON numbers and booleans; a JSON
  column may hold a scalar).
- The sizer's old parser was moved here, not copied: `parseColumnType` is now a
  thin mapping of `coltype.Parse`, and its table of tests still passes.

### Stage 2 (not started): a real NULL

The cell markers (`NULL&`, `EMPTY&`) are retired in steps, each of which can
be shipped and reverted on its own:

1. **Read the driver value.** Scan into `any` / `sql.RawBytes` plus the driver's
   own null flag so that NULL and the empty string are told apart at the source
   (this fixes the known case where `database/sql` gives an empty string as nil
   `RawBytes`). Nothing else changes: the markers are still produced from it.
2. **Add the flag next to the markers.** A batch and a page get a per-row null
   bitmap (`[]uint64`, one bit per column), and `cellmark.Decode` becomes the
   only place that asks "is this NULL" (a function of cell *and* bitmap).
   Both representations exist for a while and a test checks that they agree.
3. **Move the readers** (CSV, JSON, Foreign Key Jump, sort, edit) from the
   marker to the bitmap, one reader at a time.
4. **Stop producing `NULL&` and `EMPTY&`** in the drivers. `DEFAULT&` stays: it
   is not data of a result but the state of a pending edit, and it lives in the
   table, not in the result.

Pending edit states (NULL, EMPTY, DEFAULT chosen by the person for a cell) are
kept separate from the NULL of a result throughout; they are never mixed into
the same representation.

## Consequences

- Stage 1 changes no signature and no wire format. A driver that cannot say
  what its columns are is not a problem.
- The result of a non-streaming fallback (`ExecuteQuery`) has only names, so
  it has no types; it behaves as before.
- Alignment and typed JSON are visible changes. Both are only applied when the
  driver says the column is numeric (or boolean, for JSON).
- Stage 2 must not start before step 1 has a test on each driver that tells
  `''` from NULL, and every step needs the whole `go test -race ./...` run on a
  machine that can build the repository.
