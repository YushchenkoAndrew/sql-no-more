package plan

import (
	"math"
	"strings"
	"testing"
)

// analyzedJoin is a hash join of orders (a seq scan with a filter that throws
// most rows away) and users (an index scan under a hash), as ANALYZE gives it.
const analyzedJoin = `[{"Plan":{"Node Type":"Hash Join","Join Type":"Inner","Startup Cost":35.0,"Total Cost":120.5,
"Plan Rows":10,"Plan Width":40,"Actual Startup Time":1.2,"Actual Total Time":50.0,"Actual Rows":4321,"Actual Loops":1,
"Hash Cond":"(o.user_id = u.id)","Plans":[
{"Node Type":"Seq Scan","Parent Relationship":"Outer","Relation Name":"orders","Schema":"public","Alias":"o",
 "Startup Cost":0,"Total Cost":70,"Plan Rows":1000,"Plan Width":20,"Actual Startup Time":0.01,"Actual Total Time":30.0,
 "Actual Rows":5000,"Actual Loops":1,"Filter":"(status = 'x'::text)","Rows Removed by Filter":95000},
{"Node Type":"Hash","Parent Relationship":"Inner","Startup Cost":20,"Total Cost":20,"Plan Rows":100,"Plan Width":20,
 "Actual Startup Time":4.0,"Actual Total Time":4.0,"Actual Rows":100,"Actual Loops":1,"Hash Batches":1,"Plans":[
 {"Node Type":"Index Scan","Parent Relationship":"Outer","Relation Name":"users","Schema":"public","Alias":"u",
  "Index Name":"users_pkey","Startup Cost":0.1,"Total Cost":19,"Plan Rows":100,"Plan Width":20,
  "Actual Startup Time":0.02,"Actual Total Time":3.5,"Actual Rows":100,"Actual Loops":1}]}]},
"Planning Time":0.5,"Execution Time":52.0}]`

