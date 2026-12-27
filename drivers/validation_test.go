package drivers

import (
	"testing"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

func TestIsQueryMutation(t *testing.T) {
	tests := []struct {
		name     string
		query    string
		expected bool
	}{
		// SELECT queries (should not be mutations)
		{"simple select", "SELECT * FROM users", false},
		{"select with whitespace", "  select id from table  ", false},
		{"select with joins", "SELECT u.* FROM users u JOIN orders o ON u.id = o.user_id", false},
		{"select with subquery", "SELECT * FROM (SELECT id FROM users) AS sub", false},

		// INSERT queries (should be mutations)
		{"simple insert", "INSERT INTO users VALUES (1)", true},
		{"insert select", "INSERT INTO users SELECT * FROM temp", true},
		{"insert with spaces", "  INSERT INTO table (col) VALUES (1)", true},
		{"insert with subquery", "INSERT INTO users (id, name) SELECT id, name FROM temp WHERE id IN (SELECT id FROM active)", true},

		// UPDATE queries (should be mutations)
		{"simple update", "UPDATE users SET name='test'", true},
		{"update with where", "UPDATE users SET name='test' WHERE id=1", true},
		{"update with subquery", "UPDATE products SET price = 100 WHERE product_id IN (SELECT product_id FROM discounted)", true},

		// DELETE queries (should be mutations)
		{"simple delete", "DELETE FROM users", true},
		{"delete with where", "DELETE FROM users WHERE id=1", true},
		{"delete with subquery", "DELETE FROM products WHERE product_id IN (SELECT product_id FROM products WHERE price < 10)", true},

		// DROP queries (should be mutations)
		{"drop table", "DROP TABLE users", true},
		{"drop database", "DROP DATABASE testdb", true},
		{"drop index", "DROP INDEX idx_name", true},

		// ALTER queries (should be mutations)
		{"alter table", "ALTER TABLE users ADD COLUMN email", true},
		{"alter database", "ALTER DATABASE testdb SET timezone='UTC'", true},

		// TRUNCATE queries (should be mutations)
		{"truncate", "TRUNCATE TABLE users", true},

		// CREATE queries (should be mutations, except temp)
		{"create table", "CREATE TABLE test (id int)", true},
		{"create view", "CREATE VIEW v AS SELECT 1", true},
		{"create index", "CREATE INDEX idx ON users(name)", true},
		{"create database", "CREATE DATABASE testdb", true},

		// Temporary objects are still a CREATE: a read-only session refuses them
		{"create temp table", "CREATE TEMPORARY TABLE temp (id int)", true},
		{"create temp table short", "CREATE TEMP TABLE temp (id int)", true},
		{"create temp view", "CREATE TEMPORARY VIEW v AS SELECT 1", true},
		{"create temp view short", "CREATE TEMP VIEW v AS SELECT 1", true},

		// Comments (should ignore comments)
		{"select with single-line comment", "-- This is a comment\nSELECT * FROM users", false},
		{"select with multi-line comment", "/* This is a\n multi-line comment */ SELECT * FROM users", false},
		{"insert with comment", "-- comment\nINSERT INTO users VALUES (1)", true},
		{"commented out mutation", "-- INSERT INTO users\nSELECT * FROM users", false},

		// WITH clauses (CTE)
		{"with select", "WITH cte AS (SELECT 1) SELECT * FROM cte", false},
		{"with insert", "WITH cte AS (SELECT 1) INSERT INTO t SELECT * FROM cte", true},
		{"with update", "WITH cte AS (SELECT 1) UPDATE t SET x=1", true},

		// Multi-line CTEs (the SQL editor is multi-line, so this is how they are typed)
		{"multiline with select", "WITH cte AS (\n  SELECT 1\n)\nSELECT * FROM cte", false},
		{"multiline with insert", "WITH cte AS (\n  SELECT 1\n)\nINSERT INTO t SELECT * FROM cte", true},
		{"multiline with update", "WITH cte AS (\n  SELECT 1\n)\nUPDATE t SET x=1", true},
		{"multiline with delete", "WITH cte AS (\n  SELECT 1\n)\nDELETE FROM t", true},

		// CREATE with modifiers between CREATE and the object keyword
		{"create or replace view", "CREATE OR REPLACE VIEW v AS SELECT 1", true},
		{"create unique index", "CREATE UNIQUE INDEX idx ON users(name)", true},
		{"create materialized view", "CREATE MATERIALIZED VIEW mv AS SELECT 1", true},
		{"create or replace function", "CREATE OR REPLACE FUNCTION f() RETURNS int AS $$ SELECT 1 $$", true},
		{"create or replace temp view", "CREATE OR REPLACE TEMPORARY VIEW v AS SELECT 1", true},

		// Other mutations
		{"replace", "REPLACE INTO users VALUES (1)", true},
		{"merge", "MERGE INTO users USING source ON condition", true},
		{"grant", "GRANT SELECT ON users TO user1", true},
		{"revoke", "REVOKE SELECT ON users FROM user1", true},
		{"rename", "RENAME TABLE old TO new", true},

		// Case variations
		{"lowercase insert", "insert into users values (1)", true},
		{"mixed case insert", "InSeRt InTo users VALUES (1)", true},
		{"uppercase select", "SELECT * FROM USERS", false},

		// Complex queries
		{"explain select", "EXPLAIN SELECT * FROM users", false},
		{"explain analyze select", "EXPLAIN ANALYZE SELECT * FROM users", false},
		{"show tables", "SHOW TABLES", false},
		{"describe table", "DESCRIBE users", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := IsQueryMutation(tt.query)
			if result != tt.expected {
				t.Errorf("IsQueryMutation(%q) = %v, want %v", tt.query, result, tt.expected)
			}
		})
	}
}

