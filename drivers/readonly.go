package drivers

import (
	"errors"
	"strings"
)

// A read-only connection is protected twice. The application refuses what the
// check of the statements does not know to be harmless (validation.go), and
// where the database can do it, every session of the connection is opened
// read-only as well:
//
//   - PostgreSQL: default_transaction_read_only=on, a startup parameter.
//   - MySQL and MariaDB: transaction_read_only (tx_read_only before MariaDB 11.1).
//   - SQLite: PRAGMA query_only.
//   - SQL Server and ClickHouse: no session setting is used; only the
//     application check protects them.
//
// A session setting can be turned off again by SQL, which is why the check
// refuses those statements. Neither layer replaces a database account that has
// only the right to read.

// errReadOnlyConnection is for a change that was asked for on a read-only
// connection.
var errReadOnlyConnection = errors.New("the connection is read-only: nothing was changed")

// setURLParameter sets a parameter in the query part of a connection URL,
// replacing one of the same name. The rest of the URL, the password included,
// is left as it is written.
func setURLParameter(address, key, value string) string {
	at := strings.LastIndex(address, "@") + 1

	question := strings.Index(address[at:], "?")
	if question < 0 {
		return address + "?" + key + "=" + value
	}

	base, query := address[:at+question], address[at+question+1:]

	var kept []string

	for _, part := range strings.Split(query, "&") {
		if part != "" && !strings.HasPrefix(part, key+"=") {
			kept = append(kept, part)
		}
	}

	return base + "?" + strings.Join(append(kept, key+"="+value), "&")
}

// addURLParameter adds a parameter that may be given several times (SQLite's
// _pragma). The last one of a kind wins.
func addURLParameter(address, key, value string) string {
	separator := "?"
	if strings.Contains(address, "?") {
		separator = "&"
	}

	return address + separator + key + "=" + value
}
