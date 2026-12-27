package components

import (
	"strings"
	"testing"

	"github.com/jorgerojas26/lazysql/models"
)

func TestConnectionInfoFromEachKindOfURL(t *testing.T) {
	tests := []struct {
		name     string
		conn     models.Connection
		provider string
		want     connectionInfo
	}{
		{
			name:     "postgres url",
			conn:     models.Connection{URL: "postgres://root:s3cret@db.example.com:5432/focal?sslmode=disable"},
			provider: "postgres",
			want:     connectionInfo{Provider: "PostgreSQL", Host: "db.example.com:5432", Database: "focal"},
		},
		{
			name:     "postgresql scheme, no port",
			conn:     models.Connection{URL: "postgresql://me@db.example.com/app"},
			provider: "postgres",
			want:     connectionInfo{Provider: "PostgreSQL", Host: "db.example.com", Database: "app"},
		},
		{
			name:     "mysql url, read only",
			conn:     models.Connection{URL: "mysql://u:p@localhost:3306/shop", ReadOnly: true},
			provider: "mysql",
			want:     connectionInfo{Provider: "MySQL", Host: "localhost:3306", Database: "shop", ReadOnly: true},
		},
		{
			name:     "mysql dsn",
			conn:     models.Connection{URL: "u:p@tcp(10.0.0.5:3307)/shop?parseTime=true"},
			provider: "mysql",
			want:     connectionInfo{Provider: "MySQL", Host: "10.0.0.5:3307", Database: "shop"},
		},
		{
			name:     "sqlserver database in the query",
			conn:     models.Connection{URL: "sqlserver://sa:p@host:1433?database=Sales"},
			provider: "sqlserver",
			want:     connectionInfo{Provider: "SQL Server", Host: "host:1433", Database: "Sales"},
		},
		{
			name:     "clickhouse",
			conn:     models.Connection{URL: "clickhouse://default:@ch:9000/events"},
			provider: "clickhouse",
			want:     connectionInfo{Provider: "ClickHouse", Host: "ch:9000", Database: "events"},
		},
		{
			name:     "sqlite file url has no host",
			conn:     models.Connection{URL: "sqlite3:///home/me/data/shop.db"},
			provider: "sqlite3",
			want:     connectionInfo{Provider: "SQLite", Database: "shop.db"},
		},
		{
			name:     "sqlite relative path",
			conn:     models.Connection{URL: "file:./local.db?cache=shared"},
			provider: "sqlite3",
			want:     connectionInfo{Provider: "SQLite", Database: "local.db"},
		},
		{
			name:     "fields instead of a url",
			conn:     models.Connection{Provider: "postgres", Hostname: "localhost", Port: "5432", DBName: "app"},
			provider: "postgres",
			want:     connectionInfo{Provider: "PostgreSQL", Host: "localhost:5432", Database: "app"},
		},
		{
			name:     "ipv6 host keeps its brackets",
			conn:     models.Connection{URL: "postgres://u:p@[::1]:5432/app"},
			provider: "postgres",
			want:     connectionInfo{Provider: "PostgreSQL", Host: "[::1]:5432", Database: "app"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := newConnectionInfo(tt.conn, tt.provider); got != tt.want {
				t.Fatalf("got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestConnectionInfoNeverHoldsASecret(t *testing.T) {
	urls := []string{
		"postgres://root:s3cret@host:5432/db",
		"mysql://root:s3cret@host/db",
		"root:s3cret@tcp(host:3306)/db",
		"sqlserver://sa:s3cret@host?database=x",
		"clickhouse://u:s3cret@host/x",
		"sqlite3:///tmp/s3cret.db", // a file name is shown on purpose: not a secret
		"::not a url:: s3cret",
	}

	for _, raw := range urls {
		info := newConnectionInfo(models.Connection{URL: raw}, "")
		shown := strings.Join([]string{info.Provider, info.Host, info.Database}, " ")

		if strings.Contains(shown, "s3cret") && !strings.HasPrefix(raw, "sqlite3") {
			t.Fatalf("%q leaked into %+v", raw, info)
		}

		if strings.Contains(shown, "root") && strings.Contains(raw, "root:") {
			t.Fatalf("user name of %q leaked into %+v", raw, info)
		}
	}
}

func TestFitPartsDropsTheLeastUsefulFirst(t *testing.T) {
	info := connectionInfo{Provider: "PostgreSQL", Host: "localhost:5432", Database: "focalpoint"}
	parts := info.parts("")

	full := "PostgreSQL · localhost:5432 · focalpoint"
	if got := fitParts(parts, 100); got != full {
		t.Fatalf("wide = %q", got)
	}

	// No room for the host: it goes first.
	if got := fitParts(parts, 30); got != "PostgreSQL · focalpoint" {
		t.Fatalf("30 = %q", got)
	}

	// Then the provider; the database is what is kept.
	if got := fitParts(parts, 12); got != "focalpoint" {
		t.Fatalf("12 = %q", got)
	}

	// A name that is too long for the room is cut with an ellipsis.
	if got := fitParts(parts, 6); got != "focal…" || plainWidth(got) != 6 {
		t.Fatalf("6 = %q", got)
	}

	if got := fitParts(parts, 0); got != "" {
		t.Fatalf("0 = %q", got)
	}
}

func TestFitPartsUsesTheDatabaseOfTheTree(t *testing.T) {
	info := connectionInfo{Provider: "MySQL", Host: "h:3306", Database: "login_db"}

	// Another database selected in the tree wins over the one of the URL.
	if got := fitParts(info.parts("analytics"), 100); got != "MySQL · h:3306 · analytics" {
		t.Fatalf("got %q", got)
	}
}

func TestSQLiteShowsNoHost(t *testing.T) {
	info := newConnectionInfo(models.Connection{Provider: "sqlite3", Hostname: "ignored", Port: "1"}, "sqlite3")
	if info.Host != "" {
		t.Fatalf("host = %q, want none for a file database", info.Host)
	}
}
