package components

import (
	"testing"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

func tokenTypes(dialect sqlstmt.Dialect, input string) []SQLTokenType {
	var types []SQLTokenType
	for _, token := range tokenizeIn(dialect, input) {
		if token.Type != TokenWhitespace {
			types = append(types, token.Type)
		}
	}

	return types
}

func sameTypes(a, b []SQLTokenType) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}

	return true
}

func TestTokenOffsetsAreBytes(t *testing.T) {
	// The offsets index the text itself, also after text that is not ASCII.
	input := "SELECT 'é;ü' AS \"ñ\", ö FROM t"
	for _, token := range tokenizeIn(sqlstmt.Postgres, input) {
		if !utf8.ValidString(input[token.Start:token.End]) {
			t.Fatalf("token %+v cuts a character: %q", token, input[token.Start:token.End])
		}
	}

	aliases := resolveAliasesIn(sqlstmt.Postgres, "SELECT 'é' AS x, ü FROM users u WHERE u.id = 1", 46)
	if aliases["u"] != "users" {
		t.Errorf("alias after non-ASCII text not found: %v", aliases)
	}
}

func TestHighlightStylesAreOnePerRune(t *testing.T) {
	input := "SELECT 'é' -- ü\nFROM t"
	styles := tokenizeSQL(sqlstmt.Generic, input, tcell.ColorWhite, tcell.ColorBlack)
	if len(styles) != utf8.RuneCountInString(input) {
		t.Fatalf("got %d styles for %d runes", len(styles), utf8.RuneCountInString(input))
	}
}

func TestLexerFollowsTheDialect(t *testing.T) {
	tests := []struct {
		name    string
		dialect sqlstmt.Dialect
		input   string
		want    []SQLTokenType
	}{
		{"dollar quoted body is one string in postgres", sqlstmt.Postgres, "SELECT $$a; b$$", []SQLTokenType{TokenKeyword, TokenString}},
		{"backslash does not escape in postgres", sqlstmt.Postgres, `SELECT 'C:\' FROM t`, []SQLTokenType{TokenKeyword, TokenString, TokenKeyword, TokenIdentifier}},
		{"backslash escapes in mysql", sqlstmt.MySQL, `SELECT 'a\'b' FROM t`, []SQLTokenType{TokenKeyword, TokenString, TokenKeyword, TokenIdentifier}},
		{"hash starts a comment in mysql", sqlstmt.MySQL, "SELECT 1 # x", []SQLTokenType{TokenKeyword, TokenNumber, TokenComment}},
		{"bracket name in sql server", sqlstmt.SQLServer, "SELECT [a b] FROM t", []SQLTokenType{TokenKeyword, TokenIdentifier, TokenKeyword, TokenIdentifier}},
		{"parameters", sqlstmt.Postgres, "WHERE a = $1", []SQLTokenType{TokenKeyword, TokenIdentifier, TokenOperator, TokenParameter}},
		{"question mark parameter", sqlstmt.MySQL, "WHERE a = ?", []SQLTokenType{TokenKeyword, TokenIdentifier, TokenOperator, TokenParameter}},
		{"function call", sqlstmt.Generic, "count(*)", []SQLTokenType{TokenFunction, TokenPunctuation, TokenOperator, TokenPunctuation}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tokenTypes(tt.dialect, tt.input); !sameTypes(got, tt.want) {
				t.Errorf("tokens of %q = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}
