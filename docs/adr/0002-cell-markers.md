# 0002. Cell markers: one definition, text escaped

Status: accepted, to be replaced by ADR 0004 (the Result Set) in R8 Stage 2.
Roadmap item R2.

## Context

A result is `[][]string`: a cell has no room to say "this is NULL". The code
met the problem by putting the words `NULL&`, `EMPTY&` and `DEFAULT&` in the
cell. It did this in many places by repeating the strings, and in places by
repeating the *words* `NULL`, `EMPTY`, `DEFAULT`, so that:

- a text value `NULL` was taken for SQL NULL (the Foreign Key Jump refused it,
  the JSON viewer showed it as `null`);
- a text value `NULL&` was taken for SQL NULL, and written as nothing to a CSV;
- a result of the editor written to CSV kept `NULL&` in the file.

## Decision

`internal/cellmark` is the only place that knows the markers.

- The three constants live there; nothing else spells them.
- A driver writes a value with `cellmark.Text(value)`, which adds one `&` to
  text that looks like a marker (`NULL&` becomes `NULL&&`), and NULL with
  `cellmark.Null`. A cell is therefore a marker only if the driver says so.
- A reader asks `cellmark.Decode(cell)`, which undoes the escape and says
  whether the cell was NULL, EMPTY or DEFAULT. The table keeps the marker as the
  reference of the cell it draws, so the cell can be asked later
  (`isMarkerReference`, `cellValue`) without reading its text.
- The header row is never a marker.
- Every output (CSV, JSON viewer, Foreign Key Jump, sorting) goes through
  these functions.

## Consequences

- A column called `NULL&` and a value `NULL&` are now both safe.
- Text in `state.records` can have an extra `&`; a reader that does not use
  `cellmark` sees it. The readers that exist were moved.
- `database/sql` can give an empty string as `nil` `RawBytes` (a driver that
  returns a Go string), so an empty value may still read as NULL. Only R8 reads
  the driver's own value.
- This is a stop on the way. R8 Stage 2 replaces the strings with a flag; the
  functions of `cellmark` are the place to change and the tests say what has to
  stay true.
