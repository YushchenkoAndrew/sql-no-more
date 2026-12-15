package components

import (
	"strings"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

// SQLTokenType classifies a span of SQL text for syntax highlighting.
type SQLTokenType int

const (
	TokenWhitespace SQLTokenType = iota
	TokenKeyword
	TokenString
	TokenNumber
	TokenComment
	TokenFunction
	TokenOperator
	TokenIdentifier
	TokenPunctuation
	TokenParameter // $1, ?
	TokenTypeDef   // INT, VARCHAR, TEXT, etc.
	TokenBoolean   // TRUE, FALSE, NULL
)

// SQLToken represents a single token in SQL source.
type SQLToken struct {
	Type  SQLTokenType
	Start int // byte offset in the input (inclusive)
	End   int // byte offset in the input (exclusive)
}

// tokenizeSQL tokenizes a SQL string and returns color styles for each rune.
// It returns a slice parallel to the runes of the input mapping each to a
// tcell.Style. The dialect decides what a string, a comment or a name is.
func tokenizeSQL(dialect sqlstmt.Dialect, input string, defaultFg, defaultBg tcell.Color) []tcell.Style {
	if input == "" {
		return nil
	}

	tokens := tokenizeIn(dialect, input)
	styles := make([]tcell.Style, utf8.RuneCountInString(input))

	// Default style
	defStyle := tcell.StyleDefault.Foreground(defaultFg).Background(defaultBg)

	// Pre-fill with defaults
	for i := range styles {
		styles[i] = defStyle
	}

	// The tokens are in order, so the position in runes is counted on the way.
	runePos, bytePos := 0, 0
	for _, tok := range tokens {
		runePos += utf8.RuneCountInString(input[bytePos:tok.Start])
		length := utf8.RuneCountInString(input[tok.Start:tok.End])
		bytePos = tok.End

		fg := colorForToken(tok.Type)
		if fg == tcell.ColorDefault {
			fg = defaultFg
		}
		style := tcell.StyleDefault.Foreground(fg).Background(defaultBg)

		for i := runePos; i < runePos+length && i < len(styles); i++ {
			styles[i] = style
		}
		runePos += length
	}

	return styles
}

// tokenize splits SQL of which the dialect is not known into tokens.
func tokenize(input string) []SQLToken {
	return tokenizeIn(sqlstmt.Generic, input)
}

// tokenizeIn splits SQL input into tokens, on top of the scanner that the
// statement splitter and the export check use as well, so that all of them
// agree on where a string or a comment ends. Text that is no token of its own
// (a lone colon, an @) is left out.
func tokenizeIn(dialect sqlstmt.Dialect, input string) []SQLToken {
	scanned := sqlstmt.Scan(dialect, input)
	tokens := make([]SQLToken, 0, len(scanned))

	for _, tok := range scanned {
		var kind SQLTokenType

		switch tok.Kind {
		case sqlstmt.Space:
			kind = TokenWhitespace
		case sqlstmt.LineComment, sqlstmt.BlockComment:
			kind = TokenComment
		case sqlstmt.String, sqlstmt.DollarString:
			kind = TokenString
		case sqlstmt.QuotedIdent:
			kind = TokenIdentifier
		case sqlstmt.Number:
			kind = TokenNumber
		case sqlstmt.Param:
			kind = TokenParameter
		case sqlstmt.Operator:
			kind = TokenOperator
		case sqlstmt.Punct, sqlstmt.Semicolon:
			kind = TokenPunctuation
		case sqlstmt.Word:
			kind = classifyWord(input, tok)
		default:
			continue
		}

		tokens = append(tokens, SQLToken{Type: kind, Start: tok.Start, End: tok.End})
	}

	return tokens
}

// classifyWord tells a keyword, a type, a boolean, a function call and a plain
// name apart.
func classifyWord(input string, tok sqlstmt.Token) SQLTokenType {
	upper := strings.ToUpper(input[tok.Start:tok.End])

	switch {
	case isKeyword(upper):
		return TokenKeyword
	case isType(upper):
		return TokenTypeDef
	case isBoolean(upper):
		return TokenBoolean
	case tok.End < len(input) && input[tok.End] == '(':
		// A name followed by a parenthesis is a function call.
		return TokenFunction
	}

	return TokenIdentifier
}

// --- Color mapping ---

func colorForToken(t SQLTokenType) tcell.Color {
	switch t {
	case TokenKeyword:
		return app.Styles.SQLKeywordColor
	case TokenString:
		return app.Styles.SQLStringColor
	case TokenNumber:
		return app.Styles.SQLNumberColor
	case TokenComment:
		return app.Styles.SQLCommentColor
	case TokenFunction:
		return app.Styles.SQLFunctionColor
	case TokenOperator:
		return app.Styles.SQLOperatorColor
	case TokenTypeDef:
		return app.Styles.SQLTypeColor
	case TokenBoolean:
		return app.Styles.SQLBooleanColor
	case TokenParameter:
		return app.Styles.SQLParameterColor
	case TokenIdentifier:
		return tcell.ColorDefault
	case TokenPunctuation:
		return tcell.ColorDefault
	default:
		return tcell.ColorDefault
	}
}

// --- Keyword sets ---

var sqlKeywords = map[string]bool{
	"SELECT":      true,
	"FROM":        true,
	"WHERE":       true,
	"AND":         true,
	"OR":          true,
	"NOT":         true,
	"IN":          true,
	"IS":          true,
	"NULL":        true,
	"LIKE":        true,
	"BETWEEN":     true,
	"EXISTS":      true,
	"AS":          true,
	"ON":          true,
	"JOIN":        true,
	"INNER":       true,
	"LEFT":        true,
	"RIGHT":       true,
	"OUTER":       true,
	"CROSS":       true,
	"FULL":        true,
	"NATURAL":     true,
	"USING":       true,
	"INSERT":      true,
	"INTO":        true,
	"VALUES":      true,
	"UPDATE":      true,
	"SET":         true,
	"DELETE":      true,
	"CREATE":      true,
	"TABLE":       true,
	"INDEX":       true,
	"VIEW":        true,
	"PROCEDURE":   true,
	"FUNCTION":    true,
	"TRIGGER":     true,
	"ALTER":       true,
	"DROP":        true,
	"ADD":         true,
	"COLUMN":      true,
	"CONSTRAINT":  true,
	"PRIMARY":     true,
	"KEY":         true,
	"FOREIGN":     true,
	"UNIQUE":      true,
	"CHECK":       true,
	"DEFAULT":     true,
	"REFERENCES":  true,
	"CASCADE":     true,
	"ORDER":       true,
	"BY":          true,
	"ASC":         true,
	"DESC":        true,
	"GROUP":       true,
	"HAVING":      true,
	"LIMIT":       true,
	"OFFSET":      true,
	"UNION":       true,
	"ALL":         true,
	"INTERSECT":   true,
	"EXCEPT":      true,
	"DISTINCT":    true,
	"TOP":         true,
	"FETCH":       true,
	"NEXT":        true,
	"ROWS":        true,
	"ONLY":        true,
	"WITH":        true,
	"RECURSIVE":   true,
	"CASE":        true,
	"WHEN":        true,
	"THEN":        true,
	"ELSE":        true,
	"END":         true,
	"BEGIN":       true,
	"COMMIT":      true,
	"ROLLBACK":    true,
	"TRANSACTION": true,
	"SAVEPOINT":   true,
	"RELEASE":     true,
	"EXPLAIN":     true,
	"ANALYZE":     true,
	"DESCRIBE":    true,
	"SHOW":        true,
	"USE":         true,
	"GRANT":       true,
	"REVOKE":      true,
	"TRUNCATE":    true,
	"REPLACE":     true,
	"CALL":        true,
	"IF":          true,
	"ELSEIF":      true,
	"WHILE":       true,
	"LOOP":        true,
	"DECLARE":     true,
	"RETURN":      true,
	"DO":          true,
	"FOR":         true,
	"EACH":        true,
	"ROW":         true,
	"SCHEMA":      true,
	"DATABASE":    true,
	"TEMPORARY":   true,
	"TEMP":        true,
	"IFNULL":      true,
	"COALESCE":    true,
	"CAST":        true,
	"CONVERT":     true,
	"ANY":         true,
	"SOME":        true,
	"EXEC":        true,
	"EXECUTE":     true,
}

func isKeyword(upper string) bool {
	return sqlKeywords[upper]
}

var sqlTypes = map[string]bool{
	"INT":              true,
	"INTEGER":          true,
	"SMALLINT":         true,
	"BIGINT":           true,
	"TINYINT":          true,
	"MEDIUMINT":        true,
	"REAL":             true,
	"FLOAT":            true,
	"DOUBLE":           true,
	"DECIMAL":          true,
	"NUMERIC":          true,
	"CHAR":             true,
	"VARCHAR":          true,
	"TEXT":             true,
	"TINYTEXT":         true,
	"MEDIUMTEXT":       true,
	"LONGTEXT":         true,
	"BLOB":             true,
	"TINYBLOB":         true,
	"MEDIUMBLOB":       true,
	"LONGBLOB":         true,
	"BINARY":           true,
	"VARBINARY":        true,
	"BOOLEAN":          true,
	"BOOL":             true,
	"DATE":             true,
	"DATETIME":         true,
	"TIMESTAMP":        true,
	"TIME":             true,
	"YEAR":             true,
	"ENUM":             true,
	"SET":              true,
	"JSON":             true,
	"SERIAL":           true,
	"UUID":             true,
	"GEOMETRY":         true,
	"POINT":            true,
	"LINESTRING":       true,
	"POLYGON":          true,
	"INTERVAL":         true,
	"BYTEA":            true,
	"VARYING":          true,
	"CHARACTER":        true,
	"NVARCHAR":         true,
	"NCHAR":            true,
	"NTEXT":            true,
	"MONEY":            true,
	"SMALLMONEY":       true,
	"UNIQUEIDENTIFIER": true,
	"IMAGE":            true,
	"XML":              true,
	"CLOB":             true,
	"RAW":              true,
	"NUMBER":           true,
	"PLS_INTEGER":      true,
}

func isType(upper string) bool {
	return sqlTypes[upper]
}

var sqlBooleans = map[string]bool{
	"TRUE":    true,
	"FALSE":   true,
	"NULL":    true,
	"UNKNOWN": true,
}

func isBoolean(upper string) bool {
	return sqlBooleans[upper]
}

// visibleLen returns the display width of s, counting tabs as tabWidth spaces.
func visibleLen(s string, tabWidth int) int {
	w := 0
	for _, ch := range s {
		if ch == '\t' {
			w += tabWidth - (w % tabWidth)
		} else {
			w += runeWidth(ch)
		}
	}
	return w
}

func runeWidth(r rune) int {
	if r == '\t' || r == '\n' || r == '\r' {
		return 0
	}
	if r < 128 {
		return 1
	}
	// Simplified: treat all non-ASCII as width 2 (CJK etc.) or 1
	// For SQL purposes, this is almost always 1
	return 1
}
