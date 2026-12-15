package sqlstmt

import (
	"strings"
	"testing"
	"unicode/utf8"
)

var kindNames = map[Kind]string{
	Space: "space", LineComment: "line", BlockComment: "block", String: "string", QuotedIdent: "ident", DollarString: "dollar",
	Word: "word", Number: "number", Param: "param", Operator: "op", Punct: "punct", Semicolon: "semi", Other: "other",
}

// kinds writes the tokens of text as "kind:text" without the blanks.
func kinds(d Dialect, text string) []string {
	var out []string
	for _, tok := range Scan(d, text) {
		if tok.Kind == Space {
			continue
		}
		out = append(out, kindNames[tok.Kind]+":"+tok.Text(text))
	}

	return out
}

func statementTexts(d Dialect, text string) []string {
	var out []string
	for _, stmt := range Split(d, text) {
		out = append(out, strings.TrimSpace(text[stmt.Start:stmt.End]))
	}

	return out
}

func TestScanCoversTheTextWithoutGaps(t *testing.T) {
	texts := []string{
		"", "SELECT 1", "a; b;; 'c;d'; e", "SELECT $$a;b$$; SELECT 2", "/* a /* b */ c */ x",
		"SELECT [a;b], `c;d`, \"e;f\"", "SELECT 'it''s', E'a\\'b;' -- x\n;", "héllo wörld ✓ ; ü",
		"'unterminated", "/* unterminated", "$tag$ unterminated", "[unterminated", "SELECT :a, ?1, $2, ::int, :=",
	}
	for _, d := range []Dialect{Generic, Postgres, MySQL, SQLite, SQLServer, ClickHouse} {
		for _, text := range texts {
			end := 0
			for _, tok := range Scan(d, text) {
				if tok.Start != end || tok.End <= tok.Start {
					t.Fatalf("%s %q: token %+v does not follow %d", d, text, tok, end)
				}
				end = tok.End
			}
			if end != len(text) {
				t.Fatalf("%s %q: tokens end at %d of %d", d, text, end, len(text))
			}
		}
	}
}

func TestScanNeverCutsInsideARune(t *testing.T) {
	text := "SELECT 'é;ü' AS \"ñ;\"; -- ✓\nSELECT [ä;] /* ö */"
	for _, d := range []Dialect{Generic, Postgres, MySQL, SQLite, SQLServer, ClickHouse} {
		for _, tok := range Scan(d, text) {
			if !utf8.ValidString(text[tok.Start:tok.End]) {
				t.Fatalf("%s: token %q is not whole runes", d, text[tok.Start:tok.End])
			}
		}
	}
}

