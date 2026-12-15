package vimedit

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// run types a command line and confirms it, and returns what came out.
func run(t *testing.T, e *Editor, command string) Result {
	t.Helper()

	return press(t, e, ":"+command+"<CR>")
}

func wantText(t *testing.T, e *Editor, want string) {
	t.Helper()

	if got := e.Text(); got != want {
		t.Fatalf("text:\n got  %q\n want %q", got, want)
	}
}

func TestTheCommandLineOpensShowsWhatIsTypedAndEscapeClosesIt(t *testing.T) {
	e := newNormal("abc")

	press(t, e, ":so")

	if text, active := e.CommandLine(); !active || text != "so" || e.Pending() != ":so" {
		t.Fatalf("%q %v %q", text, active, e.Pending())
	}

	press(t, e, "<BS><BS><BS>")

	if _, active := e.CommandLine(); active {
		t.Error("Backspace on an empty line closes it")
	}

	press(t, e, ":sort<Esc>")

	if _, active := e.CommandLine(); active || e.Pending() != "" {
		t.Error("Esc closes it")
	}

	res := press(t, e, "<Esc>")
	if !res.Leave {
		t.Error("Esc afterwards is the Esc of Normal mode again")
	}
}

func TestEnterDoesNotRunTheQueryWhileTheCommandLineIsOpen(t *testing.T) {
	e := newNormal("abc")
	press(t, e, ":")

	if e.Pending() == "" {
		t.Error("the editor treats Enter as a key of the line only while Pending is not empty")
	}
}

func TestQAndAtInTheCommandLineAreText(t *testing.T) {
	e := newNormal("aqa")
	press(t, e, ":s/q/@/<CR>")

	wantText(t, e, "a@a")

	if e.Recording() != 0 {
		t.Error("q in the line did not start a recording")
	}
}

func TestEditingTheCommandLine(t *testing.T) {
	e := newNormal("")
	press(t, e, ":abcd<Left><Left>X")

	if text, _ := e.CommandLine(); text != "abXcd" || e.CommandCursor() != 3 {
		t.Fatalf("%q %d", text, e.CommandCursor())
	}

	press(t, e, "<Del><Home>Y<End>Z")

	if text, _ := e.CommandLine(); text != "YabXdZ" {
		t.Fatalf("%q", text)
	}

	press(t, e, "<C-u>")

	if text, _ := e.CommandLine(); text != "" {
		t.Fatalf("Ctrl-U: %q", text)
	}

	press(t, e, "one two three<C-w>")

	if text, _ := e.CommandLine(); text != "one two " {
		t.Fatalf("Ctrl-W: %q", text)
	}

	press(t, e, "<Esc>")
}

func TestHistoryOfTheCommandLine(t *testing.T) {
	e := newNormal("a")

	run(t, e, "1")
	run(t, e, "sort")
	run(t, e, "sort")

	if got := strings.Join(e.CommandHistory(), "|"); got != "1|sort" {
		t.Fatalf("a command is not added twice in a row: %q", got)
	}

	press(t, e, ":half<Up>")

	if text, _ := e.CommandLine(); text != "sort" {
		t.Fatalf("%q", text)
	}

	press(t, e, "<Up>")

	if text, _ := e.CommandLine(); text != "1" {
		t.Fatalf("%q", text)
	}

	press(t, e, "<Up>")

	if text, _ := e.CommandLine(); text != "1" {
		t.Fatalf("the oldest stays: %q", text)
	}

	press(t, e, "<Down><Down>")

	if text, _ := e.CommandLine(); text != "half" {
		t.Fatalf("what was typed comes back: %q", text)
	}

	press(t, e, "<Esc>")

	for i := range maxCommandHistory + 20 {
		run(t, e, fmt.Sprint(i%1))
		e.RunCommand("sort " + strings.Repeat("i", i%3))
	}

	if len(e.CommandHistory()) > maxCommandHistory {
		t.Errorf("the history is bounded: %d", len(e.CommandHistory()))
	}
}

