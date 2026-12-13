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

- **A real vim editor.** Normal, Insert and Visual modes, counts, operators (`d c y > < gu gU g~`), text objects (`iw a" i(`), undo and redo, `.` repeat. Half typed commands pop up a box with the keys that can follow.
- **Instant keys.** The key handler is rewritten, so every key is answered in the same frame. Panes move with `Ctrl-H/J/K/L`.
- **Rows to queries.** `c` turns a result row into an `UPDATE`, `d` into a `DELETE`, each in a new tab. The table is found from the query and its primary key, joins included. Nothing runs until you run it.
- **Explain in one key.** `Ctrl-A` copies the query to a new tab and runs `EXPLAIN ANALYZE`, with full scans in red and index lookups in green. Only reading queries are analyzed; an `UPDATE` or `DELETE` is explained, never run.
- **fzf-like search** (`/`) in results: narrows the rows as you type and lights the matches. In the tree it does the same: only the matches and the nodes above them stay. `Enter` shows the whole tree again with the cursor on the match, and `n` / `N` go to the other matches (`TreeFilter = false` only jumps from match to match, without hiding anything).
- **History that tells what happened.** The query history marks every run as worked, failed or stopped, with its time and row count, and `/` then `!` narrows it to the failures.
- **Know where you are.** The line at the bottom shows the keys that work where the cursor is, and at its right the connection (`● PostgreSQL · localhost:5432 · focalpoint · READ ONLY`, a file name alone for SQLite), the state of the query of the editor, and the row and column of the cursor in the results. A connection that is lost says `DISCONNECTED` in red while the app tries it again every few seconds. It shows no user name and no password.
- **Tabs that tell you.** The tab of an editor carries `●` when you have typed text that has not been run (it would be lost with the tab), `▶` while its query runs and `✗` when the last run failed and the text is still the one that failed.
- **How long it took.** The title of the results shows the time of the query at its right (`[^j] Results · 83 ms`, `· 2.35 s`) for queries run in the editor.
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
sql-no-more --config ./my.toml   # another config file
```

| Step | Keys |
| --- | --- |
| Open a node in the tree | `Ctrl-H`, `j` / `k`, `l` |
| Browse a table | `Ctrl-L` on it: a tab with its `SELECT` opens, `Enter` runs it |
| Look at the results | `Ctrl-J`, then `/` to search, `v` / `V` to select |
| Change or delete a row | `c` or `d`: a new tab holds the query, review it, run it |
| See why a query is slow | `Ctrl-A` |
| All keys | `?` |

## Keys

**Everywhere**

| Key | Does |
| --- | --- |
| `Ctrl-H` `Ctrl-J` `Ctrl-K` `Ctrl-L` | tree · results · editor · editor |
| `Ctrl-E` | new editor tab |
| mouse wheel | over the results it moves the row by one for a notch and faster for a long spin; sideways (touchpad, or `Ctrl` + wheel) it moves by single characters, not by columns, and gains speed the longer the swipe goes. Every second row of the results is a little darker |
| `Ctrl-Z` | maximise the window you are in, and put it back with a second press: the tree takes the whole width; in the tabs the tree is hidden and, in an editor tab, the editor or the results takes the whole tab. The JSON and preview popups fill the screen the same way. Moving to another window ends it |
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
| `Ctrl-K` in Insert mode | open or take a completion |
| `Ctrl-/` | comment the line or selection |
| `Ctrl-Backspace` `Alt-Backspace` | delete the word before the cursor (Insert mode) |
| `Ctrl-A` | `EXPLAIN ANALYZE` in a new tab |
| `Esc` | leave Insert (in Normal mode it does nothing; `Ctrl-J` goes to the results) |

**Tree**

| Key | Does |
| --- | --- |
| `j` `k` · `gg` `G` | down · up · first · last node |
| `l` `h` | open · close a node |
| `/` · `c` `e` | filter · collapse · expand all |
| `<` `>` | scroll the tree left · right, to read a long name (a sideways swipe or `Ctrl` / `Shift` + wheel over the tree does the same) |
| `Ctrl-/` or `D` | open an editor tab with the `CREATE TABLE` of the selected table: all columns, constraints and indexes (PostgreSQL, MySQL, SQLite, SQL Server, ClickHouse). In the tree `Ctrl-/` does this instead of opening the query history |

**Results**

| Key | Does |
| --- | --- |
| `/` `n` `N` | fuzzy search · next · previous match |
| `v` `V` | select columns · rows |
| `-` `=` | sort the column of the cursor, descending · ascending (`J` `K` too) |
| `Space` · `V` | mark a row · select rows downwards (`Space` marks them all). The marks are what `y` copies |
| `y` `Y` | choose how to copy: the cell as it is, or the row, the marked rows or the selected ones as SQL `INSERT`, Markdown, JSON or CSV (`y` also offers the plain cell and the rows as tab separated text). With `v` selected, `y` copies the cells at once |
| `p` or `Ctrl-V` | preview the data: an `EXPLAIN` result as a tree (slowest step marked), rows as Markdown; `y` copies it, `w` toggles wrap. `Ctrl-Shift-V` stays the paste of the terminal |
| `x` | choose the visible columns (saved per table) |
| `z` `Z` | JSON preview of the cell · row, or of everything selected with `v` / `V`. Arrays of more than 20 items are folded to `[...]`; `c` folds / opens them; `y` copies all of it, `w` toggles wrap |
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
- **type**, when the table's metadata has it, sets what the values need at least and at most: a boolean 5, a UUID 36 (shown whole even when `MaxCellWidth` is smaller), a date 10, a timestamp 19, a `numeric(p,s)` its precision (up to 16), JSON 8, an integer 20 at most, a `varchar(n)` n at most. Types are matched by their words, not by the names of one database, so PostgreSQL, MySQL, SQLite, SQL Server and ClickHouse work alike. The result of a query has no types; its values are sized the same way, and a column that holds only UUIDs is taken for one.
- **the header** is always shown whole (up to the limit). The header of a table keeps 2 more characters for the arrow of the sort.
- **NULL** always fits.
- **rows that arrive later** (a query that streams) can make a column wider, never narrower. A new query, or a new page, sizes the columns again; the same rows sorted, searched or shown again keep their widths.
- Widths are widths on the screen: wide (CJK) characters count 2, combining marks 0.

`DisableAutoColumnWidth = true` brings back the old behaviour, where tview sizes a column from the rows that are on the screen at the time.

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