func TestSplitPerDialect(t *testing.T) {
	tests := []struct {
		name    string
		dialect Dialect
		text    string
		want    []string
	}{
		{
			"postgres dollar quoted function body keeps its semicolons", Postgres,
			"CREATE FUNCTION f() RETURNS int AS $$ BEGIN RETURN 1; END; $$ LANGUAGE plpgsql; SELECT f();",
			[]string{"CREATE FUNCTION f() RETURNS int AS $$ BEGIN RETURN 1; END; $$ LANGUAGE plpgsql;", "SELECT f();"},
		},
		{
			"postgres tagged dollar quote", Postgres,
			"DO $body$ BEGIN PERFORM 1; END $body$; SELECT 2",
			[]string{"DO $body$ BEGIN PERFORM 1; END $body$;", "SELECT 2"},
		},
		{
			"a different tag does not close a dollar quote", Postgres,
			"SELECT $a$ x $b$ ; $a$; SELECT 2",
			[]string{"SELECT $a$ x $b$ ; $a$;", "SELECT 2"},
		},
		{
			"nested dollar quotes with other tags", Postgres,
			"SELECT $outer$ $$ ; $$ $outer$; SELECT 2",
			[]string{"SELECT $outer$ $$ ; $$ $outer$;", "SELECT 2"},
		},
		{
			"a parameter is no dollar quote", Postgres,
			"SELECT $1; SELECT $2",
			[]string{"SELECT $1;", "SELECT $2"},
		},
		{
			"a dollar sign inside a name is no dollar quote", Postgres,
			"SELECT a$b$ FROM t; SELECT 2",
			[]string{"SELECT a$b$ FROM t;", "SELECT 2"},
		},
		{
			"postgres: backslash does not escape in a plain string", Postgres,
			`SELECT 'C:\'; SELECT 2`,
			[]string{`SELECT 'C:\';`, "SELECT 2"},
		},
		{
			"postgres: backslash escapes in an E string", Postgres,
			`SELECT E'it\'s;'; SELECT 2`,
			[]string{`SELECT E'it\'s;';`, "SELECT 2"},
		},
		{
			"mysql: backslash escapes the quote", MySQL,
			`SELECT 'it\'s; still'; SELECT 2`,
			[]string{`SELECT 'it\'s; still';`, "SELECT 2"},
		},
		{
			"mysql: double quotes are strings with backslash escapes", MySQL,
			`SELECT "a\";b"; SELECT 2`,
			[]string{`SELECT "a\";b";`, "SELECT 2"},
		},
		{
			"mysql: hash comment", MySQL,
			"SELECT 1 # a; b\n; SELECT 2",
			[]string{"SELECT 1 # a; b\n;", "SELECT 2"},
		},
		{
			"postgres: hash is an operator", Postgres,
			"SELECT 1 # 2; SELECT 3",
			[]string{"SELECT 1 # 2;", "SELECT 3"},
		},
		{
			"mysql: dash dash without a blank is not a comment", MySQL,
			"SELECT 1--1; SELECT 2",
			[]string{"SELECT 1--1;", "SELECT 2"},
		},
		{
			"mysql: dash dash and a blank is a comment", MySQL,
			"SELECT 1 -- a; b\n; SELECT 2",
			[]string{"SELECT 1 -- a; b\n;", "SELECT 2"},
		},
		{
			"sqlserver: bracket names", SQLServer,
			"SELECT [a;b], [c]]d;e] FROM t; SELECT 2",
			[]string{"SELECT [a;b], [c]]d;e] FROM t;", "SELECT 2"},
		},
		{
			"sqlite: bracket names", SQLite,
			"SELECT [a;b] FROM t; SELECT 2",
			[]string{"SELECT [a;b] FROM t;", "SELECT 2"},
		},
		{
			"postgres: brackets are array syntax", Postgres,
			"SELECT a[1] FROM t; SELECT ARRAY[1,2]",
			[]string{"SELECT a[1] FROM t;", "SELECT ARRAY[1,2]"},
		},
		{
			"postgres: block comments nest", Postgres,
			"SELECT 1 /* a /* b; */ c; */; SELECT 2",
			[]string{"SELECT 1 /* a /* b; */ c; */;", "SELECT 2"},
		},
		{
			"mysql: block comments do not nest", MySQL,
			"SELECT 1 /* a /* b */; SELECT 2 */",
			[]string{"SELECT 1 /* a /* b */;", "SELECT 2 */"},
		},
		{
			"backtick names", MySQL,
			"SELECT `a;b`, `c``;d`; SELECT 2",
			[]string{"SELECT `a;b`, `c``;d`;", "SELECT 2"},
		},
		{
			"doubled quotes in every dialect", Generic,
			"SELECT 'it''s;'; SELECT \"a\"\";b\"; SELECT 3",
			[]string{"SELECT 'it''s;';", "SELECT \"a\"\";b\";", "SELECT 3"},
		},
		{
			"empty statements and comment-only statements are dropped", Generic,
			";; -- nothing\n; /* nor this */ ; SELECT 1;;",
			[]string{"SELECT 1;"},
		},
		{
			"text after the last semicolon", Generic,
			"SELECT 1; SELECT 2",
			[]string{"SELECT 1;", "SELECT 2"},
		},
		{
			"unterminated string swallows the rest", Generic,
			"SELECT 'a; SELECT 2",
			[]string{"SELECT 'a; SELECT 2"},
		},
		{
			"unterminated dollar quote swallows the rest", Postgres,
			"SELECT $$ a; SELECT 2",
			[]string{"SELECT $$ a; SELECT 2"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := statementTexts(tt.dialect, tt.text)
			if strings.Join(got, "\x00") != strings.Join(tt.want, "\x00") {
				t.Errorf("Split(%s, %q)\n got %q\nwant %q", tt.dialect, tt.text, got, tt.want)
			}
		})
	}
}