func parse(t *testing.T, text string) *Plan {
	t.Helper()

	p, err := ParsePostgres(text)
	if err != nil {
		t.Fatalf("ParsePostgres: %v", err)
	}

	return p
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func find(p *Plan, typ string) *Node {
	var found *Node

	p.Root.Walk(func(n *Node) bool {
		if found == nil && n.Type == typ {
			found = n
		}

		return true
	})

	return found
}

func TestParseReadsTheTreeAndWhatEachStepReads(t *testing.T) {
	p := parse(t, analyzedJoin)

	if p.Source != "postgres" || !p.Analyzed || p.Basis != BasisTime || p.Nodes != 4 {
		t.Fatalf("%+v", p)
	}

	if !near(p.Planning, 0.5) || !near(p.Execution, 52) || !near(p.Total, 52) {
		t.Errorf("planning %v execution %v total %v", p.Planning, p.Execution, p.Total)
	}

	scan := find(p, "Seq Scan")
	if scan.Relation != "public.orders" || scan.Alias != "o" || scan.Filter != "(status = 'x'::text)" || scan.Parent != p.Root {
		t.Errorf("%+v", scan)
	}

	if label := scan.Label(); label != "Seq Scan on public.orders o" {
		t.Errorf("label %q", label)
	}

	index := find(p, "Index Scan")
	if label := index.Label(); label != "Index Scan using users_pkey on public.users u" {
		t.Errorf("label %q", label)
	}

	if p.Root.Label() != "Hash Join" || p.Root.HashCond != "(o.user_id = u.id)" {
		t.Errorf("%q %q", p.Root.Label(), p.Root.HashCond)
	}

	if hash := find(p, "Hash"); len(hash.Details) != 1 || hash.Details[0] != (Detail{"Hash Batches", "1"}) {
		t.Errorf("details %+v", hash.Details)
	}
}

func TestTimeOfEachStepAlone(t *testing.T) {
	p := parse(t, analyzedJoin)

	want := map[string]float64{"Hash Join": 16, "Seq Scan": 30, "Hash": 0.5, "Index Scan": 3.5}

	for typ, exclusive := range want {
		if got := find(p, typ).Exclusive; !near(got, exclusive) {
			t.Errorf("%s alone took %v, want %v", typ, got, exclusive)
		}
	}

	if got := find(p, "Seq Scan").Share; !near(got, 30.0/52.0) {
		t.Errorf("share %v", got)
	}

	if !p.Root.Flags.Has(FlagUnderestimate) || find(p, "Seq Scan").Flags.Has(FlagHottest) == false {
		t.Errorf("flags root %b scan %b", p.Root.Flags, find(p, "Seq Scan").Flags)
	}
}

func TestFlagsOfTheJoin(t *testing.T) {
	p := parse(t, analyzedJoin)

	scan := find(p, "Seq Scan")
	for _, flag := range []Flag{FlagSeqScan, FlagHot, FlagHottest, FlagWasted} {
		if !scan.Flags.Has(flag) {
			t.Errorf("the seq scan lacks flag %d: %v", flag, FlagNames(scan.Flags))
		}
	}

	// 1000 expected, 5000 got: off by 5 times, below the limit of 10
	if scan.Flags.Has(FlagUnderestimate) || !near(scan.Ratio, 5) || !scan.Under {
		t.Errorf("ratio %v under %v flags %v", scan.Ratio, scan.Under, FlagNames(scan.Flags))
	}

	root := p.Root
	if !root.Flags.Has(FlagUnderestimate) || root.Flags.Has(FlagOverestimate) || root.Ratio < 400 {
		t.Errorf("root ratio %v flags %v", root.Ratio, FlagNames(root.Flags))
	}

	index := find(p, "Index Scan")
	if !index.Flags.Has(FlagIndex) || index.Flags.Warning() {
		t.Errorf("an index is information, not a warning: %v", FlagNames(index.Flags))
	}

	if !scan.Flags.Warning() {
		t.Error("a hot seq scan is a warning")
	}

	// only one step is the hottest
	hottest := 0

	p.Root.Walk(func(n *Node) bool {
		if n.Flags.Has(FlagHottest) {
			hottest++
		}

		return true
	})

	if hottest != 1 {
		t.Errorf("%d hottest steps", hottest)
	}
}

func TestReasonsAreSaidInWords(t *testing.T) {
	p := parse(t, analyzedJoin)

	got := map[string]string{}
	for _, d := range p.Flagged(find(p, "Seq Scan")) {
		got[d.Name] = d.Value
	}

	for name, want := range map[string]string{
		"hottest":     "took the most of the time, by itself",
		"hot":         "took 58% of the time by itself",
		"wasted rows": "read 100,000 rows and threw 95,000 away",
		"seq scan":    "reads the whole table",
	} {
		if got[name] != want {
			t.Errorf("%s: %q, want %q", name, got[name], want)
		}
	}

	if reason := p.FlagReason(p.Root, FlagUnderestimate); !strings.Contains(reason, "expected 10 rows and got 4,321") {
		t.Errorf("%q", reason)
	}
}

func TestParallelStepsAreMeasuredByTheWallClock(t *testing.T) {
	text := `[{"Plan":{"Node Type":"Gather","Startup Cost":0,"Total Cost":100,"Plan Rows":100,"Plan Width":4,
	"Actual Startup Time":1,"Actual Total Time":110,"Actual Rows":300,"Actual Loops":1,"Workers Planned":2,"Workers Launched":2,
	"Plans":[{"Node Type":"Seq Scan","Parent Relationship":"Outer","Parallel Aware":true,"Relation Name":"t","Alias":"t",
	"Startup Cost":0,"Total Cost":90,"Plan Rows":50,"Plan Width":4,"Actual Startup Time":0.5,"Actual Total Time":100,
	"Actual Rows":100,"Actual Loops":3}]},"Execution Time":111}]`

	p := parse(t, text)
	scan := find(p, "Seq Scan")

	// each worker took 100 ms side by side: the wait was 100, not 300
	if !near(scan.Inclusive, 100) || !near(p.Root.Exclusive, 10) || !near(scan.RowsTotal, 300) {
		t.Errorf("scan %v gather alone %v rows %v", scan.Inclusive, p.Root.Exclusive, scan.RowsTotal)
	}

	if scan.Share > 1 {
		t.Errorf("a share of more than the whole: %v", scan.Share)
	}

	if p.Root.WorkersLaunched != 2 || p.Root.WorkersPlanned != 2 {
		t.Errorf("workers %d/%d", p.Root.WorkersLaunched, p.Root.WorkersPlanned)
	}
}

func TestAStepThatNeverRanTakesNothing(t *testing.T) {
	text := `{"Plan":{"Node Type":"Nested Loop","Startup Cost":0,"Total Cost":10,"Plan Rows":1,"Plan Width":4,
	"Actual Startup Time":0.1,"Actual Total Time":0.2,"Actual Rows":0,"Actual Loops":1,"Plans":[
	{"Node Type":"Seq Scan","Parent Relationship":"Outer","Relation Name":"a","Startup Cost":0,"Total Cost":1,"Plan Rows":1,"Plan Width":4,
	 "Actual Startup Time":0.1,"Actual Total Time":0.15,"Actual Rows":0,"Actual Loops":1},
	{"Node Type":"Index Scan","Parent Relationship":"Inner","Relation Name":"b","Index Name":"b_pkey","Startup Cost":0,"Total Cost":5,"Plan Rows":1000,"Plan Width":4,
	 "Actual Startup Time":0,"Actual Total Time":0,"Actual Rows":0,"Actual Loops":0}]},"Execution Time":0.3}`

	p := parse(t, text)
	inner := find(p, "Index Scan")

	if inner.Inclusive != 0 || inner.RowsTotal != 0 || inner.Flags.Has(FlagOverestimate) || inner.Flags.Has(FlagLoops) {
		t.Errorf("%+v", inner)
	}

	if got := p.RowsText(inner); got != "never run" {
		t.Errorf("%q", got)
	}
}

func TestAStepBelowALimitIsNotAnOverestimate(t *testing.T) {
	limited := `[{"Plan":{"Node Type":"Limit","Startup Cost":0,"Total Cost":1,"Plan Rows":10,"Plan Width":4,
	"Actual Startup Time":0,"Actual Total Time":0.1,"Actual Rows":10,"Actual Loops":1,"Plans":[
	{"Node Type":"Index Scan","Parent Relationship":"Outer","Relation Name":"t","Index Name":"i","Startup Cost":0,"Total Cost":900,"Plan Rows":100000,"Plan Width":4,
	 "Actual Startup Time":0,"Actual Total Time":0.08,"Actual Rows":10,"Actual Loops":1}]},"Execution Time":0.2}]`

	if scan := find(parse(t, limited), "Index Scan"); scan.Flags.Has(FlagOverestimate) {
		t.Errorf("the limit stopped it: %v", FlagNames(scan.Flags))
	}

	// the same step without the limit is one
	free := strings.Replace(limited, `"Node Type":"Limit"`, `"Node Type":"Result"`, 1)
	if scan := find(parse(t, free), "Index Scan"); !scan.Flags.Has(FlagOverestimate) {
		t.Errorf("not under a limit: %v ratio %v", FlagNames(scan.Flags), scan.Ratio)
	}
}

func TestSpillAndLoopsAreFlagged(t *testing.T) {
	text := `[{"Plan":{"Node Type":"Sort","Startup Cost":0,"Total Cost":10,"Plan Rows":10,"Plan Width":4,
	"Actual Startup Time":1,"Actual Total Time":9,"Actual Rows":10,"Actual Loops":1,"Sort Key":["a","b DESC"],
	"Sort Method":"external merge","Sort Space Used":4096,"Sort Space Type":"Disk","Plans":[
	{"Node Type":"Index Scan","Parent Relationship":"Outer","Relation Name":"t","Index Name":"i","Startup Cost":0,"Total Cost":5,"Plan Rows":1,"Plan Width":4,
	 "Actual Startup Time":0.001,"Actual Total Time":0.001,"Actual Rows":1,"Actual Loops":5000}]},"Execution Time":10}]`

	p := parse(t, text)

	if !p.Root.SpillsToDisk || !p.Root.Flags.Has(FlagSpill) {
		t.Errorf("the sort spilled: %v", FlagNames(p.Root.Flags))
	}

	if inner := find(p, "Index Scan"); !inner.Flags.Has(FlagLoops) {
		t.Errorf("5000 loops: %v", FlagNames(inner.Flags))
	}

	var key string

	for _, d := range p.Root.Details {
		if d.Name == "Sort Key" {
			key = d.Value
		}
	}

	if key != "a, b DESC" {
		t.Errorf("a list is joined: %q", key)
	}

	// details come in the order that is worth reading
	if p.Root.Details[0].Name != "Sort Key" {
		t.Errorf("%+v", p.Root.Details)
	}
}

func TestAPlanThatWasNotRunHasCostsAndNoTimes(t *testing.T) {
	text := `[{"Plan":{"Node Type":"Hash Join","Join Type":"Left","Startup Cost":1,"Total Cost":200,"Plan Rows":50,"Plan Width":8,"Plans":[
	{"Node Type":"Seq Scan","Parent Relationship":"Outer","Relation Name":"a","Startup Cost":0,"Total Cost":150,"Plan Rows":500,"Plan Width":4},
	{"Node Type":"Hash","Parent Relationship":"Inner","Startup Cost":0,"Total Cost":20,"Plan Rows":50,"Plan Width":4}]}}]`

	p := parse(t, text)

	if p.Analyzed || p.Basis != BasisCost || !near(p.Total, 200) {
		t.Fatalf("%+v", p)
	}

	if !near(p.Root.Exclusive, 30) || !near(find(p, "Seq Scan").Share, 0.75) {
		t.Errorf("join alone %v scan share %v", p.Root.Exclusive, find(p, "Seq Scan").Share)
	}

	// nothing can be said about the rows that were not produced
	for _, n := range []*Node{p.Root, find(p, "Seq Scan")} {
		if n.Flags.Has(FlagUnderestimate) || n.Flags.Has(FlagOverestimate) || n.Ratio != 1 {
			t.Errorf("%s: %v", n.Type, FlagNames(n.Flags))
		}
	}

	if got := p.RowsText(p.Root); got != "rows ~50" {
		t.Errorf("%q", got)
	}

	if label := p.Root.Label(); label != "Left Hash Join" {
		t.Errorf("%q", label)
	}

	if summary := p.Summary(find(p, "Seq Scan")); summary != "rows ~500 · cost 150.00 · 75%" {
		t.Errorf("%q", summary)
	}
}

func TestSummaryAndTextOfAPlanThatWasRun(t *testing.T) {
	p := parse(t, analyzedJoin)

	if got := p.Summary(find(p, "Seq Scan")); got != "rows 1,000 → 5,000 (×5.0 more) · 30.0 ms · 58%" {
		t.Errorf("%q", got)
	}

	text := p.Text(nil)

	for _, want := range []string{
		"Hash Join  (rows 10 → 4,321 (×432 more) · 16.0 ms · 31%)  [hot, underestimate]",
		"├─ Seq Scan on public.orders o  (rows 1,000 → 5,000 (×5.0 more) · 30.0 ms · 58%)  [hottest, hot, wasted rows, seq scan]",
		"└─ Hash  (",
		"   └─ Index Scan using users_pkey on public.users u",
		"Planning: 0.50 ms",
		"Execution: 52.0 ms",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the text lacks %q:\n%s", want, text)
		}
	}
}

