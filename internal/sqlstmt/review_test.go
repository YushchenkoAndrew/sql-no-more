package sqlstmt

import (
	"strings"
	"testing"
)

type wantDanger struct {
	kind   DangerKind
	object string
}

func TestReviewFindsTheDangerOfAStatement(t *testing.T) {
	tests := []struct {
		name string
		d    Dialect
		sql  string
		want []wantDanger
	}{
		{"delete without where", Postgres, "DELETE FROM orders", []wantDanger{{NoWhere, "orders"}}},
		{"delete with where", Postgres, "DELETE FROM orders WHERE id = 1", nil},
		{"update without where", Postgres, "update public.orders set paid = true", []wantDanger{{NoWhere, "public.orders"}}},
		{"update with where", Postgres, "UPDATE orders SET paid = true WHERE id = 1;", nil},
		{"quoted names", Postgres, `DELETE FROM "my"."Orders"`, []wantDanger{{NoWhere, `"my"."Orders"`}}},
		{"where only in a subquery", Postgres, "UPDATE t SET a = (SELECT b FROM u WHERE u.id = 1)", []wantDanger{{NoWhere, "t"}}},
		{"where in a string", Postgres, "DELETE FROM t -- WHERE id = 1", []wantDanger{{NoWhere, "t"}}},
		{"where in a string literal", Postgres, "UPDATE t SET note = 'where' ", []wantDanger{{NoWhere, "t"}}},
		{"where in a comment block", Postgres, "DELETE /* WHERE x */ FROM t", []wantDanger{{NoWhere, "t"}}},
		{"quoted where is a name", Postgres, `UPDATE t SET "where" = 1`, []wantDanger{{NoWhere, "t"}}},
		{"always true", Postgres, "DELETE FROM t WHERE 1 = 1", []wantDanger{{AlwaysTrue, "t"}}},
		{"always true word", MySQL, "update t set a = 1 where true", []wantDanger{{AlwaysTrue, "t"}}},
		{"always true or", Postgres, "DELETE FROM t WHERE id = 3 OR 1=1", []wantDanger{{AlwaysTrue, "t"}}},
		{"always true string", Postgres, "DELETE FROM t WHERE 'a' = 'a'", []wantDanger{{AlwaysTrue, "t"}}},
		{"always true number", MySQL, "DELETE FROM t WHERE 1", []wantDanger{{AlwaysTrue, "t"}}},
		{"always true in parens", Postgres, "DELETE FROM t WHERE (1 = 1) RETURNING id", []wantDanger{{AlwaysTrue, "t"}}},
		{"not always true", Postgres, "DELETE FROM t WHERE 1 = 2", nil},
		{"not always true and", Postgres, "DELETE FROM t WHERE id = 1 AND 1 = 1", nil},
		{"zero is not true", MySQL, "DELETE FROM t WHERE 0", nil},
		{"cte delete without where", Postgres, "WITH gone AS (DELETE FROM orders RETURNING id) SELECT count(*) FROM gone", []wantDanger{{NoWhere, "orders"}}},
		{"cte delete with where", Postgres, "WITH gone AS (DELETE FROM orders WHERE id = 1 RETURNING id) SELECT * FROM gone", nil},
		{"cte then update", Postgres, "WITH x AS (SELECT 1) UPDATE t SET a = 1", []wantDanger{{NoWhere, "t"}}},
		{"cte then update with where", Postgres, "WITH x AS (SELECT 1 AS id) UPDATE t SET a = 1 FROM x WHERE t.id = x.id", nil},
		{"for update is a lock", Postgres, "SELECT * FROM t WHERE id = 1 FOR UPDATE", nil},
		{"for no key update", Postgres, "SELECT * FROM t FOR NO KEY UPDATE", nil},
		{"upsert", Postgres, "INSERT INTO t (id) VALUES (1) ON CONFLICT (id) DO UPDATE SET a = 1", nil},
		{"on duplicate key", MySQL, "INSERT INTO t (id) VALUES (1) ON DUPLICATE KEY UPDATE a = 1", nil},
		{"merge", Postgres, "MERGE INTO t USING s ON t.id = s.id WHEN MATCHED THEN DELETE", nil},
		{"explain is not run", Postgres, "EXPLAIN DELETE FROM t", nil},
		{"explain analyze is", Postgres, "EXPLAIN ANALYZE DELETE FROM t", []wantDanger{{NoWhere, "t"}}},
		{"explain analyze in parens", Postgres, "EXPLAIN (ANALYZE) UPDATE t SET a = 1", []wantDanger{{NoWhere, "t"}}},
		{"a column named like it", Postgres, "SELECT update_at, delete_flag FROM t", nil},
		{"qualified name", Postgres, "SELECT t.update FROM t", nil},
		{"mysql delete with limit but no where", MySQL, "DELETE FROM t LIMIT 10", []wantDanger{{NoWhere, "t"}}},
		{"mysql update low priority", MySQL, "UPDATE LOW_PRIORITY IGNORE t SET a = 1", []wantDanger{{NoWhere, "t"}}},
		{"sql server top", SQLServer, "DELETE TOP (10) FROM t", []wantDanger{{NoWhere, "t"}}},
		{"sql server brackets", SQLServer, "DELETE FROM [dbo].[t]", []wantDanger{{NoWhere, "[dbo].[t]"}}},
		{"sql server without semicolons", SQLServer, "SELECT 1\nDELETE FROM t\nSELECT * FROM u WHERE id = 1", []wantDanger{{NoWhere, "t"}}},
		{"sql server two changes", SQLServer, "UPDATE a SET x = 1 WHERE id = 1\nDELETE FROM b", []wantDanger{{NoWhere, "b"}}},
		{"select into is not a danger of this kind", Postgres, "SELECT * INTO copy FROM t", nil},
		{"read", Postgres, "SELECT * FROM t", nil},
		{"insert", Postgres, "INSERT INTO t VALUES (1)", nil},
		{"drop table", Postgres, "DROP TABLE users", []wantDanger{{Drop, "users"}}},
		{"drop table if exists", Postgres, "drop table if exists public.users cascade", []wantDanger{{Drop, "public.users"}}},
		{"drop database", MySQL, "DROP DATABASE shop", []wantDanger{{Drop, "shop"}}},
		{"drop materialized view", Postgres, "DROP MATERIALIZED VIEW IF EXISTS v", []wantDanger{{Drop, "v"}}},
		{"drop index concurrently", Postgres, "DROP INDEX CONCURRENTLY idx", []wantDanger{{Drop, "idx"}}},
		{"truncate", Postgres, "TRUNCATE TABLE ONLY users RESTART IDENTITY", []wantDanger{{Truncate, "users"}}},
		{"truncate plain", MySQL, "truncate `users`", []wantDanger{{Truncate, "`users`"}}},
		{"alter drop column", Postgres, "ALTER TABLE users DROP COLUMN age", []wantDanger{{DropPart, "users"}}},
		{"alter add column", Postgres, "ALTER TABLE users ADD COLUMN age int", nil},
		{"alter drop not null", Postgres, "ALTER TABLE users ALTER COLUMN age DROP NOT NULL", nil},
		{"alter drop default", Postgres, "ALTER TABLE users ALTER COLUMN age DROP DEFAULT", nil},
		{"alter type", Postgres, "ALTER TABLE users ALTER COLUMN age TYPE bigint", []wantDanger{{ChangeType, "users"}}},
		{"alter modify", MySQL, "ALTER TABLE users MODIFY age BIGINT", []wantDanger{{ChangeType, "users"}}},
		{"alter column on sql server", SQLServer, "ALTER TABLE users ALTER COLUMN age BIGINT", []wantDanger{{ChangeType, "users"}}},
		{"alter rename", Postgres, "ALTER TABLE users RENAME TO people", []wantDanger{{Rename, "users"}}},
		{"alter drop and add", MySQL, "ALTER TABLE t ADD x INT, DROP COLUMN y", []wantDanger{{DropPart, "t"}}},
		{"rename table", MySQL, "RENAME TABLE a TO b", []wantDanger{{Rename, ""}}},
		{"create or replace", Postgres, "CREATE OR REPLACE VIEW v AS SELECT 1", []wantDanger{{Replace, "v"}}},
		{"create", Postgres, "CREATE TABLE t (id int, FOREIGN KEY (id) REFERENCES u ON DELETE CASCADE ON UPDATE CASCADE)", nil},
		{"create trigger", Postgres, "CREATE TRIGGER x AFTER UPDATE ON t FOR EACH ROW EXECUTE FUNCTION f()", nil},
		{"grant", Postgres, "GRANT UPDATE, DELETE ON t TO bob", nil},
		{"transaction control", Postgres, "COMMIT", nil},
		{"a call is opaque", Postgres, "CALL delete_everything()", nil},
		{"empty", Postgres, "  -- nothing\n", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []wantDanger

			for _, r := range Review(tt.d, tt.sql) {
				for _, d := range r.Dangers {
					got = append(got, wantDanger{d.Kind, d.Object})
				}
			}

			if len(got) != len(tt.want) {
				t.Fatalf("%q: got %v, want %v", tt.sql, got, tt.want)
			}

			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("%q: got %v, want %v", tt.sql, got, tt.want)
				}
			}
		})
	}
}