func TestGotoLine(t *testing.T) {
	e := newNormal("a\n  b\nc")

	run(t, e, "2")
	wantCursor(t, e, 1, 2)

	run(t, e, "$")
	wantCursor(t, e, 2, 0)

	run(t, e, "1")
	wantCursor(t, e, 0, 0)

	run(t, e, ".+2")
	wantCursor(t, e, 2, 0)

	if res := run(t, e, "9"); res.Error != "Invalid range" {
		t.Errorf("%+v", res)
	}

	wantCursor(t, e, 2, 0)
}

func TestSubstitute(t *testing.T) {
	e := newNormal("foo foo\nbar foo\nbaz")

	res := run(t, e, "s/foo/X/")
	wantText(t, e, "X foo\nbar foo\nbaz")

	if res.Message != "1 substitution on 1 line" || res.Error != "" {
		t.Errorf("%+v", res)
	}

	res = run(t, e, "%s/foo/Y/g")
	wantText(t, e, "X Y\nbar Y\nbaz")

	if res.Message != "2 substitutions on 2 lines" {
		t.Errorf("%+v", res)
	}

	wantCursor(t, e, 1, 0)
	press(t, e, "u")
	wantText(t, e, "X foo\nbar foo\nbaz")
}

func TestSubstituteWithGroupsAmpersandAndIgnoreCase(t *testing.T) {
	e := newNormal("Hello World")

	run(t, e, `s/(\w+) (\w+)/\2 \1 [&]/`)
	wantText(t, e, "World Hello [Hello World]")

	run(t, e, "s/WORLD/x/i")
	wantText(t, e, "x Hello [Hello World]")

	run(t, e, `s#\[.*\]#\&#`)
	wantText(t, e, "x Hello &")
}

func TestSubstituteRangesAndLineBreaks(t *testing.T) {
	e := newNormal("a,b\na,b\na,b")

	run(t, e, `2,3s/,/\r/`)
	wantText(t, e, "a,b\na\nb\na\nb")

	run(t, e, `1s/,/\//`)
	wantText(t, e, "a/b\na\nb\na\nb")
}

func TestSubstituteErrorsLeaveTheTextAlone(t *testing.T) {
	e := newNormal("abc")

	for command, want := range map[string]string{
		"s/x/y/":    "Pattern not found: x",
		"s/(/y/":    "Invalid pattern:",
		"s/a/b/q":   "Unknown flag: q",
		"s":         "Usage:",
		"s a b":     "Usage:",
		"nonsense":  "Not an editor command: nonsense",
		"sort z":    "Unknown sort option: z",
		"5,6s/a/b/": "Invalid range",
	} {
		res := run(t, e, command)
		if !strings.Contains(res.Error, want) {
			t.Errorf(":%s -> %q, want %q", command, res.Error, want)
		}

		wantText(t, e, "abc")
	}

	if res := run(t, newNormal("abc"), "s//y/"); res.Error != "No previous pattern" {
		t.Errorf("%+v", res)
	}

	long := strings.Repeat("a", maxPatternLength+1)
	if res := e.RunCommand("s/" + long + "/x/"); !strings.Contains(res.Error, "too long") {
		t.Errorf("%q", res.Error)
	}
}

func TestSubstituteWithAnEmptyPatternUsesTheLastOne(t *testing.T) {
	e := newNormal("ab ab")

	run(t, e, "s/a/X/")
	wantText(t, e, "Xb ab")

	run(t, e, "s//Y/g")
	wantText(t, e, "Xb Yb")
}

func TestAPatternThatCouldTakeForeverIsLinear(t *testing.T) {
	e := newNormal(strings.Repeat("a", 5000) + "b")

	run(t, e, `s/(a*)*c/x/`)

	if !strings.Contains(e.Text(), "aaa") {
		t.Error("it finished and found nothing")
	}
}

func TestFind(t *testing.T) {
	e := newNormal("one\ntwo\nthree two")

	run(t, e, "/two")
	wantCursor(t, e, 1, 0)

	run(t, e, "/two")
	wantCursor(t, e, 2, 6)

	res := run(t, e, "/two")
	wantCursor(t, e, 1, 0)

	if !strings.Contains(res.Message, "continuing at the top") {
		t.Errorf("%+v", res)
	}

	if res := run(t, e, "/zzz"); res.Error != "Pattern not found: zzz" {
		t.Errorf("%+v", res)
	}

	// An empty pattern is the last one.
	run(t, e, "/")
	wantCursor(t, e, 1, 0)
}

