// Package sqlstmt finds the SQL statement around a cursor position and the
// tables that a SELECT names.
package sqlstmt

// Bounds returns the byte range [start, end) of the statement that contains
// cursor. Statements are separated by semicolons that are not inside a string,
// a quoted identifier or a comment. The separator belongs to the statement
// before it. A cursor outside the text is clamped.
func Bounds(text string, cursor int) (start, end int) {
	cursor = min(max(cursor, 0), len(text))
	end = len(text)

	stmtStart := 0
	for i := 0; i < len(text); {
		switch c := text[i]; {
		case c == '\'' || c == '"' || c == '`':
			i = skipQuoted(text, i, c)
		case c == '-' && i+1 < len(text) && text[i+1] == '-':
			i = skipLine(text, i)
		case c == '/' && i+1 < len(text) && text[i+1] == '*':
			i = skipBlock(text, i)
		case c == ';':
			i++
			// A cursor right behind the semicolon still belongs to the
			// statement that was just typed; it is already complete.
			if cursor <= i {
				return stmtStart, i
			}
			stmtStart = i
		default:
			i++
		}
	}
	return stmtStart, end
}

// Text returns the statement around cursor and the cursor position inside it.
func Text(text string, cursor int) (stmt string, pos int) {
	start, end := Bounds(text, cursor)
	cursor = min(max(cursor, start), end)
	return text[start:end], cursor - start
}

func skipQuoted(text string, i int, quote byte) int {
	i++
	for i < len(text) {
		if text[i] == quote {
			// A doubled quote is an escaped quote.
			if i+1 < len(text) && text[i+1] == quote {
				i += 2
				continue
			}
			return i + 1
		}
		if text[i] == '\\' && quote == '\'' {
			i++
		}
		i++
	}
	return len(text)
}

func skipLine(text string, i int) int {
	for i < len(text) && text[i] != '\n' {
		i++
	}
	return i
}

func skipBlock(text string, i int) int {
	i += 2
	for i+1 < len(text) {
		if text[i] == '*' && text[i+1] == '/' {
			return i + 2
		}
		i++
	}
	return len(text)
}
