package writeguard

import (
	"strings"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

func TestParseEnv(t *testing.T) {
	tests := []struct {
		in    string
		kind  Kind
		short string
	}{
		{"", None, ""},
		{"  ", None, ""},
		{"dev", Development, "DEV"},
		{"Development", Development, "DEV"},
		{"TEST", Testing, "TEST"},
		{"testing", Testing, "TEST"},
		{"stage", Staging, "STAGING"},
		{"Staging", Staging, "STAGING"},
		{"prod", Production, "PROD"},
		{"PRODUCTION", Production, "PROD"},
		{" prod ", Production, "PROD"},
		{"eu-west replica", Custom, "eu-west replica"},
		{"a very very long custom label here", Custom, "a very very lon…"},
		{"produksjon", Custom, "produksjon"},
	}

	for _, tt := range tests {
		e := ParseEnv(tt.in)
		if e.Kind != tt.kind || e.Short() != tt.short {
			t.Errorf("%q: %v %q, want %v %q", tt.in, e.Kind, e.Short(), tt.kind, tt.short)
		}

		if e.Production() != (tt.kind == Production) {
			t.Errorf("%q: production", tt.in)
		}

		if e.Tagged() != (tt.kind != None) {
			t.Errorf("%q: tagged", tt.in)
		}
	}

	if got := len([]rune(ParseEnv(strings.Repeat("é", 100)).Short())); got != MaxLabel {
		t.Errorf("a label is cut by characters, not bytes: %d", got)
	}

	if ParseEnv("prod").Name() != "production" || ParseEnv("x").Name() != "x" || ParseEnv("").Name() != "" {
		t.Error("names")
	}
}

func TestParseLevelNeverTurnsTheGuardOffByATypo(t *testing.T) {
	for in, want := range map[string]Level{"": Standard, "standard": Standard, "OFF": Off, "none": Off, "strict": Strict, "All": Strict} {
		if got, ok := ParseLevel(in); !ok || got != want {
			t.Errorf("%q: %v %v", in, got, ok)
		}
	}

	for _, in := range []string{"of", "stirct", "0", "disabled"} {
		if got, ok := ParseLevel(in); ok || got != Standard {
			t.Errorf("%q must be reported and be standard: %v %v", in, got, ok)
		}
	}

	if Off.String() != "off" || Strict.String() != "strict" || Standard.String() != "standard" {
		t.Error("names")
	}
}

func decideSQL(sql string, ctx Context) Verdict { return Decide(sqlstmt.Postgres, sql, ctx) }

func TestDecide(t *testing.T) {
	prod := Env{Kind: Production}
	dev := Env{Kind: Development}
	custom := ParseEnv("eu replica")

	tests := []struct {
		name string
		sql  string
		ctx  Context
		want Action
	}{
		{"read anywhere", "SELECT * FROM t", Context{Env: prod, Level: Strict}, Allow},
		{"read with a cte", "WITH x AS (SELECT 1) SELECT * FROM x", Context{Env: prod, Level: Strict}, Allow},
		{"transaction control", "BEGIN; COMMIT", Context{Env: prod, Level: Strict}, Allow},
		{"set", "SET search_path = x", Context{Env: prod, Level: Strict}, Allow},
		{"explain", "EXPLAIN DELETE FROM t", Context{Env: prod, Level: Strict}, Allow},

		{"plain write untagged", "INSERT INTO t VALUES (1)", Context{}, Allow},
		{"plain write dev", "UPDATE t SET a = 1 WHERE id = 1", Context{Env: dev}, Allow},
		{"plain write custom", "UPDATE t SET a = 1 WHERE id = 1", Context{Env: custom}, Allow},
		{"plain write prod", "UPDATE t SET a = 1 WHERE id = 1", Context{Env: prod}, Confirm},
		{"plain write strict", "INSERT INTO t VALUES (1)", Context{Level: Strict}, Confirm},
		{"plain write off in prod", "INSERT INTO t VALUES (1)", Context{Env: prod, Level: Off}, Allow},

		{"delete all untagged", "DELETE FROM t", Context{}, Confirm},
		{"delete all dev", "DELETE FROM t", Context{Env: dev}, Confirm},
		{"delete all prod", "DELETE FROM t", Context{Env: prod}, ConfirmTyped},
		{"delete all off", "DELETE FROM t", Context{Env: prod, Level: Off}, Allow},
		{"update all", "UPDATE t SET a = 1", Context{}, Confirm},
		{"where 1=1", "DELETE FROM t WHERE 1=1", Context{}, Confirm},
		{"drop", "DROP TABLE t", Context{}, Confirm},
		{"drop prod", "DROP TABLE t", Context{Env: prod}, ConfirmTyped},
		{"truncate", "TRUNCATE t", Context{Env: dev}, Confirm},
		{"drop column", "ALTER TABLE t DROP COLUMN a", Context{}, Confirm},

		{"retype untagged", "ALTER TABLE t ALTER COLUMN a TYPE bigint", Context{}, Allow},
		{"retype prod", "ALTER TABLE t ALTER COLUMN a TYPE bigint", Context{Env: prod}, Confirm},
		{"retype strict", "ALTER TABLE t ALTER COLUMN a TYPE bigint", Context{Level: Strict}, Confirm},
		{"replace view untagged", "CREATE OR REPLACE VIEW v AS SELECT 1", Context{}, Allow},
		{"replace view strict", "CREATE OR REPLACE VIEW v AS SELECT 1", Context{Level: Strict}, Confirm},
		{"create table prod", "CREATE TABLE t (id int)", Context{Env: prod}, Confirm},
		{"create table dev", "CREATE TABLE t (id int)", Context{Env: dev}, Allow},

		{"the worst of a script wins", "UPDATE t SET a = 1 WHERE id = 1; DELETE FROM u", Context{Env: prod}, ConfirmTyped},
		{"a script of reads and one danger", "SELECT 1; DROP TABLE t; SELECT 2", Context{}, Confirm},

		{"transaction covers a plain write", "UPDATE t SET a = 1 WHERE id = 1", Context{Env: prod, InTransaction: true}, Allow},
		{"transaction covers a plain write when strict", "INSERT INTO t VALUES (1)", Context{Level: Strict, InTransaction: true}, Allow},
		{"transaction lowers typed to yes/no", "DELETE FROM t", Context{Env: prod, InTransaction: true}, Confirm},
		{"transaction still asks about a dangerous one", "DELETE FROM t", Context{InTransaction: true}, Confirm},
		{"mysql ddl is not covered", "DROP TABLE t", Context{Env: prod, InTransaction: true, CommitsDDL: true}, ConfirmTyped},
		{"mysql ddl plain is not covered", "CREATE TABLE t (id int)", Context{Env: prod, InTransaction: true, CommitsDDL: true}, Confirm},
		{"mysql dml is covered", "UPDATE t SET a = 1 WHERE id = 1", Context{Env: prod, InTransaction: true, CommitsDDL: true}, Allow},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := decideSQL(tt.sql, tt.ctx)
			if got.Action != tt.want {
				t.Fatalf("%q: %v (%v), want %v", tt.sql, got.Action, got.Reasons, tt.want)
			}

			if tt.want == Allow && (len(got.Reasons) != 0 || got.Title != "") {
				t.Fatalf("an allowed script has no question: %+v", got)
			}

			if tt.want != Allow && (len(got.Reasons) == 0 || got.Title == "") {
				t.Fatalf("a question has reasons and a title: %+v", got)
			}
		})
	}
}

