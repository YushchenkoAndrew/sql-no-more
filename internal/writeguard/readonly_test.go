package writeguard

import (
	"testing"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

func TestReadOnlyRefusesEveryKindOfChange(t *testing.T) {
	pg, my, lite, ms, ch := sqlstmt.Postgres, sqlstmt.MySQL, sqlstmt.SQLite, sqlstmt.SQLServer, sqlstmt.ClickHouse

	refused := map[sqlstmt.Dialect][]string{
		pg: {
			// the statements that the earlier check let through
			"SELECT * INTO copy_t FROM t", "COPY t FROM '/tmp/x.csv'", "COPY t TO PROGRAM 'sh'",
			"DO $$ BEGIN DELETE FROM t; END $$", "VACUUM FULL t", "REINDEX TABLE t",
			"SELECT setval('s', 1)", "SET default_transaction_read_only = off",
			// more ways to the same
			"SELECT nextval('s')", `SELECT "setval"('s', 1)`, "SELECT pg_catalog.setval('s', 1)",
			"SELECT setval /* c */ ('s', 1)", `SELECT U&"s\0065tval"('s', 1)`,
			"SELECT set_config('default_transaction_read_only', 'off', false)",
			`SET "default_transaction_read_only" = off`, "SET SESSION default_transaction_read_only TO off",
			"SET transaction_read_only = off", "SET SESSION CHARACTERISTICS AS TRANSACTION READ WRITE",
			"SET TRANSACTION READ WRITE", "BEGIN READ WRITE", "START TRANSACTION READ WRITE",
			"RESET default_transaction_read_only", "RESET ALL", "DISCARD ALL",
			"SET standard_conforming_strings = off", "SET SESSION AUTHORIZATION admin",
			"SELECT pg_terminate_backend(1)", "SELECT pg_cancel_backend(pid) FROM pg_stat_activity",
			"SELECT lo_unlink(1)", "SELECT dblink_exec('c', 'delete from t')",
			"NOTIFY x", "ANALYZE t", "CLUSTER t", "CHECKPOINT", "CALL p()", "LOCK TABLE t",
			"COMMENT ON TABLE t IS 'x'", "REFRESH MATERIALIZED VIEW m", "IMPORT FOREIGN SCHEMA s FROM SERVER x INTO y",
			"PREPARE TRANSACTION 'x'", "COMMIT PREPARED 'x'", "CREATE TEMP TABLE x (a int)",
			"EXPLAIN ANALYZE SELECT setval('s', 1)", "EXPLAIN ANALYZE CREATE TABLE x AS SELECT 1",
			"(DELETE FROM t)", "frobnicate",
			// scripts, comments and strings
			"SELECT 1; DELETE FROM t", "SELECT 1;\n-- c\nDROP TABLE t", "/* a /* nested */ */ DELETE FROM t",
			"SELECT 'a'; UPDATE t SET a = 1", "WITH d AS (DELETE FROM t RETURNING *) SELECT * FROM d",
			"WITH a AS (SELECT 1) SELECT * INTO x FROM a", "SELECT 'open",
		},
		my: {
			"LOAD DATA INFILE '/x' INTO TABLE t", "OPTIMIZE TABLE t", "SET GLOBAL read_only = 0",
			"SET SESSION transaction_read_only = 0", "SET @@tx_read_only = 0",
			"SET time_zone = 'UTC', SESSION transaction_read_only = 0", "SET @a = 1, sql_mode = ''",
			"SELECT 1 /*!50000 , 2 */", "SELECT * FROM t INTO OUTFILE '/tmp/x'", "FLUSH TABLES",
			"SET STATEMENT max_statement_time = 1 FOR DELETE FROM t", "SET PASSWORD = 'x'",
		},
		lite: {
			"ATTACH DATABASE 'x.db' AS x", "DETACH x", "VACUUM INTO 'copy.db'",
			"PRAGMA user_version = 5", "PRAGMA user_version(5)", "PRAGMA query_only = 0", "PRAGMA query_only(0)",
			"PRAGMA main.journal_mode = WAL", "PRAGMA wal_checkpoint", "PRAGMA optimize",
			"SELECT load_extension('x')", "REPLACE INTO t VALUES (1)",
		},
		ms: {
			"EXEC sp_executesql N'DELETE FROM t'", "SELECT * INTO x FROM t",
			"SELECT 1 DELETE FROM t", "DECLARE @x int DELETE FROM t", "SET NOCOUNT ON DELETE FROM t",
			"IF 1 = 1 DROP TABLE t", "BACKUP DATABASE d TO DISK = 'x'", "DBCC CHECKIDENT ('t', RESEED, 0)",
		},
		ch: {
			"SYSTEM DROP DNS CACHE", "OPTIMIZE TABLE t FINAL", "ALTER TABLE t DELETE WHERE 1",
			"SET readonly = 0", "SELECT 1 SETTINGS readonly = 0",
		},
	}

	for d, statements := range refused {
		for _, sql := range statements {
			if ReadOnlyViolation(d, sql) == "" {
				t.Errorf("%s: %q was allowed on a read-only connection", d, sql)
			}
		}
	}
}

func TestReadOnlyAllowsReading(t *testing.T) {
	allowed := map[sqlstmt.Dialect][]string{
		sqlstmt.Postgres: {
			"SELECT * FROM t", "select 1; select 2;", "(SELECT 1) UNION (SELECT 2)", "TABLE t", "VALUES (1)",
			"WITH a AS (SELECT 1) SELECT * FROM a", "EXPLAIN DELETE FROM t", "EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM t",
			"SHOW search_path", "SET search_path TO a, b", "SET LOCAL statement_timeout = '5s'", "SET TIME ZONE 'UTC'",
			"SET enable_seqscan = off", "RESET search_path", "SET TRANSACTION ISOLATION LEVEL SERIALIZABLE",
			"BEGIN", "BEGIN READ ONLY", "COMMIT", "ROLLBACK", "SAVEPOINT a", "ROLLBACK TO SAVEPOINT a",
			"SELECT 'DELETE FROM t; setval(1)'", "SELECT $$ drop table t $$", `SELECT "delete" FROM t`,
			"-- DROP TABLE t\nSELECT 1", "SELECT replace(a, 'x', 'y') FROM t", "SELECT setval FROM t",
			"DECLARE c CURSOR FOR SELECT 1", "FETCH 10 FROM c", "CLOSE c", "",
		},
		sqlstmt.MySQL:      {"SHOW TABLES", "DESCRIBE t", "USE db", "SET @a = 1", "SET NAMES utf8mb4", "SELECT 1 /* DELETE */"},
		sqlstmt.SQLite:     {"PRAGMA table_info(t)", "PRAGMA main.index_list('t')", "PRAGMA user_version", "SELECT * FROM t"},
		sqlstmt.SQLServer:  {"SELECT [delete], [update] FROM t", "SET NOCOUNT ON", "SELECT t.delete FROM t", "USE db"},
		sqlstmt.ClickHouse: {"SELECT * FROM t SETTINGS max_threads = 1", "SHOW DATABASES"},
	}

	for d, statements := range allowed {
		for _, sql := range statements {
			if reason := ReadOnlyViolation(d, sql); reason != "" {
				t.Errorf("%s: %q was refused: %s", d, sql, reason)
			}
		}
	}
}
