package sqlstmt

import "strings"

// Class says what a statement is for, as far as its first words say: whether it
// only reads, changes rows, changes the schema, or controls a transaction. It is
// read from the tokens, so words in strings, comments and quoted names are never
// taken for keywords, and the statements of a script are told apart.
type Class uint8

const (
	// ClassUnknown is a statement that starts with a word that is not known here. It
	// is treated as one that may write.
	ClassUnknown Class = iota
	// ClassRead only reads: SELECT, VALUES, TABLE, SHOW, DESCRIBE, EXPLAIN.
	ClassRead
	ClassInsert // INSERT, REPLACE
	ClassUpdate
	ClassDelete
	ClassMerge
	// ClassSchema changes the structure of the database or what may be done: CREATE,
	// ALTER, DROP, TRUNCATE, RENAME, GRANT, REVOKE, COMMENT.
	ClassSchema
	// ClassOther is a known statement that is none of these: SET, USE, CALL, DO, EXEC,
	// COPY, LOCK, VACUUM...
	ClassOther
	// The statements that control a transaction.
	ClassBegin
	ClassCommit
	ClassRollback
	// ClassRollbackTo is ROLLBACK TO SAVEPOINT: it undoes a part and the transaction
	// goes on.
	ClassRollbackTo
	ClassSavepoint
	ClassRelease
)

func (c Class) String() string {
	names := [...]string{"unknown", "read", "insert", "update", "delete", "merge", "schema", "other", "begin", "commit", "rollback", "rollback to", "savepoint", "release"}
	if int(c) < len(names) {
		return names[c]
	}

	return "unknown"
}

// Control reports that the statement is one of the transaction control kinds.
func (c Class) Control() bool { return c >= ClassBegin }

// Info is what is known of a statement.
type Info struct {
	Class Class
	// Writes: the statement may change data or the schema. It is true for every
	// kind that changes something, for a WITH that has a data-changing step in it, for
	// EXPLAIN ANALYZE of one, for SELECT ... INTO, and for a statement that is not
	// known. It is the answer to "can I run this where nothing may change".
	Writes bool
	// Options: a BEGIN or START TRANSACTION that has more than the plain form
	// (an isolation level, READ ONLY...).
	Options bool
}

// Classify reads the first statement of text. An empty text is ClassUnknown without
// Writes.
func Classify(d Dialect, text string) Info {
	statements := Split(d, text)
	if len(statements) == 0 {
		return Info{}
	}

	return classifyTokens(d, text, statements[0].Tokens)
}

// ClassifyAll reads every statement of a script.
func ClassifyAll(d Dialect, text string) []Info {
	statements := Split(d, text)
	out := make([]Info, len(statements))

	for i, s := range statements {
		out[i] = classifyTokens(d, text, s.Tokens)
	}

	return out
}

// words are the upper-case keywords among the tokens, with the depth of the
// parentheses they are in; everything that is not a keyword or a name is kept as
// an empty word so that positions are preserved.
type word struct {
	text  string
	depth int
}

func wordsOf(text string, tokens []Token) []word {
	out := make([]word, 0, len(tokens))
	depth := 0

	for _, t := range tokens {
		w := word{depth: depth}

		switch t.Kind {
		case Word:
			w.text = strings.ToUpper(t.Text(text))
		case Punct:
			switch text[t.Start:t.End] {
			case "(":
				depth++
			case ")":
				depth = max(depth-1, 0)
			}

			w.depth = depth
		}

		out = append(out, w)
	}

	return out
}

func hasWord(words []word, from int, wanted ...string) bool {
	for _, w := range words[from:] {
		for _, want := range wanted {
			if w.text == want {
				return true
			}
		}
	}

	return false
}

