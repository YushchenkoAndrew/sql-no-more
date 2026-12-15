package sqlstmt

import "strings"

// QuoteString writes text as a string literal of the dialect: in single
// quotes, with the quote doubled. MySQL and ClickHouse also read a backslash as
// an escape (the text a\ would otherwise close its own string or eat the
// quote), so there the backslash is doubled as well. Generic cannot know and
// uses the form that is safe in every dialect: it doubles both.
//
// A NUL character cannot be part of a literal in most servers; it is dropped
// rather than sent, and the caller sees a shorter text, not a broken statement.
func QuoteString(d Dialect, text string) string {
	var b strings.Builder
	b.Grow(len(text) + 2)
	b.WriteByte('\'')

	backslash := d == MySQL || d == ClickHouse || d == Generic

	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == 0:
		case c == '\'':
			b.WriteString("''")
		case c == '\\' && backslash:
			b.WriteString(`\\`)
		default:
			b.WriteByte(c)
		}
	}

	b.WriteByte('\'')

	return b.String()
}

// StringLiteral is QuoteString for a value that is compared with, or put in, a
// column of text. SQL Server reads a plain literal in the code page of the
// database, which loses the characters outside it, unless the literal is
// national (N'...'), so there it is.
func StringLiteral(d Dialect, text string) string {
	if d == SQLServer {
		return "N" + QuoteString(d, text)
	}

	return QuoteString(d, text)
}

// QuoteIdent writes a name as a quoted identifier of the dialect: `name` in
// MySQL and ClickHouse, [name] in SQL Server, "name" in the others, the closing
// quote doubled in each. ClickHouse reads escape sequences in an identifier as
// in a string, so there the backslash is doubled too (MySQL does not, and
// doubling it would change the name).
func QuoteIdent(d Dialect, name string) string {
	switch d {
	case MySQL:
		return "`" + strings.ReplaceAll(name, "`", "``") + "`"
	case ClickHouse:
		return "`" + strings.ReplaceAll(strings.ReplaceAll(name, `\`, `\\`), "`", "``") + "`"
	case SQLServer:
		return "[" + strings.ReplaceAll(name, "]", "]]") + "]"
	}

	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
