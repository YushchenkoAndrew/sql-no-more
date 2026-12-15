package components

import (
	"testing"

	"github.com/jorgerojas26/lazysql/internal/plan"
)

func navOf(t *testing.T, text string) *planNav {
	t.Helper()

	p, err := plan.ParsePostgres(text)
	if err != nil {
		t.Fatal(err)
	}

	return newPlanNav(p)
}

// navPlan: a hash join whose seq scan is the slowest step and whose hash has an
// index scan below it.
const navPlan = `[{"Plan":{"Node Type":"Hash Join","Join Type":"Inner","Startup Cost":35,"Total Cost":120,"Plan Rows":10,"Plan Width":40,
"Actual Startup Time":1,"Actual Total Time":50,"Actual Rows":12,"Actual Loops":1,"Plans":[
{"Node Type":"Seq Scan","Parent Relationship":"Outer","Relation Name":"orders","Alias":"o","Startup Cost":0,"Total Cost":70,"Plan Rows":1000,"Plan Width":20,
 "Actual Startup Time":0.01,"Actual Total Time":45,"Actual Rows":1000,"Actual Loops":1},
{"Node Type":"Hash","Parent Relationship":"Inner","Startup Cost":20,"Total Cost":20,"Plan Rows":100,"Plan Width":20,
 "Actual Startup Time":1,"Actual Total Time":1,"Actual Rows":100,"Actual Loops":1,"Plans":[
 {"Node Type":"Index Scan","Parent Relationship":"Outer","Relation Name":"users","Alias":"u","Index Name":"users_pkey","Startup Cost":0.1,"Total Cost":19,
  "Plan Rows":100,"Plan Width":20,"Actual Startup Time":0.02,"Actual Total Time":0.9,"Actual Rows":100,"Actual Loops":1}]}]},"Execution Time":51}]`

func TestPlanNavStartsOnTheSlowestStep(t *testing.T) {
	nav := navOf(t, navPlan)

	if got := nav.current(); got == nil || got.Type != "Seq Scan" {
		t.Errorf("the cursor starts on %v", got)
	}

	if len(nav.rows) != 4 {
		t.Errorf("%d rows", len(nav.rows))
	}
}

func TestPlanNavMoveStaysInsideThePlan(t *testing.T) {
	nav := navOf(t, navPlan)

	nav.move(-100)

	if nav.cursor != 0 {
		t.Errorf("top: %d", nav.cursor)
	}

	nav.move(100)

	if nav.cursor != 3 {
		t.Errorf("bottom: %d", nav.cursor)
	}

	nav.top()
	nav.move(2)

	if nav.current().Type != "Hash" {
		t.Errorf("%s", nav.current().Type)
	}

	nav.bottom()

	if nav.current().Type != "Index Scan" {
		t.Errorf("%s", nav.current().Type)
	}
}

func TestPlanNavFoldHidesWhatIsBelow(t *testing.T) {
	nav := navOf(t, navPlan)

	nav.top()

	if !nav.fold() || len(nav.rows) != 1 || !nav.rows[0].Folded {
		t.Fatalf("folding the root: %d rows", len(nav.rows))
	}

	// opening it again lists the steps and keeps the cursor on the root
	if !nav.fold() || len(nav.rows) != 4 || nav.current().Type != "Hash Join" {
		t.Errorf("%d rows at %s", len(nav.rows), nav.current().Type)
	}

	// a step with nothing below it cannot be folded
	nav.bottom()

	if nav.fold() || len(nav.rows) != 4 {
		t.Errorf("a leaf was folded")
	}

	// folding the hash keeps the cursor on it, and the index scan is gone
	nav.move(-1)

	if nav.current().Type != "Hash" || !nav.fold() || len(nav.rows) != 3 || nav.current().Type != "Hash" {
		t.Errorf("%d rows at %s", len(nav.rows), nav.current().Type)
	}
}

func TestPlanNavNextWarningRevealsAHiddenStepAndGoesRound(t *testing.T) {
	nav := navOf(t, navPlan)

	// the flagged steps of this plan: the seq scan (hottest, hot, seq scan) and the
	// join (its estimate of 10 rows was 12: not a warning), so the seq scan only
	flagged := 0

	nav.plan.Root.Walk(func(n *plan.Node) bool {
		if n.Flags.Warning() {
			flagged++
		}

		return true
	})

	if flagged < 1 {
		t.Fatal("the plan has nothing to look at")
	}

	// fold the join: the seq scan is hidden
	nav.top()
	nav.fold()

	if len(nav.rows) != 1 {
		t.Fatalf("%d rows", len(nav.rows))
	}

	if !nav.nextWarning(1) || nav.current().Type != "Seq Scan" || len(nav.rows) != 4 {
		t.Errorf("the hidden step was not revealed: %d rows at %v", len(nav.rows), nav.current())
	}

	// going on goes round to a flagged step again, and backwards works too
	if !nav.nextWarning(1) || !nav.current().Flags.Warning() {
		t.Errorf("round: %v", nav.current())
	}

	if !nav.nextWarning(-1) || !nav.current().Flags.Warning() {
		t.Errorf("back: %v", nav.current())
	}
}

func TestPlanNavNextWarningInAPlanWithNone(t *testing.T) {
	nav := navOf(t, `[{"Plan":{"Node Type":"Result","Startup Cost":0,"Total Cost":0,"Plan Rows":1,"Plan Width":4}}]`)

	// a plan that was not run has no times, so no step is the slowest
	if nav.nextWarning(1) {
		t.Errorf("the step %v needs a look in a plan with nothing in it", nav.current())
	}
}

func TestPlanNavFollowScrollsTheWindow(t *testing.T) {
	nav := navOf(t, navPlan)

	nav.top()
	nav.follow(2)

	if nav.offset != 0 {
		t.Errorf("%d", nav.offset)
	}

	nav.bottom()
	nav.follow(2)

	if nav.offset != 2 {
		t.Errorf("offset %d", nav.offset)
	}

	// a window taller than the plan shows it all
	nav.follow(50)

	if nav.offset != 0 {
		t.Errorf("offset %d", nav.offset)
	}

	nav.follow(0) // no room: nothing changes, nothing crashes
}
