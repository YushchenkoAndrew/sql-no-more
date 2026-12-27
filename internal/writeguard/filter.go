package writeguard

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// CheckFilter says whether the text of the filter box is one condition and
// nothing more, so that it can be written into the statements that read a
// table: the page, the count, the export, the profile. It may begin with WHERE,
// and may be followed by ORDER BY or LIMIT.
//
// The text is read as tokens of the dialect, so a ; or a word inside a string
// or a quoted name is only text. It is refused when it has a second statement or
// a comment, when its parentheses or quotes do not close, when it joins another
// query to this one, when it holds a statement that changes data, or calls a
// function that does.
func CheckFilter(d sqlstmt.Dialect, filter string) error {
	tokens := sqlstmt.Scan(d, filter)
	depth := 0
	previous := ""
	semicolonInText, quoteAfterBackslash := strings.Contains(filter, ";"), false

	for i, t := range tokens {
		raw := t.Text(filter)

		switch {
		case t.Kind == sqlstmt.Semicolon:
			return errors.New("a filter is one condition: ; is not allowed")
		case t.Kind == sqlstmt.LineComment || t.Kind == sqlstmt.BlockComment:
			return errors.New("comments are not allowed in a filter")
		case t.Flags&sqlstmt.Unterminated != 0:
			return errors.New("a quote or a name is not closed")
		case t.Flags&sqlstmt.Ambiguous != 0 && t.Kind != sqlstmt.QuotedIdent:
			return fmt.Errorf("%q may be read in more than one way", raw)
		case t.Trivia():
			continue
		case oddBackslashBeforeQuote(raw):
			quoteAfterBackslash = true
		}

		word := ""

		switch t.Kind {
		case sqlstmt.Word:
			word = strings.ToUpper(raw)
		case sqlstmt.Punct:
			switch raw {
			case "(":
				depth++
			case ")":
				depth--
				if depth < 0 {
					return errors.New("a ) has no ( before it")
				}
			}
		}

		if word != "" && previous != "." {
			next := ""
			if i+1 < len(tokens) {
				next = tokens[i+1].Text(filter)
			}

			if err := filterWord(d, word, depth, next); err != nil {
				return err
			}
		}

		previous = raw
	}

	if depth != 0 {
		return errors.New("a ( is not closed")
	}

	// A server that reads \' as a quote in the text (PostgreSQL with
	// standard_conforming_strings off, MySQL with another sql_mode) would end
	// the string elsewhere, and a ; inside it would become a separator.
	if semicolonInText && quoteAfterBackslash {
		return errors.New(`a filter cannot hold both \' and ;`)
	}

	if name := SideEffectCall(filter, tokens); name != "" {
		return fmt.Errorf("%s() changes the server or its data, and is not allowed in a filter", name)
	}

	return nil
}

func filterWord(d sqlstmt.Dialect, word string, depth int, next string) error {
	switch word {
	case "UNION", "INTERSECT", "EXCEPT", "SELECT", "INTO":
		if depth == 0 {
			return fmt.Errorf("%s is not allowed in a filter outside parentheses", word)
		}
	case "UPDATE", "DELETE", "DROP", "ALTER", "CREATE", "TRUNCATE", "GRANT", "REVOKE":
		return fmt.Errorf("%s is not allowed in a filter; quote it if it is a column", word)
	case "INSERT":
		// INSERT() is a string function of MySQL.
		if next != "(" || d != sqlstmt.MySQL {
			return fmt.Errorf("%s is not allowed in a filter; quote it if it is a column", word)
		}
	}

	// SQL Server needs no ; between statements.
	if d == sqlstmt.SQLServer && (sqlServerWriteWords[word] || sqlServerStatementWords[word]) {
		return fmt.Errorf("%s is not allowed in a filter; write [%s] if it is a column", word, strings.ToLower(word))
	}

	return nil
}

var sqlServerStatementWords = map[string]bool{
	"DECLARE": true, "SET": true, "USE": true, "BEGIN": true, "COMMIT": true,
	"ROLLBACK": true, "SAVE": true, "WAITFOR": true, "PRINT": true, "RAISERROR": true,
	"THROW": true, "IF": true, "WHILE": true, "GOTO": true, "RETURN": true,
}

// oddBackslashBeforeQuote says that a quoted text holds its own quote with an
// odd number of backslashes in front of it.
func oddBackslashBeforeQuote(literal string) bool {
	if len(literal) < 3 || (literal[0] != '\'' && literal[0] != '"') {
		return false
	}

	backslashes := 0

	for i := 1; i < len(literal); i++ {
		if literal[i] == '\\' {
			backslashes++

			continue
		}

		if literal[i] == literal[0] && backslashes%2 == 1 {
			return true
		}

		backslashes = 0
	}

	return false
}
