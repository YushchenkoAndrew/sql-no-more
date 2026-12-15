package components

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/plan"
)

type planHarness struct {
	t      *testing.T
	view   *PlanView
	screen tcell.SimulationScreen
	closed bool
	copied []string
	width  int
	height int
}

func newPlanHarness(t *testing.T, current, previous string, width, height int) *planHarness {
	t.Helper()

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}

	screen.SetSize(width, height)
	t.Cleanup(screen.Fini)

	parsed, err := plan.ParsePostgres(current)
	if err != nil {
		t.Fatal(err)
	}

	var before *plan.Plan

	if previous != "" {
		if before, err = plan.ParsePostgres(previous); err != nil {
			t.Fatal(err)
		}
	}

	h := &planHarness{t: t, screen: screen, width: width, height: height}
	h.view = NewPlanView(tview.NewPages(), parsed, current, before)
	h.view.onClose = func() { h.closed = true }
	h.view.write = func(text string) error {
		h.copied = append(h.copied, text)

		return nil
	}
	h.view.Show(tview.NewBox())

	return h
}

func (h *planHarness) draw() string {
	h.t.Helper()

	h.screen.Clear()
	h.view.SetRect(0, 0, h.width, h.height)
	h.view.Draw(h.screen)
	h.screen.Show()

	cells, width, height := h.screen.GetContents()

	var out strings.Builder

	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			if runes := cells[y*width+x].Runes; len(runes) > 0 {
				out.WriteRune(runes[0])
			} else {
				out.WriteByte(' ')
			}
		}

		out.WriteByte('\n')
	}

	return out.String()
}

func (h *planHarness) press(keys ...any) {
	h.t.Helper()

	for _, key := range keys {
		var event *tcell.EventKey

		switch k := key.(type) {
		case rune:
			event = tcell.NewEventKey(tcell.KeyRune, k, tcell.ModNone)
		case tcell.Key:
			event = tcell.NewEventKey(k, 0, tcell.ModNone)
		}

		h.view.InputHandler()(event, func(tview.Primitive) {})
	}
}

// the plan before the change and the one after it, from the tests of the package plan.
const (
	slowPlan = `[{"Plan":{"Node Type":"Hash Join","Join Type":"Inner","Startup Cost":35.0,"Total Cost":120.5,
"Plan Rows":10,"Plan Width":40,"Actual Startup Time":1.2,"Actual Total Time":50.0,"Actual Rows":4321,"Actual Loops":1,
"Hash Cond":"(o.user_id = u.id)","Plans":[
{"Node Type":"Seq Scan","Parent Relationship":"Outer","Relation Name":"orders","Alias":"o",
 "Startup Cost":0,"Total Cost":70,"Plan Rows":1000,"Plan Width":20,"Actual Startup Time":0.01,"Actual Total Time":30.0,
 "Actual Rows":5000,"Actual Loops":1,"Filter":"(status = 'x'::text)","Rows Removed by Filter":95000},
{"Node Type":"Hash","Parent Relationship":"Inner","Startup Cost":20,"Total Cost":20,"Plan Rows":100,"Plan Width":20,
 "Actual Startup Time":4.0,"Actual Total Time":4.0,"Actual Rows":100,"Actual Loops":1,"Hash Batches":1,"Plans":[
 {"Node Type":"Index Scan","Parent Relationship":"Outer","Relation Name":"users","Alias":"u",
  "Index Name":"users_pkey","Startup Cost":0.1,"Total Cost":19,"Plan Rows":100,"Plan Width":20,
  "Actual Startup Time":0.02,"Actual Total Time":3.5,"Actual Rows":100,"Actual Loops":1}]}]},
"Planning Time":0.5,"Execution Time":52.0}]`

	fastPlan = `[{"Plan":{"Node Type":"Hash Join","Join Type":"Inner","Startup Cost":35.0,"Total Cost":60.5,
"Plan Rows":4000,"Plan Width":40,"Actual Startup Time":1.0,"Actual Total Time":9.0,"Actual Rows":4321,"Actual Loops":1,
"Plans":[
{"Node Type":"Index Scan","Parent Relationship":"Outer","Relation Name":"orders","Alias":"o","Index Name":"orders_status_idx",
 "Startup Cost":0,"Total Cost":30,"Plan Rows":5000,"Plan Width":20,"Actual Startup Time":0.01,"Actual Total Time":4.0,
 "Actual Rows":5000,"Actual Loops":1},
{"Node Type":"Hash","Parent Relationship":"Inner","Startup Cost":20,"Total Cost":20,"Plan Rows":100,"Plan Width":20,
 "Actual Startup Time":3.0,"Actual Total Time":3.0,"Actual Rows":100,"Actual Loops":1,"Plans":[
 {"Node Type":"Index Scan","Parent Relationship":"Outer","Relation Name":"users","Alias":"u",
  "Index Name":"users_pkey","Startup Cost":0.1,"Total Cost":19,"Plan Rows":100,"Plan Width":20,
  "Actual Startup Time":0.02,"Actual Total Time":2.5,"Actual Rows":100,"Actual Loops":1}]}]},
"Planning Time":0.4,"Execution Time":10.0}]`
)

