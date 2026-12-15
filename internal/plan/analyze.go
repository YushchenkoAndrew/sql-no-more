package plan

import (
	"math"
	"strings"
)

// Analyze works out the rest of the plan from what the database said: the time or
// cost of each step alone and with what is below it, its share of the plan, how
// wrong the planner was about its rows, and the flags. It can be run again with
// other limits.
func (p *Plan) Analyze(options Options) {
	if p == nil || p.Root == nil {
		return
	}

	defaults := DefaultOptions()
	if options.HotShare <= 0 {
		options.HotShare = defaults.HotShare
	}

	if options.MisestimateRatio <= 1 {
		options.MisestimateRatio = defaults.MisestimateRatio
	}

	if options.WastedRows <= 0 {
		options.WastedRows = defaults.WastedRows
	}

	if options.WastedTimes <= 0 {
		options.WastedTimes = defaults.WastedTimes
	}

	if options.LoopCount <= 0 {
		options.LoopCount = defaults.LoopCount
	}

	p.Analyzed = p.Root.Actual
	p.Basis = BasisCost

	if p.Analyzed {
		p.Basis = BasisTime
	}

	p.measure(p.Root, 1)

	switch {
	case p.Basis == BasisCost:
		p.Total = p.Root.TotalCost
	case p.Execution > 0:
		p.Total = p.Execution
	default:
		p.Total = p.Root.Inclusive
	}

	var hottest *Node

	p.Root.Walk(func(n *Node) bool {
		n.Flags = 0

		if p.Total > 0 {
			n.Share = n.Exclusive / p.Total
		} else {
			n.Share = 0
		}

		p.estimate(n)
		p.flag(n, options)

		if n.Exclusive > 0 && (hottest == nil || n.Exclusive > hottest.Exclusive) {
			hottest = n
		}

		return true
	})

	if hottest != nil {
		hottest.Flags |= Flags(FlagHottest)
	}
}

// measure works out the time (or cost) of a node and of the nodes below it. The
// divisor is how many workers ran the node side by side: the time of a step under a
// Gather is what each worker spent, not what they spent all together.
func (p *Plan) measure(n *Node, divisor float64) {
	for _, child := range n.Children {
		childDivisor := divisor

		if strings.HasPrefix(n.Type, "Gather") {
			childDivisor = float64(n.WorkersLaunched + 1)
		}

		p.measure(child, childDivisor)
	}

	switch {
	case p.Basis == BasisCost:
		n.Inclusive = n.TotalCost
		n.RowsTotal = n.PlanRows
	case !n.Actual || n.Loops <= 0:
		// a step that did not run took no time
		n.Inclusive = 0
		n.RowsTotal = 0
	default:
		loops := math.Max(n.Loops/divisor, 1)
		n.Inclusive = n.ActualTotal * loops
		n.RowsTotal = n.ActualRows * n.Loops
	}

	below := 0.0
	for _, child := range n.Children {
		below += child.Inclusive
	}

	n.Exclusive = math.Max(n.Inclusive-below, 0)
}

// estimate works out by how many times the planner was wrong about the rows.
func (p *Plan) estimate(n *Node) {
	n.Ratio, n.Under = 1, false

	if p.Basis != BasisTime || !n.Actual || n.Loops <= 0 {
		return
	}

	expected := math.Max(n.PlanRows, 1)
	got := math.Max(n.ActualRows, 1)

	n.Under = got > expected
	n.Ratio = math.Max(expected, got) / math.Min(expected, got)
}

// flag sets what is worth looking at in a step.
func (p *Plan) flag(n *Node, options Options) {
	if strings.Contains(n.Type, "Seq Scan") {
		n.Flags |= Flags(FlagSeqScan)
	}

	if strings.Contains(n.Type, "Index") {
		n.Flags |= Flags(FlagIndex)
	}

	if p.Total > 0 && n.Share >= options.HotShare {
		n.Flags |= Flags(FlagHot)
	}

	if n.Ratio >= options.MisestimateRatio {
		switch {
		case n.Under:
			n.Flags |= Flags(FlagUnderestimate)
		case !underLimit(n):
			// A step below a Limit is stopped early, so it gives fewer rows than
			// expected without the planner being wrong.
			n.Flags |= Flags(FlagOverestimate)
		}
	}

	if n.Actual && n.Loops > 0 {
		removed := n.RowsRemovedByFilter * n.Loops

		if removed >= options.WastedRows && removed >= options.WastedTimes*math.Max(n.RowsTotal, 1) {
			n.Flags |= Flags(FlagWasted)
		}

		if n.Loops >= options.LoopCount {
			n.Flags |= Flags(FlagLoops)
		}
	}

	if n.SpillsToDisk {
		n.Flags |= Flags(FlagSpill)
	}
}

// underLimit says whether a Limit is above the node.
func underLimit(n *Node) bool {
	for parent := n.Parent; parent != nil; parent = parent.Parent {
		if parent.Type == "Limit" {
			return true
		}
	}

	return false
}