func TestTypedConfirmationAsksForTheConnectionName(t *testing.T) {
	v := decideSQL("DROP TABLE users", Context{Env: Env{Kind: Production}, Connection: " focal-prod "})
	if v.Action != ConfirmTyped || v.Phrase != "focal-prod" {
		t.Fatalf("%+v", v)
	}

	if v := decideSQL("DROP TABLE users", Context{Env: Env{Kind: Production}}); v.Phrase != "production" {
		t.Fatalf("a connection with no name asks for the word: %q", v.Phrase)
	}

	if v := decideSQL("DROP TABLE users", Context{}); v.Phrase != "" {
		t.Fatalf("only the typed kind has a phrase: %q", v.Phrase)
	}
}

func TestVerdictSaysWhatIsWrongAndWhere(t *testing.T) {
	sql := "UPDATE a SET x = 1 WHERE id = 1;\nDELETE FROM orders;\nDROP TABLE old_orders;\nINSERT INTO c VALUES (1)"
	v := decideSQL(sql, Context{Env: Env{Kind: Production}, Connection: "shop"})

	if v.Writes != 4 {
		t.Fatalf("writes: %d", v.Writes)
	}

	if !strings.Contains(v.Title, "PRODUCTION") || !strings.Contains(v.Title, "4 statements") || !strings.Contains(v.Title, "destroy") {
		t.Fatalf("title: %q", v.Title)
	}

	if len(v.Reasons) != 4 {
		t.Fatalf("every statement that matters is listed: %+v", v.Reasons)
	}

	first := v.Reasons[0]
	if first.Statement != 2 || first.Of != 4 || !first.Destructive || !strings.Contains(first.Text, "DELETE without WHERE") || !strings.Contains(first.Text, "orders") || first.Excerpt != "DELETE FROM orders" {
		t.Fatalf("the worst come first, in script order: %+v", first)
	}

	if v.Reasons[1].Statement != 3 || !strings.Contains(v.Reasons[1].Text, "DROP TABLE old_orders") {
		t.Fatalf("%+v", v.Reasons[1])
	}

	if last := v.Reasons[3]; last.Destructive || last.Text != "changes data" {
		t.Fatalf("plain changes are last: %+v", last)
	}
}

