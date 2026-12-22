# Configuration reference

Every setting that sql-no-more reads, with its default and what it does. The
README has the short version; this file is the complete one.

## Where the settings come from

1. `~/.config/lazysql/config.toml` (or `$XDG_CONFIG_HOME/lazysql/config.toml`),
   the global file. Pass another one with `-c` / `--config PATH`.
2. `.sql-no-more.toml` (or `.lazysql.toml`), the project file: the first one
   found going up from the current directory, stopping at the root of the git
   repository. The nearest directory wins; in one directory `.sql-no-more.toml`
   comes first. It is the same kind of file as the global one, and can also have
   `[connection]` and `[ui]` (see [the project file](#the-project-file)).

`-c` / `--config PATH` loads **exactly that file**: no project file is looked
for, and when the file is missing or is not valid TOML that is an error, never a
silent fall back to another file. `--no-config` turns off the search for a
project file (the global file is still read). The two cannot be used together.

The two are merged. A local scalar replaces the global one, and tables are merged
key by key. A list is **replaced**, not added to: a `[[database]]` in the local
file replaces the whole list of connections of the global file (and saving a
connection writes back to the local file then). A setting that is in neither
file keeps its default.

`${env:NAME}` in either file is replaced by the environment variable `NAME`, so
a password does not have to be in the file. Other `${...}` text is left as it is.

## `[application]`

| Option | Default | What it does |
| --- | --- | --- |
| `DefaultPageSize` | `300` | Rows of a page of a table. |
| `MaxQueryHistoryPerConnection` | `100` | How many queries of the history are kept for each connection. |
| `TreeWidth` | `30` | Width of the tree in columns at start (at least 24; it can be resized from the keyboard). |
| `DisableSidebar` | `false` | Do not open the sidebar by itself when a table has loaded. |
| `SidebarOverlay` | `false` | Draw the sidebar over the table instead of next to it. |
| `TreeFilter` | `true` | `/` in the tree shows only the matches and their parents. `false` only jumps from match to match. |
| `EnterRunsQuery` | `true` | `Enter` in Normal mode of the editor runs the query. |
| `EscLeavesEditor` | `false` | `Esc` in Normal mode of the editor moves to the results. |
| `EnterOpensJSONViewer` | `false` | `Enter` on a cell opens the JSON viewer (a foreign key cell still jumps). |
| `JSONViewerWordWrap` | `true` | The JSON viewer wraps long lines (`w` toggles it). |
| `MaxCellWidth` | `32` | Widest a column of the results is, in columns of the screen. A longer value ends in an ellipsis. `0` is no limit. |
| `DisableAutoColumnWidth` | `false` | `true`: columns are not sized from their content. |
| `query_parameters` | `true` | Ask for the values of the `$1`, `?`, `:name` and `@name` of a query of the editor before it runs, and send them apart from the query (see [Query values](../README.md#query-values-parameters)). `false`: every query is sent as it is, and a `-- [PARAMS]` comment is only a comment. |
| `snapshots_per_tab` | `5` | How many snapshots of results (`m`) each tab keeps; the oldest is dropped for a new one. |
| `snapshot_memory_mb` | `32` | Memory the snapshots of one tab may take together, in MB. A result larger than this is not kept, and the message says so. |
| `snapshot_previous_results` | `false` | `true`: when a query of the editor is about to replace the rows on the screen, they are kept as a snapshot first (the same snapshots as `m`, with the same two limits above), so `M` can compare the new result with the one before without pressing `m` first. A result with no rows, a plan, one that was still loading, and one that is already a snapshot are not kept. |
| `restore_session` | `false` | `true`: the tabs that are open are kept when the program is left (and every few seconds while it runs), and opened again the next time the same connection is opened: tables with their filter and sort (read again with a plain `SELECT`), editors with their text and cursor. A restored editor is **never run**. The file is `lazysql/sessions/<connection>.json` in the config folder, readable by its owner only; it holds the text of the editors, so it may hold what you typed there. A file that is damaged or from another version is ignored. |
| `write_protection` | `standard` | How much the editor asks before it runs a statement that changes something. `standard`: before an `UPDATE` or `DELETE` with no `WHERE` (or one that is always true), `DROP`, `TRUNCATE` and `ALTER ... DROP`; on a connection tagged `production` also before every statement that changes anything, and for the dangerous ones the name of the connection has to be typed. `strict`: before every statement that changes anything, everywhere, and before a change of the type of a column or a `CREATE OR REPLACE`. `off`: never asks (the tag is still shown). A connection can say its own. Anything else is read as `standard`. See [Write protection](../README.md#write-protection-and-environment-tags). |
| `transaction_idle_warning_seconds` | `300` | How long an open transaction (`F6`) may sit unused before the bar turns red and says `idle`. A negative value turns the warning off. Nothing is ever rolled back for it. |
| `DisableUpdateCheck` | `false` | Do not look for a new version at start. `LAZYSQL_NO_UPDATE_CHECK=1` does the same. |
| `ConfirmOnQuit` | `false` | Not read any more: `q` quits at once. |

### Result limits

| Option | Default | What it does |
| --- | --- | --- |
| `max_query_rows` | `1000` | Most rows that the result of a query of the editor keeps. The stream reads one row more to know whether the result was cut and says so in the status. `0` is no limit on the number of rows. Negative is an error. |
| `max_result_memory_mb` | `128` | Most memory, in megabytes, that one interactive result may retain: the rows **and the table that shows them** (a cell of the table costs about 240 bytes whatever it holds), estimated from the structure of the result, not from the length of its text. 128 MB is about 15,000 rows of 30 mixed columns, or about 45,000 rows of 10. It applies **whatever `max_query_rows` is**, so `max_query_rows = 0` cannot use all of the memory of the machine. When it is used up the stream stops, the rows that fit stay on the screen and the status says `result capped at N MB of memory`. `0` is the default (it does not turn the limit off). Negative is an error. |
| `exact_count_threshold` | `50000` | A table whose estimated size is above this is not counted exactly on its own; the estimate is shown (`~`). `0`: when the database gives an estimate it stays the estimate. |
| `exact_count_timeout_ms` | `200` | How long the automatic exact count of a table may run before it is cancelled. `0` turns the automatic count off. The count of the whole table can always be asked for by hand. |
| `schema_bulk_load_threshold` | `200` | A schema of up to this many tables has the columns of all of them loaded in one query for autocomplete. A larger schema loads the columns of a table when it is needed. `0` turns the eager load off. |

What the memory limit measures: the text of the cells and the headers of their
slices, which is a lower bound. The table that draws the rows needs more, so the
real use is some multiple of the number. A single value is read whole before it
is counted, so one very large cell can still use more than the limit; the first
row of a result is always kept. **Export All** writes to a file as it reads
and does not use this limit.

### Connection pool

| Option | Default | What it does |
| --- | --- | --- |
| `max_open_connections` | `8` | Most connections that the pool of one database may open. |
| `max_idle_connections` | `8` | Most idle connections that it keeps. It cannot be more than the open limit. |

Both can be set in `[application]` and again, for one database, in its
`[[database]]` entry (a value there wins; leave it out to inherit). `0` is the
default above. A negative value, or more idle than open connections, is an error
at start. SQLite always uses one connection, whatever is set.

## `[[database]]`

| Option | What it does |
| --- | --- |
| `Name` | The name in the list of connections. |
| `URL` | The connection URL (`postgres://…`, `mysql://…`, `sqlserver://…`, `clickhouse://…`, a file for SQLite). Use it, or the fields below. |
| `Provider` | `postgres`, `mysql`, `sqlite3`, `sqlserver` or `clickhouse`. |
| `Hostname`, `Port`, `Username`, `Password`, `DBName`, `URLParams` | The parts of a URL, when `URL` is not given. |
| `ReadOnly` | `true`: only reading queries are run. The check reads every statement of the text and refuses a script that mixes a read with a change. |
| `environment` | `development`, `testing`, `staging`, `production` (`dev`, `test`, `stage`, `prod` too), or a label of your own (up to 16 characters shown). Shown in the bar, in the tree and in the list of connections; `production` is drawn in the error color and asks for more before a change (see `write_protection`). A custom label is protected as a connection with no tag. |
| `write_protection` | `standard`, `strict` or `off` for this connection; empty is the one of `[application]`. |
| `Schemas` | The schemas the tree shows (PostgreSQL and SQL Server). Empty: all. |
| `max_open_connections`, `max_idle_connections` | The pool of this database (see above). |
| `Commands` | Commands to run before connecting, for a tunnel for example, as `[[database.Commands]]` with `Command`, `WaitForPort`, `SaveOutputTo` and `Timeout` (seconds, default 5). |

Do not keep a password in a file that is shared or committed: use
`${env:NAME}`, or put the connection in `~/.config/lazysql/config.toml`, which is
yours.

## The project file

`.sql-no-more.toml` (and any file named with `-c`) can hold, besides everything
above, the connection of the project and two settings of the screen. These are
the same files, found the same way, as the rest of the configuration; there is
no second kind.

```toml
[connection]
name     = "focal"                      # `sql-no-more connect focal` finds it by this
driver   = "postgres"                   # postgres, mysql, sqlite, sqlserver or clickhouse
host     = "localhost"
port     = 5432
username = "app"
password = "${env:FOCAL_DB_PASSWORD}"   # see the warning below
database = "focal"                      # for SQLite: the file

[connection.options]                    # passed to the driver as they are
sslmode         = "require"
connect_timeout = 10

[ui]
theme          = "nord"                 # a preset of [theme]; this run only
max_query_rows = 5000                   # as [application] MaxQueryRows (0 = no limit)
```

| Key | What it does |
| --- | --- |
| `[connection] name` | The name `connect NAME` finds the connection by. |
| `driver` | `postgres`, `mysql`, `sqlite` (or `sqlite3`), `sqlserver` (or `mssql`), `clickhouse`. Needed when `connect` is used without a driver. |
| `host`, `port` | Where the server is. The host is `localhost` when it is not given; the port is the driver's own. Not used for SQLite. |
| `username`, `password` | The login. `password` can be `"${env:NAME}"`. |
| `database` | The database; for SQLite the file (`./database.db`). |
| `[connection.options]` | Driver options such as `sslmode` or `connect_timeout`. A number or `true`/`false` is written as it reads. |
| `[ui] theme` | The theme of the project, stronger than `[theme] Preset`, weaker than `--theme`. An unknown name is an error that lists the presets. |
| `[ui] max_query_rows` | Rows of an editor query that are kept (a whole number, 0 for no limit). |

A key that is not in the list is an error (a typo does not go unseen); the error
names the key, never its value.

**A password in a file is a risk.** The file is read as it is, and a file in a
repository gets committed. Prefer `password = "${env:NAME}"`, or leave it out and
you are asked (see below). When the file has a password in clear text, a warning
says so every time it is read, and says more when other users can read the file
(`chmod 600` it). The password is never put in a log, in the line that shows the
connection, or in an error message.

Nothing connects by itself: the file is used by `sql-no-more connect`. Without
it, the connection picker opens as always (the `[ui]` settings still apply).

### The `connect` command

```bash
sql-no-more connect postgres -H localhost -p 5432 -U app -d focal
sql-no-more connect mysql --host db.local --user root --database shop --option tls=true
sql-no-more connect sqlite --database ./database.db       # no host, port or user
sql-no-more connect focal                                  # a connection by its name
sql-no-more connect                                        # the [connection] of the config file
sql-no-more postgres://app@localhost/focal                 # a URL, as it always was
```

| Option | |
| --- | --- |
| `-H`, `--host` | Host of the server (default `localhost`). |
| `-p`, `--port` | Port. |
| `-U`, `--user` | User name. |
| `-d`, `--database` | Database; for SQLite the file. |
| `-o`, `--option key=value` | Driver option; repeat it for more (`-o sslmode=require -o connect_timeout=5`). |
| `-W`, `--password PASSWORD` | The password, as an argument. See the warning below. |
| `--password-env NAME` | Read the password from the environment variable `NAME`. |
| `--password-file PATH` | Read it from the first line of a file. |
| `--password-stdin` | Read it from the first line of the standard input. |
| `--no-password` | Do not ask for one. |

The drivers are `postgres` (`postgresql`, `pg`), `mysql` (`mariadb`), `sqlite`
(`sqlite3`), `sqlserver` (`mssql`) and `clickhouse` (`ch`). The first word after
`connect` is a driver, or else the `name` of a connection of the config files
(a driver wins if both are the same word). A connection of the picker that runs
commands before it connects has to be opened from the picker.

**Password on the command line.** `--password` (or `-W`) takes the password as it is
typed, and hands it to the driver whole: spaces, quotes, `@`, `:`, `/`, `#`, `%` and
non-ASCII text are kept, so quote it for your shell (`--password 'my secret #1'`).
Nothing is trimmed or decoded; it is only escaped once, when the URL for the driver
is made. `--password ''` is an empty password, and is not asked about again.

> **Security trade-off.** A password given as an argument can stay in the history
> of your shell and is visible to other users of the machine in the list of
> processes (`ps`, `/proc/<pid>/cmdline`) for as long as the program runs. It is
> there because you asked for it, and it works, but if that exposure matters use
> one of these instead: the `[connection]` of a config file (with
> `password = "${env:NAME}"` to keep it out of the file too), `--password-env`,
> `--password-file`, `--password-stdin`, or leave the password out and you are
> asked, with nothing shown on the screen.

The program never writes the password anywhere: not in the log, not in the line that
shows the connection, not in an error (a URL in a message has `xxxxx` in its place), and
a connection that is printed with `%v` has `password=xxxxx`. It cannot hide the argument
from `ps`, which is the operating system's.

Where the password comes from, first one wins: `--password`, `--password-stdin`,
`--password-file` or `--password-env` (only one of them: two are an error), then
`password` of the config file, then the prompt, which is asked when the connection
has a user, the driver is not SQLite, and the standard input is a terminal. An empty
answer means no password. **What the command line says is stronger than the config
file**, so `--password` replaces `password` of the `[connection]`.

**Precedence**, strongest first:

1. what the command line says (`--host`, `--user`, `--option`, ...),
2. the `[connection]` of the config file, when it is for the same driver
   (a file for MySQL is not used for a `connect postgres`),
3. the defaults (host `localhost`, the port of the driver).

A connection of the config that is given by a `URL` cannot be changed with
`--host`, `--port` and the like: that is an error, not a guess. `--theme NAME`
is stronger than `[ui] theme` and `[theme] Preset`, and is not written to any
file; `--read-only` applies to every way of connecting.

## `[theme]`

`Preset` (`sqlit` by default, `lazygit`, `default`, `light`, `dracula`,
`gruvbox-dark`, `solarized-light`, `nord`, `tokyo-night`, `catppuccin-mocha`),
`Transparent`, and `[theme.Colors]` with single colors as `"#RRGGBB"`.

## Environment

| Variable | What it does |
| --- | --- |
| `XDG_CONFIG_HOME` | Where the config and the history are. |
| `LAZYSQL_NO_UPDATE_CHECK` | Any value: no check for a new version. |
| `LAZYSQL_NO_TELEMETRY`, `DO_NOT_TRACK`, `CI` | No counts are sent (see `telemetry.md`). |
| `SQL_NO_MORE_PLAIN_KEYS` | `1`: no extended key protocol. |
| `SQL_NO_MORE_KEY_LOG`, `SQL_NO_MORE_LATENCY_LOG`, `SQL_NO_MORE_FRAME_LOG` | Debug logs of keys, slow keys and frames (with `--loglevel debug --logfile`). |