func TestRowsOfTheTreeAndFolding(t *testing.T) {
	p := parse(t, analyzedJoin)

	rows := p.Rows(nil)
	if len(rows) != 4 {
		t.Fatalf("%d rows", len(rows))
	}

	prefixes := []string{"", "├─ ", "└─ ", "   └─ "}
	for i, row := range rows {
		if row.Prefix != prefixes[i] || row.Depth != []int{0, 1, 1, 2}[i] {
			t.Errorf("row %d: %q depth %d", i, row.Prefix, row.Depth)
		}
	}

	hash := find(p, "Hash")

	folded := p.Rows(map[*Node]bool{hash: true})
	if len(folded) != 3 || !folded[2].Folded || folded[1].Folded {
		t.Errorf("%+v", folded)
	}

	// folding a step with no children does nothing
	if got := p.Rows(map[*Node]bool{find(p, "Index Scan"): true}); len(got) != 4 || got[3].Folded {
		t.Errorf("%+v", got)
	}

	if got := p.Rows(map[*Node]bool{p.Root: true}); len(got) != 1 || !got[0].Folded {
		t.Errorf("%+v", got)
	}
}

func TestFormatting(t *testing.T) {
	millis := map[float64]string{
		0: "0 ms", 0.004: "<0.01 ms", 0.05: "0.05 ms", 9.99: "9.99 ms", 12.34: "12.3 ms", 99.9: "99.9 ms",
		250.4: "250 ms", 1500: "1.50 s", 59990: "59.99 s", 125000: "2 min 5 s", -3: "0 ms",
	}

	for in, want := range millis {
		if got := Millis(in); got != want {
			t.Errorf("Millis(%v) = %q, want %q", in, got, want)
		}
	}

	counts := map[float64]string{
		0: "0", 7: "7", 999: "999", 1000: "1,000", 1234567: "1,234,567", 12.6: "13", -1: "?", math.NaN(): "?", math.Inf(1): "?", 1e16: "1e+16",
	}

	for in, want := range counts {
		if got := Count(in); got != want {
			t.Errorf("Count(%v) = %q, want %q", in, got, want)
		}
	}

	percents := map[float64]string{0: "0%", 0.0004: "<0.1%", 0.025: "2.5%", 0.5: "50%", 1: "100%", -1: "0%"}

	for in, want := range percents {
		if got := Percent(in); got != want {
			t.Errorf("Percent(%v) = %q, want %q", in, got, want)
		}
	}

	if Times(5) != "×5.0" || Times(432.1) != "×432" || Times(12345) != "×12,345" {
		t.Errorf("%q %q %q", Times(5), Times(432.1), Times(12345))
	}
}

