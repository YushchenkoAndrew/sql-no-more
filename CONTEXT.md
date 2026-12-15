# Lazysql

Context language for interactive database exploration in terminal UI.

## Language

**Foreign Key Jump**:
Keyboard action that follows a foreign key value from a source row cell to a referenced table view with a prefilled filter.
_Avoid_: FK drilldown, relation follow, link jump

**Foreign Key Peek**:
The row that a foreign key points to, shown in a small window on `K` without opening a table or a tab. The row is fetched on another goroutine and a late answer is dropped.
_Avoid_: FK preview, hover

**Column Profile**:
What a column of the result holds, read once from the rows that are loaded (`A`): NULLs, empty values, different values, the smallest and the largest, the most common values and their spread. The whole column is asked of the database only on request (`t`), in three separate questions with their own context.
_Avoid_: statistics, summary

**Session**:
The tabs of one connection as they were when the program was left: for a table its name, filter and sort; for an editor its text and cursor. It is data about places, not something to run: restoring it reads the pages of the tables and never runs an editor's text. Kept only when `restore_session` is on.
_Avoid_: workspace (that is the **Transaction Workspace**), layout

**Editor Effect**:
What a command of the editor's command line asks of the program around the editor (run a query, sort or search the results, export, leave). The Vim engine only returns it in the result of the key; the caller carries it out. This keeps the engine free of tview.
_Avoid_: callback, hook

**Jump Trail**:
The places that **Foreign Key Jumps** went through, in order, with the one the person is at. `Ctrl-O` goes back to the place before (the row, column and scroll the cursor had when it was left) and `Tab` forward again. A place is a tab, so going back never opens one.
_Avoid_: history (that is the history of queries), breadcrumbs, back stack

**Plan tree**:
The plan of a query (PostgreSQL `EXPLAIN (FORMAT JSON)`) shown as a tree of steps, each with the time it took itself, estimated against actual rows and a mark when it needs a look. `P` opens it; `d` compares it with the previous plan of the same query. A plan that was only explained (not run) has costs but no times, and is said to be.
_Avoid_: explain result (that is the text of `Ctrl-A`), execution plan viewer

**Query parameter**:
A `$1`, `?`, `:name` or `@name` in a query of the editor that stands for a value. The value is asked for when the query runs and is sent to the database as an argument, apart from the text of the query: it is never written into the SQL. What counts as one depends on the database.
_Avoid_: bind variable, placeholder (that is what the driver writes in its place), substitution, interpolation

**Schema drift**:
The columns of a table as its rows have them now differ from the columns that were cached for it: columns added or removed, or a column that changed to another kind of type. Noticed from the header of a page that was read anyway, so it costs no query; shown on the bar, and `R` reads the schema again. Never raised for the results of the editor.
_Avoid_: stale schema (that is what it means, not what it is called), schema mismatch

**Snapshot**:
A copy of a Result Set that the person kept (`m`) to compare a later result with (`M`). It is **deliberately old data**: the one exception to the Stale Data rule, allowed because it is never shown as the current result: wherever it is shown it carries the time it was kept, and when it is put back as a result the status says it is a snapshot, and Export All (which runs the query again) is not offered for it. Each tab keeps a few, within a memory limit, and they are never written to disk.
_Avoid_: backup, checkpoint, cached result

**Transaction Workspace**:
One open database transaction of an editor tab, on a connection that is kept for it, with the statements that ran in it logged. While it is open every statement of the tab runs in it; it ends by commit, by rollback, or because the connection was lost or the database committed it. Nothing else (the tree, other tabs, tables opened from the tree) takes part in it, so they do not see its changes. It is always shown (bar and tab mark) and never ended without the person saying so, except by a lost connection.
_Avoid_: session (that is the connection), unit of work, pending changes (that is what the table editor keeps before Save)

**Object palette**:
The `F3` list of the tables and views of the connection, searched by typing some of the letters of a name in order. It is built from the schema the tree has already loaded (no query), and shows favorites, recently opened and often opened objects first. What it keeps (counts, last time, favorites) is per connection and is only a memory of names: an object that is no longer in the schema stays listed as missing until it is forgotten, and is never opened.
_Avoid_: quick open, search (Search is the one in the table), bookmarks

**Write guard**:
The question the editor asks before it runs a script that changes something, when the statements in it can do damage (an `UPDATE` or `DELETE` that reaches every row, `DROP`, `TRUNCATE`...) or the connection is tagged production. What is dangerous is read from the tokens of each statement, never by matching text. It is answered by the person (`y`, or the name of the connection typed on production), never by default, and a script that is not confirmed is not run. It is a net for mistakes, not a security boundary.
_Avoid_: permission, lock (the connection's `ReadOnly` is what refuses writes), confirmation dialog (the table editor's own)

**Environment tag**:
The label of a connection that says what it is for (development, testing, staging, production, or the person's own). Production is drawn in the bar, the tree and the connection list so that it cannot be mistaken for another connection; the others are quieter. A custom label is protected like an untagged connection.
_Avoid_: profile, stage (as a noun for the tag)

## Relationships

- A **Foreign Key Jump** starts from one selected table cell in a source row.
- A **Foreign Key Jump** targets one referenced table view filtered by the selected value.
- A **Foreign Key Jump** adds a place to the **Jump Trail**; going back or forward never does.

## Example dialogue

> **Dev:** "Should Enter open JSON or follow relation here?"
> **Domain expert:** "If this cell supports **Foreign Key Jump**, Enter follows relation; otherwise Enter keeps existing behavior."

## Flagged ambiguities

- "drilldown" was used to mean both JSON inspection and FK navigation - resolved: use **Foreign Key Jump** only for relation navigation.

## Loading state

**Non-blocking Loading**:
A state where a DB operation is in-flight but the UI remains interactive. A status line indicator replaces the previous blocking modal.
_Avoid_: blocking modal, loading overlay

**Loading Indicator**:
A thin text indicator on the table's pagination bar showing "Loading..." while a query runs. Does not steal focus or block input.
_Avoid_: loading spinner modal

**Load Cancellation**:
When a new load is triggered on a table with an in-flight load, the previous operation is cancelled via context cancellation before starting the new one.
_Avoid_: queue, race

**Stale Data**:
Old table results remain visible during a reload. Only cleared on success when new data arrives. Exception: SQL editor queries clear immediately on execute. A second exception: a **Snapshot** is data that is old on purpose; it is only ever shown with the time it was kept.
_Avoid_: blank screen during load

## Results

**Result Budget**:
The number of bytes of memory that the rows of one interactive result (a query of the editor) may take. When it is used up the stream stops, the rows that fit stay, and the status says the result was capped.
_Avoid_: row limit (that is `max_query_rows`, a different cap), quota

**Cell Marker**:
The text a result uses, until it has a real flag, for a cell that is SQL NULL, an empty string or a DEFAULT. Only `internal/cellmark` knows its spelling.
_Avoid_: NULL string, magic value

**Result Set**:
The rows of a result together with what the columns are: their kind (integer, text, timestamp...), whether they can be NULL and their declared size. It is what the driver says, not what the values look like; a reader falls back to the values only when the driver said nothing.
_Avoid_: schema, table metadata (that is what a table has, not a result)
