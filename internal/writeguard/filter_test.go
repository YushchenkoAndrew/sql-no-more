package writeguard

import (
	"testing"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

func TestCheckFilterRefusesWhatIsNotOneCondition(t *testing.T) {
	pg, my, ms := sqlstmt.Postgres, sqlstmt.MySQL, sqlstmt.SQLServer

	refused := map[sqlstmt.Dialect][]string{
		pg: {
			"WHERE 1=1; DELETE FROM t", "1=1;DELETE FROM t", "id = 1;", "1=1 -- x", "1=1 /* x */", "a = 'open",
			`"a = 1`, "1=1) OR (1=1", "(1=1", "true UNION SELECT 1", "true INTERSECT SELECT 1", "true EXCEPT SELECT 1",
			"a = 1 FOR UPDATE", "id IN (DELETE FROM t RETURNING id)", "setval('s', 5) > 0",
			"pg_terminate_backend(pid)", `"setval"('s', 5) > 0`, `a = 'x\' OR ';DELETE FROM t'`, "a = $$open",
		},
		my: {"1=1; DELETE FROM t", `a = "x\" ; DELETE FROM t -- "`, "1=1 # x", "1=1 /*! OR 1 */", "a = `x", `a = 'x\'`, "1 INTO OUTFILE '/tmp/x'"},
		ms: {
			"1=1 DELETE FROM t", "1=1 EXEC('DELETE FROM t')", "1=1 EXECUTE sp_x", "1=1 DECLARE @x int",
			"1=1 SELECT 1", "1=1 DROP TABLE t", "1=1 SHUTDOWN", "1=1 SET NOCOUNT ON", "1=1 WAITFOR DELAY '1'",
		},
		sqlstmt.SQLite:     {"1=1; DELETE FROM t", "load_extension('x')"},
		sqlstmt.ClickHouse: {"1=1; DROP TABLE t"},
	}

	for d, filters := range refused {
		for _, filter := range filters {
			if CheckFilter(d, filter) == nil {
				t.Errorf("%s: the filter %q was accepted", d, filter)
			}
		}
	}
}

func TestCheckFilterKeepsOrdinaryConditions(t *testing.T) {
	allowed := map[sqlstmt.Dialect][]string{
		sqlstmt.Postgres: {
			"", "WHERE id > 3", "name = 'a;b'", "name = 'it''s -- not a note'", "a = 1 AND (b = 2 OR c IS NULL)",
			"id IN (SELECT id FROM u)", "EXISTS (SELECT 1 FROM u WHERE u.id = t.id)", "a IS DISTINCT FROM b",
			"extract(year FROM created_at) = 2024", `"delete" = true`, "t.update > 1", "deleted_at IS NULL",
			"name ILIKE '%drop%'", "data @> '{\"a\":1}'", "id = 1 ORDER BY id DESC", `path = 'C:\'`,
			`note LIKE '%\_%'`, "body = $$a;b$$", "created_at > now() - interval '1 day'", `"id" = 'x'' OR ''1''=''1'`,
		},
		sqlstmt.MySQL:     {"`id` = 'a\\\\'", `name = 'it\'s'`, "INSERT(name, 1, 1, 'x') = 'x'", "`order` = 1"},
		sqlstmt.SQLServer: {"[id] = N'ü'", "[delete] = 1 AND [set] = 2", "IIF(a > 1, 1, 0) = 1"},
		sqlstmt.SQLite:    {"id = ? OR name GLOB 'a*'"},
	}

	for d, filters := range allowed {
		for _, filter := range filters {
			if err := CheckFilter(d, filter); err != nil {
				t.Errorf("%s: the filter %q was refused: %v", d, filter, err)
			}
		}
	}
}