func TestReviewTellsTheStatementsOfAScriptApart(t *testing.T) {
	sql := "UPDATE a SET x = 1 WHERE id = 1; -- ok\nDELETE FROM b;\n/* c */ DROP TABLE c; SELECT 1"
	got := Review(Postgres, sql)

	if len(got) != 4 {
		t.Fatalf("four statements: %d", len(got))
	}

	kinds := []int{0, 1, 1, 0}
	for i, r := range got {
		if len(r.Dangers) != kinds[i] {
			t.Errorf("statement %d has %d dangers: %v", i, len(r.Dangers), r.Dangers)
		}

		if r.Index != i {
			t.Errorf("index %d is %d", i, r.Index)
		}
	}

	if got[1].Dangers[0].Verb != "DELETE" || got[2].Dangers[0].Verb != "DROP TABLE" {
		t.Errorf("verbs: %v %v", got[1].Dangers, got[2].Dangers)
	}

	if text := got[2].Excerpt(sql, 100); text != "DROP TABLE c" {
		t.Errorf("the excerpt leaves the comment in front out: %q", text)
	}
}

func TestReviewedExcerptIsOneShortLine(t *testing.T) {
	sql := "DELETE\n  FROM   orders\n  WHERE created < now() - interval '1 year' AND status = 'cancelled'"
	r := Review(Postgres, sql)[0]

	got := r.Excerpt(sql, 30)
	if strings.Contains(got, "\n") || len([]rune(got)) != 30 || !strings.HasSuffix(got, "…") {
		t.Fatalf("%q", got)
	}

	if whole := r.Excerpt(sql, 500); strings.Contains(whole, "  ") || strings.Contains(whole, "\n") {
		t.Fatalf("blanks are folded: %q", whole)
	}
}

func TestDestructiveKinds(t *testing.T) {
	for _, k := range []DangerKind{NoWhere, AlwaysTrue, Truncate, Drop, DropPart} {
		if !k.Destructive() {
			t.Errorf("%s is destructive", k)
		}
	}

	for _, k := range []DangerKind{ChangeType, Rename, Replace, 0} {
		if k.Destructive() {
			t.Errorf("%s is not", k)
		}
	}
}

func FuzzReviewDoesNotPanic(f *testing.F) {
	for _, s := range []string{"DELETE", "UPDATE", "WITH x AS (", "DROP", "ALTER TABLE", "DELETE FROM t WHERE", "DELETE TOP (", "EXPLAIN", "CREATE OR REPLACE", "((((", "'", "DELETE FROM t WHERE 1 =", "TRUNCATE"} {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, s string) {
		for _, d := range []Dialect{Generic, Postgres, MySQL, SQLite, SQLServer, ClickHouse} {
			for _, r := range Review(d, s) {
				_ = r.Excerpt(s, 40)
			}
		}
	})
}
