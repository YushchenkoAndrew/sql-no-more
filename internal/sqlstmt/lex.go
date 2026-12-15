package sqlstmt

import "strings"

// Dialect says which SQL the text is written in. The dialects differ in how
// strings, comments and identifiers are written, and a scanner that guesses
// wrong cuts a statement in the wrong place or reads a comment as code.
//
// Generic is for text of which the dialect is not known. It reads the
// standard SQL that every dialect has in common, and it marks (Ambiguous) the
// tokens whose meaning depends on the dialect, so a caller that must be sure
// can refuse them.
type Dialect uint8

const (
	Generic Dialect = iota
	Postgres
	MySQL
	SQLite
	SQLServer
	ClickHouse
)

// DialectOf returns the dialect of a driver, by its provider name (the name
// that Driver.GetProvider returns). An unknown name is Generic.
func DialectOf(provider string) Dialect {
	switch provider {
	case "postgres":
		return Postgres
	case "mysql":
		return MySQL
	case "sqlite3":
		return SQLite
	case "sqlserver":
		return SQLServer
	case "clickhouse":
		return ClickHouse
	}

	return Generic
}

// String is the name of the dialect.
func (d Dialect) String() string {
	switch d {
	case Postgres:
		return "postgres"
	case MySQL:
		return "mysql"
	case SQLite:
		return "sqlite"
	case SQLServer:
		return "sqlserver"
	case ClickHouse:
		return "clickhouse"
	}

	return "generic"
}

// Kind is what a token is.
type Kind uint8

const (
	Space        Kind = iota // blanks and line breaks
	LineComment              // -- and (MySQL, ClickHouse) # up to the line break
	BlockComment             // /* ... */
	String                   // 'text', E'text', and a MySQL "text"
	QuotedIdent              // "name", `name`, [name]
	DollarString             // $tag$ ... $tag$ (PostgreSQL)
	Word                     // a keyword or an unquoted name
	Number                   // 12, 1.5, .5, 1e9
	Param                    // $1, ?, ?1, :name, $name (SQLite)
	Operator                 // = <> <= >= != || := + - * / % | & ^ ~ and the like
	Punct                    // ( ) , . [ ]
	Semicolon                // ;
	Other                    // anything else: @, #, :, {, } ...
)

// Flag marks tokens that need care.
type Flag uint8

const (
	// Unterminated: the token runs to the end of the text because its end is
	// missing (a string that is not closed, a comment that is not closed).
	Unterminated Flag = 1 << iota
	// Ambiguous: what the token is depends on the dialect or on the settings of
	// the server, and the dialect given did not settle it. Only Generic leaves
	// such tokens; a known dialect decides.
	Ambiguous
)

// Token is a piece of text. Start and End are byte offsets, End excluded. The
// tokens of a text cover it completely, without gaps.
type Token struct {
	Kind  Kind
	Flags Flag
	Start int
	End   int
}

// Trivia reports whether the token has no meaning for the statement: blanks
// and comments.
func (t Token) Trivia() bool {
	return t.Kind == Space || t.Kind == LineComment || t.Kind == BlockComment
}

// Text returns the text of the token.
func (t Token) Text(source string) string { return source[t.Start:t.End] }

// Is reports whether the token is the word (without regard to case).
func (t Token) Is(source, word string) bool {
	return t.Kind == Word && strings.EqualFold(source[t.Start:t.End], word)
}

// Scan splits text into tokens. It never fails: text that is not valid SQL
// still gives tokens, and a token that is not closed runs to the end and is
// flagged Unterminated.
func Scan(d Dialect, text string) []Token {
	sc := scanner{d: d, s: text}
	var tokens []Token
	for {
		tok, ok := sc.next()
		if !ok {
			return tokens
		}
		tokens = append(tokens, tok)
	}
}

type scanner struct {
	d Dialect
	s string
	i int
}