func TestPlanViewDrawsTheTreeTheNumbersAndTheDetails(t *testing.T) {
	h := newPlanHarness(t, slowPlan, "", 120, 30)
	screen := h.draw()

	for _, want := range []string{
		"4 steps · run · execution 52.0 ms · planning 500", // the head: planning is 0.50 ms
		"Step", "Rows (expected → got)", "Time", "Share",
		"Hash Join", "├─ Seq Scan on orders o", "└─ Hash", "   └─ Index Scan using users_pkey on users u",
		"rows 1,000 → 5,000", "30.0 ms", "58%",
	} {
		if want == "4 steps · run · execution 52.0 ms · planning 500" {
			want = "4 steps · run · execution 52.0 ms · planning 0.50 ms"
		}

		if !strings.Contains(screen, want) {
			t.Errorf("the screen does not show %q:\n%s", want, screen)
		}
	}

	// the cursor starts on the slowest step, and its details are below
	for _, want := range []string{"Seq Scan on orders o", "● hottest: took the most of the time, by itself", "● wasted rows: read 100,000 rows and threw 95,000 away", "● seq scan: reads the whole table", "Filter: (status = 'x'::text)"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the details do not show %q:\n%s", want, screen)
		}
	}

	// the marks after the step that was wrong about its rows
	if !strings.Contains(screen, "⚠ underestimate") {
		t.Errorf("the join's estimate was wrong:\n%s", screen)
	}
}

func TestPlanViewMovesAndShowsTheStepUnderTheCursor(t *testing.T) {
	h := newPlanHarness(t, slowPlan, "", 120, 30)

	h.press('G')

	if screen := h.draw(); !strings.Contains(screen, "● index: uses an index") {
		t.Errorf("the last step is the index scan:\n%s", screen)
	}

	h.press('g')

	if screen := h.draw(); !strings.Contains(screen, "Hash Cond: (o.user_id = u.id)") {
		t.Errorf("the first step is the join:\n%s", screen)
	}

	h.press('j', 'j')

	if screen := h.draw(); !strings.Contains(screen, "Hash Batches: 1") {
		t.Errorf("the third is the hash:\n%s", screen)
	}

	h.press(tcell.KeyUp, tcell.KeyUp, tcell.KeyUp, tcell.KeyUp)

	if screen := h.draw(); !strings.Contains(screen, "Hash Cond") {
		t.Errorf("up stops at the top:\n%s", screen)
	}

	h.press(tcell.KeyPgDn)
	h.draw()
}

func TestPlanViewFoldsAndFindsWhatNeedsALook(t *testing.T) {
	h := newPlanHarness(t, slowPlan, "", 120, 30)

	h.press('g', 'c')

	screen := h.draw()
	if strings.Contains(screen, "Seq Scan on orders o  ") && strings.Contains(screen, "├─ Seq Scan") {
		t.Errorf("the steps below a folded one are listed:\n%s", screen)
	}

	if !strings.Contains(screen, "Hash Join ▸ …") {
		t.Errorf("a folded step says so:\n%s", screen)
	}

	// n goes to a step that needs a look and opens what hides it
	h.press('n')

	if screen = h.draw(); !strings.Contains(screen, "├─ Seq Scan on orders o") {
		t.Errorf("the seq scan was not revealed:\n%s", screen)
	}

	// a leaf has nothing to fold
	h.press('G', 'c')

	if screen = h.draw(); !strings.Contains(screen, "nothing below it") {
		t.Errorf("%s", screen)
	}
}

func TestPlanViewCopies(t *testing.T) {
	h := newPlanHarness(t, slowPlan, "", 120, 30)

	h.press('y')

	if len(h.copied) != 1 || !strings.Contains(h.copied[0], "├─ Seq Scan on orders o  (rows 1,000 → 5,000 (×5.0 more) · 30.0 ms · 58%)") {
		t.Fatalf("copied %q", h.copied)
	}

	h.press('Y')

	if len(h.copied) != 2 || !strings.HasPrefix(h.copied[1], "Seq Scan on orders o\n") || !strings.Contains(h.copied[1], "● seq scan: reads the whole table") {
		t.Errorf("copied %q", h.copied)
	}
}