// The three inputs that the audit found cut in the wrong place (C1).
func TestBoundsAuditRegressions(t *testing.T) {
	function := "CREATE FUNCTION f() RETURNS int AS $$ BEGIN RETURN 1; END; $$ LANGUAGE plpgsql;"
	stmt, _ := Text(Postgres, function+" SELECT 2", len("CREATE FUNCTION f() RETURNS int AS $$ BEGIN RETURN 1"))
	if stmt != function {
		t.Errorf("cursor inside a $$ body: got %q, want the whole function", stmt)
	}

	script := `SELECT 'C:\'; SELECT 2; SELECT 3`
	stmt, _ = Text(Postgres, script, len(script)-2)
	if stmt != " SELECT 3" {
		t.Errorf("a string that ends in a backslash swallowed the next statements: got %q", stmt)
	}

	bracket := "SELECT [a;b] FROM t; SELECT 2"
	stmt, _ = Text(SQLServer, bracket, 10)
	if stmt != "SELECT [a;b] FROM t;" {
		t.Errorf("bracket name cut at the semicolon: got %q", stmt)
	}
}

func TestSplitStatementsCarryTheirTokens(t *testing.T) {
	text := "-- c\nSELECT 1; /* x */ UPDATE t SET a = 1 ;"
	stmts := Split(Generic, text)
	if len(stmts) != 2 {
		t.Fatalf("got %d statements, want 2", len(stmts))
	}
	if !stmts[0].Tokens[0].Is(text, "select") || !stmts[1].Tokens[0].Is(text, "UPDATE") {
		t.Errorf("first words are wrong: %q %q", stmts[0].Tokens[0].Text(text), stmts[1].Tokens[0].Text(text))
	}
	for _, stmt := range stmts {
		for _, tok := range stmt.Tokens {
			if tok.Trivia() || tok.Kind == Semicolon {
				t.Errorf("trivia or semicolon among the tokens: %+v", tok)
			}
		}
	}
}

func TestSplitRangesDoNotOverlapAndAreInOrder(t *testing.T) {
	text := "a; b;; $$c;d$$; 'e;f'; g"
	end := 0
	for _, stmt := range Split(Postgres, text) {
		if stmt.Start < end || stmt.End <= stmt.Start || stmt.End > len(text) {
			t.Fatalf("bad range %d..%d after %d", stmt.Start, stmt.End, end)
		}
		end = stmt.End
	}
}

func TestTokenKindsPerDialect(t *testing.T) {
	tests := []struct {
		dialect Dialect
		text    string
		want    string
	}{
		{Postgres, "$1", "param:$1"},
		{Postgres, "a[1:2]", "word:a punct:[ number:1 other:: number:2 punct:]"},
		{Postgres, "x::int", "word:x other:::  word:int"},
		{Postgres, "x := 1", "word:x op::= number:1"},
		{MySQL, "a = ? AND b = :name", "word:a op:= param:? word:AND word:b op:= param::name"},
		{SQLite, "?1 $name :n", "param:?1 param:$name param::n"},
		{SQLServer, "@p1 [a b]", "other:@ word:p1 ident:[a b]"},
		{Postgres, "E'a\\'b' 'c'", "string:E'a\\'b' string:'c'"},
		{Postgres, "ee'x'", "word:ee string:'x'"},
		{MySQL, "SELECT \"x\"", "word:SELECT string:\"x\""},
		{Postgres, "SELECT \"x\"", "word:SELECT ident:\"x\""},
		{Generic, "1.5e3 .5 7", "number:1.5e3 number:.5 number:7"},
		{Generic, "a<=b<>c||d", "word:a op:<= word:b op:<> word:c op:|| word:d"},
		{Generic, "f(a, b.c)", "word:f punct:( word:a punct:, word:b punct:. word:c punct:)"},
	}
	for _, tt := range tests {
		got := strings.Join(kinds(tt.dialect, tt.text), " ")
		want := strings.Join(strings.Fields(tt.want), " ")
		if got != want {
			t.Errorf("%s %q\n got %s\nwant %s", tt.dialect, tt.text, got, want)
		}
	}
}