func TestVerdictCapsTheListAndCountsTheRest(t *testing.T) {
	var sql strings.Builder

	for i := 0; i < 20; i++ {
		sql.WriteString("DELETE FROM t;\n")
	}

	v := decideSQL(sql.String(), Context{})
	if len(v.Reasons) != MaxReasons || v.More != 20-MaxReasons {
		t.Fatalf("%d %d", len(v.Reasons), v.More)
	}
}

func TestVerdictInATransactionSaysSo(t *testing.T) {
	v := decideSQL("DELETE FROM t", Context{InTransaction: true})
	if !v.Rollback {
		t.Fatal("a transaction can undo it, and the question says so")
	}

	if v := decideSQL("DELETE FROM t", Context{}); v.Rollback {
		t.Fatal("no transaction")
	}
}

func TestTitleNamesTheEnvironment(t *testing.T) {
	if v := decideSQL("UPDATE t SET a = 1", Context{Env: ParseEnv("staging")}); !strings.Contains(v.Title, "on staging") {
		t.Fatalf("%q", v.Title)
	}

	if v := decideSQL("UPDATE t SET a = 1", Context{Env: ParseEnv("eu replica")}); !strings.Contains(v.Title, "on eu replica") {
		t.Fatalf("%q", v.Title)
	}

	if v := decideSQL("UPDATE t SET a = 1", Context{}); strings.Contains(v.Title, " on ") {
		t.Fatalf("%q", v.Title)
	}

	if v := decideSQL("ALTER TABLE t ALTER COLUMN a TYPE bigint", Context{Level: Strict}); strings.Contains(v.Title, "destroy") {
		t.Fatalf("a question that is not about what is destroyed does not say so: %q", v.Title)
	}
}

func TestDecideOnEmptyOrBrokenText(t *testing.T) {
	for _, sql := range []string{"", "   ", "-- only a comment", ";;;", "DELETE", "UPDATE", "'unterminated"} {
		_ = decideSQL(sql, Context{Env: Env{Kind: Production}, Level: Strict}) // must not panic
	}

	if v := decideSQL("", Context{Env: Env{Kind: Production}, Level: Strict}); v.Action != Allow {
		t.Fatal("nothing to run")
	}

	// A DELETE that stops short is still read as one.
	if v := decideSQL("DELETE", Context{}); v.Action != Confirm {
		t.Fatalf("%+v", v)
	}
}

func TestMySQLAndSQLServerDialects(t *testing.T) {
	if v := Decide(sqlstmt.MySQL, "DELETE FROM `t` LIMIT 5", Context{}); v.Action != Confirm {
		t.Fatalf("%+v", v)
	}

	if v := Decide(sqlstmt.SQLServer, "DELETE FROM t\nGO\nSELECT 1", Context{}); v.Action != Confirm {
		t.Fatalf("%+v", v)
	}
}