func classifyTokens(d Dialect, text string, tokens []Token) Info {
	words := wordsOf(text, tokens)
	if len(words) == 0 || words[0].text == "" {
		return Info{Class: ClassUnknown, Writes: len(words) > 0}
	}

	first := words[0].text

	next := func(i int) string {
		if i < len(words) {
			return words[i].text
		}

		return ""
	}

	switch first {
	case "SELECT":
		// SELECT ... INTO makes a table (PostgreSQL, SQL Server) or writes a file
		// or sets a variable (MySQL).
		into := false

		for _, w := range words[1:] {
			if w.depth == 0 && w.text == "INTO" {
				into = true
			}
		}

		return Info{Class: ClassRead, Writes: into}
	case "VALUES", "TABLE", "SHOW", "DESCRIBE", "DESC":
		return Info{Class: ClassRead}
	case "EXPLAIN":
		// EXPLAIN ANALYZE runs the statement it explains.
		writes := hasWord(words, 1, "ANALYZE", "ANALYSE") && hasWord(words, 1, "INSERT", "UPDATE", "DELETE", "MERGE", "REPLACE")

		return Info{Class: ClassRead, Writes: writes}
	case "WITH":
		return classifyWith(words)
	case "INSERT", "REPLACE", "UPSERT":
		return Info{Class: ClassInsert, Writes: true}
	case "UPDATE":
		return Info{Class: ClassUpdate, Writes: true}
	case "DELETE":
		return Info{Class: ClassDelete, Writes: true}
	case "MERGE":
		return Info{Class: ClassMerge, Writes: true}
	case "CREATE", "ALTER", "DROP", "TRUNCATE", "RENAME", "GRANT", "REVOKE", "COMMENT":
		return Info{Class: ClassSchema, Writes: true}
	case "BEGIN":
		return beginInfo(d, words, 1)
	case "START":
		if next(1) == "TRANSACTION" {
			return Info{Class: ClassBegin, Options: len(words) > 2}
		}
	case "COMMIT":
		return Info{Class: ClassCommit}
	case "END":
		// END closes a block in SQL Server, MySQL and PL/SQL; only PostgreSQL and
		// SQLite have it as COMMIT.
		if (d == Postgres || d == SQLite) && (len(words) == 1 || next(1) == "TRANSACTION" || next(1) == "WORK") {
			return Info{Class: ClassCommit}
		}
	case "ABORT":
		if d == Postgres {
			return Info{Class: ClassRollback}
		}
	case "ROLLBACK":
		if hasWord(words, 1, "TO") {
			return Info{Class: ClassRollbackTo}
		}

		return Info{Class: ClassRollback}
	case "SAVEPOINT":
		return Info{Class: ClassSavepoint}
	case "SAVE":
		if next(1) == "TRANSACTION" || next(1) == "TRAN" {
			return Info{Class: ClassSavepoint}
		}
	case "RELEASE":
		return Info{Class: ClassRelease}
	case "SET", "USE", "PRAGMA", "RESET", "DISCARD", "LISTEN", "UNLISTEN", "DECLARE", "FETCH", "CLOSE", "PREPARE", "DEALLOCATE", "ANALYZE", "ANALYSE":
		// SET and the like change the session, not the data. PRAGMA can do both
		// in SQLite (writable_schema); a pragma with = is a setting, so say it writes.
		return Info{Class: ClassOther, Writes: first == "PRAGMA" && hasEquals(text, tokens)}
	case "CALL", "DO", "EXEC", "EXECUTE", "COPY", "LOCK", "VACUUM", "REINDEX", "CLUSTER", "REFRESH", "OPTIMIZE", "LOAD", "IMPORT", "NOTIFY", "CHECKPOINT", "ATTACH", "DETACH", "KILL":
		return Info{Class: ClassOther, Writes: true}
	}

	return Info{Class: ClassUnknown, Writes: true}
}

func hasEquals(text string, tokens []Token) bool {
	for _, t := range tokens {
		if t.Kind == Operator && text[t.Start:t.End] == "=" {
			return true
		}
	}

	return false
}

// beginInfo reads what follows BEGIN. Only the plain forms are a transaction:
// BEGIN, BEGIN TRANSACTION, BEGIN WORK, SQLite's BEGIN DEFERRED|IMMEDIATE|EXCLUSIVE
// [TRANSACTION]. BEGIN TRY, BEGIN CATCH, a compound statement of MySQL and the
// block of PL/SQL are not.
func beginInfo(d Dialect, words []word, at int) Info {
	i := at

	if d == SQLite && i < len(words) {
		switch words[i].text {
		case "DEFERRED", "IMMEDIATE", "EXCLUSIVE":
			i++
		}
	}

	if i < len(words) {
		switch words[i].text {
		case "TRANSACTION", "TRAN", "WORK":
			i++
		}
	}

	switch {
	case i == len(words):
		return Info{Class: ClassBegin}
	case words[i].text == "ISOLATION" || words[i].text == "READ" || words[i].text == "NOT" || words[i].text == "DEFERRABLE":
		// PostgreSQL's BEGIN with modes.
		if d == Postgres {
			return Info{Class: ClassBegin, Options: true}
		}
	}

	return Info{Class: ClassOther, Writes: true}
}

// classifyWith finds the statement that a WITH is in front of, and whether a step
// of the WITH changes data (PostgreSQL's data-modifying CTE).
func classifyWith(words []word) Info {
	main := Info{Class: ClassRead}

	for _, w := range words[1:] {
		if w.depth != 0 {
			continue
		}

		switch w.text {
		case "SELECT", "VALUES", "TABLE":
			main = Info{Class: ClassRead}
		case "INSERT", "REPLACE":
			main = Info{Class: ClassInsert, Writes: true}
		case "UPDATE":
			main = Info{Class: ClassUpdate, Writes: true}
		case "DELETE":
			main = Info{Class: ClassDelete, Writes: true}
		case "MERGE":
			main = Info{Class: ClassMerge, Writes: true}
		default:
			continue
		}

		break
	}

	if !main.Writes && hasWord(words, 1, "INSERT", "UPDATE", "DELETE", "MERGE") {
		// A step in the parentheses changes data. UPDATE in "FOR UPDATE" is a
		// lock, not a change.
		for i, w := range words {
			if w.text == "INSERT" || w.text == "DELETE" || w.text == "MERGE" {
				main.Writes = true
			}

			if w.text == "UPDATE" && !(i > 0 && words[i-1].text == "FOR") && !(i > 0 && words[i-1].text == "NO") {
				main.Writes = true
			}
		}
	}

	return main
}
