package vimedit

import "testing"

type editCase struct {
	name   string
	text   string
	keys   string
	want   string
	row    int
	col    int
	skipPo bool // do not assert the cursor
}

func runCases(t *testing.T, cases []editCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := check(t, tc.text, tc.keys, tc.want)
			if !tc.skipPo {
				wantCursor(t, e, tc.row, tc.col)
			}
		})
	}
}

func TestMotions(t *testing.T) {
	runCases(t, []editCase{
		{name: "w", text: "foo bar baz", keys: "w", want: "foo bar baz", col: 4},
		{name: "2w", text: "foo bar baz", keys: "2w", want: "foo bar baz", col: 8},
		{name: "w punctuation", text: "a.b", keys: "w", want: "a.b", col: 1},
		{name: "w next line", text: "foo\n  bar", keys: "w", want: "foo\n  bar", row: 1, col: 2},
		{name: "w stops at empty line", text: "foo\n\nbar", keys: "w", want: "foo\n\nbar", row: 1, col: 0},
		{name: "W skips punctuation", text: "a.b c", keys: "W", want: "a.b c", col: 4},
		{name: "b", text: "foo bar", keys: "$b", want: "foo bar", col: 4},
		{name: "b to previous line", text: "foo\nbar", keys: "jb", want: "foo\nbar", row: 0, col: 0},
		{name: "e", text: "foo bar", keys: "e", want: "foo bar", col: 2},
		{name: "ee", text: "foo bar", keys: "ee", want: "foo bar", col: 6},
		{name: "0 and $", text: "  foo  ", keys: "$0", want: "  foo  ", col: 0},
		{name: "caret", text: "   foo", keys: "$^", want: "   foo", col: 3},
		{name: "gg and G", text: "a\nb\nc", keys: "Ggg", want: "a\nb\nc", row: 0, col: 0},
		{name: "G", text: "a\nb\nc", keys: "G", want: "a\nb\nc", row: 2, col: 0},
		{name: "2G", text: "a\nb\nc", keys: "2G", want: "a\nb\nc", row: 1, col: 0},
		{name: "3gg", text: "a\nb\nc", keys: "3gg", want: "a\nb\nc", row: 2, col: 0},
		{name: "j keeps column", text: "abcdef\nab\nabcdef", keys: "4ljj", want: "abcdef\nab\nabcdef", row: 2, col: 4},
		{name: "$ is sticky", text: "ab\nabcdef\nabc", keys: "$jj", want: "ab\nabcdef\nabc", row: 2, col: 2},
		{name: "f", text: "a,b,c", keys: "f,", want: "a,b,c", col: 1},
		{name: "2f", text: "a,b,c", keys: "2f,", want: "a,b,c", col: 3},
		{name: "t", text: "a,b,c", keys: "t,", want: "a,b,c", col: 0},
		{name: "t then ; does not stick", text: "a,b,c,d", keys: "t,;", want: "a,b,c,d", col: 2},
		{name: "f then ; and ,", text: "a,b,c,d", keys: "f,;;,", want: "a,b,c,d", col: 3},
		{name: "F", text: "a,b,c", keys: "$F,", want: "a,b,c", col: 3},
		{name: "percent", text: "f(a(b)c)", keys: "f(%", want: "f(a(b)c)", col: 7},
		{name: "percent back", text: "f(a(b)c)", keys: "$%", want: "f(a(b)c)", col: 1},
		{name: "percent multiline", text: "(\n a\n)", keys: "%", want: "(\n a\n)", row: 2, col: 0},
		{name: "paragraph down", text: "a\nb\n\nc", keys: "}", want: "a\nb\n\nc", row: 2, col: 0},
		{name: "paragraph up", text: "a\n\nb\nc", keys: "G{", want: "a\n\nb\nc", row: 1, col: 0},
		{name: "arrow keys", text: "ab\ncd", keys: "<Right><Down><Left>", want: "ab\ncd", row: 1, col: 0},
		{name: "enter goes down", text: "a\n  b", keys: "<CR>", want: "a\n  b", row: 1, col: 2},
		{name: "motion fails at edge", text: "ab", keys: "hhkk", want: "ab", col: 0},
	})
}

