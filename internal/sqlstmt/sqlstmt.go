// Package sqlstmt reads SQL text: it splits it into tokens (Scan), finds the
// statement around a cursor position, splits a script into statements and
// finds the tables that a SELECT names. It depends on nothing but the standard
// library, so the editor, the drivers and the export can all use it.
//
// What counts as a string, a comment or a quoted name depends on the SQL
// dialect, and so does where a statement ends: a PostgreSQL function body
// between $$ marks holds semicolons, and the text 'C:\' is closed in
// PostgreSQL and not in MySQL. Every function therefore takes the Dialect of
// the text.
package sqlstmt

// Bounds returns the byte range [start, end) of the statement that contains
// cursor. Statements are separated by semicolons that are not inside a string,
// a quoted identifier or a comment. The separator belongs to the statement
// before it. A cursor outside the text is clamped.
func Bounds(d Dialect, text string, cursor int) (start, end int) {
	cursor = min(max(cursor, 0), len(text))

	sc := scanner{d: d, s: text}
	stmtStart := 0

	for {
		tok, ok := sc.next()
		if !ok {
			return stmtStart, len(text)
		}

		if tok.Kind != Semicolon {
			continue
		}

		// A cursor right behind the semicolon still belongs to the statement
		// that was just typed; it is already complete.
		if cursor <= tok.End {
			return stmtStart, tok.End
		}

		stmtStart = tok.End
	}
}

// Text returns the statement around cursor and the cursor position inside it.
func Text(d Dialect, text string, cursor int) (stmt string, pos int) {
	start, end := Bounds(d, text, cursor)
	cursor = min(max(cursor, start), end)

	return text[start:end], cursor - start
}

// Statement is one statement of a script.
type Statement struct {
	// Start and End are the byte range of the statement in the script. It
	// includes the semicolon that ends it, and the blanks and comments in front
	// of it.
	Start, End int
	// Tokens are the tokens that mean something: no blanks, no comments and no
	// semicolon. A statement always has at least one.
	Tokens []Token
}

// Split cuts a script into its statements. Empty statements (only blanks,
// comments and semicolons) are left out. The statements together hold every
// token of the script, so nothing is dropped that could run.
func Split(d Dialect, text string) []Statement {
	var (
		statements []Statement
		current    Statement
	)

	flush := func(end int) {
		if len(current.Tokens) > 0 {
			current.End = end
			statements = append(statements, current)
		}
		current = Statement{Start: end}
	}

	sc := scanner{d: d, s: text}
	for {
		tok, ok := sc.next()
		if !ok {
			break
		}

		switch {
		case tok.Kind == Semicolon:
			flush(tok.End)
		case tok.Trivia():
		default:
			current.Tokens = append(current.Tokens, tok)
		}
	}

	flush(len(text))

	return statements
}
