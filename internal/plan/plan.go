// Package plan is the plan of a query as a tree that the interface can draw and
// compare. It reads what a database says (PostgreSQL's EXPLAIN (FORMAT JSON) is
// the first dialect) into one shape, works out from it what the person is looking
// for (where the time went, which estimate was wrong, which scan reads a whole
// table) and compares two plans of the same query. It knows nothing of tview or
// of tables, so all of it is tested alone.
//
// Another database comes in by writing a parser that fills the same Node: the type
// of the step, what it reads, its estimated and actual rows, its cost and time,
// and its children. Everything the shape has no field for goes in Details, and is
// shown and copied as it is.
package plan

// Basis says what the shares of a plan are measured in.
type Basis uint8

const (
	// BasisCost is the estimated cost: the plan was not run.
	BasisCost Basis = iota
	// BasisTime is the time that was measured: the plan was run (ANALYZE).
	BasisTime
)

// Plan is a plan that was read.
type Plan struct {
	// Source is the dialect that was read ("postgres").
	Source string
	Root   *Node
	// Analyzed is true when the plan was run and the nodes carry actual rows and
	// times.
	Analyzed bool
	// Planning and Execution are the milliseconds the database says it took to
	// plan and to run. Both are zero when it did not say.
	Planning, Execution float64
	// Basis is what Node.Share is a share of.
	Basis Basis
	// Nodes is how many nodes there are.
	Nodes int
	// Total is what the shares are shares of: the milliseconds of the run, or the
	// cost of the root.
	Total float64
}

// Node is a step of a plan.
type Node struct {
	// Type is what the step does: "Seq Scan", "Hash Join", "Index Only Scan".
	Type string
	// Relation is the table the step reads (schema included when there is one),
	// Alias what it is called in the query, Index the index it uses.
	Relation, Alias, Index string
	// JoinType and Strategy narrow the type: "Left", "Hashed".
	JoinType, Strategy string
	// Relationship says how it hangs from its parent: "Outer", "Inner",
	// "InitPlan", "SubPlan", "Member".
	Relationship string
	// SubplanName is the name the database gives an InitPlan or SubPlan.
	SubplanName string

	StartupCost, TotalCost float64
	// PlanRows is the rows the planner expected out of each loop of the step.
	PlanRows  float64
	PlanWidth int

	// Actual is true when the step was run and has the values that follow.
	Actual bool
	// ActualRows, ActualStartup and ActualTotal are per loop, as the database
	// reports them; Loops is how many times the step ran.
	ActualRows, ActualStartup, ActualTotal, Loops float64

	// Workers are the parallel workers the step launched (Gather and the like).
	WorkersPlanned, WorkersLaunched int

	// Filter conditions and what they did, in the words of the database.
	Filter, IndexCond, RecheckCond, JoinFilter, HashCond, MergeCond string
	// RowsRemovedByFilter is the rows that the filter threw away in each loop, as
	// the database reports it.
	RowsRemovedByFilter float64
	// SpillsToDisk says the step had to use disk (a sort that did not fit in
	// memory, a hash in several batches).
	SpillsToDisk bool

	// Details is every other property, ready to show, in a stable order.
	Details []Detail

	Parent   *Node
	Children []*Node

	// What follows is worked out by Analyze.

	// Inclusive is the step with everything below it, Exclusive the step alone.
	// Both are in milliseconds for a plan that was run and in cost for one that
	// was not (see Plan.Basis). In a parallel step they are the time the person
	// waited, not the time of the workers added up.
	Inclusive, Exclusive float64
	// Share is Exclusive as a part of Plan.Total.
	Share float64
	// RowsTotal is the rows the step produced over all of its loops.
	RowsTotal float64
	// Ratio is by how many times the planner was wrong about the rows (at least
	// 1), and Under says the step produced more rows than expected.
	Ratio float64
	Under bool
	// Flags is what the person should look at in the step.
	Flags Flags
}

// Detail is a property of a step that has no field of its own.
type Detail struct {
	Name, Value string
}

// Flag is one of the things worth the person's attention in a step.
type Flag uint16

const (
	// FlagSeqScan: the step reads the whole table.
	FlagSeqScan Flag = 1 << iota
	// FlagIndex: the step uses an index (information, not a warning).
	FlagIndex
	// FlagHot: the step alone took a large share of the plan.
	FlagHot
	// FlagHottest: the step that took the most.
	FlagHottest
	// FlagUnderestimate: the planner expected far fewer rows than there were.
	FlagUnderestimate
	// FlagOverestimate: the planner expected far more rows than there were.
	FlagOverestimate
	// FlagWasted: the step read many rows and threw most of them away.
	FlagWasted
	// FlagSpill: the step used disk.
	FlagSpill
	// FlagLoops: the step ran very many times.
	FlagLoops
)

// Flags is a set of Flag.
type Flags uint16

// Has says whether f has the flag.
func (f Flags) Has(flag Flag) bool { return f&Flags(flag) != 0 }

// Warning says whether f has any flag that is a problem to look at (the index
// mark is not one).
func (f Flags) Warning() bool { return f&^Flags(FlagIndex) != 0 }

// Options are the limits that decide the flags.
type Options struct {
	// HotShare is the share of the plan from which a step is hot (0.25).
	HotShare float64
	// MisestimateRatio is by how many times the rows must be off (10).
	MisestimateRatio float64
	// WastedRows is how many rows a step must discard, and WastedTimes how many
	// times what it kept, to be flagged (1000 and 10).
	WastedRows, WastedTimes float64
	// LoopCount is the loops from which a step is flagged (1000).
	LoopCount float64
}

// DefaultOptions are the limits used when none are given.
func DefaultOptions() Options {
	return Options{HotShare: 0.25, MisestimateRatio: 10, WastedRows: 1000, WastedTimes: 10, LoopCount: 1000}
}

// Walk calls visit for the node and all below it, parents first, in the order of
// the plan. It stops going down a node when visit returns false.
func (n *Node) Walk(visit func(*Node) bool) {
	if n == nil || !visit(n) {
		return
	}

	for _, child := range n.Children {
		child.Walk(visit)
	}
}

// Label is the step as one line says it: "Seq Scan on users u", "Index Scan using
// users_pkey on users".
func (n *Node) Label() string {
	label := n.Type

	if n.JoinType != "" && n.JoinType != "Inner" {
		label = n.JoinType + " " + label
	}

	if n.Index != "" {
		label += " using " + n.Index
	}

	if n.Relation != "" {
		label += " on " + n.Relation

		if n.Alias != "" && n.Alias != baseName(n.Relation) {
			label += " " + n.Alias
		}
	}

	if n.SubplanName != "" {
		label += " [" + n.SubplanName + "]"
	}

	return label
}

// baseName is the name of a relation without its schema.
func baseName(relation string) string {
	for i := len(relation) - 1; i >= 0; i-- {
		if relation[i] == '.' {
			return relation[i+1:]
		}
	}

	return relation
}