// next returns the next token.
func (sc *scanner) next() (Token, bool) {
	s := sc.s
	if sc.i >= len(s) {
		return Token{}, false
	}

	start := sc.i
	c := s[start]
	kind, flags, end := Other, Flag(0), start+1

	switch {
	case isSpaceByte(c):
		end = start + 1
		for end < len(s) && isSpaceByte(s[end]) {
			end++
		}
		kind = Space

	case c == '-' && at(s, start+1) == '-':
		// MySQL needs a blank after the two dashes; without it this is a minus
		// and a minus.
		blank := start+2 >= len(s) || isSpaceByte(s[start+2])
		switch {
		case blank || sc.d != MySQL:
			kind, end = LineComment, lineEnd(s, start)
			if !blank && sc.d == Generic {
				flags |= Ambiguous
			}
		default:
			kind, end = Operator, start+1
		}

	case c == '#':
		switch sc.d {
		case MySQL, ClickHouse:
			kind, end = LineComment, lineEnd(s, start)
		case Postgres:
			kind = Operator
		case Generic:
			// A comment in MySQL, an operator in PostgreSQL.
			kind, flags = Other, Ambiguous
		}

	case c == '/' && at(s, start+1) == '*':
		kind = BlockComment
		end, flags = sc.blockComment(start)

	case c == '\'':
		kind = String
		end, flags = sc.quoted(start, '\'', sc.d == MySQL || sc.d == ClickHouse)

	case c == '"':
		if sc.d == MySQL {
			// A string, unless the server runs in ANSI_QUOTES mode.
			kind = String
			end, flags = sc.quoted(start, '"', true)
		} else {
			kind = QuotedIdent
			end, flags = sc.quoted(start, '"', sc.d == ClickHouse)
		}

	case c == '`':
		kind = QuotedIdent
		end, flags = sc.quoted(start, '`', sc.d == ClickHouse)

	case c == '[':
		kind, end, flags = sc.bracket(start)

	case c == '$':
		kind, end, flags = sc.dollar(start)

	case c == '?':
		kind = Param
		end = start + 1
		for end < len(s) && isDigit(s[end]) {
			end++
		}

	case c == ':':
		kind, end = sc.colon(start)

	case isDigit(c) || (c == '.' && isDigit(at(s, start+1))):
		kind, end = Number, numberEnd(s, start)

	case isWordStart(c):
		end = start + 1
		for end < len(s) && isWordPart(s[end]) {
			end++
		}
		kind = Word

		// E'..' is a string in which the backslash escapes (PostgreSQL).
		if (sc.d == Postgres || sc.d == Generic) && end == start+1 && (c == 'e' || c == 'E') && at(s, end) == '\'' {
			kind = String
			var f Flag
			end, f = sc.quoted(end, '\'', true)
			flags |= f
		}

	case c == ';':
		kind = Semicolon

	case isPunct(c):
		kind = Punct

	case isOperatorByte(c):
		kind, end = Operator, operatorEnd(s, start)
	}

	sc.i = end

	return Token{Kind: kind, Flags: flags, Start: start, End: end}, true
}

// quoted finds the end of the text in quotes that starts at start. A doubled
// quote is a quote in the text. With backslash a backslash escapes the next
// character; Generic leaves that open (it differs between dialects) and flags
// a backslash it finds.
func (sc *scanner) quoted(start int, quote byte, backslash bool) (end int, flags Flag) {
	s := sc.s
	for i := start + 1; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\':
			// Where the backslash escapes it hides the next character. Generic
			// does not know whether it escapes, and says so.
			if sc.d == Generic {
				flags |= Ambiguous
			}
			if backslash {
				i++
			}
		case c == quote:
			if at(s, i+1) == quote {
				i++
				continue
			}

			return i + 1, flags
		}
	}

	return len(s), flags | Unterminated
}

// blockComment finds the end of the comment that starts at start. PostgreSQL
// and SQL Server nest these comments; the other dialects end them at the first
// star and slash.
func (sc *scanner) blockComment(start int) (end int, flags Flag) {
	s := sc.s

	// MySQL and MariaDB run the text of /*! ... */ and /*M! ... */ as SQL.
	if sc.d == MySQL || sc.d == Generic {
		rest := s[start+2:]
		if strings.HasPrefix(rest, "!") || strings.HasPrefix(rest, "M!") {
			flags |= Ambiguous
		}
	}

	nest := sc.d == Postgres || sc.d == SQLServer
	depth := 1

	for i := start + 2; i+1 < len(s); i++ {
		switch {
		case s[i] == '/' && s[i+1] == '*':
			if nest {
				depth++
				i++
			} else if sc.d == Generic {
				// Whether this opens a second comment depends on the dialect.
				flags |= Ambiguous
			}
		case s[i] == '*' && s[i+1] == '/':
			depth--
			if depth == 0 {
				return i + 2, flags
			}
			i++
		}
	}

	return len(s), flags | Unterminated
}

