package writeguard

import (
	"fmt"
	"strings"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// The read-only rules of a connection. They read the statements with the same
// classifier as the write guard (internal/sqlstmt), and are stricter than it:
// the guard asks about what it knows to be a change, while a read-only
// connection runs only what it knows to be harmless.
//
// What this cannot know: what a function or a view of the database does. A
// server-side read-only session (PostgreSQL, MySQL, SQLite) covers most of
// that, and a database account that has only SELECT is the strongest
// protection of all.

// ReadOnlyViolation says why a script may not run on a read-only connection. It
// is "" for a script that may.
func ReadOnlyViolation(d sqlstmt.Dialect, text string) string {
	if reason := uncheckable(d, text); reason != "" {
		return reason
	}

	infos := sqlstmt.ClassifyAll(d, text)

	for i, statement := range sqlstmt.Split(d, text) {
		if reason := statementViolation(d, text, statement.Tokens, infos[i]); reason != "" {
			return reason
		}
	}

	return ""
}

// uncheckable is text that the server may read as something else than the
// check does.
func uncheckable(d sqlstmt.Dialect, text string) string {
	tokens := sqlstmt.Scan(d, text)

	for i, t := range tokens {
		raw := t.Text(text)

		switch {
		case t.Flags&sqlstmt.Unterminated != 0:
			return "a string, name or comment is not closed"
		case t.Kind == sqlstmt.BlockComment && (d == sqlstmt.MySQL || d == sqlstmt.Generic) &&
			(strings.HasPrefix(raw, "/*!") || strings.HasPrefix(raw, "/*M!")):
			return "MySQL runs the text of a /*! */ comment as SQL"
		case t.Kind == sqlstmt.Word && strings.EqualFold(raw, "u") && i+2 < len(tokens) &&
			tokens[i+1].Text(text) == "&" && tokens[i+2].Kind == sqlstmt.QuotedIdent:
			return `a U&"..." name hides what it names`
		}
	}

	return ""
}

func statementViolation(d sqlstmt.Dialect, text string, tokens []sqlstmt.Token, info sqlstmt.Info) string {
	words := upperWords(text, tokens)

	// (SELECT ...) UNION ...: the first word is inside the parentheses.
	start := 0
	for start < len(words) && words[start] == "(" {
		start++
	}

	if start == len(words) {
		return "the statement cannot be read"
	}

	first := words[start]
	if first == "" {
		return "the statement cannot be read"
	}

	if name := SideEffectCall(text, tokens); name != "" {
		return fmt.Sprintf("%s() changes the server or its data", name)
	}

	// SQL Server needs no semicolon between statements, so a change may follow
	// a SELECT in what looks like one statement.
	if d == sqlstmt.SQLServer {
		for i, w := range words {
			if sqlServerWriteWords[w] && (i == 0 || words[i-1] != ".") {
				return w + " changes data, the schema or the server"
			}
		}
	}

	if d == sqlstmt.ClickHouse && contains(words, "SETTINGS") && mentions(text, tokens, "readonly") {
		return "the query changes the readonly setting"
	}

	if info.Class.Control() {
		switch {
		case contains(words, "WRITE"):
			return "a READ WRITE transaction is not allowed"
		case contains(words, "PREPARED"):
			return "finishing a prepared transaction changes data"
		}

		return ""
	}

	if info.Writes {
		return first + " may change data or the schema"
	}

	if info.Class != sqlstmt.ClassOther {
		return ""
	}

	switch first {
	case "USE", "FETCH", "CLOSE", "DECLARE", "DEALLOCATE", "LISTEN", "UNLISTEN":
		return ""
	case "PREPARE":
		if contains(words, "TRANSACTION") {
			return "PREPARE TRANSACTION changes data"
		}

		return ""
	case "SET", "RESET":
		return settingViolation(d, text, tokens[start:], words[start:])
	case "PRAGMA":
		return pragmaViolation(text, tokens[start:])
	}

	return first + " is not allowed"
}

// upperWords are the keywords and names in capitals, the punctuation as it is,
// and "" for the rest, one for each token.
func upperWords(text string, tokens []sqlstmt.Token) []string {
	words := make([]string, len(tokens))

	for i, t := range tokens {
		switch t.Kind {
		case sqlstmt.Word:
			words[i] = strings.ToUpper(t.Text(text))
		case sqlstmt.Punct:
			words[i] = t.Text(text)
		}
	}

	return words
}

func contains(words []string, wanted string) bool {
	for _, w := range words {
		if w == wanted {
			return true
		}
	}

	return false
}

// mentions says that a word, a quoted name or a string holds the text.
func mentions(text string, tokens []sqlstmt.Token, what string) bool {
	for _, t := range tokens {
		if strings.Contains(strings.ToLower(t.Text(text)), what) {
			return true
		}
	}

	return false
}

var sqlServerWriteWords = map[string]bool{
	"INSERT": true, "UPDATE": true, "DELETE": true, "MERGE": true, "INTO": true,
	"DROP": true, "ALTER": true, "CREATE": true, "TRUNCATE": true,
	"EXEC": true, "EXECUTE": true, "GRANT": true, "REVOKE": true, "DENY": true,
	"BACKUP": true, "RESTORE": true, "KILL": true, "SHUTDOWN": true, "DBCC": true,
	"BULK": true, "RECONFIGURE": true, "WRITETEXT": true, "UPDATETEXT": true,
}

// settingsThatCannotWrite are the session settings that change neither data nor
// the read-only state, nor how the text of a statement is read. Every other
// SET and RESET is refused.
var settingsThatCannotWrite = map[string]bool{
	// PostgreSQL
	"search_path": true, "statement_timeout": true, "lock_timeout": true,
	"idle_in_transaction_session_timeout": true, "idle_session_timeout": true,
	"timezone": true, "time": true, "datestyle": true, "intervalstyle": true,
	"extra_float_digits": true, "bytea_output": true, "client_encoding": true,
	"names": true, "client_min_messages": true, "application_name": true,
	"work_mem": true, "role": true, "schema": true, "jit": true,
	"random_page_cost": true, "max_parallel_workers_per_gather": true,
	// MySQL
	"time_zone": true, "lc_messages": true, "lc_time": true, "lc_time_names": true,
	"character_set_results": true, "sql_select_limit": true,
	"max_execution_time": true, "max_statement_time": true, "group_concat_max_len": true,
	// SQL Server
	"nocount": true, "arithabort": true, "ansi_nulls": true, "statistics": true,
	"showplan_all": true, "showplan_xml": true, "showplan_text": true,
	"rowcount": true, "datefirst": true, "dateformat": true, "language": true,
	"deadlock_priority": true, "xact_abort": true,
}

func settingViolation(d sqlstmt.Dialect, text string, tokens []sqlstmt.Token, words []string) string {
	refused := words[0] + " is allowed only for session settings that cannot write"

	// SET a = 1, b = 2 sets two things in MySQL; only PostgreSQL has a list as
	// the value of one (search_path = a, b).
	if d != sqlstmt.Postgres {
		depth := 0

		for _, w := range words {
			switch w {
			case "(":
				depth++
			case ")":
				depth--
			case ",":
				if depth == 0 {
					return words[0] + " of several settings at once is not allowed"
				}
			}
		}
	}

	i := 1
	for i < len(words) && (words[i] == "SESSION" || words[i] == "LOCAL") {
		i++
	}

	if i >= len(tokens) {
		return refused
	}

	// A user variable of MySQL or SQL Server: @name. @@name is a setting.
	if tokens[i].Text(text) == "@" && i+1 < len(tokens) && tokens[i+1].Kind == sqlstmt.Word {
		return ""
	}

	name := strings.ToLower(tokens[i].Text(text))
	if tokens[i].Kind == sqlstmt.QuotedIdent && len(name) > 1 {
		name = name[1 : len(name)-1]
	}

	switch {
	case name == "transaction" || name == "characteristics":
		// SET TRANSACTION ISOLATION LEVEL ..., ... READ ONLY
		if contains(words, "WRITE") {
			return "a READ WRITE transaction is not allowed"
		}

		return ""
	case settingsThatCannotWrite[name], strings.HasPrefix(name, "enable_"):
		return ""
	}

	return refused
}

// pragmasThatRead are the SQLite pragmas that only read when they are written
// without a value, and pragmasWithArgument those that only read with a name in
// parentheses.
var pragmasThatRead = map[string]bool{
	"table_info": true, "table_xinfo": true, "table_list": true, "index_list": true,
	"index_info": true, "index_xinfo": true, "foreign_key_list": true,
	"foreign_key_check": true, "integrity_check": true, "quick_check": true,
	"database_list": true, "collation_list": true, "compile_options": true,
	"function_list": true, "module_list": true, "pragma_list": true,
	"page_count": true, "page_size": true, "freelist_count": true,
	"user_version": true, "schema_version": true, "application_id": true,
	"journal_mode": true, "synchronous": true, "foreign_keys": true,
	"encoding": true, "cache_size": true, "busy_timeout": true, "query_only": true,
}

var pragmasWithArgument = map[string]bool{
	"table_info": true, "table_xinfo": true, "table_list": true, "index_list": true,
	"index_info": true, "index_xinfo": true, "foreign_key_list": true,
	"foreign_key_check": true, "integrity_check": true, "quick_check": true,
}

func pragmaViolation(text string, tokens []sqlstmt.Token) string {
	const refused = "only PRAGMAs that read are allowed"

	i := 1
	// PRAGMA schema.name
	if i+2 < len(tokens) && tokens[i+1].Text(text) == "." {
		i += 2
	}

	if i >= len(tokens) || tokens[i].Kind != sqlstmt.Word {
		return refused
	}

	name := strings.ToLower(tokens[i].Text(text))

	switch {
	case i+1 == len(tokens) && pragmasThatRead[name]:
		return ""
	case i+1 < len(tokens) && tokens[i+1].Text(text) == "(" && pragmasWithArgument[name]:
		return ""
	}

	return refused
}

// sideEffectFunctions change data or the state of the server although the
// statement that calls them looks like a read. The list cannot hold the
// functions that people write themselves.
var sideEffectFunctions = map[string]bool{
	"setval": true, "nextval": true, "set_config": true,
	"pg_terminate_backend": true, "pg_cancel_backend": true, "pg_reload_conf": true,
	"pg_rotate_logfile": true, "pg_switch_wal": true, "pg_promote": true,
	"pg_create_restore_point": true, "pg_create_physical_replication_slot": true,
	"pg_create_logical_replication_slot": true, "pg_copy_physical_replication_slot": true,
	"pg_copy_logical_replication_slot": true, "pg_drop_replication_slot": true,
	"pg_replication_slot_advance": true, "pg_logical_slot_get_changes": true,
	"pg_logical_slot_get_binary_changes": true, "pg_logical_emit_message": true,
	"pg_notify": true, "pg_import_system_collations": true,
	"pg_wal_replay_pause": true, "pg_wal_replay_resume": true,
	"pg_backup_start": true, "pg_backup_stop": true,
	"pg_start_backup": true, "pg_stop_backup": true,
	"pg_stat_reset": true, "pg_stat_reset_shared": true, "pg_stat_reset_slru": true,
	"pg_stat_reset_single_table_counters": true, "pg_stat_reset_single_function_counters": true,
	"pg_stat_reset_replication_slot": true, "pg_stat_statements_reset": true,
	"pg_advisory_lock": true, "pg_advisory_xact_lock": true,
	"pg_try_advisory_lock": true, "pg_try_advisory_xact_lock": true,
	"lo_create": true, "lo_creat": true, "lo_import": true, "lo_export": true,
	"lo_unlink": true, "lo_put": true, "lo_from_bytea": true, "lowrite": true,
	"lo_truncate": true, "lo_truncate64": true,
	"dblink": true, "dblink_exec": true, "dblink_send_query": true,
	"brin_summarize_new_values": true, "brin_desummarize_range": true,
	"gin_clean_pending_list": true, "load_extension": true,
	"sys_exec": true, "sys_eval": true,
}

// SideEffectCall is the name of the first function with a side effect that the
// tokens call, "" when there is none.
func SideEffectCall(text string, tokens []sqlstmt.Token) string {
	previous := ""

	for _, t := range tokens {
		if t.Trivia() {
			continue
		}

		raw := t.Text(text)
		if raw == "(" && sideEffectFunctions[previous] {
			return previous
		}

		switch t.Kind {
		case sqlstmt.Word:
			previous = strings.ToLower(raw)
		case sqlstmt.QuotedIdent:
			previous = ""
			if len(raw) > 1 {
				previous = strings.ToLower(raw[1 : len(raw)-1])
			}
		default:
			previous = ""
		}
	}

	return ""
}