func TestSortLines(t *testing.T) {
	e := newNormal("pear\nApple\nfig\napple\nfig")

	run(t, e, "sort")
	wantText(t, e, "Apple\napple\nfig\nfig\npear")

	run(t, e, "sort!")
	wantText(t, e, "pear\nfig\nfig\napple\nApple")

	run(t, e, "sort iu")
	wantText(t, e, "apple\nfig\npear")

	press(t, e, "u")
	wantText(t, e, "pear\nfig\nfig\napple\nApple")
}

func TestSortNumericallyAndByRange(t *testing.T) {
	e := newNormal("x\nb10\na9\nc-2.5\nd")

	run(t, e, "sort n")
	wantText(t, e, "x\nd\nc-2.5\na9\nb10")

	f := newNormal("z\nc\nb\na\nz")
	run(t, f, "2,4sort")
	wantText(t, f, "z\na\nb\nc\nz")

	g := newNormal("c\nb\na")
	press(t, g, "Vj:sort<CR>")
	wantText(t, g, "b\nc\na")
}

func TestSortIsStableAndDoesNothingWhenSorted(t *testing.T) {
	e := newNormal("1b\n1a\n1c")

	before := e.Revision()
	run(t, e, "sort n")
	wantText(t, e, "1b\n1a\n1c")

	if e.Revision() != before {
		t.Error("lines with the same number keep their order, so nothing changes")
	}

	run(t, e, "sort")
	wantText(t, e, "1a\n1b\n1c")

	before = e.Revision()
	run(t, e, "sort")

	if e.Revision() != before {
		t.Error("an already sorted buffer is not changed")
	}
}

func TestVisualColonStartsTheRangeAndKeepsTheMarks(t *testing.T) {
	e := newNormal("a\nb\nc\nd")

	press(t, e, "jVj:")

	if text, _ := e.CommandLine(); text != "'<,'>" {
		t.Fatalf("%q", text)
	}

	wantMode(t, e, Normal)

	press(t, e, "s/$/!/<CR>")
	wantText(t, e, "a\nb!\nc!\nd")

	// The marks stay for a later command.
	run(t, e, "'<lt>,'>s/!//")
	wantText(t, e, "a\nb\nc\nd")

	f := newNormal("a\nb")
	if res := run(t, f, "'<lt>,'>s/a/b/"); res.Error != "Mark not set" {
		t.Errorf("%+v", res)
	}
}

func TestACountBeforeColonGivesARange(t *testing.T) {
	e := newNormal("a\nb\nc\nd")

	press(t, e, "3:")

	if text, _ := e.CommandLine(); text != ".,.+2" {
		t.Fatalf("%q", text)
	}

	press(t, e, "s/$/!/<CR>")
	wantText(t, e, "a!\nb!\nc!\nd")
}

func TestNormalCommandRunsKeysOnEachLine(t *testing.T) {
	e := newNormal("a\nb\nc")

	run(t, e, "%normal A;<lt>Esc>")
	wantText(t, e, "a;\nb;\nc;")

	press(t, e, "u")
	wantText(t, e, "a\nb\nc")

	run(t, e, "2,3normal I-")
	wantText(t, e, "a\n-b\n-c")

	if res := run(t, e, "normal <lt>Bogus>"); !strings.Contains(res.Error, "unknown key") {
		t.Errorf("%+v", res)
	}
}

func TestNormalCommandWithAMacroOverARange(t *testing.T) {
	e := newNormal("1\n2\n3\n4")

	press(t, e, "qaA!<Esc>q")
	wantText(t, e, "1!\n2\n3\n4")

	run(t, e, "2,$normal @a")
	wantText(t, e, "1!\n2!\n3!\n4!")

	press(t, e, "u")
	wantText(t, e, "1!\n2\n3\n4")
}