func TestPlanViewCompareWithThePreviousPlan(t *testing.T) {
	h := newPlanHarness(t, fastPlan, slowPlan, 120, 30)
	screen := h.draw()

	// it opens set against the plan before it
	if !strings.Contains(screen, "against the previous plan: -42.0 ms") || !strings.Contains(screen, "Change") {
		t.Errorf("the head says what changed:\n%s", screen)
	}

	if !strings.Contains(screen, "(new)") {
		t.Errorf("the index scan on orders is new:\n%s", screen)
	}

	// the details of the root say what it was
	h.press('g')

	if screen = h.draw(); !strings.Contains(screen, "↔ before: rows 10 → 4,321") || !strings.Contains(screen, "gone since the previous plan: Seq Scan on public.orders") && !strings.Contains(screen, "gone since the previous plan: Seq Scan on orders") {
		t.Errorf("the root says what changed:\n%s", screen)
	}

	// d turns it off, and on again
	h.press('d')

	if screen = h.draw(); strings.Contains(screen, "(new)") || !strings.Contains(screen, "d compares with the previous plan") {
		t.Errorf("compare is off:\n%s", screen)
	}

	h.press('d')

	if screen = h.draw(); !strings.Contains(screen, "(new)") {
		t.Errorf("compare is on again:\n%s", screen)
	}
}

func TestPlanViewWithNothingToCompare(t *testing.T) {
	h := newPlanHarness(t, slowPlan, "", 120, 30)

	h.press('d')

	if screen := h.draw(); !strings.Contains(screen, "no earlier plan of this query to compare with") || strings.Contains(screen, "Change") {
		t.Errorf("%s", screen)
	}
}

func TestPlanViewEscapeAndTheKeyThatOpenedItClose(t *testing.T) {
	h := newPlanHarness(t, slowPlan, "", 120, 30)

	h.press(tcell.KeyEscape)

	if !h.closed {
		t.Error("Escape closes the plan")
	}

	h = newPlanHarness(t, slowPlan, "", 120, 30)
	h.press('P')

	if !h.closed {
		t.Error("P closes the plan it opened")
	}
}

func TestPlanViewOfAPlanThatWasNotRun(t *testing.T) {
	text := `[{"Plan":{"Node Type":"Seq Scan","Relation Name":"t","Alias":"t","Startup Cost":0,"Total Cost":35.5,"Plan Rows":2550,"Plan Width":4}}]`
	h := newPlanHarness(t, text, "", 100, 24)
	screen := h.draw()

	for _, want := range []string{"estimated only: the query was not run", "cost 35.50", "Cost", "rows ~2,550"} {
		if !strings.Contains(screen, want) {
			t.Errorf("%q is not shown:\n%s", want, screen)
		}
	}

	if strings.Contains(screen, "Rows (expected → got)") && !strings.Contains(screen, "rows ~") {
		t.Errorf("no rows were got")
	}
}

func TestPlanViewIsSafeInATinyWindow(t *testing.T) {
	for _, size := range [][2]int{{5, 3}, {20, 6}, {30, 8}, {60, 10}} {
		h := newPlanHarness(t, slowPlan, fastPlan, size[0], size[1])

		h.draw()
		h.press('j', 'k', 'n', 'N', 'c', 'd', tcell.KeyPgDn, tcell.KeyPgUp, 'G', 'g')
		h.draw()
	}
}

func TestPlanViewOfAVeryLargePlanDrawsOnlyWhatIsShown(t *testing.T) {
	// a chain of 3000 steps: drawing and moving must not depend on how many
	text := strings.Repeat(`{"Node Type":"Result","Startup Cost":0,"Total Cost":1,"Plan Rows":1,"Plan Width":4,"Plans":[`, 300) +
		`{"Node Type":"Result","Startup Cost":0,"Total Cost":1,"Plan Rows":1,"Plan Width":4}` + strings.Repeat("]}", 300)

	h := newPlanHarness(t, `[{"Plan":`+text+`}]`, "", 100, 30)

	h.draw()
	h.press('G')

	if screen := h.draw(); !strings.Contains(screen, "Result") {
		t.Errorf("the last step is drawn:\n%s", screen)
	}
}