func TestValidateQueryForReadOnly(t *testing.T) {
	tests := []struct {
		name      string
		query     string
		shouldErr bool
	}{
		{"select allowed", "SELECT * FROM users", false},
		{"insert blocked", "INSERT INTO users VALUES (1)", true},
		{"update blocked", "UPDATE users SET x=1", true},
		{"delete blocked", "DELETE FROM users", true},
		{"temp table blocked", "CREATE TEMP TABLE t (id int)", true},
		{"regular table blocked", "CREATE TABLE t (id int)", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateQueryForReadOnly(tt.query)
			if (err != nil) != tt.shouldErr {
				if tt.shouldErr {
					t.Errorf("ValidateQueryForReadOnly(%q) expected error, got nil", tt.query)
				} else {
					t.Errorf("ValidateQueryForReadOnly(%q) expected no error, got: %v", tt.query, err)
				}
			}
		})
	}
}

// A script is several statements, and any of them may change data. These
// queries were all accepted in read-only mode before the check read tokens.
func TestIsQueryMutationReadsWholeScripts(t *testing.T) {
	tests := []struct {
		name     string
		dialect  sqlstmt.Dialect
		query    string
		expected bool
	}{
		{"mutation after a select", sqlstmt.Generic, "SELECT 1; DELETE FROM users", true},
		{"mutation after a select and a line break", sqlstmt.Postgres, "SELECT 1;\nUPDATE users SET a = 1", true},
		{"mutation after a comment after a select", sqlstmt.Postgres, "SELECT 1; -- next\nDROP TABLE users", true},
		{"mutation after an empty statement", sqlstmt.Postgres, ";; DELETE FROM users", true},
		{"only selects", sqlstmt.Postgres, "SELECT 1; SELECT 2;", false},
		{"semicolon inside a string", sqlstmt.Postgres, "SELECT 'a; DELETE FROM users'", false},
		{"keyword inside a dollar quoted string", sqlstmt.Postgres, "SELECT $$ DELETE FROM users; $$", false},
		{"keyword in a quoted name", sqlstmt.Postgres, `SELECT "delete" FROM t`, false},
		{"backslash decides where the string ends in postgres", sqlstmt.Postgres, `SELECT 'a\'; DELETE FROM users; --'`, true},
		{"backslash decides where the string ends in mysql", sqlstmt.MySQL, `SELECT 'a\'; DELETE FROM users; --'`, false},
		{"explain analyze runs the delete", sqlstmt.Postgres, "EXPLAIN ANALYZE DELETE FROM users", true},
		{"explain analyze with options runs the update", sqlstmt.Postgres, "EXPLAIN (ANALYZE, BUFFERS) UPDATE users SET a = 1", true},
		{"explain without analyze only plans", sqlstmt.Postgres, "EXPLAIN DELETE FROM users", false},
		{"data modifying cte", sqlstmt.Postgres, "WITH gone AS (DELETE FROM users RETURNING *) SELECT * FROM gone", true},
		{"replace function in a cte query", sqlstmt.Postgres, "WITH t AS (SELECT 'a' AS v) SELECT replace(v, 'a', 'b') FROM t", false},
		{"mysql executable comment holds a statement", sqlstmt.MySQL, "SELECT 1 /*!50000 ; DELETE FROM users */", true},
		{"ordinary comment holds a statement", sqlstmt.MySQL, "SELECT 1 /* ; DELETE FROM users */", false},
		{"create unlogged table", sqlstmt.Postgres, "CREATE UNLOGGED TABLE t (id int)", true},
		{"create sequence", sqlstmt.Postgres, "CREATE SEQUENCE s", true},
		{"create temporary table", sqlstmt.Postgres, "CREATE TEMPORARY TABLE t (id int)", true},
		{"create temp sequence is still a create", sqlstmt.Postgres, "CREATE TEMP SEQUENCE s", true},
		{"sql server bracket name", sqlstmt.SQLServer, "SELECT [delete] FROM t", false},
		{"column named like a keyword prefix", sqlstmt.Postgres, "SELECT updated_at, deleted FROM t", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsQueryMutationIn(tt.dialect, tt.query); got != tt.expected {
				t.Errorf("IsQueryMutationIn(%s, %q) = %v, want %v", tt.dialect, tt.query, got, tt.expected)
			}
		})
	}
}

func TestValidateQueryForReadOnlyInRefusesAScript(t *testing.T) {
	if err := ValidateQueryForReadOnlyIn(sqlstmt.Postgres, "SELECT 1; DELETE FROM users"); err == nil {
		t.Error("a script with a DELETE passed the read-only check")
	}
	if err := ValidateQueryForReadOnlyIn(sqlstmt.Postgres, "SELECT 1; SELECT 2"); err != nil {
		t.Errorf("a script of selects was refused: %v", err)
	}
}
