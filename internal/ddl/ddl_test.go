package ddl

import (
	"errors"
	"strings"
	"testing"
)

// fakeDB answers a query with the rows of the first key that the query holds.
func fakeDB(answers map[string][][]string) (Query, *[]string) {
	var asked []string

	return func(query string) ([][]string, error) {
		asked = append(asked, query)

		for key, rows := range answers {
			if strings.Contains(query, key) {
				return rows, nil
			}
		}

		return nil, errors.New("unexpected query: " + query)
	}, &asked
}

func TestPostgresTable(t *testing.T) {
	run, asked := fakeDB(map[string][][]string{
		"FROM pg_attribute": {
			{"attname", "format_type", "notnull", "default", "identity", "generated", "name"},
			{"id", "integer", "1", "", "a", "", `public.users`},
			{"email", "character varying(255)", "1", "", "", "", `public.users`},
			{"role", "text", "0", "'user'::text", "", "", `public.users`},
			{"slug", "text", "0", "lower(email)", "", "s", `public.users`},
			{`"order"`, "integer", "0", "", "", "", `public.users`},
		},
		"pg_get_constraintdef": {
			{"conname", "def"},
			{"users_pkey", "PRIMARY KEY (id)"},
			{"users_role_fkey", "FOREIGN KEY (role) REFERENCES roles(name)"},
		},
		"pg_get_indexdef": {
			{"indexdef"},
			{"CREATE INDEX users_email_idx ON public.users USING btree (lower(email))"},
		},
	})

	got, err := CreateTable("postgres", "focal", "public", "users", run)
	if err != nil {
		t.Fatal(err)
	}

	want := `CREATE TABLE public.users (
  id integer GENERATED ALWAYS AS IDENTITY NOT NULL,
  email character varying(255) NOT NULL,
  role text DEFAULT 'user'::text,
  slug text GENERATED ALWAYS AS (lower(email)) STORED,
  "order" integer,
  CONSTRAINT users_pkey PRIMARY KEY (id),
  CONSTRAINT users_role_fkey FOREIGN KEY (role) REFERENCES roles(name)
);

CREATE INDEX users_email_idx ON public.users USING btree (lower(email));
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	if !strings.Contains((*asked)[0], "n.nspname = 'public' AND c.relname = 'users'") {
		t.Errorf("the table is not looked up by name: %s", (*asked)[0])
	}
}

func TestPostgresTableThatIsNotThere(t *testing.T) {
	run, _ := fakeDB(map[string][][]string{"FROM pg_attribute": {{"attname"}}})

	if _, err := CreateTable("postgres", "focal", "public", "nope", run); err == nil {
		t.Fatal("a table that is not there gave a statement")
	}
}

func TestPostgresTableNameIsQuotedAsALiteral(t *testing.T) {
	run, asked := fakeDB(map[string][][]string{"FROM pg_attribute": {{"attname"}}})

	_, _ = CreateTable("postgres", "focal", "public", "it's", run)

	if !strings.Contains((*asked)[0], "c.relname = 'it''s'") {
		t.Errorf("the quote is not doubled: %s", (*asked)[0])
	}
}

func TestMySQLAndClickHouseAndSQLite(t *testing.T) {
	run, asked := fakeDB(map[string][][]string{
		"SHOW CREATE TABLE": {{"Table", "Create Table"}, {"users", "CREATE TABLE `users` (\n  `id` int\n)"}},
	})

	got, err := CreateTable("mysql", "shop", "", "us`ers", run)
	if err != nil || got != "CREATE TABLE `users` (\n  `id` int\n);\n" {
		t.Errorf("mysql: %q, %v", got, err)
	}

	if !strings.Contains((*asked)[0], "SHOW CREATE TABLE `us``ers`") {
		t.Errorf("mysql asked %q", (*asked)[0])
	}

	run, asked = fakeDB(map[string][][]string{
		"SHOW CREATE TABLE": {{"statement"}, {"CREATE TABLE shop.users (id UInt64) ENGINE = Memory"}},
	})

	got, err = CreateTable("clickhouse", "shop", "", "users", run)
	if err != nil || got != "CREATE TABLE shop.users (id UInt64) ENGINE = Memory;\n" {
		t.Errorf("clickhouse: %q, %v", got, err)
	}

	if !strings.Contains((*asked)[0], "`shop`.`users`") {
		t.Errorf("clickhouse asked %q", (*asked)[0])
	}

	run, _ = fakeDB(map[string][][]string{
		"sqlite_master": {{"sql"}, {"CREATE TABLE users (id INTEGER PRIMARY KEY)"}, {"CREATE INDEX users_id ON users (id)"}},
	})

	got, err = CreateTable("sqlite3", "", "", "users", run)
	want := "CREATE TABLE users (id INTEGER PRIMARY KEY);\n\nCREATE INDEX users_id ON users (id);\n"

	if err != nil || got != want {
		t.Errorf("sqlite: %q, %v", got, err)
	}
}

func TestSQLServerTable(t *testing.T) {
	run, _ := fakeDB(map[string][][]string{
		"INFORMATION_SCHEMA.COLUMNS": {
			{"c", "t", "l", "p", "s", "n", "d"},
			{"id", "int", "", "10", "0", "NO", ""},
			{"name", "nvarchar", "-1", "", "", "YES", ""},
			{"price", "decimal", "", "9", "2", "NO", "((0))"},
		},
		"PRIMARY KEY' AND": {{"COLUMN_NAME"}, {"id"}},
	})

	got, err := CreateTable("sqlserver", "shop", "dbo", "items", run)
	if err != nil {
		t.Fatal(err)
	}

	want := `CREATE TABLE [dbo].[items] (
  [id] int NOT NULL,
  [name] nvarchar(MAX) NULL,
  [price] decimal(9, 2) DEFAULT ((0)) NOT NULL,
  PRIMARY KEY ([id])
);
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestUnknownProvider(t *testing.T) {
	if _, err := CreateTable("oracle", "", "", "t", nil); err == nil {
		t.Fatal("unknown provider gave a statement")
	}
}