// bracket reads what starts with [. In SQL Server and SQLite it quotes a name
// ([a b]; ]] is a ]). In the other dialects it is punctuation (an array). In
// Generic it is a name only when it closes, and it is Ambiguous.
func (sc *scanner) bracket(start int) (kind Kind, end int, flags Flag) {
	s := sc.s

	switch sc.d {
	case SQLServer, SQLite:
	case Generic:
		flags = Ambiguous
	default:
		return Punct, start + 1, 0
	}

	for i := start + 1; i < len(s); i++ {
		if s[i] != ']' {
			continue
		}
		if at(s, i+1) == ']' {
			i++
			continue
		}

		return QuotedIdent, i + 1, flags
	}

	if sc.d == Generic {
		return Punct, start + 1, 0
	}

	return QuotedIdent, len(s), flags | Unterminated
}

// dollar reads what starts with $: a parameter ($1), a PostgreSQL dollar-quoted
// string ($$..$$, $tag$..$tag$), or a SQLite named parameter ($name).
func (sc *scanner) dollar(start int) (kind Kind, end int, flags Flag) {
	s := sc.s

	if isDigit(at(s, start+1)) {
		end = start + 1
		for end < len(s) && isDigit(s[end]) {
			end++
		}

		return Param, end, 0
	}

	if sc.d == Postgres || sc.d == Generic {
		// The tag is empty or a name that does not start with a digit.
		tagEnd := start + 1
		if isWordStart(at(s, tagEnd)) {
			for tagEnd < len(s) && isTagPart(s[tagEnd]) {
				tagEnd++
			}
		}

		if at(s, tagEnd) == '$' {
			tag := s[start : tagEnd+1]
			if closeAt := strings.Index(s[tagEnd+1:], tag); closeAt >= 0 {
				return DollarString, tagEnd + 1 + closeAt + len(tag), 0
			}

			return DollarString, len(s), Unterminated
		}
	}

	if sc.d == SQLite && isWordStart(at(s, start+1)) {
		end = start + 1
		for end < len(s) && isWordPart(s[end]) {
			end++
		}

		return Param, end, 0
	}

	return Other, start + 1, 0
}

// colon reads what starts with a colon: the cast ::, the assignment :=, or a
// named parameter. PostgreSQL has no named parameters (a colon is a slice
// there), the other dialects do.
func (sc *scanner) colon(start int) (Kind, int) {
	s := sc.s

	switch next := at(s, start+1); {
	case next == ':':
		return Other, start + 2
	case next == '=':
		return Operator, start + 2
	case sc.d != Postgres && (isWordStart(next) || isDigit(next)):
		end := start + 1
		for end < len(s) && isParamPart(s[end]) {
			end++
		}

		return Param, end
	}

	return Other, start + 1
}

func at(s string, i int) byte {
	if i < len(s) {
		return s[i]
	}

	return 0
}

func lineEnd(s string, i int) int {
	for i < len(s) && s[i] != '\n' {
		i++
	}

	return i
}

func numberEnd(s string, i int) int {
	if s[i] == '.' {
		i++
	}
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && isDigit(s[i]) {
			i++
		}
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		for i < len(s) && isDigit(s[i]) {
			i++
		}
	}

	return i
}

func operatorEnd(s string, i int) int {
	c, next := s[i], at(s, i+1)
	switch {
	case c == '<' && (next == '=' || next == '>'),
		c == '>' && next == '=',
		c == '!' && next == '=',
		c == '|' && next == '|':
		return i + 2
	}

	return i + 1
}

func isSpaceByte(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v' || c == 0
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// isWordStart: letters, the underscore and every byte of a multi-byte letter.
func isWordStart(c byte) bool {
	return c == '_' || c >= 0x80 || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// isWordPart also allows digits and the dollar sign, which PostgreSQL and MySQL
// accept inside names.
func isWordPart(c byte) bool { return isWordStart(c) || isDigit(c) || c == '$' }

// isTagPart: the tag of a dollar-quoted string has no dollar sign.
func isTagPart(c byte) bool { return isWordStart(c) || isDigit(c) }

func isParamPart(c byte) bool { return isWordStart(c) || isDigit(c) }

func isPunct(c byte) bool {
	switch c {
	case '(', ')', ',', '.', ']':
		return true
	}

	return false
}

func isOperatorByte(c byte) bool {
	switch c {
	case '=', '<', '>', '!', '+', '-', '*', '/', '%', '|', '&', '^', '~':
		return true
	}

	return false
}