func TestDelete(t *testing.T) {
	runCases(t, []editCase{
		{name: "x", text: "abc", keys: "x", want: "bc", col: 0},
		{name: "x last char", text: "abc", keys: "$x", want: "ab", col: 1},
		{name: "3x", text: "abcdef", keys: "3x", want: "def", col: 0},
		{name: "x on empty line", text: "", keys: "x", want: "", col: 0},
		{name: "X", text: "abc", keys: "$X", want: "ac", col: 1},
		{name: "dw", text: "foo bar", keys: "dw", want: "bar", col: 0},
		{name: "d2w", text: "a b c d", keys: "d2w", want: "c d", col: 0},
		{name: "2dw", text: "a b c d", keys: "2dw", want: "c d", col: 0},
		{name: "dw last word keeps line break", text: "foo bar\nbaz", keys: "wdw", want: "foo \nbaz", row: 0, col: 3},
		{name: "de", text: "foo bar", keys: "de", want: " bar", col: 0},
		{name: "db", text: "foo bar", keys: "$db", want: "foo r", col: 4},
		{name: "d$", text: "foo bar", keys: "wd$", want: "foo ", col: 3},
		{name: "D", text: "foo bar", keys: "wD", want: "foo ", col: 3},
		{name: "d0", text: "foo bar", keys: "wd0", want: "bar", col: 0},
		{name: "dd", text: "a\nb\nc", keys: "jdd", want: "a\nc", row: 1, col: 0},
		{name: "dd last line", text: "a\nb", keys: "jdd", want: "a", row: 0, col: 0},
		{name: "dd only line", text: "a", keys: "dd", want: "", row: 0, col: 0},
		{name: "3dd", text: "a\nb\nc\nd", keys: "3dd", want: "d", row: 0, col: 0},
		{name: "dd too many", text: "a\nb", keys: "9dd", want: "", row: 0, col: 0},
		{name: "dj", text: "a\nb\nc", keys: "dj", want: "c", row: 0, col: 0},
		{name: "dk", text: "a\nb\nc", keys: "jdk", want: "c", row: 0, col: 0},
		{name: "dG", text: "a\nb\nc", keys: "jdG", want: "a", row: 0, col: 0},
		{name: "dgg", text: "a\nb\nc", keys: "jdgg", want: "c", row: 0, col: 0},
		{name: "df", text: "a,b,c", keys: "df,", want: "b,c", col: 0},
		{name: "dt", text: "a,b,c", keys: "dt,", want: ",b,c", col: 0},
		{name: "d%", text: "x(a)y", keys: "ld%", want: "xy", col: 1},
		{name: "d} is linewise from line start", text: "a\nb\n\nc", keys: "d}", want: "\nc", row: 0, col: 0},
		{name: "dl on last char", text: "ab", keys: "$dl", want: "a", col: 0},
		{name: "d on failing motion is a no-op", text: "ab", keys: "dh", want: "ab", col: 0},
		{name: "dh", text: "abc", keys: "ldh", want: "bc", col: 0},
		{name: "Delete key", text: "abc", keys: "<Del>", want: "bc", col: 0},
	})
}

func TestChange(t *testing.T) {
	runCases(t, []editCase{
		{name: "cw", text: "foo bar", keys: "cwxy<Esc>", want: "xy bar", col: 1},
		{name: "cw on last char of word", text: "foo bar", keys: "$ccx<Esc>", want: "x", col: 0, skipPo: true},
		{name: "cw single char word", text: "a b", keys: "cwX<Esc>", want: "X b", col: 0},
		{name: "c2w", text: "a b c", keys: "c2wX<Esc>", want: "X c", col: 0},
		{name: "cw on blank behaves like dw", text: "a   b", keys: "lcwX<Esc>", want: "aXb", col: 1},
		{name: "ce", text: "foo bar", keys: "ceX<Esc>", want: "X bar", col: 0},
		{name: "cc keeps indent", text: "  foo\nbar", keys: "ccX<Esc>", want: "  X\nbar", row: 0, col: 2},
		{name: "cc", text: "foo\nbar", keys: "ccX<Esc>", want: "X\nbar", row: 0, col: 0},
		{name: "C", text: "foo bar", keys: "wCX<Esc>", want: "foo X", col: 4},
		{name: "s", text: "abc", keys: "sX<Esc>", want: "Xbc", col: 0},
		{name: "S", text: "  abc\nd", keys: "SX<Esc>", want: "  X\nd", row: 0, col: 2},
		{name: "c$", text: "foo bar", keys: "wc$X<Esc>", want: "foo X", col: 4},
		{name: "cj", text: "a\nb\nc", keys: "cjX<Esc>", want: "X\nc", row: 0, col: 0},
		{name: "ct", text: "a,b", keys: "ct,X<Esc>", want: "X,b", col: 0},
		{name: "change is one undo step", text: "foo bar", keys: "cwxyz<Esc>u", want: "foo bar", col: 0},
	})
}