func TestWhatIsNotAPlanIsRefused(t *testing.T) {
	bad := map[string]string{
		"empty":            "",
		"not JSON":         "Seq Scan on users",
		"empty list":       "[]",
		"a number":         "42",
		"no plan":          `[{"Execution Time": 1}]`,
		"plan not object":  `[{"Plan": 3}]`,
		"no node type":     `[{"Plan": {"Total Cost": 3}}]`,
		"child no type":    `[{"Plan": {"Node Type": "Result", "Plans": [{"Total Cost": 1}]}}]`,
		"truncated":        analyzedJoin[:200],
		"list of numbers":  `[1, 2]`,
		"object of arrays": `{"Plan": []}`,
	}

	for name, text := range bad {
		if p, err := ParsePostgres(text); err == nil || p != nil {
			t.Errorf("%s was taken for a plan", name)
		}
	}
}

func TestEveryPrefixOfAPlanIsRefusedWithoutPanicking(t *testing.T) {
	for i := 0; i < len(analyzedJoin); i++ {
		// a prefix is never a whole document, so it must be an error and not a crash
		if p, err := ParsePostgres(analyzedJoin[:i]); err == nil && p == nil {
			t.Fatalf("prefix %d: no plan and no error", i)
		}
	}
}

func TestAPlanThatIsTooDeepOrTooLargeIsRefused(t *testing.T) {
	deep := strings.Repeat(`{"Node Type":"Result","Plans":[`, maxDepth+5) + `{"Node Type":"Result"}` + strings.Repeat("]}", maxDepth+5)
	if _, err := ParsePostgres(`[{"Plan":` + deep + `}]`); err == nil {
		t.Error("a plan nested past the limit was read")
	}

	fine := strings.Repeat(`{"Node Type":"Result","Plans":[`, 50) + `{"Node Type":"Result"}` + strings.Repeat("]}", 50)
	if p, err := ParsePostgres(`[{"Plan":` + fine + `}]`); err != nil || p.Nodes != 51 {
		t.Errorf("a plan of 51 steps: %v", err)
	}

	if _, err := ParsePostgres(strings.Repeat(" ", maxDocument+1)); err == nil {
		t.Error("a document past the size limit was read")
	}
}

