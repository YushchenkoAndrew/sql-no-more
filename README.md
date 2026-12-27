<div align="center">

# sql-no-more

### The terminal SQL client for people who live in vim.

A [lazysql](https://github.com/jorgerojas26/lazysql) fork with its own vim editor, a rewritten key handler and a lazygit look.

![Go](https://img.shields.io/badge/Go-1.23+-00ADD8?logo=go&logoColor=white)
![Nix](https://img.shields.io/badge/Nix-flake-5277C3?logo=nixos&logoColor=white)
![License](https://img.shields.io/badge/license-MIT-green)

PostgreSQL · MySQL · SQLite · SQL Server · ClickHouse

</div>

```
┌─ Tree ─────────┐┌─ Editor ─────────────────────────────────────────┐
│ ▾ public       ││ SELECT u.id, u.name, count(o.id)                 │
│   ▸ users      ││ FROM users u JOIN orders o ON o.user_id = u.id   │
│   ▸ orders     ││ GROUP BY 1, 2;                                   │
│                │├─ Results  / ali  2/40 ───────────────────────────┤
│                ││ id │ name  │ count                               │
│                ││ 1  │ alice │ 12                                  │
│                ││ 2  │ bob   │ 7                                   │
└────────────────┘└──────────────────────────────────────────────────┘
```

## Highlights

- **A real vim editor.** Normal, Insert and Visual modes, counts, operators (`d c y > < gu gU g~`), text objects (`iw a" i(`), undo and redo, `.` repeat, macros (`qa` … `q` records into register `a`, `@a` plays it, `3@a` three times, `@@` the last one, `qA` adds to `a`; registers are `a`-`z` and `0`-`9`, they live as long as the editor does, and the status bar says `recording @a`). A macro feeds the recorded keys to the editor one by one, so it does what typing them does; it cannot run for more than 100,000 keys or nest more than 32 deep, and a pass that changes nothing ends the repeats. A command line opens with `:` (in Visual mode with the selected lines as the range, `'<,'>`; `3:` starts `.,.+2`): `:N` goes to a line, `:/pattern` finds the next line that matches, `:[range]s/pattern/replacement/[gi]` substitutes (Go regular expressions, `&` and `\1`-`\9` in the replacement, `\r` breaks the line), `:[range]sort[!] [i][n][u]` sorts lines (the sort is stable and `u` removes duplicates), `:[range]normal keys` types keys on each line of the range (`<Esc>`, `<CR>`, `<C-x>` and `<lt>` are written like that; the lines go from the last to the first, so a command that adds lines does not shift the rest; one undo), `:[range]run` runs the lines (or the whole text) the way Ctrl-R does, `:rsort column [desc]` and `:rsearch text` sort and search the rows of the results, `:export [path]` opens the export window with the path filled in (nothing is written until it is confirmed), `:q` leaves the editor and `:help` lists the commands. Up/Down browse the commands that were run, Ctrl-U/Ctrl-W/Home/End/Left/Right edit the line, Esc closes it, `@:` repeats the last one, and a macro records the command line too. What a command did or why it failed shows in the status bar until the next key. Half typed commands pop up a box with the keys that can follow.
- **Instant keys.** The key handler is rewritten, so every key is answered in the same frame. Panes move with `Ctrl-H/J/K/L`.
- **Rows to queries.** `c` turns a result row into an `UPDATE`, `d` into a `DELETE`, each in a new tab. The table is found from the query and its primary key, joins included. Nothing runs until you run it.
- **Explain in one key.** `Ctrl-A` copies the query to a new tab and runs `EXPLAIN ANALYZE`, with full scans in red and index lookups in green. Only reading queries are analyzed; an `UPDATE` or `DELETE` is explained, never run.
- **Values, not text.** A query with `$1` (PostgreSQL), `?` or `:name` (MySQL, SQLite, ClickHouse), `@name` (SQL Server, SQLite) asks for the values before it runs, each with a type (integer, decimal, boolean, timestamp, JSON, NULL...). The values are sent to the database apart from the query, never written into it, so what you type cannot change what the query does. A `?` or `$1` in a string or a comment is not a parameter.
- **fzf-like search** (`/`) in results: narrows the rows as you type and lights the matches. In the tree it does the same: only the matches and the nodes above them stay. `Enter` shows the whole tree again with the cursor on the match, and `n` / `N` go to the other matches (`TreeFilter = false` only jumps from match to match, without hiding anything). Several words are looked for together, in any order and anywhere in the name or in the names above it: `pub users` finds `users` in the schema `public`. Case, repeated spaces and tabs do not matter, and every `/` starts with an empty box.
- **History that tells what happened.** The query history marks every run as worked, failed or stopped, with its time and row count, and `/` then `!` narrows it to the failures.
- **Know where you are.** The line at the bottom shows the keys that work where the cursor is, and at its right the connection (`● PostgreSQL · localhost:5432 · focalpoint · READ ONLY`, a file name alone for SQLite), the state of the query of the editor, and the row and column of the cursor in the results. A connection that is lost says `DISCONNECTED` in red while the app tries it again every few seconds. It shows no user name and no password.
- **Tabs that tell you.** The tab of an editor carries `●` when you have typed text that has not been run (it would be lost with the tab), `▶` while its query runs and `✗` when the last run failed and the text is still the one that failed.
- **How long it took, and how many rows.** The title of the results shows the time of the query and the rows it gave at its right (`[^j] Results · 83 ms · 120 rows`) for queries run in the editor, and so does the bar at the bottom. A `+` after the number (`500+ rows`) says that there are more than were read.
- **Looks right.** lazygit-style borders, the `sqlit` theme, ten presets, optional transparency.
- **Mouse and touchpad.** Click to focus, swipe left/right (or hold `Ctrl` and turn the wheel) to scroll wide results, or a long name in the tree.

## Install

### Nix (flake)

Try it:

```bash
nix run github:YushchenkoAndrew/sql-no-more
```

On NixOS, add it to your system flake:

```nix
{
  inputs.sql-no-more.url = "github:YushchenkoAndrew/sql-no-more";
  inputs.sql-no-more.inputs.nixpkgs.follows = "nixpkgs";

  outputs = { nixpkgs, sql-no-more, ... }: {
    nixosConfigurations.myhost = nixpkgs.lib.nixosSystem {
      modules = [
        ({ pkgs, ... }: {
          environment.systemPackages = [
            sql-no-more.packages.${pkgs.stdenv.hostPlatform.system}.default
          ];
        })
      ];
    };
  };
}
```

Or use the overlay and write `pkgs.sql-no-more` wherever you list packages (also fine for home-manager):

```nix
nixpkgs.overlays = [ inputs.sql-no-more.overlays.default ];
```

Update later with `nix flake update sql-no-more`. `nix develop` gives a shell with Go, gopls, golangci-lint and delve.

### From source

Go 1.23 or newer:

```bash
git clone https://github.com/YushchenkoAndrew/sql-no-more
cd sql-no-more
go build -o sql-no-more .
```

## Quick start

```bash
sql-no-more                      # pick or add a connection
sql-no-more --read-only          # no writes
sql-no-more -c ./my.toml         # exactly this config file (an error if it is missing)
sql-no-more --no-config          # no project file (.sql-no-more.toml)
sql-no-more --theme nord         # a theme for this run
sql-no-more connect postgres -H localhost -p 5432 -U app -d focal   # asks for the password
sql-no-more connect postgres -H db.example.com -U app -d shop -W 'my secret'        # a password as an argument
sql-no-more connect sqlite --database ./database.db
sql-no-more connect focal        # a connection by its name
sql-no-more postgres://app@localhost/focal   # a URL, as always
```

A project can keep its connection in `.sql-no-more.toml` (`[connection]`, `[connection.options]`, `[ui]`),
found from the current directory upwards, and open it with `sql-no-more connect`. The password is asked for
(hidden), or comes from `--password` / `-W` (it can stay in the shell history and show in `ps`: use the file,
`--password-env` or the prompt if that matters), `--password-env`, `--password-file` or `--password-stdin`;
the command line wins over the file. A password written in the file is allowed, with a warning not to commit
it (`password = "${env:NAME}"` keeps it out).
Everything is in [docs/configuration.md](docs/configuration.md#the-project-file).

| Step | Keys |
| --- | --- |
| Open a node in the tree | `Ctrl-H`, `j` / `k`, `l` |
| Browse a table | `Ctrl-L` on it: a new editor tab with its `SELECT` opens (every press makes another), `Enter` runs it |
| Look at the results | `Ctrl-J`, then `/` to search, `v` / `V` to select |
| Change or delete a row | `c` or `d`: a new tab holds the query, review it, run it |
| See why a query is slow | `Ctrl-A` |
| All keys | `?` |

## Default Keybindings

**Everywhere**

| Key | Does |
| --- | --- |
| `Ctrl-H` `Ctrl-J` `Ctrl-K` `Ctrl-L` | tree · results · editor · editor |
| `Ctrl-E` `Ctrl-T` | new editor tab (`Ctrl-T` works from the tree, the results and the editor itself; the tab is empty, independent of the others and has the focus) |
| `Ctrl-L` in the tree | a new editor tab with a `SELECT` of the table or view under the cursor; the editors that are open are not touched |
| `F9` | the theme picker (it was `Ctrl-T` before) |
| mouse wheel | over the results it moves the row by one for a notch and faster for a long spin; sideways (touchpad, or `Ctrl` + wheel) it moves by single characters, not by columns, and gains speed the longer the swipe goes; the cursor moves along to the nearest column that is whole in the view, so it is never out of sight. Every second row of the results is a little darker |
| `Ctrl-Z` | maximise the window you are in, and put it back with a second press: the tree takes the whole width; in the tabs the tree is hidden and, in an editor tab, the editor or the results takes the whole tab. The JSON and preview popups fill the screen the same way. Moving to another window ends it |
| `F3` | the object palette: go to a table or view by typing a few of its letters. See [Going to a table by name](#going-to-a-table-by-name) |
| `F6` | the transaction panel of the SQL editor tab (also from the editor): begin, commit, roll back, and the log of what ran in it. See [Transactions](#transactions-in-the-editor) |
| `F4` | query history (and saved queries). Every query from the editor is listed with a mark for how it ended (`✓` worked, `✗` failed, `⊘` stopped), when it ran, how long it took and how many rows it gave. `/` filters by the text of the query or of its error; start the filter with `!` to see only the failed ones (`!users`). `Enter` opens the query in the editor, `y` copies it, `s` saves it. Entries from before these columns were kept show them blank |
| `Ctrl-W` | close the current tab (also while typing in the editor) |
| `Ctrl-G` | duplicate the editor tab (also while typing): the same query, the cursor where it is and the same database, in a new tab named `Editor copy`. The copy has its own text, its own undo history (empty) and no results, and nothing of the original is run again |
| `[` `]` | previous · next tab |
| `Ctrl-C` | quit, no questions |

**Editor**

| Key | Does |
| --- | --- |
| `Ctrl-R` `F5` `Ctrl-Enter` `Alt-Enter` | run the query |
| `Enter` in Normal mode | run the query |
| `F8` | run only the statement under the cursor, or the selection |
| `Ctrl-K` in Insert mode | open or take a completion |
| `Ctrl-/` | comment the line or selection |
| `Ctrl-Backspace` `Alt-Backspace` | delete the word before the cursor (Insert mode). In a terminal that sends `Ctrl-H` for `Ctrl-Backspace`, the same key in Normal mode goes to the tree |
| `Tab` `Shift-Tab` in Insert mode | indent by two spaces · remove one indent; with suggestions listed, next · previous suggestion instead |
| `↓` `↑` · `Ctrl-N` `Ctrl-P` · `Enter` | with suggestions listed: next · previous · take it |
| click | put the cursor there, or take the suggestion clicked. A click outside the editor within half a second of typing is ignored, so a touchpad tap does not move the keyboard away |
| `Ctrl-A` | `EXPLAIN ANALYZE` of the selection or the statement under the cursor, in a new tab |
| `Esc` | leave Insert (in Normal mode it does nothing; `Ctrl-J` goes to the results) |

**Tree**

| Key | Does |
| --- | --- |
| `j` `k` · `gg` `G` | down · up · first · last node |
| `l` `h` | open · close a node |
| `/` · `c` `e` | filter · collapse · expand all |
| `<` `>` | scroll the tree left · right, to read a long name (a sideways swipe or `Ctrl` / `Shift` + wheel over the tree does the same) |
| `Ctrl-/` or `D` | open an editor tab with the `CREATE TABLE` of the selected table: all columns, constraints and indexes (PostgreSQL, MySQL, SQLite, SQL Server, ClickHouse). |

**Results**

| Key | Does |
| --- | --- |
| `/` `n` `N` | fuzzy search · next · previous match |
| `v` `V` | select columns · rows |
| `(` `)` | after a script: the result of the statement before · after |
| `-` `=` | sort the column of the cursor, descending · ascending (`J` `K` too) |
| `Space` · `V` | mark a row · select rows downwards (`Space` marks them all). The marks are what `y` copies |
| `y w` | copy the value of the cell (an empty string is copied as nothing, `NULL` as `NULL`). Rebind the keys after `y` in `[keymap.yank]` |
| `y y` | copy the row as text, tab separated (the marked rows, or the selected ones, when there are any) |
| `y s` `y m` `y j` `y c` | copy the row, the marked rows or the selected ones as SQL `INSERT`, Markdown, JSON or CSV, with no menu: one key after `y` |
| `y Enter` `Y` | the menu of all of those (arrows, or the same keys `w` `y` `s` `m` `j` `c`; `Esc` closes it). Any other key after `y` cancels. With `v` selected, `y` copies the cells at once |
| empty and `NULL` | an empty string is drawn as `''` and `NULL` as `NULL`, both in italic and in a colour that reads on every row, on the row of the cursor and under the cursor itself. A cell of spaces is drawn blank. What is copied or exported is the value, never the mark |
| `p` or `Ctrl-V` | preview the data: an `EXPLAIN` result as a tree (slowest step marked), rows as Markdown; `y` copies it, `w` toggles wrap. `Ctrl-Shift-V` stays the paste of the terminal |
| `x` | choose the visible columns (saved per table) |
| `z` `Z` | JSON preview of the cell · row, or of everything selected with `v` / `V`. Arrays of more than 20 items are folded to `[...]`; `c` folds / opens them; `y` copies all of it, `w` toggles wrap |
| `K` on a foreign key | the foreign key peek: the row the key points to, in a small window, without opening a table or a tab. It opens at once and says "Loading the row…"; `Esc` closes it and stops the query. `Enter` goes to the row (the same as the foreign key jump), `j` `k` `g` `G` scroll a wide row, `K` or `q` close it. A key that points to nothing says so; a NULL value has nothing to peek at, so `K` sorts as it does elsewhere (the other sort keys sort on a foreign key too) |
| `Ctrl-O` · `Tab` | the Jump Trail. After a foreign key jump, `Ctrl-O` goes back to the table you jumped from, on the row, column and scroll you left (the tab is not opened again), and `Tab` goes forward again. Chained jumps are followed one by one; a tab that was closed is skipped and said so; if the result was loaded again meanwhile the position is kept as well as the rows allow and the status says so. `Tab` is also `Ctrl-I` in a terminal, so the two cannot be told apart; both are ignored while you type in the editor or a field. Rebind them in `[keymap.table]` as `JumpBack = "..."` and `JumpForward = "..."` |
| `I` | the Inspector: every field of the row on the left (`PK`/`FK` marks, `NULL`/`empty` told apart) and the value of the field under the cursor on the right, in full, with line numbers. `j` `k` `g` `G` move (between fields, or between lines after `Tab`), `[` `]` go to the previous · next row without closing it, `/` filters the fields by name (on the left) or searches the value (on the right; `n` `N` next · previous match; the first `Esc` ends the search), `r` raw / formatted, `w` wrap, `t` a JSON value as a tree (`c` folds long arrays, `p` copies the path of the line as `$.a[0]`, `P` as a PostgreSQL `#>>` path), `y` copies the raw value, `Y` as shown, `S` as a SQL literal, `Enter` follows a foreign key. It shows the rows that were there when it was opened and closes by itself if they are replaced |
| `A` | the profile of the column of the cursor, for the rows that are loaded: how many values are NULL and empty, how many are different (`Unique` when every one is), the smallest and the largest (as numbers or dates when every value reads as one, else as text), the mean, the 5 most common values and a spread in 10 ranges, drawn as bars. `t` asks the database for the whole column (rows, not NULL, different, smallest, largest: three questions, so a type that cannot be compared loses only its own figure; the filter of the table applies); `Esc` closes the window and stops them. Only on the Records tab; a result of a query can be profiled for its loaded rows only |
| `P` | the plan of a query as a tree (PostgreSQL). On the result of an editor query it runs `EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON)` in a new tab for a reading statement, and a plain `EXPLAIN (FORMAT JSON)` for one that writes (an `UPDATE`, `DELETE`, or a `WITH` that changes data is never run to be explained), and opens the tree when it is done; on a result that already is a JSON plan it opens at once. Each step shows its own time (what the step itself took, not its children), its share of the whole, estimated against actual rows, loops, buffers and what the planner chose. The slowest step, table scans that throw away most rows, indexes, wrong estimates (`underestimate`, `overestimate`, `wasted`), disk spills and steps run thousands of times are marked and the reason is written next to them. `j` `k` `g` `G` move, `c` or `Enter` folds, `n` `N` jump between the steps that need a look, `d` compares with the previous plan of the same query in this session (time, cost and every step that got faster or slower, new or gone), `y` copies the plan as text, `Y` the details of the step, `P` or `Esc` closes. Rebind them in `[keymap.plan]` |
| `m` · `M` | keep a snapshot of the result · compare the result with a snapshot: rows added, removed and changed, with the cells that changed (see [Comparing results](#comparing-results-snapshots)) |
| `c` `d` | `UPDATE` · `DELETE` query in a new tab |
| `D` | mark the row deleted (`Ctrl-S` applies) |
| `Ctrl-A` | explain the query |

## Configure

Config file: `~/.config/lazysql/config.toml` (the same place as lazysql).

```toml
[application]
EnterRunsQuery = true            # Enter in Normal mode runs the query
EscLeavesEditor = false         # true: Esc in Normal mode goes to the results
TreeFilter = true                # / in the tree shows only the matches and their parents; false walks from match to match with n / N
MaxCellWidth = 32               # widest a column of the results is, in columns of the screen; a longer value ends in an ellipsis (Ctrl-V shows it whole). 0 = no limit
DisableAutoColumnWidth = false  # true: the columns are not sized from their content (see below), tview sizes them from the rows on the screen

[theme]
Preset = "sqlit"                 # see the list below
Transparent = true               # let the terminal's own opacity show through

[theme.Colors]
Border = "#6D8DC4"               # override single colors
```

Presets: `sqlit` (default), `lazygit`, `default`, `light`, `dracula`, `gruvbox-dark`, `solarized-light`, `nord`, `tokyo-night`, `catppuccin-mocha`.

`Transparent` also turns off the highlight of the line with the cursor and the tint of every second row, so the whole table lets the window show through. Transparency is the terminal's job. Set its opacity, for example kitty `background_opacity 0.8`, alacritty `opacity = 0.8`, ghostty `background-opacity = 0.8`.

### How wide a column is

Each column of the results is given one width when the result arrives, and keeps it: moving the cursor, scrolling, hiding a column or redrawing never changes it.

```
width = clamp(4, max(header, values), MaxCellWidth)
```

- **values** is the width that 90 % of a bounded sample of the values fit in (95 % for `TEXT`, the widest value for numbers, dates and the like), not the widest value. One long value does not decide the width: it ends in an ellipsis and `Ctrl-V` shows it whole. A value that is only a little wider than that (a fifth, two characters at least) is shown whole.
- **sample**: the first 1024 rows, all of them; after that every 16th row, 4096 rows at most. So the width of a result of up to 1024 rows does not depend on how it is sorted.
- **type**, when the table's metadata has it, sets what the values need at least and at most: a boolean 5, a UUID 36 (shown whole even when `MaxCellWidth` is smaller), a date 10, a timestamp 19, a `numeric(p,s)` its precision (up to 16), JSON 8, an integer 20 at most, a `varchar(n)` n at most. Types are matched by their words, not by the names of one database, so PostgreSQL, MySQL, SQLite, SQL Server and ClickHouse work alike. The columns of a query result have types too, as the driver reports them for the result (`INT8`, `NUMERIC(10,2)`, `VARCHAR`...): they size the columns, put numbers on the right, decide how a column is sorted (a `varchar` of digits is text, like `ORDER BY`) and how the JSON viewer writes its values. When a driver does not say, the values are looked at instead, and a column that holds only UUIDs is taken for one.
- **the header** is always shown whole (up to the limit). The header of a table keeps 2 more characters for the arrow of the sort.
- **NULL** always fits.
- **rows that arrive later** (a query that streams) can make a column wider, never narrower. A new query, or a new page, sizes the columns again; the same rows sorted, searched or shown again keep their widths.
- Widths are widths on the screen: wide (CJK) characters count 2, combining marks 0.

`DisableAutoColumnWidth = true` brings back the old behaviour, where tview sizes a column from the rows that are on the screen at the time.

## Query values (parameters)

Run a query that has parameters and a box asks for them:

```sql
SELECT * FROM orders WHERE user_id = $1 AND created_at >= $2;   -- PostgreSQL
SELECT * FROM orders WHERE user_id = :user AND status = :status; -- MySQL, SQLite, ClickHouse
SELECT * FROM orders WHERE user_id = @user;                      -- SQL Server (and SQLite)
```

| Key | |
| --- | --- |
| any text | goes to the value that is active (marked `▸`): a `q` is a `q`, nothing else in the program is bound while the box is open. A value is a small editor: arrows, `Home`/`End` (or `Ctrl-A`/`Ctrl-E`), `Backspace`/`Delete`, `Shift`+arrows to select, `Ctrl-Z` to undo, paste |
| `Enter` | a new line in the value (a value can have several lines; pasted line breaks are kept) |
| `Tab` · `Shift-Tab` | next / previous value; `Up` / `Down` do the same from the first / last line of a value |
| `Ctrl-Y` | the type of the value: auto, text, integer, float, decimal, boolean, timestamp, json, null |
| `Ctrl-N` | the value is NULL (again: back to its type) |
| `Ctrl-Enter` | run, when every value fits its type; otherwise it goes to the first that does not and says why. Terminals that cannot tell `Ctrl-Enter` from `Enter` send `Ctrl-J` or `Alt-Enter`; `F5` and `Ctrl-R` run too |
| `Esc` | cancel: nothing is run |

Rebind them in `[keymap.params]` (`ParamRun`, `ParamNext`, `ParamPrev`, `ParamKind`, `ParamNull`). `Ctrl-Enter` always runs. Only `Ctrl-C` (quit), `F9` and `F10` still act on the whole program while the box is open.

- **What is a parameter** depends on the database. PostgreSQL: `$1`, `$2`, ... (its `?` is an operator of `jsonb`, and `:x` is a slice). MySQL and ClickHouse: `?` and `:name`. SQLite: `?`, `?3`, `:name`, `@name`, `$name`. SQL Server: `@name`, but not `@@global`, and not in a text that has `DECLARE` or `SET @x` (those are variables, which cannot be told from values). Anything inside a string, a quoted name, a comment or a `$$ ... $$` body is not a parameter. A statement that starts with `CREATE`, `ALTER`, `DROP`, `TRUNCATE`, `GRANT`, `REVOKE`, `COMMENT`, `RENAME` (and `EXEC` on SQL Server) is run as it is: no database takes a parameter there.
- **The types.** `auto` sends a plain integer (`42`, not `007` or `+5`) as an integer and anything else as text, so a zip code or a code with leading zeros is never changed. `integer` and `float` are checked and sent as numbers; `decimal` is checked and sent as typed, so no digit is lost; `timestamp` is checked (`2026-01-31`, `2026-01-31 10:00:05`, `10:00`, with an offset if you want) and sent as typed, so no time zone is applied for you; `json` is checked; `null` is NULL. A value that does not fit its type is never sent.
- **The same parameter twice** (`$1` twice, `:id` twice) is asked once.
- **PostgreSQL runs a query with values as one statement** (that is how the protocol works), so a selection of several statements with parameters fails there: run them one at a time. A value that has no type to take from the query (`SELECT $1`) needs a cast, `SELECT $1::int`, as in `psql`.
- **Values in the query: `-- [PARAMS]`.** A query can carry its own values in a line comment at the end of its statement, a JSON array, the way many programs log a query. Paste it into the editor and run it: no box is asked.

  ```sql
  SELECT *
  FROM some_table
  WHERE id = $1
    AND category IN ($2, $3, $4)
    AND status = $5
  ORDER BY created_at DESC
  -- [PARAMS] [123, "Contract", "Supplier", "User", true]
  ```

  The comment is taken out of the statement and the values are sent to the database as arguments of the query, never written into the SQL text. The first value is for `$1`, the second for `$2`, and so on; strings stay strings (`"007"` is text, not 7), integers, decimals, booleans and `null` are sent as such, and a number that an `int64` or a float cannot hold exactly is sent as the digits that were written. An array or an object (`[1, 2]`, `{"a": 1}`) is sent as JSON text. A long list may go over several comment lines, each starting with `--`:

  ```sql
  -- [PARAMS] [
  --   "uuid-1",
  --   "uuid-2"
  -- ]
  ```

  - **Where it is read.** Only where the text is a real `--` line comment: the same words in a string, a quoted name, a `/* */` comment or a `$$ ... $$` body are just text, and a comment such as `-- note [PARAMS] ...` is an ordinary comment. Blanks around the marker do not matter (`--[PARAMS][1]` works). Your other comments are kept.
  - **A script of several statements.** The values of a statement are in the comment at its end, before or after its `;`; one comment before the first statement belongs to that statement. Each statement runs with its own values, one after the other, and the last one gives the result. It stops at the first that fails and says which (`statement 2 of 3`). In a script where some statement has a comment, a statement with parameters and no comment of its own is refused (without any comment the box asks for the values, as before), and so is a second comment in one statement. The statements of a script run each on its own connection of the pool, unless a transaction is open (`F6`): then all of them run in it.
  - **Errors, never a silent run.** A list that is not valid JSON, not closed (`]` missing), not an array, a count that does not fit (`$3` and two values, or three values and `$2` as the last), a value that does not fit, a comment with no list: the query is **not run**, and the message says the line, the statement and the parameter. It never prints a value. This is checked before the write guard asks about the script.
  - **Other databases.** The marker works with every driver, but the values are matched to the placeholders as the database writes them. PostgreSQL: `$1`, `$2` ... by number (every number from 1 to the last must be used). MySQL, ClickHouse and SQLite: `?` by position (`?3` of SQLite by number). Named parameters (`:name`, `@name`, `$name`, SQL Server's `@p1`) take the values in the order the names **first appear**, and a name used twice is one value; the list cannot carry the names. A statement that mixes numbered and named placeholders is refused. A `#` comment (MySQL) is not read, only `--`. PostgreSQL sends a value apart from the statement, so a bare `SELECT $1` needs a cast (`$1::int`), and a JSON array is a JSON value, not a PostgreSQL array: write `$1::jsonb` and `jsonb_array_elements_text` or an `IN ($1, $2, ...)` list.
  - **History.** The history keeps the query as written, comment included, so the values are in it, and it can be run again. Export All is not offered for such a result, as for values typed in the box.
  - **Off.** With `query_parameters = false` the comment is just a comment and the query is sent as it is.
- **Remembered values.** The values typed for a query start the box the next time the same query is run in this session. When the query is one of your saved queries (the whole text, or one of its statements), the values are also kept in a file next to the saved queries (`saved_queries/<connection>.params.json`, readable only by you), so they are there after a restart. They are only ever data: they are read back as values and sent as arguments. A value of more than 4 KB is not kept. Nothing about a query that is not saved is written to disk.
- **History and export.** The history keeps the query as you wrote it, with the placeholders, never the values. Export All is not offered for the result of a query with parameters, because it runs the query again and has no values to give it.
- Turn it off with `query_parameters = false` in `[application]`: every query is then sent as it is.

## Comparing results (snapshots)

Run a query, press `m` to keep a **snapshot** of the rows on the screen, change the data or the query, run it again and press `M`: the new result is set against the snapshot.

| Key | |
| --- | --- |
| `m` | keep a snapshot of the result (the rows as the database gave them, with NULL and empty text kept apart) |
| `M` | compare the result on the screen with the newest snapshot of this tab; `M` or `Esc` closes |

In the comparison:

| Key | |
| --- | --- |
| `j` `k` `g` `G` | move between the changed rows; `h` `l` scroll the columns |
| `Tab` | switch between the changed rows and the rows of the snapshot (read-only) |
| `[` `]` | compare with an older · newer snapshot of this tab |
| `K` | choose the key columns (`Space` toggles a column, `Enter` compares again, none chosen = automatic) |
| `r` | put the snapshot back as the result (editor results only; it is marked as a snapshot, not live) |
| `x` | drop the snapshot |
| `y` | copy the changes as text (`+` added, `-` removed, `~` changed with `(was ...)`) |

Rebind them in `[keymap.diff]`.

- **Rows are matched by a key.** The columns you chose win; otherwise the primary key of the table, when both results have all of its columns; otherwise whole rows are compared, so a changed row shows as one removed and one added. The head of the columns underlines the key.
- **Changed cells** are drawn in reverse video in the row (no new theme color is needed) and the line under the list says what each changed cell was: `status: paid → shipped`.
- **Duplicate and missing keys are said, not guessed.** A key that two rows have is marked `?` on those rows and counted at the top; rows with a NULL in the key cannot be matched by it and are compared as whole rows; a column that is only in one of the results is listed and not compared.
- **A snapshot is old data.** It is always shown with the time it was kept, and `r` puts it back with a status line that says it is not the current result, and Export All (which would run the query again) is not offered for it. A result that was cut short (the row limit, an error part of the way) is marked partial in the snapshot and in the comparison, because rows that were not read show as added or removed.
- **It is a copy of the rows on the screen**: for a table, the page, sort and filter that are shown, without pending edits; for the editor, the result of the last query. Nothing is read from the database again.
- **Memory.** Each tab keeps 5 snapshots at most and 32 MB together (`snapshots_per_tab`, `snapshot_memory_mb` in `[application]`); the oldest go first, and a result that does not fit alone is refused with a message that names the setting. Closing the tab drops its snapshots; they are not written to disk. With `snapshot_previous_results = true` (off by default) a query of the editor first keeps the result it is about to replace, under the same limits, so `M` can compare the new result with the one before without pressing `m` (a result with no rows, a plan, one still loading and one that is already a snapshot are not kept). Comparing is limited to 400 000 rows in the two results together.

## Going to a table by name

`F3` opens a list of every table and view of the connection. Type some of the letters of a name, in order, and the list narrows to what matches, best first (`ordit` finds `order_items`); words separated by a space must all match, a lower case query ignores case and one with a capital letter does not. The matching letters are drawn in the accent color.

```
 Go to table or view
 > ord
 Favorites · 1
 ★ public.orders                          shop · 12× · 5 min ago
 All objects · 2
   public.order_items                     shop
   audit.order_log                        shop
```

- **Before you type**, the list is your favorites, then the ones opened last (8), then the ones opened most often (8, at least twice), and then every object by name. After you type there are no headings, only matches.
- **Keys.** `Enter` opens it, as from the tree (a table shows its rows; a view opens a tab with `SELECT * FROM` it). `Ctrl-L` opens a `SELECT * FROM` it in an editor tab, for a table too. `Ctrl-F` makes it a favorite, or takes it off. `Ctrl-X` forgets what is kept of it (its count and its mark). `Down`/`Ctrl-N`/`Tab` and `Up`/`Ctrl-P` move; `PgDn`/`PgUp` move a page. `Esc` or `F3` closes it. Rebind them in `[keymap.objects]`.
- **What is counted.** Every table opened from the tree, from this list or by a foreign key jump counts as one use. The counts, the last time and the favorites are kept per connection in `lazysql/objects/<connection>.json` in the config directory (written by renaming, readable by you only), up to 1000 objects and 200 favorites; the ones opened longest ago and least go first.
- **Dropped or renamed.** An object that was kept but is not in the schema any more is still listed, marked `not in the schema · Ctrl-X forgets`, and `Enter` says so instead of opening it. It is only called gone for a database the tree has loaded; for one it has not read yet it is opened as usual. A rename shows as a missing object and a new one.
- **No query is sent.** The list is made from the schema the tree has already loaded. If a database is still being read the list says so, and more objects appear when you press `F3` again.
- Tables and views only; functions and procedures are not in the list.

## Write protection and environment tags

Tag a connection with what it is for, and the editor asks before it runs what can do damage. In the configuration:

```toml
[application]
write_protection = "standard"      # or "strict" or "off"

[[database]]
Name = "shop (live)"
environment = "production"         # development, testing, staging, production, or a label of your own
URL = "postgres://…"
# write_protection = "strict"      # this connection's own level
```

The connection form has an Environment field too. A tag is shown: ` PROD ` in reverse video in the bar, `[PROD]` on the tree, `PRODUCTION` across the top of the main window and before the name in the list of connections; development, testing, staging and your own labels are shown quieter.

```
 ┌ Write guard · PROD ───────────────────────────────────────────┐
 │ Run these 2 statements on PRODUCTION? It can destroy data     │
 │                                                               │
 │ 2/2  DELETE without WHERE: every row of orders is changed     │
 │          DELETE FROM orders                                   │
 │ 1/2  changes data                                             │
 │          UPDATE users SET active = false WHERE id = 7         │
 │                                                               │
 │  Type shop (live) to run it: ▏                                │
 │ Enter run (when the name is right) · Esc cancel               │
 └───────────────────────────────────────────────────────────────┘
```

- **What is asked.** `standard` (the default): before an `UPDATE` or `DELETE` that reaches every row (no `WHERE`, or one that is always true, such as `WHERE 1 = 1`), `DROP`, `TRUNCATE` and `ALTER TABLE ... DROP`; on a production connection also before every statement that changes anything, and for the dangerous ones **the name of the connection has to be typed**. `strict`: before every statement that changes anything, on every connection, and before a change of the type of a column or a `CREATE OR REPLACE`. `off`: never (the tag is still shown). A misspelled level is `standard`, never `off`.
- **How it is read.** From the tokens of each statement, not by looking for words: a `WHERE` in a string, a comment or a subquery is not the statement's; the steps of a `WITH`, `EXPLAIN ANALYZE`, `ON CONFLICT DO UPDATE`, `FOR UPDATE` and `ON DUPLICATE KEY UPDATE` are read as what they are; every statement of a script is looked at, and the question lists the ones that matter and where they are (`2/5`). A `CALL` or `EXEC` cannot be read: on production it is asked about as a change.
- **The answer is yours.** `y` runs it; `n` or `Esc` does not (nothing is run, and nothing is put in the history); `Enter` and every other key do nothing, and there is no timeout. Keys: `[keymap.guard]`.
- **In a transaction** (`F6`) a plain change is not asked about, a dangerous one is asked as a yes or no, and the question says it can be rolled back. On MySQL a schema change commits by itself, so it is asked about in full.
- **Rows changed** are shown after a statement runs (`12 rows affected`), and are in the query history and in the log of a transaction.
- **The table.** Changes made in the table (`Ctrl-S`) keep their preview and their question, which names the environment. They change rows by their key, and exactly one row each (see [row changes](#read-only-connections-and-row-changes)).
- **It is a net for mistakes**, not a security boundary: it does not read what a stored procedure does, and whoever can edit the configuration can turn it off. A read-only connection (`ReadOnly`) is still the way to forbid changes.

## Running statements and scripts

`Ctrl-R`, `F5` and `Enter` run the whole editor, or the selection when there is one. `F8` runs one statement: the one under the cursor (between two statements, the one below). A trigger or a routine with `BEGIN … END` is one statement. Where the text cannot be split safely (SQL Server control flow, MySQL `DELIMITER`) nothing is run and the status says why: select the text instead.

- **PostgreSQL and SQLite** run the statements of a script one at a time, so each keeps its result: `(` and `)` go through them. A script stops at the first error and names it. PostgreSQL still applies all of a script or nothing, as when the script is sent in one piece; SQLite keeps the statements before the failure, as before.
- **SQL Server and MySQL** get the script in one piece, and only one result is shown. The status says when there was more.
- **`EXPLAIN`** (`Ctrl-A`) takes exactly one statement.
- `EXEC`, `CALL` and `TABLE name` show their rows. A read-only connection still refuses `EXEC` and `CALL`, and write protection still asks about them.

## Read-only connections and row changes

A read-only connection (`ReadOnly` or `--read-only`) checks every statement before it is sent. PostgreSQL, MySQL/MariaDB and SQLite are also opened with a read-only session. SQL Server and ClickHouse have the check only. Neither check knows what your own functions do: **an account that only has `SELECT` is the one complete protection.**

The filter box takes a `WHERE` condition only. A semicolon, a comment, or a clause that would add a statement or a query next to it is refused.

A change made in the table must hit exactly one row, or the whole batch is rolled back. A table with no primary key is matched on all its columns; identical rows cannot be changed there. ClickHouse cannot say how many rows a change hits, so it refuses updates and deletes from the table (inserts work, and the `UPDATE` / `DELETE` queries can still be generated and run by hand).

## Transactions in the editor

`F6` opens the transaction panel of an editor tab. `b` begins a transaction; from then on every statement you run in that tab runs inside it, until you commit (`c`) or roll back (`r`). `BEGIN`, `COMMIT` and `ROLLBACK` typed in the editor do the same, one statement at a time (`SAVEPOINT`, `RELEASE` and `ROLLBACK TO` are statements of the transaction, and run in it).

```
 ◆ TX open · 3 statements (2 may change data) · in shop · begun 10:03:22
 Seq  Time      OK   Rows       Statement
   1  10:03:30  ok   2 rows     update orders set paid = true where id in (…)
   2  10:03:41  ok   1 row      delete from carts where order_id = 7
 > 3  10:03:55  ERR            select * from nope
```

- **It is shown, always.** While a transaction is open the bar at the bottom starts with `◆ TX open · N statements`, and the tab has a `◆` in front of its name. It turns red and says `idle 6m` when nothing has run in it for `transaction_idle_warning_seconds` (5 minutes by default), because an idle transaction keeps its locks. It is a warning only: nothing is rolled back for you.
- **Its own connection.** The transaction is begun on one connection of the pool that is kept for it until it ends, so every statement is in it; a statement that is canceled with `Esc` does not end it. **The tree, the other tabs and the tables you open from the tree use other connections and do not see what the transaction changed until it is committed.**
- **Commit and roll back ask twice.** `c` (or `r`) in the panel asks, in its title, for the same key again; any other key cancels. A `COMMIT` or `ROLLBACK` typed in the editor is the person saying it, and is run.
- **A tab or the program is not closed by accident.** Closing a tab (`Ctrl-W`) or quitting (`q`) with a transaction open asks first, and says how many statements it holds. Yes rolls it back and closes.
- **The log** lists each statement that ran in the transaction, with its time, rows and error. `y` copies it as text. It keeps the last 500 statements, each cut at 2 KB, and stays after the transaction ended until the next one begins.
- **When something goes wrong.** PostgreSQL fails the whole transaction at the first error: the panel says `TX FAILED`, further statements are not sent (the database would refuse them), and only `ROLLBACK` or `ROLLBACK TO SAVEPOINT` are. If the connection is lost the transaction is gone: the database rolls back what was not committed, and the status says so; nothing is ever re-run for you.
- **Where it is offered.** PostgreSQL, MySQL/MariaDB and SQL Server. Not on a read-only connection. Not on SQLite (its one connection would be held by the transaction and block every other tab; a `BEGIN` you type there still runs on that one connection, as before) or ClickHouse; the panel says why.
- **Database differences.** MySQL commits by itself when a statement changes the schema (`CREATE`, `ALTER`, `DROP`...): the transaction ends there and the log says so. PostgreSQL's schema changes are part of the transaction, and the tree is rebuilt when it is committed. `BEGIN` with options (`ISOLATION LEVEL ...`) is not run; begin with `b` and run `SET TRANSACTION` as the first statement.
- **A script that mixes `BEGIN`/`COMMIT`/`ROLLBACK` with other statements is not run**: run them on their own, one at a time.

## When the table changes under you

A column added, dropped or changed to another kind of type (say integer to text) by a migration or by someone else is noticed without asking the database anything: the page of rows you read comes from `SELECT *`, so its columns are the table as it is now, and they are set against the description of the columns that was cached when the table was first opened. When they differ the bar at the bottom says `schema changed +1 -1 ~1 · R` (columns that came, went and changed type) and the status line names them; nothing else is interrupted. `R` on the records then reads the columns, keys, constraints and indexes again together with the page; `R` on the Columns tab reads just the columns.

- A type counts as changed only when both sides are a known type and they are not the same kind (a `varchar` made `text` is not a change; `integer` made `numeric` is).
- A table with no cached description (a materialized view that the database does not list, a description that failed to load) and the results of the editor are never compared, so they cannot raise a false alarm.
- The tree and the completion of the editor have their own caches and are not touched by it; `R` in the tree reads those again.

## Restoring the tabs (sessions)

With `restore_session = true` in `[application]` (off by default) the tabs that are open are kept in a file while the program runs (every few seconds, and when it is left with the quit key) and opened again the next time the same connection is opened.

- **Tables** come back with their filter and sort, and are read again with a plain page `SELECT`. A filter that is not a single expression (a second statement after `;`, a comment) is not put back. A sort on a column that is no longer in the table is left out.
- **Editors** come back with their text and cursor, in Normal mode. **A restored editor never runs**: nothing in the session is sent to the database but the page reads of the tables.
- The tab that was in front is in front again. The session is restored only when no tab is open yet, and nothing is written until it has been restored, so quitting at once cannot replace it with an empty one.
- The file is `lazysql/sessions/<connection>.json` in the config folder, readable only by you (0600, folder 0700), and replaced as a whole. It **holds the text of the editors**, so it may hold what you typed there (queries may carry secrets). A text over 1 MB is not kept (the editor comes back with a note), at most 50 tabs are kept, and a file that is damaged or of another version is ignored.
- Not kept: the rows, the result of a query, transactions, snapshots, unsaved edits of cells, the macro registers.

## Application settings

Every option is in [docs/configuration.md](docs/configuration.md): the application settings, the result limits, the pool of connections, the databases and the theme. The ones about results and the network are below.

## Result and network semantics

- **A table is shown from one page.** The first rows are drawn as soon as the page arrives. The row count, the key and the foreign keys load after it, in the background, and a slow one never holds the table back. Moving to another table or pressing `Esc` cancels what is still loading (Load Cancellation); an answer that arrives late is dropped (Stale Data).
- **The row count** starts as the estimate of the database (`~`) and becomes exact when the table is small (`exact_count_threshold`) and the count is fast (`exact_count_timeout_ms`). A count that is cancelled stays an estimate; the exact count can be asked for by hand.
- **A query of the editor streams.** Rows are drawn as they arrive, in batches, and `Esc` stops the query and keeps the rows that came.
- **Results are capped, and it says so.** At most `max_query_rows` rows (1000) and at most `max_result_memory_mb` (128 MB of memory, counted with the table that shows the rows and not only their text) are kept. When either is reached the status says which, with the number of rows shown. The memory limit also holds when `max_query_rows = 0`. Export All reads the whole result into a file and has neither limit.
- **Pool.** A connection pool is `max_open_connections` / `max_idle_connections` (8 / 8), per database if set there.
- **Sorting** a table sorts in the database (the key is added so that pages follow one another); sorting a query result sorts the rows that are on the screen, and waits for a query that is still streaming.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `Ctrl-Enter` types a new line | The terminal cannot tell it from Enter (GNOME Terminal and other VTE ones, Konsole). Use `Alt-Enter`, `Ctrl-R` or `F5`. kitty, foot, ghostty, wezterm, alacritty, iTerm2, xterm and tmux (`extended-keys on`) work. |
| The terminal acts oddly after a crash | Run `reset`. `SQL_NO_MORE_PLAIN_KEYS=1` turns the extended key protocol off. |
| Touchpad swipe or `Ctrl` / `Shift` + wheel does not scroll | `SQL_NO_MORE_KEY_LOG=1 sql-no-more --loglevel debug --logfile /tmp/keys.log`, swipe, and look for `mouse` lines. A `scroll-left-raw` / `scroll-right-raw` line means the terminal sent it and the app got it (the `modifiers` field of that line is the terminal's own button code: 66 / 67 for a swipe, 80 / 81 for `Ctrl` + wheel). No line at all means the terminal did not send it. `h` / `l` always move. |
| A key does nothing | `SQL_NO_MORE_KEY_LOG=1 sql-no-more --loglevel debug --logfile /tmp/keys.log` shows what the terminal sends. |
| Keys feel slow | `SQL_NO_MORE_LATENCY_LOG=1 sql-no-more --loglevel debug --logfile /tmp/keys.jsonl` logs every key that takes over 16 ms to draw. |
| Scrolling the results feels slow | `SQL_NO_MORE_FRAME_LOG=1 sql-no-more --loglevel debug --logfile /tmp/frames.jsonl`, scroll for a few seconds, and look at the `frame` lines: `build_ms` is the time to build a frame, `show_ms` the time to send it to the terminal. A large `show_ms` means the terminal is the slow part. |
| Nix: hash mismatch | `nix run .#update-vendor-hash`, then commit `nix/vendor-hash`. |

## Credits

Built on [lazysql](https://github.com/jorgerojas26/lazysql) by Jorge Rojas, [tview](https://github.com/rivo/tview) and [tcell](https://github.com/gdamore/tcell). MIT licensed, like upstream.