func TestNormalCommandThatAddsLinesDoesNotShiftTheOthers(t *testing.T) {
	e := newNormal("a\nb\nc")

	run(t, e, "%normal oX<lt>Esc>")
	wantText(t, e, "a\nX\nb\nX\nc\nX")
}

func TestNormalCommandIsBounded(t *testing.T) {
	e := newNormal(strings.Repeat("x\n", 300) + "x")
	press(t, e, "qaA.<Esc>q")

	res := run(t, e, "%normal 400@a")

	if res.Error == "" && e.MacroAborted() == "" {
		t.Error("a run that is too long is cut and says so")
	}
}

func TestCommandsThatAskTheProgram(t *testing.T) {
	e := newNormal("SELECT 1;\nSELECT 2;")

	res := run(t, e, "run")
	if len(res.Effects) != 1 || res.Effects[0] != (Effect{Kind: EffectRun, Text: "SELECT 1;\nSELECT 2;"}) {
		t.Fatalf("%+v", res)
	}

	res = run(t, e, "2run")
	if len(res.Effects) != 1 || res.Effects[0].Text != "SELECT 2;" {
		t.Fatalf("a range runs its lines: %+v", res)
	}

	res = run(t, e, "q")
	if len(res.Effects) != 1 || res.Effects[0].Kind != EffectLeave {
		t.Fatalf("%+v", res)
	}

	res = run(t, e, "export /tmp/out.csv")
	if len(res.Effects) != 1 || res.Effects[0] != (Effect{Kind: EffectExport, Text: "/tmp/out.csv"}) {
		t.Fatalf("%+v", res)
	}

	res = run(t, e, "rsort total desc")
	if len(res.Effects) != 1 || res.Effects[0] != (Effect{Kind: EffectSortResults, Column: "total", Desc: true}) {
		t.Fatalf("%+v", res)
	}

	res = run(t, e, "rsort! created at")
	if res.Effects[0] != (Effect{Kind: EffectSortResults, Column: "created at", Desc: true}) {
		t.Fatalf("a name with a blank: %+v", res.Effects)
	}

	res = run(t, e, "rsort total asc")
	if res.Effects[0] != (Effect{Kind: EffectSortResults, Column: "total"}) {
		t.Fatalf("%+v", res.Effects)
	}

	res = run(t, e, "rsearch ann smith")
	if res.Effects[0] != (Effect{Kind: EffectSearchResults, Text: "ann smith"}) {
		t.Fatalf("%+v", res.Effects)
	}

	res = run(t, e, "help")
	if res.Effects[0].Kind != EffectHelp {
		t.Fatalf("%+v", res.Effects)
	}

	for _, bad := range []string{"rsort", "run now", "9run"} {
		if res := run(t, e, bad); res.Error == "" || len(res.Effects) != 0 {
			t.Errorf(":%s: %+v", bad, res)
		}
	}

	empty := newNormal("  \n")
	if res := run(t, empty, "run"); res.Error != "Nothing to run" || len(res.Effects) != 0 {
		t.Errorf("%+v", res)
	}
}

func TestOnlyOneQueryIsRunForAKeyPress(t *testing.T) {
	e := newNormal("SELECT 1;")

	press(t, e, "qa:run<CR>q")
	press(t, e, "5@a")

	// The macro asked for the query once, and the rest were refused.
	res := e.RunCommand("run")

	if len(res.Effects) != 1 {
		t.Fatalf("%+v", res)
	}
}

func TestEffectsOfAMacroComeOutWithTheKeyThatPlayedIt(t *testing.T) {
	e := newNormal("SELECT 1;\n")

	press(t, e, "qa:run<CR>q")

	var res Result

	for _, k := range parseKeys(t, "@a") {
		res = e.Handle(k)
	}

	if len(res.Effects) != 1 || res.Effects[0].Kind != EffectRun {
		t.Fatalf("%+v", res)
	}

	if res.Error != "" {
		t.Errorf("%q", res.Error)
	}
}

