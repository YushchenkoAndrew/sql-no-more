package drivers

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jorgerojas26/lazysql/models"
)

// These tests change data. Set the URLs to disposable databases:
//
//	LAZYSQL_TEST_POSTGRES_URL='postgres://user:pass@127.0.0.1:5432/scratch?sslmode=disable'
//	LAZYSQL_TEST_MYSQL_URL='mysql://user:pass@127.0.0.1:3306/scratch'
//
// SQLite needs nothing: it uses a temporary file.

// safetyServer is a driver on a disposable database, opened for writing and
// read-only.
type safetyServer struct {
	name            string
	writer, reader  Driver
	database, table string // table is as the driver wants it named
	sqlName         string // table as SQL names it
}

func safetyServers(t *testing.T) []safetyServer {
	t.Helper()

	var servers []safetyServer

	connect := func(driver Driver, url string) {
		t.Helper()
		if err := driver.Connect(context.Background(), url); err != nil {
			t.Fatal(err)
		}
	}

	if url := os.Getenv("LAZYSQL_TEST_POSTGRES_URL"); url != "" {
		writer, reader := &Postgres{}, &Postgres{ReadOnly: true}
		connect(writer, url)
		connect(reader, url)
		t.Cleanup(func() { _ = writer.Connection.Close(); _ = reader.Connection.Close() })
		servers = append(servers, safetyServer{"postgres", writer, reader, writer.CurrentDatabase, "public.safety_t", "public.safety_t"})
	}

	if url := os.Getenv("LAZYSQL_TEST_MYSQL_URL"); url != "" {
		writer, reader := &MySQL{}, &MySQL{ReadOnly: true}
		connect(writer, url)
		connect(reader, url)
		t.Cleanup(func() { _ = writer.Connection.Close(); _ = reader.Connection.Close() })
		servers = append(servers, safetyServer{"mysql", writer, reader, writer.CurrentDatabase, "safety_t", "safety_t"})
	}

	file := filepath.Join(t.TempDir(), "safety.db")
	writer, reader := &SQLite{}, &SQLite{ReadOnly: true}
	connect(writer, file)
	connect(reader, file)
	t.Cleanup(func() { _ = writer.Connection.Close(); _ = reader.Connection.Close() })

	return append(servers, safetyServer{"sqlite", writer, reader, "main", "safety_t", "safety_t"})
}