func TestAbsurdNumbersDoNotBreakTheAnalysis(t *testing.T) {
	text := `[{"Plan":{"Node Type":"Seq Scan","Relation Name":"t","Startup Cost":-5,"Total Cost":1e999,"Plan Rows":-1,"Plan Width":4,
	"Actual Startup Time":0,"Actual Total Time":1e308,"Actual Rows":1e308,"Actual Loops":1e308,"Rows Removed by Filter":1e308},"Execution Time":0}]`

	p, err := ParsePostgres(text)
	if err != nil {
		t.Fatalf("%v", err)
	}

	for _, v := range []float64{p.Total, p.Root.Share, p.Root.Exclusive, p.Root.Ratio} {
		if math.IsNaN(v) {
			t.Errorf("NaN in %+v", p.Root)
		}
	}

	// and the text can still be written
	if p.Text(nil) == "" {
		t.Error("no text")
	}
}

func TestLooksLikePostgres(t *testing.T) {
	if !LooksLikePostgres(analyzedJoin) || !LooksLikePostgres("  \n"+analyzedJoin) {
		t.Error("a plan was not recognised")
	}

	for _, text := range []string{"", "[]", `{"a":1}`, "QUERY PLAN", `[{"Plan":1}]`, "Seq Scan on users  (cost=0.00..1.00 rows=1 width=4)"} {
		if LooksLikePostgres(text) {
			t.Errorf("%q was taken for a plan", text)
		}
	}
}

