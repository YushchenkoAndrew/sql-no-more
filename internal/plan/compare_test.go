package plan

import "testing"

// the same query once the index exists: the seq scan of orders becomes an index scan.
const improvedJoin = `[{"Plan":{"Node Type":"Hash Join","Join Type":"Inner","Startup Cost":35.0,"Total Cost":60.5,
"Plan Rows":4000,"Plan Width":40,"Actual Startup Time":1.0,"Actual Total Time":9.0,"Actual Rows":4321,"Actual Loops":1,
"Plans":[
{"Node Type":"Index Scan","Parent Relationship":"Outer","Relation Name":"orders","Schema":"public","Alias":"o","Index Name":"orders_status_idx",
 "Startup Cost":0,"Total Cost":30,"Plan Rows":5000,"Plan Width":20,"Actual Startup Time":0.01,"Actual Total Time":4.0,
 "Actual Rows":5000,"Actual Loops":1},
{"Node Type":"Hash","Parent Relationship":"Inner","Startup Cost":20,"Total Cost":20,"Plan Rows":100,"Plan Width":20,
 "Actual Startup Time":3.0,"Actual Total Time":3.0,"Actual Rows":100,"Actual Loops":1,"Plans":[
 {"Node Type":"Index Scan","Parent Relationship":"Outer","Relation Name":"users","Schema":"public","Alias":"u",
  "Index Name":"users_pkey","Startup Cost":0.1,"Total Cost":19,"Plan Rows":100,"Plan Width":20,
  "Actual Startup Time":0.02,"Actual Total Time":2.5,"Actual Rows":100,"Actual Loops":1}]}]},
"Planning Time":0.4,"Execution Time":10.0}]`

func TestCompareAFasterPlan(t *testing.T) {
	before := parse(t, analyzedJoin)
	after := parse(t, improvedJoin)

	c := Compare(before, after)
	if c == nil || !c.SameBasis {
		t.Fatalf("%+v", c)
	}

	if !near(c.Execution, -42) || !near(c.Planning, -0.1) || !near(c.Cost, 60.5-120.5) {
		t.Errorf("execution %v planning %v cost %v", c.Execution, c.Planning, c.Cost)
	}

	// the join and the hash and the users scan are in both plans
	root := c.Deltas[after.Root]
	if root.Status != StatusSame || root.Previous != before.Root || !near(root.Inclusive, 9-50) {
		t.Errorf("%+v", root)
	}

	users := c.Deltas[find(after, "Hash").Children[0]]
	if users.Previous == nil || !near(users.Exclusive, 2.5-3.5) {
		t.Errorf("%+v", users)
	}

	// the seq scan on orders is gone; the index scan on orders is new
	var added *Node

	for n, d := range c.Deltas {
		if d.Status == StatusAdded {
			added = n
		}
	}

	if added == nil || added.Type != "Index Scan" || added.Relation != "public.orders" {
		t.Errorf("added %+v", added)
	}

	if len(c.Removed) != 1 || c.Removed[0].Type != "Seq Scan" {
		t.Errorf("removed %+v", c.Removed)
	}

	// every step of the new plan has an entry
	count := 0

	after.Root.Walk(func(n *Node) bool {
		if _, ok := c.Deltas[n]; !ok {
			t.Errorf("no delta for %s", n.Label())
		}

		count++

		return true
	})

	if count != len(c.Deltas) {
		t.Errorf("%d deltas for %d steps", len(c.Deltas), count)
	}
}

func TestCompareAPlanWithItself(t *testing.T) {
	a, b := parse(t, analyzedJoin), parse(t, analyzedJoin)

	c := Compare(a, b)

	if c.Execution != 0 || c.Cost != 0 || len(c.Removed) != 0 {
		t.Errorf("%+v", c)
	}

	for n, d := range c.Deltas {
		if d.Status != StatusSame || d.Exclusive != 0 || d.Rows != 0 || d.Previous == nil {
			t.Errorf("%s: %+v", n.Label(), d)
		}
	}
}

func TestCompareAPlanThatWasRunWithOneThatWasNot(t *testing.T) {
	estimated := parse(t, `[{"Plan":{"Node Type":"Seq Scan","Relation Name":"t","Startup Cost":0,"Total Cost":10,"Plan Rows":5,"Plan Width":4}}]`)
	run := parse(t, `[{"Plan":{"Node Type":"Seq Scan","Relation Name":"t","Startup Cost":0,"Total Cost":12,"Plan Rows":5,"Plan Width":4,
	"Actual Startup Time":0,"Actual Total Time":3,"Actual Rows":5,"Actual Loops":1},"Execution Time":3.1}]`)

	c := Compare(estimated, run)

	if c.SameBasis || c.Execution != 0 {
		t.Errorf("%+v", c)
	}

	// no time against a cost: only the cost and the rows are compared
	d := c.Deltas[run.Root]
	if d.Exclusive != 0 || d.Inclusive != 0 || !near(c.Cost, 2) {
		t.Errorf("%+v cost %v", d, c.Cost)
	}
}

func TestCompareNeedsTwoPlans(t *testing.T) {
	p := parse(t, analyzedJoin)

	if Compare(nil, p) != nil || Compare(p, nil) != nil || Compare(&Plan{}, p) != nil {
		t.Error("a comparison of nothing")
	}
}

func TestCompareDifferentRootsAreStillMatched(t *testing.T) {
	a := parse(t, `[{"Plan":{"Node Type":"Seq Scan","Relation Name":"t","Startup Cost":0,"Total Cost":10,"Plan Rows":5,"Plan Width":4}}]`)
	b := parse(t, `[{"Plan":{"Node Type":"Index Scan","Relation Name":"t","Index Name":"i","Startup Cost":0,"Total Cost":4,"Plan Rows":5,"Plan Width":4}}]`)

	c := Compare(a, b)

	if d := c.Deltas[b.Root]; d.Previous != a.Root || d.Status != StatusSame {
		t.Errorf("%+v", d)
	}

	if !near(c.Cost, -6) {
		t.Errorf("%v", c.Cost)
	}
}