func TestYankAndPaste(t *testing.T) {
	runCases(t, []editCase{
		{name: "yw p", text: "foo bar", keys: "ywP", want: "foo foo bar", col: 3}, //nolint:dupword // the expected text repeats a word on purpose
		{name: "yw then p", text: "ab cd", keys: "ywwp", want: "ab cab d", skipPo: true},
		{name: "yy p", text: "a\nb", keys: "yyp", want: "a\na\nb", row: 1, col: 0}, //nolint:dupword // the expected text repeats a word on purpose
		{name: "yy P", text: "a\nb", keys: "jyyP", want: "a\nb\nb", row: 1, col: 0},
		{name: "3yy p", text: "a\nb\nc", keys: "3yyGp", want: "a\nb\nc\na\nb\nc", row: 3, col: 0},
		{name: "Y", text: "a\nb", keys: "Yjp", want: "a\nb\na", row: 2, col: 0},
		{name: "dd p moves a line", text: "a\nb\nc", keys: "ddp", want: "b\na\nc", row: 1, col: 0},
		{name: "x p swaps", text: "ab", keys: "xp", want: "ba", col: 1},
		{name: "2p", text: "a", keys: "yl2p", want: "aaa", col: 2},
		{name: "yiw cursor", text: "foo bar", keys: "wyiw", want: "foo bar", col: 4},
		{name: "yank keeps cursor for yy", text: "abc\nd", keys: "llyy", want: "abc\nd", col: 2},
		{name: "paste empty register does nothing", text: "a", keys: "p", want: "a", col: 0},
	})
}

func TestTextObjects(t *testing.T) {
	runCases(t, []editCase{
		{name: "diw", text: "foo bar baz", keys: "wdiw", want: "foo  baz", col: 4},
		{name: "daw", text: "foo bar baz", keys: "wdaw", want: "foo baz", col: 4},
		{name: "daw last word takes leading space", text: "foo bar", keys: "wdaw", want: "foo", col: 2},
		{name: "ciw", text: "foo bar", keys: "ciwX<Esc>", want: "X bar", col: 0},
		{name: "diW", text: "a.b c", keys: "diW", want: " c", col: 0},
		{name: "yiw p", text: "foo bar", keys: "yiwwviwp", want: "foo foo", skipPo: true}, //nolint:dupword // the expected text repeats a word on purpose
		{name: "ci double quote", text: `x = "abc" + 1`, keys: `f"ci"Z<Esc>`, want: `x = "Z" + 1`, skipPo: true},
		{name: "ci quote from outside", text: `x = "abc"`, keys: `ci"Z<Esc>`, want: `x = "Z"`, skipPo: true},
		{name: "di single quote", text: "a 'b c' d", keys: "fbdi'", want: "a '' d", skipPo: true},
		{name: "da quote takes trailing space", text: `a "b" c`, keys: `fbda"`, want: "a c", skipPo: true},
		{name: "ci paren", text: "f(a, b)", keys: "fbci(X<Esc>", want: "f(X)", skipPo: true},
		{name: "di paren nested", text: "f(a, g(b), c)", keys: "fbdi(", want: "f(a, g(), c)", skipPo: true},
		{name: "da paren", text: "f(a) x", keys: "fada(", want: "f x", skipPo: true},
		{name: "dib alias", text: "f(a)", keys: "fadib", want: "f()", skipPo: true},
		{name: "ci bracket", text: "a[1, 2]", keys: "f1ci[X<Esc>", want: "a[X]", skipPo: true},
		{name: "di brace multiline", text: "{\n  a\n  b\n}", keys: "jdi{", want: "{\n}", row: 0, skipPo: true},
		{name: "di paren multiline subquery", text: "(\n  SELECT 1\n)", keys: "jdi(", want: "(\n)", skipPo: true},
		{name: "dip", text: "a\nb\n\nc", keys: "dip", want: "\nc", skipPo: true},
		{name: "dap", text: "a\nb\n\nc", keys: "dap", want: "c", skipPo: true},
		{name: "yip then P", text: "a\nb\n\nc", keys: "yipGP", want: "a\nb\n\na\nb\nc", skipPo: true},
		{name: "cursor on closing paren", text: "f(a)", keys: "$di(", want: "f()", skipPo: true},
		{name: "unmatched object is a no-op", text: "abc", keys: "di(", want: "abc", col: 0},
	})
}

