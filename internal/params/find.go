// Package params finds the parameters of a SQL statement (the $1, ?, :name and
// @name that stand for a value), turns the values a person typed into typed
// arguments, and rewrites the statement into the placeholders of the driver, so
// that the values travel as arguments of the query and are never written into
// the SQL text.
//
// It reads the statement with the scanner of internal/sqlstmt, so a ? in a
// string, a $1 in a comment or in a dollar-quoted body, and a :name in a
// quoted name are not parameters. It has no dependency on the terminal or on the
// database drivers.
package params

import (
	"strconv"
	"strings"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// A Param is a parameter of a statement: one value, which may be used in more than
// one place.
type Param struct {
	// Key is what makes two uses the same parameter: "$1", "?2", ":id", "@id".
	// A ? with no number is numbered as the database numbers it (one more than the
	// largest number so far), so its key is "?1", "?2" and so on.
	Key string
	// Label is what the person is shown. It is the key, except that a bare ? says
	// so: "?1".
	Label string
	// Uses is how many times the statement uses it.
	Uses int
}

// A Use is a place in the statement where a parameter stands.
type Use struct {
	Start, End int
	Key        string
}

// Found is what Find saw in a statement.
type Found struct {
	// Params are the distinct parameters in the order they first appear.
	Params []Param
	// Uses are all the places, in the order of the text.
	Uses []Use
}

// Empty reports whether the statement takes no parameters.
func (f Found) Empty() bool { return len(f.Params) == 0 }

// Find reads the parameters of one statement in the way the dialect writes them:
//
//	PostgreSQL   $1 $2          (a ? is an operator there, a :x is a slice)
//	MySQL        ? :name
//	SQLite       ? ?1 :name @name $name
//	SQL Server   @name          (not @@global, not a variable that DECLARE makes)
//	ClickHouse   ? :name
//
// A dialect it does not know has no parameters. A statement that defines
// something (CREATE, ALTER, DROP, TRUNCATE, GRANT, REVOKE, COMMENT, RENAME),
// that calls a procedure (EXEC, EXECUTE, CALL) or that declares variables has
// none either: a database does not take a parameter there, and a @name in them
// is a name, not a value.
func Find(d sqlstmt.Dialect, sql string) Found {
	switch d {
	case sqlstmt.Postgres, sqlstmt.MySQL, sqlstmt.SQLite, sqlstmt.SQLServer, sqlstmt.ClickHouse:
	default:
		return Found{}
	}

	tokens := sqlstmt.Scan(d, sql)
	if d == sqlstmt.SQLServer && declaresVariables(sql, tokens) {
		return Found{}
	}

	var (
		found   Found
		index   = map[string]int{}
		highest int
	)

	use := func(start, end int, key, label string) {
		found.Uses = append(found.Uses, Use{Start: start, End: end, Key: key})
		if at, ok := index[key]; ok {
			found.Params[at].Uses++
			return
		}
		index[key] = len(found.Params)
		found.Params = append(found.Params, Param{Key: key, Label: label, Uses: 1})
	}

	// Each statement of the text is judged by its first word.
	var (
		first = true
		skip  bool
	)

	for i, tok := range tokens {
		text := tok.Text(sql)

		if tok.Kind == sqlstmt.Semicolon {
			first, skip = true, false
			continue
		}
		if first && !tok.Trivia() && !(tok.Kind == sqlstmt.Punct && text == "(") {
			first = false
			skip = definesOrCalls(d, tok, text)
		}
		if skip {
			continue
		}

		switch {
		case tok.Kind == sqlstmt.Param && tok.Flags&sqlstmt.Unterminated == 0:
			switch text[0] {
			case '$':
				if d == sqlstmt.Postgres {
					if n, ok := number(text[1:]); ok && n >= 1 {
						use(tok.Start, tok.End, text, text)
					}
				} else if d == sqlstmt.SQLite && len(text) > 1 {
					use(tok.Start, tok.End, text, text)
				}
			case '?':
				if d == sqlstmt.Postgres || d == sqlstmt.SQLServer {
					continue // PostgreSQL: the operators of jsonb (? ?| ?&); T-SQL has none
				}
				if len(text) == 1 {
					highest++
					key := "?" + strconv.Itoa(highest)
					use(tok.Start, tok.End, key, key)
					continue
				}
				if d != sqlstmt.SQLite {
					continue // ?1 is the numbering of SQLite only
				}
				if n, ok := number(text[1:]); ok && n >= 1 {
					if n > highest {
						highest = n
					}
					use(tok.Start, tok.End, text, text)
				}
			case ':':
				if d != sqlstmt.Postgres && d != sqlstmt.SQLServer && len(text) > 1 && !isNumber(text[1:]) && !isTypedBrace(sql, tokens, i) {
					use(tok.Start, tok.End, text, text)
				}
			}

		case tok.Kind == sqlstmt.Other && text == "@" && (d == sqlstmt.SQLServer || d == sqlstmt.SQLite):
			if i+1 >= len(tokens) {
				continue
			}
			word := tokens[i+1]
			if word.Kind != sqlstmt.Word || word.Start != tok.End {
				continue
			}
			if i > 0 && tokens[i-1].End == tok.Start {
				// @@name is a server variable; name@host is no parameter.
				switch tokens[i-1].Kind {
				case sqlstmt.Word, sqlstmt.Number, sqlstmt.Param, sqlstmt.Other:
					continue
				}
			}
			name := "@" + word.Text(sql)
			use(tok.Start, word.End, name, name)
		}
	}

	return found
}

// definesOrCalls tells the statements in which nothing is a parameter, by the
// word they start with: a database does not take a parameter in a statement that
// defines something, and a @name after EXEC is the name of an argument.
func definesOrCalls(d sqlstmt.Dialect, first sqlstmt.Token, text string) bool {
	if first.Kind != sqlstmt.Word {
		return false
	}

	switch strings.ToUpper(text) {
	case "CREATE", "ALTER", "DROP", "TRUNCATE", "GRANT", "REVOKE", "COMMENT", "RENAME":
		return true
	case "EXEC", "EXECUTE":
		return d == sqlstmt.SQLServer
	}

	return false
}

// declaresVariables tells a T-SQL text that has variables of its own (DECLARE
// @x, SET @x = ...): a @name there is a variable, and which ones are values to
// ask for cannot be told, so none is.
func declaresVariables(sql string, tokens []sqlstmt.Token) bool {
	for i, tok := range tokens {
		if tok.Kind != sqlstmt.Word {
			continue
		}
		switch strings.ToUpper(tok.Text(sql)) {
		case "DECLARE":
			return true
		case "SET":
			// SET @x = 1, but not SET NOCOUNT ON.
			for _, next := range tokens[i+1:] {
				if next.Trivia() {
					continue
				}
				if next.Kind == sqlstmt.Other && next.Text(sql) == "@" {
					return true
				}
				break
			}
		}
	}

	return false
}

// isTypedBrace tells the :Type of {name:Type}, the parameter that ClickHouse binds
// on the server: it is not a :name of this package.
func isTypedBrace(sql string, tokens []sqlstmt.Token, i int) bool {
	if i < 2 {
		return false
	}
	name, brace := tokens[i-1], tokens[i-2]

	return name.Kind == sqlstmt.Word && name.End == tokens[i].Start &&
		brace.Kind == sqlstmt.Other && brace.End == name.Start && brace.Text(sql) == "{"
}

func number(s string) (int, bool) {
	if s == "" || len(s) > 9 || !isNumber(s) {
		return 0, false
	}
	n, err := strconv.Atoi(s)

	return n, err == nil
}

func isNumber(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}

	return true
}
