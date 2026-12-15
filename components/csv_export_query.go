package components

import (
	"strings"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// isReplaySafeQuery accepts only result-producing SQL whose text can be
// conservatively replayed for an Export All Results operation. It is
// intentionally stricter than the read-only connection validator: unknown
// statements, mutation verbs, and multiple statements are refused rather than
// guessed at.
func isReplaySafeQuery(query string) bool {
	tokens, ok := tokenizeReplayQuery(query)
	if !ok || len(tokens) == 0 {
		return false
	}

	end := len(tokens)
	for i, token := range tokens {
		if token.kind != replayTokenSemicolon {
			continue
		}
		if i != len(tokens)-1 {
			return false
		}
		end = i
	}
	if end == 0 {
		return false
	}
	tokens = tokens[:end]

	if tokens[0].kind != replayTokenWord {
		return false
	}
	first := tokens[0].text
	switch first {
	case "SELECT", "WITH", "EXPLAIN", "SHOW", "DESCRIBE", "DESC":
	default:
		return false
	}

	if replayContainsUnsafeSyntax(tokens) {
		return false
	}

	for i, token := range tokens {
		if token.kind == replayTokenWord {
			if replayUnsafeWord[token.text] {
				return false
			}
			if replayFunctionCall(tokens, i) {
				// A qualified name can resolve to a user-defined function even
				// when its last component happens to name a pure built-in.
				if i > 0 && tokens[i-1].text == "." {
					return false
				}
				if !replaySafeFunction[token.text] && !replayStructuralWord[token.text] {
					return false
				}
			}
			continue
		}
		if token.kind == replayTokenQuoted && replayFunctionCall(tokens, i) {
			// A quoted function name cannot be classified without resolving it
			// against the connected database, so do not replay it automatically.
			return false
		}
	}

	// A WITH query is only replayable when its final statement is a SELECT.
	// Looking for a top-level SELECT avoids accepting a CTE body alone while
	// still allowing nested SELECTs inside the CTE and the result query.
	if first == "WITH" {
		for _, token := range tokens[1:] {
			if token.kind == replayTokenWord && token.depth == 0 && token.text == "SELECT" {
				return true
			}
		}
		return false
	}

	return true
}

type replayTokenKind uint8

const (
	replayTokenWord replayTokenKind = iota
	replayTokenPunctuation
	replayTokenSemicolon
	replayTokenQuoted
)

type replayToken struct {
	text  string
	kind  replayTokenKind
	depth int
}

// These words either mutate state directly or commonly represent a
// potentially side-effecting statement. The list is deliberately broader than
// drivers.IsQueryMutation because Export All must never guess about unknown
// result-producing SQL.
var replayUnsafeWord = map[string]bool{
	"INSERT":    true,
	"UPDATE":    true,
	"DELETE":    true,
	"MERGE":     true,
	"REPLACE":   true,
	"UPSERT":    true,
	"DROP":      true,
	"ALTER":     true,
	"TRUNCATE":  true,
	"CREATE":    true,
	"GRANT":     true,
	"REVOKE":    true,
	"RENAME":    true,
	"CALL":      true,
	"DO":        true,
	"EXEC":      true,
	"EXECUTE":   true,
	"VACUUM":    true,
	"ANALYZE":   true,
	"COPY":      true,
	"LOAD":      true,
	"ATTACH":    true,
	"DETACH":    true,
	"PRAGMA":    true,
	"SET":       true,
	"USE":       true,
	"BEGIN":     true,
	"START":     true,
	"COMMIT":    true,
	"ROLLBACK":  true,
	"SAVEPOINT": true,
	"RELEASE":   true,
	"LOCK":      true,
	"KILL":      true,
	"FLUSH":     true,
	"RESET":     true,
	"DISCARD":   true,
	"REINDEX":   true,
	"REFRESH":   true,
	"INTO":      true, // SELECT INTO can create or overwrite data.
	// Known side-effecting functions in common drivers.
	"NEXTVAL":                true,
	"SETVAL":                 true,
	"PG_ADVISORY_LOCK":       true,
	"PG_TRY_ADVISORY_LOCK":   true,
	"PG_NOTIFY":              true,
	"DBLINK_EXEC":            true,
	"DBLINK_EXECU":           true,
	"LO_CREATE":              true,
	"LO_UNLINK":              true,
	"PG_ADVISORY_UNLOCK":     true,
	"PG_ADVISORY_UNLOCK_ALL": true,
	"PG_SLEEP":               true,
	"SLEEP":                  true,
	"SET_CONFIG":             true,
	"LOAD_EXTENSION":         true,
	"RANDOM":                 true,
	"RAND":                   true,
	"NEWID":                  true,
	"UUID":                   true,
	"GEN_RANDOM_UUID":        true,
}

// SQL grammar uses parentheses for a few constructs that are not function
// calls. All other function names must be known pure built-ins; an arbitrary
// user-defined function can have side effects even when it returns rows.
var replayStructuralWord = map[string]bool{
	"SELECT": true, "FROM": true, "JOIN": true, "ON": true,
	"IN": true, "EXISTS": true, "NOT": true, "AS": true,
	"VALUES": true, "OVER": true, "FILTER": true,
}

var replaySafeFunction = map[string]bool{
	"ABS": true, "ARRAY_AGG": true, "AVG": true, "BOOL_AND": true,
	"BOOL_OR": true, "CAST": true, "COALESCE": true, "CONCAT": true,
	"CONVERT": true, "COUNT": true, "DATE": true, "DATEADD": true,
	"DATEDIFF": true, "DATE_PART": true, "DATE_TRUNC": true,
	"DATETIME": true, "EXTRACT": true, "FORMAT": true,
	"GREATEST": true, "GROUP_CONCAT": true, "IIF": true,
	"IF": true, "IFNULL": true, "ISNULL": true, "JSON_ARRAY": true,
	"JSON_BUILD_ARRAY": true, "JSON_BUILD_OBJECT": true,
	"JSON_EXTRACT": true, "JSON_OBJECT": true, "JSON_VALUE": true,
	"LEAST": true, "LEFT": true, "LENGTH": true, "LEN": true,
	"LOWER": true, "MAX": true, "MIN": true, "NULLIF": true,
	"PRINTF": true, "REGEXP_REPLACE": true, "ROUND": true,
	"SPLIT_PART": true, "STRING_AGG": true, "STRFTIME": true,
	"SUBSTR": true, "SUM": true, "TO_CHAR": true, "TO_DATE": true,
	"TO_TIMESTAMP": true, "TRIM": true, "TYPEOF": true,
	"UNNEST": true, "UPPER": true,
}

func replayFunctionCall(tokens []replayToken, index int) bool {
	return index+1 < len(tokens) &&
		tokens[index+1].kind == replayTokenPunctuation && tokens[index+1].text == "("
}

// replayContainsUnsafeSyntax catches result-producing expressions whose side
// effects are expressed by SQL grammar rather than a function call. These
// forms must not be replayed automatically even when their leading statement
// is SELECT or WITH.
func replayContainsUnsafeSyntax(tokens []replayToken) bool {
	for i := range tokens {
		if replayWordSequence(tokens, i, "NEXT", "VALUE", "FOR") ||
			replayWordSequence(tokens, i, "FOR", "UPDATE") ||
			replayWordSequence(tokens, i, "FOR", "NO", "KEY", "UPDATE") ||
			replayWordSequence(tokens, i, "FOR", "SHARE") ||
			replayWordSequence(tokens, i, "FOR", "KEY", "SHARE") {
			// SQL Server sequence expressions advance the sequence, while the
			// locking clauses can change server state when replayed.
			return true
		}
	}

	// MySQL user-variable assignment is an expression, not a function call.
	// The tokenizer keeps := as two punctuation tokens so whitespace and
	// comments cannot bypass this check.
	for i := 0; i+1 < len(tokens); i++ {
		if tokens[i].kind != replayTokenPunctuation || tokens[i].text != ":" ||
			tokens[i+1].kind != replayTokenPunctuation || tokens[i+1].text != "=" {
			continue
		}
		return true
	}
	return false
}

func replayWordSequence(tokens []replayToken, start int, words ...string) bool {
	if start+len(words) > len(tokens) {
		return false
	}
	for offset, word := range words {
		token := tokens[start+offset]
		if token.kind != replayTokenWord || token.text != word {
			return false
		}
	}
	return true
}

// tokenizeReplayQuery reads the query with the scanner that the editor uses,
// in the Generic dialect: the export does not know how the server will read the
// text, so anything that depends on the dialect is refused (ok is false)
// instead of guessed. That is a backslash in a string, a # comment, a -- without
// a blank behind it, a /*! comment that MySQL runs, a comment inside a comment,
// and text that is not closed.
func tokenizeReplayQuery(query string) ([]replayToken, bool) {
	var tokens []replayToken
	depth := 0

	for _, tok := range sqlstmt.Scan(sqlstmt.Generic, query) {
		if tok.Flags&(sqlstmt.Unterminated|sqlstmt.Ambiguous) != 0 && tok.Kind != sqlstmt.QuotedIdent {
			return nil, false
		}

		text := tok.Text(query)

		switch tok.Kind {
		case sqlstmt.Space:
			// A NUL byte is blank to the scanner, and may not be to the server.
			if strings.IndexByte(text, 0) >= 0 {
				return nil, false
			}
		case sqlstmt.LineComment, sqlstmt.BlockComment:
		case sqlstmt.String, sqlstmt.DollarString:
			tokens = append(tokens, replayToken{kind: replayTokenQuoted, depth: depth})
		case sqlstmt.QuotedIdent:
			if tok.Flags&sqlstmt.Unterminated != 0 {
				return nil, false
			}
			// Brackets can also enclose PostgreSQL array expressions. Only
			// simple identifiers are unambiguous enough for automatic replay.
			if text[0] == '[' && strings.ContainsAny(text[1:len(text)-1], "('`\"/[\\") {
				return nil, false
			}
			if text[0] != '[' && tok.Flags&sqlstmt.Ambiguous != 0 {
				return nil, false
			}
			tokens = append(tokens, replayToken{kind: replayTokenQuoted, depth: depth})
		case sqlstmt.Semicolon:
			tokens = append(tokens, replayToken{kind: replayTokenSemicolon, depth: depth})
		case sqlstmt.Word:
			tokens = append(tokens, replayToken{text: strings.ToUpper(text), kind: replayTokenWord, depth: depth})
		default:
			// Everything else is punctuation, one character at a time, so that
			// whitespace and comments cannot split or hide a pair such as := .
			for i := 0; i < len(text); i++ {
				switch c := text[i]; c {
				case '[':
					// An unclosed bracket cannot be classified.
					return nil, false
				case '(':
					tokens = append(tokens, replayToken{text: "(", kind: replayTokenPunctuation, depth: depth})
					depth++
				case ')':
					if depth == 0 {
						return nil, false
					}
					depth--
					tokens = append(tokens, replayToken{text: ")", kind: replayTokenPunctuation, depth: depth})
				default:
					tokens = append(tokens, replayToken{text: string(c), kind: replayTokenPunctuation, depth: depth})
				}
			}
		}
	}

	return tokens, depth == 0
}