func TestCaseAndIndent(t *testing.T) {
	runCases(t, []editCase{
		{name: "gUiw", text: "select 1", keys: "gUiw", want: "SELECT 1", col: 0},
		{name: "guiw", text: "SELECT 1", keys: "guiw", want: "select 1", col: 0},
		{name: "gUU", text: "select\nfrom", keys: "gUU", want: "SELECT\nfrom", skipPo: true},
		{name: "gUgU", text: "select\nfrom", keys: "gUgU", want: "SELECT\nfrom", skipPo: true},
		{name: "g~~", text: "aB", keys: "g~~", want: "Ab", skipPo: true},
		{name: "gUw", text: "ab cd", keys: "gUw", want: "AB cd", col: 0},
		{name: "tilde", text: "abc", keys: "~", want: "Abc", col: 1},
		{name: "3 tilde", text: "abcd", keys: "3~", want: "ABCd", col: 3},
		{name: "indent line", text: "a\nb", keys: ">>", want: "  a\nb", col: 2},
		{name: "indent two lines", text: "a\nb\nc", keys: ">j", want: "  a\n  b\nc", skipPo: true},
		{name: "3>>", text: "a\nb\nc\nd", keys: "3>>", want: "  a\n  b\n  c\nd", skipPo: true},
		{name: "dedent", text: "    a", keys: "<<", want: "  a", col: 2},
		{name: "dedent only removes available", text: " a", keys: "<<", want: "a", col: 0},
		{name: "indent skips blank lines", text: "a\n\nb", keys: ">G", want: "  a\n\n  b", skipPo: true},
	})
}

func TestMiscCommands(t *testing.T) {
	runCases(t, []editCase{
		{name: "r", text: "abc", keys: "rX", want: "Xbc", col: 0},
		{name: "3r", text: "abcd", keys: "3rX", want: "XXXd", col: 2},
		{name: "r too long is a no-op", text: "ab", keys: "3rX", want: "ab", col: 0},
		{name: "J", text: "a\nb", keys: "J", want: "a b", col: 1},
		{name: "J trims indent", text: "a\n   b", keys: "J", want: "a b", col: 1},
		{name: "3J", text: "a\nb\nc\nd", keys: "3J", want: "a b c\nd", col: 3},
		{name: "J before paren", text: "f(a\n)", keys: "J", want: "f(a)", skipPo: true},
		{name: "J on last line", text: "a", keys: "J", want: "a", col: 0},
		{name: "o", text: "a\nb", keys: "oX<Esc>", want: "a\nX\nb", row: 1, col: 0},
		{name: "O", text: "a\nb", keys: "jOX<Esc>", want: "a\nX\nb", row: 1, col: 0},
		{name: "o keeps indent", text: "  a", keys: "oX<Esc>", want: "  a\n  X", row: 1, col: 2},
		{name: "o with nothing typed drops indent", text: "  a", keys: "o<Esc>", want: "  a\n", row: 1, col: 0},
		{name: "I", text: "   a b", keys: "$IX<Esc>", want: "   Xa b", skipPo: true},
		{name: "A", text: "ab", keys: "AX<Esc>", want: "abX", col: 2},
		{name: "a", text: "ab", keys: "aX<Esc>", want: "aXb", col: 1},
		{name: "a on empty line", text: "", keys: "aX<Esc>", want: "X", col: 0},
		{name: "i then Esc moves left", text: "abc", keys: "llix<Esc>", want: "abxc", col: 2},
		{name: "u", text: "abc", keys: "xxu", want: "bc", col: 0},
		{name: "redo with U", text: "abc", keys: "xuU", want: "bc", col: 0},
		{name: "2u", text: "abc", keys: "xx2u", want: "abc", col: 0},
		{name: "Ctrl-r redoes", text: "abc", keys: "xu<C-r>", want: "bc", col: 0},
	})
}