func TestAmbiguityIsFlaggedOnlyInGeneric(t *testing.T) {
	ambiguous := func(d Dialect, text string) bool {
		for _, tok := range Scan(d, text) {
			if tok.Flags&Ambiguous != 0 {
				return true
			}
		}

		return false
	}

	cases := []struct {
		text string
	}{
		{`SELECT 'a\b'`},
		{"SELECT 1 # x"},
		{"SELECT 1 --x"},
		{"SELECT 1 /*! x */"},
		{"SELECT 1 /*M! x */"},
		{"SELECT 1 /* a /* b */ */"},
		{"SELECT [a]"},
		{`SELECT "a\b"`},
	}
	for _, c := range cases {
		if !ambiguous(Generic, c.text) {
			t.Errorf("Generic should flag %q", c.text)
		}
	}

	for _, d := range []Dialect{Postgres, SQLite, SQLServer, ClickHouse} {
		for _, text := range []string{`SELECT 'a\b'`, "SELECT 1 # x", "SELECT 1 --x", "SELECT 1 /* a /* b */ */"} {
			if ambiguous(d, text) {
				t.Errorf("%s should decide %q", d, text)
			}
		}
	}

	if !ambiguous(MySQL, "SELECT 1 /*! x */") {
		t.Error("an executable comment stays ambiguous in MySQL: its version decides")
	}
}

func TestUnterminatedFlag(t *testing.T) {
	for _, text := range []string{"'abc", "\"abc", "`abc", "/* abc", "$$ abc"} {
		toks := Scan(Postgres, text)
		last := toks[len(toks)-1]
		if last.Flags&Unterminated == 0 {
			t.Errorf("%q: last token %+v should be Unterminated", text, last)
		}
	}
	for _, text := range []string{"'abc'", "\"abc\"", "`abc`", "/* abc */", "$$ abc $$"} {
		for _, tok := range Scan(Postgres, text) {
			if tok.Flags&Unterminated != 0 {
				t.Errorf("%q: %+v should be closed", text, tok)
			}
		}
	}
}

func TestDialectOf(t *testing.T) {
	want := map[string]Dialect{
		"postgres": Postgres, "mysql": MySQL, "sqlite3": SQLite, "sqlserver": SQLServer, "clickhouse": ClickHouse, "": Generic, "oracle": Generic,
	}
	for provider, d := range want {
		if got := DialectOf(provider); got != d {
			t.Errorf("DialectOf(%q) = %v, want %v", provider, got, d)
		}
	}
}

// Whatever the text is, the scanner terminates, covers it and keeps ranges
// sorted: a cheap fuzz over the alphabet that makes trouble.
func TestScanSurvivesRandomText(t *testing.T) {
	alphabet := []string{"'", "\"", "`", "[", "]", "$", "$$", "$a$", "/*", "*/", "--", "#", ";", "\\", "\n", " ", "E", "x", "1", ":", "?", "é"}
	state := uint32(12345)
	rnd := func(n int) int {
		state = state*1664525 + 1013904223
		return int(state>>16) % n
	}

	for round := 0; round < 3000; round++ {
		var b strings.Builder
		for n := rnd(24); n > 0; n-- {
			b.WriteString(alphabet[rnd(len(alphabet))])
		}
		text := b.String()
		for _, d := range []Dialect{Generic, Postgres, MySQL, SQLite, SQLServer, ClickHouse} {
			end := 0
			for _, tok := range Scan(d, text) {
				if tok.Start != end || tok.End <= tok.Start {
					t.Fatalf("%s %q: bad token %+v after %d", d, text, tok, end)
				}
				end = tok.End
			}
			if end != len(text) {
				t.Fatalf("%s %q: covered %d of %d", d, text, end, len(text))
			}

			// Splitting is a partition of the significant tokens.
			count := 0
			for _, stmt := range Split(d, text) {
				count += len(stmt.Tokens)
			}
			significant := 0
			for _, tok := range Scan(d, text) {
				if !tok.Trivia() && tok.Kind != Semicolon {
					significant++
				}
			}
			if count != significant {
				t.Fatalf("%s %q: statements hold %d tokens, text has %d", d, text, count, significant)
			}
		}
	}
}

func BenchmarkBoundsLargeScript(b *testing.B) {
	script := strings.Repeat("SELECT a, b, 'it''s; fine' FROM t WHERE c = $1 /* note; */ ORDER BY a;\n", 14000) // about 1 MB
	b.SetBytes(int64(len(script)))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		Bounds(Postgres, script, len(script)/2)
	}
}

func BenchmarkSplitLargeScript(b *testing.B) {
	script := strings.Repeat("SELECT a, b, 'it''s; fine' FROM t WHERE c = $1 /* note; */ ORDER BY a;\n", 14000)
	b.SetBytes(int64(len(script)))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		Split(Postgres, script)
	}
}