func TestEffectsAreBoundedForOneKeyPress(t *testing.T) {
	e := newNormal(strings.Repeat("a\n", 60) + "a")

	press(t, e, "qa:rsearch x<CR>jq")

	var res Result

	for _, k := range parseKeys(t, "100@a") {
		res = e.Handle(k)
	}

	if len(res.Effects) > maxEffects || res.Error == "" {
		t.Errorf("%d effects, error %q", len(res.Effects), res.Error)
	}
}

func TestAtColonRepeatsTheLastCommand(t *testing.T) {
	e := newNormal("a a a a")

	run(t, e, "s/a/b/")
	press(t, e, "@:")
	wantText(t, e, "b b a a")

	press(t, e, "2@:")
	wantText(t, e, "b b b b")

	f := newNormal("x")
	if res := press(t, f, "@:"); res.Error != "No previous command line" {
		t.Errorf("%+v", res)
	}
}

func TestACommandLineInsideARecordedMacroIsRecorded(t *testing.T) {
	e := newNormal("a1\na2\na3")

	press(t, e, "qa:s/a/b/<CR>jq")
	wantText(t, e, "b1\na2\na3")

	press(t, e, "2@a")
	wantText(t, e, "b1\nb2\nb3")
}

func TestRunCommandMatchesTyping(t *testing.T) {
	typed := newNormal("b\na")
	run(t, typed, "sort")

	direct := newNormal("b\na")
	res := direct.RunCommand("sort")

	if typed.Text() != direct.Text() || !res.Changed {
		t.Errorf("%q %q %+v", typed.Text(), direct.Text(), res)
	}
}

func TestParseKeys(t *testing.T) {
	keys, err := ParseKeys("a<Esc>é<C-w><lt>")
	if err != nil || len(keys) != 5 || keys[1].Code != KeyEsc || keys[2].Rune != 'é' || !keys[3].Ctrl || keys[4].Rune != '<' {
		t.Errorf("%v %v", keys, err)
	}

	if keys, err = ParseKeys("a < b"); err != nil || len(keys) != 5 {
		t.Errorf("a < that has no > is a character: %v %v", keys, err)
	}

	if _, err = ParseKeys("<Nope>"); err == nil {
		t.Error("an unknown key is an error")
	}
}

// Random command lines never panic, never leave the cursor out of the buffer,
// and give the same result twice.
func TestCommandLinesOnRandomInput(t *testing.T) {
	pieces := []string{"s/a/b/", "s/(a)/\\1\\1/g", "sort", "sort!", "sort n", "%", "1,2", "$", ".", "+1", "-1", "normal x", "normal A!<lt>Esc>", "/a", "'<lt>,'>", "3", "d", "run", "q", "export", "rsort a", "s", "/", ",", " ", "u", "normal @a"}

	for seed := range 300 {
		rng := rand.New(rand.NewSource(int64(seed)))

		var script strings.Builder

		for range 12 {
			script.WriteString(":")

			for range 1 + rng.Intn(3) {
				script.WriteString(pieces[rng.Intn(len(pieces))])
			}

			script.WriteString("<CR>")
		}

		play := func() string {
			e := newNormal("a1 a2\nb a\n\nlast a line")
			press(t, e, "qaA-<Esc>q")

			for _, k := range parseKeys(t, script.String()) {
				e.Handle(k)
			}

			row, col := e.Cursor()
			if row < 0 || row > len(e.Lines())-1 || col < 0 || col > len(e.Lines()[row]) {
				t.Fatalf("seed %d: cursor (%d,%d) is outside the buffer %q", seed, row, col, e.Text())
			}

			return fmt.Sprintf("%q %d,%d", e.Text(), row, col)
		}

		if a, b := play(), play(); a != b {
			t.Fatalf("seed %d, %q:\n%s\n%s", seed, script.String(), a, b)
		}
	}
}

func BenchmarkSubstituteTenThousandLines(b *testing.B) {
	text := strings.Repeat("select name, price from items where id = 1\n", 10_000)

	b.ReportAllocs()

	for range b.N {
		e := New()
		e.SetText(text, false)
		e.mode = Normal
		e.RunCommand("%s/items/products/g")
	}
}