func TestDotRepeat(t *testing.T) {
	runCases(t, []editCase{
		{name: "dot repeats x", text: "abcd", keys: "x.", want: "cd", col: 0},
		{name: "dot repeats dw", text: "a b c d", keys: "dw.", want: "c d", col: 0},
		{name: "dot repeats dd", text: "a\nb\nc", keys: "dd.", want: "c", skipPo: true},
		{name: "dot repeats insert", text: "a\nb", keys: "A;<Esc>j.", want: "a;\nb;", skipPo: true},
		{name: "dot repeats cw", text: "foo bar baz", keys: "cwX<Esc>w.", want: "X X baz", skipPo: true}, //nolint:dupword // the expected text repeats a word on purpose
		{name: "dot repeats ciw", text: "foo bar", keys: "ciwX<Esc>w.", want: "X X", skipPo: true},
		{name: "dot repeats o", text: "a", keys: "ox<Esc>.", want: "a\nx\nx", skipPo: true},
		{name: "dot ignores motions", text: "abcd", keys: "xl.", want: "bd", skipPo: true},
		{name: "dot is one undo step", text: "abcd", keys: "x.u", want: "bcd", col: 0},
		{name: "dot twice", text: "abcdef", keys: "x..", want: "def", col: 0},
		{name: "dot after undo repeats the last change", text: "abcd", keys: "xu.", want: "bcd", col: 0},
		{name: "dot with nothing recorded", text: "abc", keys: ".", want: "abc", col: 0},
	})
}

func TestVisualMode(t *testing.T) {
	runCases(t, []editCase{
		{name: "vd", text: "abcdef", keys: "vlld", want: "def", col: 0},
		{name: "vy P", text: "abc", keys: "vlyP", want: "ababc", skipPo: true},
		{name: "vwd", text: "foo bar", keys: "vwd", want: "ar", col: 0},
		{name: "v c", text: "abc", keys: "vlcX<Esc>", want: "Xc", col: 0},
		{name: "Vd", text: "a\nb\nc", keys: "Vjd", want: "c", row: 0, col: 0},
		{name: "Vy p", text: "a\nb", keys: "VyGp", want: "a\nb\na", row: 2, col: 0},
		{name: "V >", text: "a\nb\nc", keys: "Vj>", want: "  a\n  b\nc", skipPo: true},
		{name: "viw", text: "foo bar", keys: "wviwd", want: "foo ", skipPo: true},
		{name: "vi paren", text: "f(ab)", keys: "fav" + "i(d", want: "f()", skipPo: true},
		{name: "vip", text: "a\nb\n\nc", keys: "vipd", want: "\nc", skipPo: true},
		{name: "v o swaps ends", text: "abcdef", keys: "llvlohd", want: "aef", skipPo: true},
		{name: "vU", text: "abc", keys: "vlU", want: "ABc", col: 0},
		{name: "vu", text: "ABC", keys: "vllu", want: "abc", col: 0},
		{name: "v~", text: "aB", keys: "vl~", want: "Ab", col: 0},
		{name: "vJ", text: "a\nb\nc", keys: "vjJ", want: "a b\nc", skipPo: true},
		{name: "vr", text: "abcd", keys: "vllrX", want: "XXXd", col: 0},
		{name: "vp replaces selection", text: "foo bar", keys: "yiwwviwp", want: "foo foo", skipPo: true}, //nolint:dupword // the expected text repeats a word on purpose
		{name: "Vp replaces lines", text: "a\nb", keys: "yyjVp", want: "a\na", skipPo: true},
		{name: "vf", text: "a,b,c", keys: "vf,d", want: "b,c", col: 0},
		{name: "v with count", text: "abcdef", keys: "v3ld", want: "ef", col: 0},
		{name: "v Esc leaves selection", text: "abc", keys: "vl<Esc>x", want: "ac", skipPo: true},
		{name: "vx", text: "abc", keys: "vx", want: "bc", col: 0},
		{name: "vD deletes lines", text: "a\nb\nc", keys: "jvD", want: "a\nc", skipPo: true},
		{name: "vv exits", text: "abc", keys: "vvx", want: "bc", skipPo: true},
		{name: "v V switches", text: "a\nb", keys: "vVd", want: "b", skipPo: true},
		{name: "v gg", text: "a\nb", keys: "jvggd", want: "", skipPo: true},
	})
}