func TestParserFor(t *testing.T) {
	if parse, ok := ParserFor("postgres"); !ok || parse == nil {
		t.Error("PostgreSQL has a parser")
	}

	for _, provider := range []string{"mysql", "sqlite3", "", "mssql"} {
		if _, ok := ParserFor(provider); ok {
			t.Errorf("%q has no parser yet", provider)
		}
	}
}

func TestAnalyzeAgainWithOtherLimits(t *testing.T) {
	p := parse(t, analyzedJoin)

	scan := find(p, "Seq Scan")
	if scan.Flags.Has(FlagUnderestimate) {
		t.Fatal("5 times is under the limit of 10")
	}

	p.Analyze(Options{MisestimateRatio: 3, HotShare: 0.9})

	if !scan.Flags.Has(FlagUnderestimate) || scan.Flags.Has(FlagHot) {
		t.Errorf("limits of 3 and 90%%: %v", FlagNames(scan.Flags))
	}

	// the flags are worked out again, not added to
	p.Analyze(DefaultOptions())

	if scan.Flags.Has(FlagUnderestimate) || !scan.Flags.Has(FlagHot) {
		t.Errorf("%v", FlagNames(scan.Flags))
	}

	var nilPlan *Plan

	nilPlan.Analyze(DefaultOptions()) // must not panic

	if nilPlan.Rows(nil) != nil {
		t.Error("rows of nothing")
	}
}
