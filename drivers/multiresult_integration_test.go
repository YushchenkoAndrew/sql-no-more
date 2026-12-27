package drivers

import (
	"context"
	"os"
	"strings"
	"testing"
)

// A script sent in one piece: it is said that there was more than the result
// that is shown, and the error of a later statement is reported.
func TestIntegrationLaterResultSets(t *testing.T) {
	for _, provider := range []string{"POSTGRES", "MYSQL"} {
		t.Run(provider, func(t *testing.T) {
			url := os.Getenv("LAZYSQL_TEST_" + provider + "_URL")
			if url == "" {
				t.Skip("disposable database URL not set")
			}

			var db interface {
				Driver
				QueryStreamer
			}
			database, broken := "", "SELECT 1; SELECT * FROM missing_table"
			if provider == "POSTGRES" {
				db = &Postgres{}
			} else {
				db = &MySQL{}
				// The driver runs several statements only when it is asked to.
				sep := "?"
				if strings.Contains(url, "?") {
					sep = "&"
				}
				url += sep + "multiStatements=true"
			}
			if err := db.Connect(context.Background(), url); err != nil {
				t.Fatal(err)
			}

			var rows [][]string
			collect := func(batch QueryBatch) error { rows = append(rows, batch.Rows...); return nil }

			result, err := db.StreamQuery(context.Background(), database, "SELECT 1; SELECT 2; SELECT 3", 100, collect)
			if err != nil || !result.MoreResults || len(rows) != 1 || rows[0][0] != "1" {
				t.Fatalf("rows %v, %+v, %v", rows, result, err)
			}

			result, err = db.StreamQuery(context.Background(), database, "SELECT 1", 100, collect)
			if err != nil || result.MoreResults {
				t.Fatalf("one statement: %+v, %v", result, err)
			}

			if _, err := db.StreamQuery(context.Background(), database, broken, 100, collect); err == nil {
				t.Fatal("the error of the second statement was lost")
			}

			// Every statement ran, and the connection still works.
			for _, q := range []string{"DROP TABLE IF EXISTS later_it", "CREATE TABLE later_it (id int)"} {
				if _, err := db.ExecuteDMLStatement(context.Background(), database, q); err != nil {
					t.Fatal(err)
				}
			}
			defer func() { _, _ = db.ExecuteDMLStatement(context.Background(), database, "DROP TABLE later_it") }()

			if _, err := db.StreamQuery(context.Background(), database, "SELECT 1; INSERT INTO later_it VALUES (1); SELECT 2", 100, collect); err != nil {
				t.Fatal(err)
			}
			got, _, err := db.ExecuteQuery(context.Background(), database, "SELECT count(*) FROM later_it")
			if err != nil || got[1][0] != "1" {
				t.Fatalf("the statements after the first result did not run: %v %v", got, err)
			}
		})
	}
}
