package components

import (
	"net"
	"net/url"
	"path"
	"strings"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/writeguard"
	"github.com/jorgerojas26/lazysql/models"
)

// connectionInfo is what the bar shows about the connection. It holds no
// user name and no password: only what is safe to show on a screen that
// someone else may look at.
type connectionInfo struct {
	// Provider is the name of the database system ("PostgreSQL").
	Provider string
	// Host is "host:port", or "host" when no port is set. It is empty for
	// SQLite, which has a file and no server.
	Host string
	// Database is the database of the URL, or the file of SQLite.
	Database string
	ReadOnly bool
	// Env is the tag of the connection (production, staging...), shown first among
	// the words of the chip and never dropped for lack of room.
	Env writeguard.Env
}

// providerLabel is the name of a database system as people write it.
func providerLabel(provider string) string {
	switch strings.ToLower(provider) {
	case drivers.DriverPostgres, "postgresql", "pgx", "pg":
		return "PostgreSQL"
	case drivers.DriverMySQL, "mariadb":
		return "MySQL"
	case drivers.DriverSqlite, "sqlite", "file":
		return "SQLite"
	case drivers.DriverMSSQL, "mssql", "sqlsrv":
		return "SQL Server"
	case drivers.DriverClickHouse, "ch":
		return "ClickHouse"
	case "":
		return ""
	}

	return provider
}

// newConnectionInfo reads the connection of the configuration. A URL wins over
// the separate fields, as it does when the connection is opened. provider is
// the name that the driver reports, and is what decides how the rest is read.
func newConnectionInfo(connection models.Connection, provider string) connectionInfo {
	info := connectionInfo{ReadOnly: connection.ReadOnly, Env: writeguard.ParseEnv(connection.Environment)}

	if connection.URL != "" {
		info.fromURL(connection.URL)
	} else {
		info.Provider = providerLabel(connection.Provider)
		info.Host = joinHostPort(connection.Hostname, connection.Port)
		info.Database = connection.DBName
	}

	// The driver knows best what it is.
	if label := providerLabel(provider); label != "" {
		info.Provider = label
	}

	if info.Provider == "SQLite" {
		info.Host = ""
	}

	return info
}

func (info *connectionInfo) fromURL(raw string) {
	scheme, rest, hasScheme := strings.Cut(raw, ":")
	if hasScheme && !strings.HasPrefix(rest, "//") && !strings.EqualFold(scheme, "file") && !strings.HasPrefix(strings.ToLower(scheme), "sqlite") {
		// Not a URL: the DSN of MySQL, "user:pass@tcp(host:3306)/db".
		info.fromMySQLDSN(raw)

		return
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		// Never fall back to showing the text: it may hold a password.
		return
	}

	info.Provider = providerLabel(parsed.Scheme)

	if info.Provider == "SQLite" {
		file := parsed.Path
		if file == "" {
			file = parsed.Opaque
		}

		if file == "" {
			file = parsed.Host
		}

		info.Database = path.Base(strings.TrimRight(file, "/"))
		if info.Database == "." || info.Database == "/" {
			info.Database = ""
		}

		return
	}

	info.Host = joinHostPort(parsed.Hostname(), parsed.Port())
	info.Database = strings.Trim(parsed.Path, "/")

	// SQL Server may name its database in the query: ?database=name.
	if info.Database == "" {
		info.Database = parsed.Query().Get("database")
	}
}

func (info *connectionInfo) fromMySQLDSN(raw string) {
	info.Provider = "MySQL"

	at := strings.LastIndex(raw, "@")
	if at < 0 {
		return
	}

	rest := raw[at+1:]

	if open := strings.Index(rest, "("); open >= 0 {
		if closing := strings.Index(rest[open:], ")"); closing > 0 {
			info.Host = rest[open+1 : open+closing]
			rest = rest[open+closing+1:]
		}
	}

	rest = strings.TrimPrefix(rest, "/")
	if cut := strings.IndexAny(rest, "?"); cut >= 0 {
		rest = rest[:cut]
	}

	info.Database = rest
}

func joinHostPort(host, port string) string {
	switch {
	case host == "":
		return ""
	case port == "":
		return host
	}

	return net.JoinHostPort(host, port)
}

// chipPart is one piece of the chip, with what it is for.
type chipPart struct {
	text string
	// keep is the order in which the parts are dropped when there is no room:
	// the lowest goes first. A part with a high keep stays.
	keep int
}

// parts lists what is known, in the order that it is shown.
func (info connectionInfo) parts(database string) []chipPart {
	if database == "" {
		database = info.Database
	}

	var parts []chipPart

	if info.Provider != "" {
		parts = append(parts, chipPart{info.Provider, 2})
	}

	if info.Host != "" {
		parts = append(parts, chipPart{info.Host, 1})
	}

	if database != "" {
		parts = append(parts, chipPart{database, 3})
	}

	return parts
}

// fitParts joins the parts with " · " to at most width columns. It drops the
// parts with the lowest keep first and, when only one is left and still too
// long, shortens it with an ellipsis. It returns "" when nothing useful fits.
func fitParts(parts []chipPart, width int) string {
	const separator = " · "

	kept := append([]chipPart(nil), parts...)

	join := func() string {
		texts := make([]string, len(kept))
		for i, part := range kept {
			texts[i] = part.text
		}

		return strings.Join(texts, separator)
	}

	for len(kept) > 1 && plainWidth(join()) > width {
		lowest := 0
		for i, part := range kept {
			if part.keep < kept[lowest].keep {
				lowest = i
			}
		}

		kept = append(kept[:lowest], kept[lowest+1:]...)
	}

	text := join()
	if plainWidth(text) <= width {
		return text
	}

	// A name that is too long keeps its start and its end is cut.
	return truncateDisplay(text, width)
}

// plainWidth is the width of a text on screen when it is shown as it is: a
// "[x]" in the name of a database is not a color tag.
func plainWidth(text string) int {
	return displayWidth(tview.Escape(text))
}

// truncateDisplay cuts a text to width columns and ends it with an ellipsis.
func truncateDisplay(text string, width int) string {
	if width <= 0 {
		return ""
	}

	if plainWidth(text) <= width {
		return text
	}

	used := 0
	var out []rune

	for _, r := range text {
		w := runeWidth(r)
		if used+w > width-1 {
			break
		}

		out = append(out, r)
		used += w
	}

	return string(out) + "…"
}