func (s safetyServer) exec(t *testing.T, query string) {
	t.Helper()
	if _, err := s.writer.ExecuteDMLStatement(context.Background(), "", query); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

// reset makes the table anew with the rows of values.
func (s safetyServer) reset(t *testing.T, definition, values string) {
	t.Helper()
	s.exec(t, "DROP TABLE IF EXISTS "+s.sqlName)
	s.exec(t, "CREATE TABLE "+s.sqlName+" ("+definition+")")
	if values != "" {
		s.exec(t, "INSERT INTO "+s.sqlName+" VALUES "+values)
	}
}

// rows is the first column of the query, one string a row.
func (s safetyServer) rows(t *testing.T, query string) []string {
	t.Helper()
	records, _, err := s.writer.ExecuteQuery(context.Background(), "", query)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	var out []string
	for _, record := range records[1:] {
		out = append(out, record[0])
	}
	return out
}

// The statements go to the driver directly, past the check of the
// application: what refuses them here is the session of the server.
func TestIntegrationReadOnlySessionRefusesWrites(t *testing.T) {
	for _, s := range safetyServers(t) {
		t.Run(s.name, func(t *testing.T) {
			s.reset(t, "a int", "(1)")

			writes := []string{
				"INSERT INTO " + s.sqlName + " VALUES (2)",
				"UPDATE " + s.sqlName + " SET a = 3",
				"DELETE FROM " + s.sqlName,
				"DROP TABLE " + s.sqlName,
			}
			if s.name == "postgres" {
				writes = append(writes, "DO $$ BEGIN DELETE FROM safety_t; END $$", "SELECT * INTO safety_copy FROM safety_t")
			}

			for _, query := range writes {
				if _, err := s.reader.ExecuteDMLStatement(context.Background(), "", query); err == nil {
					t.Errorf("the read-only session ran %q", query)
				}
			}

			if got := s.rows(t, "SELECT a FROM "+s.sqlName); len(got) != 1 || got[0] != "1" {
				t.Fatalf("rows after the refused writes = %v, want [1]", got)
			}

			records, _, err := s.reader.ExecuteQuery(context.Background(), "", "SELECT a FROM "+s.sqlName)
			if err != nil || len(records) != 2 {
				t.Fatalf("reading on the read-only session: %v, %v", records, err)
			}
		})
	}
}

// A PostgreSQL connection to another database is made from the same URL, so it
// is read-only too.
func TestIntegrationReadOnlyCoversOtherDatabases(t *testing.T) {
	url := os.Getenv("LAZYSQL_TEST_POSTGRES_URL")
	if url == "" {
		t.Skip("disposable database URL not set")
	}
	reader := &Postgres{ReadOnly: true}
	if err := reader.Connect(context.Background(), url); err != nil {
		t.Fatal(err)
	}
	defer reader.Connection.Close()

	if _, err := reader.ExecuteDMLStatement(context.Background(), "postgres", "CREATE TABLE safety_other (a int)"); err == nil {
		t.Fatal("the connection to another database was not read-only")
	} else {
		t.Log(err)
	}
}

// A filter that carries a second statement does not reach the server, on the
// page or on the count.
func TestIntegrationFilterCannotRunAStatement(t *testing.T) {
	for _, s := range safetyServers(t) {
		t.Run(s.name, func(t *testing.T) {
			ctx := context.Background()
			s.reset(t, "a int", "(1), (2), (3)")

			for _, filter := range []string{
				"WHERE 1=1; DELETE FROM " + s.sqlName,
				"WHERE 1=1; DROP TABLE " + s.sqlName,
				"WHERE 1=1 -- the rest",
				"WHERE a IN (DELETE FROM " + s.sqlName + " RETURNING a)",
			} {
				if _, err := s.writer.GetRecords(ctx, s.database, s.table, filter, "", 0, 10); err == nil {
					t.Errorf("a page was read with the filter %q", filter)
				}
				if _, err := s.writer.GetExactRowCount(ctx, s.database, s.table, filter); err == nil {
					t.Errorf("rows were counted with the filter %q", filter)
				}
			}

			if got := s.rows(t, "SELECT a FROM "+s.sqlName); len(got) != 3 {
				t.Fatalf("rows after the refused filters = %v, want 3", got)
			}

			page, err := s.writer.GetRecords(ctx, s.database, s.table, "WHERE a > 1 AND 'x;y' <> ''", "", 0, 10)
			if err != nil || len(page.Rows) != 3 {
				t.Fatalf("an ordinary filter: %v, %v", page.Rows, err)
			}
			count, err := s.writer.GetExactRowCount(ctx, s.database, s.table, "WHERE a > 1")
			if err != nil || count != 2 {
				t.Fatalf("count with an ordinary filter = %d, %v", count, err)
			}
		})
	}
}

// Edits and deletes from the table view change one row or nothing.
func TestIntegrationChangesOfARow(t *testing.T) {
	for _, s := range safetyServers(t) {
		t.Run(s.name, func(t *testing.T) {
			ctx := context.Background()
			apply := func(changes ...models.DBDMLChange) error {
				for i := range changes {
					changes[i].Database, changes[i].Table = s.database, s.table
				}
				return s.writer.ExecutePendingChanges(ctx, changes)
			}
			set := func(value string, key ...models.PrimaryKeyInfo) models.DBDMLChange {
				return models.DBDMLChange{Type: models.DMLUpdateType, Values: []models.CellValue{{Column: "b", Value: value, Type: models.String}}, PrimaryKeyInfo: key}
			}
			remove := func(key ...models.PrimaryKeyInfo) models.DBDMLChange {
				return models.DBDMLChange{Type: models.DMLDeleteType, PrimaryKeyInfo: key}
			}
			is := func(name string, value any) models.PrimaryKeyInfo {
				return models.PrimaryKeyInfo{Name: name, Value: value}
			}
			state := func() []string {
				return s.rows(t, "SELECT CONCAT(COALESCE(a, -1), ':', b) FROM "+s.sqlName+" ORDER BY a, b")
			}
			want := func(rows ...string) {
				t.Helper()
				if got := state(); !slices.Equal(got, rows) {
					t.Fatalf("rows = %v, want %v", got, rows)
				}
			}
			refused := func(err error, matched int64) {
				t.Helper()
				var count *RowCountError
				if !errors.As(err, &count) || count.Rows != matched {
					t.Fatalf("error = %v, want a refusal for %d rows", err, matched)
				}
			}
			reset := func(values string) {
				s.reset(t, "a int, b varchar(20)", values)
			}

			// A row with a NULL and no key is found, edited and deleted.
			reset("(NULL, 'x'), (1, 'y')")
			if err := apply(set("z", is("a", nil), is("b", "x"))); err != nil {
				t.Fatal(err)
			}
			if err := apply(remove(is("a", nil), is("b", "z"))); err != nil {
				t.Fatal(err)
			}
			want("1:y")

			// Rows that are the same: neither an edit nor a delete touches them.
			reset("(1, 'x'), (1, 'x'), (2, 'y')")
			refused(apply(set("z", is("a", "1"), is("b", "x"))), 2)
			refused(apply(remove(is("a", "1"), is("b", "x"))), 2)
			want("1:x", "1:x", "2:y")

			// A row that is gone.
			refused(apply(remove(is("a", "7"), is("b", "x"))), 0)
			refused(apply(set("z", is("a", "7"))), 0)

			// One refused change rolls back the changes before it.
			reset("(1, 'x'), (2, 'y'), (2, 'y')")
			err := apply(
				set("changed", is("a", "1")),
				models.DBDMLChange{Type: models.DMLInsertType, Values: []models.CellValue{{Column: "a", Value: "9", Type: models.String}, {Column: "b", Value: "new", Type: models.String}}},
				remove(is("a", "2")),
			)
			refused(err, 2)
			want("1:x", "2:y", "2:y")

			// The ordinary case, and a value that is set to what it was.
			if err := apply(set("x", is("a", "1"))); err != nil {
				t.Fatalf("writing the same value: %v", err)
			}
			if err := apply(set("w", is("a", "1"))); err != nil {
				t.Fatal(err)
			}
			want("1:w", "2:y", "2:y")
		})
	}
}