func TestVisualEscStaysInEditor(t *testing.T) {
	e := newNormal("abc")
	press(t, e, "v")
	wantMode(t, e, Visual)
	if res := e.Handle(Key{Code: KeyEsc}); res.Leave {
		t.Fatal("Esc in Visual mode must only leave Visual mode")
	}
	wantMode(t, e, Normal)
}

func TestSelectionSpan(t *testing.T) {
	e := newNormal("abcd\nef\n\ngh")
	if _, _, _, ok := e.SelectionSpan(0); ok {
		t.Fatal("no selection expected in Normal mode")
	}
	press(t, e, "llvj")
	from, to, nl, ok := e.SelectionSpan(0)
	if !ok || from != 2 || to != 4 || !nl {
		t.Fatalf("row 0 span = %d,%d,%v,%v", from, to, nl, ok)
	}
	from, to, nl, ok = e.SelectionSpan(1)
	if !ok || from != 0 || to != 2 || nl {
		t.Fatalf("row 1 span = %d,%d,%v,%v", from, to, nl, ok)
	}
	if _, _, _, ok = e.SelectionSpan(3); ok {
		t.Fatal("row 3 is outside the selection")
	}

	press(t, e, "<Esc>ggVj")
	from, to, nl, ok = e.SelectionSpan(1)
	if !ok || from != 0 || to != 2 || nl {
		t.Fatalf("linewise span = %d,%d,%v,%v", from, to, nl, ok)
	}
}

func TestPendingDisplay(t *testing.T) {
	e := newNormal("abc")
	press(t, e, "2d")
	if e.Pending() != "2d" {
		t.Fatalf("pending = %q", e.Pending())
	}
	press(t, e, "w")
	if e.Pending() != "" {
		t.Fatalf("pending = %q after finishing the command", e.Pending())
	}
	press(t, e, "ci")
	if e.Pending() != "ci" {
		t.Fatalf("pending = %q", e.Pending())
	}
}

// The old editor executed a half-typed "d" on a timer when the next key came
// late, which wiped the current line. A pending operator must simply wait.
func TestPendingOperatorNeverFiresOnItsOwn(t *testing.T) {
	e := newNormal("keep me\nsecond")
	press(t, e, "d")
	press(t, e, "j")
	if got := e.Text(); got != "" && got != "keep me\nsecond" {
		// dj legitimately deletes both lines here; only an empty-line wipe
		// like the old leader timeout would leave "\nsecond".
		t.Fatalf("text = %q", got)
	}
	e = newNormal("keep me\nsecond")
	press(t, e, "d")
	if got := e.Text(); got != "keep me\nsecond" {
		t.Fatalf("a lone d must not change anything, got %q", got)
	}
}

func TestCtrlPageMotions(t *testing.T) {
	text := "1\n2\n3\n4\n5\n6\n7\n8\n9\n10"
	e := newNormal(text)
	e.SetPageSize(6)
	press(t, e, "<C-f>")
	wantCursor(t, e, 4, 0)
	press(t, e, "<C-b>")
	wantCursor(t, e, 0, 0)
	press(t, e, "<C-d>")
	wantCursor(t, e, 3, 0)
	press(t, e, "<C-u>")
	wantCursor(t, e, 0, 0)
	press(t, e, "<PageDown>")
	wantCursor(t, e, 4, 0)
}
