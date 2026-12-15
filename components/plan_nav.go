package components

import "github.com/jorgerojas26/lazysql/internal/plan"

// planNav is where the cursor is in the tree of a plan, which steps are folded
// and what is on the screen. It draws nothing, so the rules of moving, folding
// and going to the next step that needs a look are tested alone.
type planNav struct {
	plan   *plan.Plan
	folded map[*plan.Node]bool
	rows   []plan.Row
	cursor int
	offset int
}

func newPlanNav(p *plan.Plan) *planNav {
	nav := &planNav{plan: p, folded: map[*plan.Node]bool{}}
	nav.rows = p.Rows(nav.folded)

	// the cursor starts on the step that took the most: that is what the
	// person opened the plan to find
	nav.cursor = 0

	for i, row := range nav.rows {
		if row.Node.Flags.Has(plan.FlagHottest) {
			nav.cursor = i
		}
	}

	return nav
}

// current is the step under the cursor.
func (n *planNav) current() *plan.Node {
	if n.cursor < 0 || n.cursor >= len(n.rows) {
		return nil
	}

	return n.rows[n.cursor].Node
}

func (n *planNav) move(delta int) {
	n.cursor = min(max(n.cursor+delta, 0), len(n.rows)-1)
}

func (n *planNav) top()    { n.cursor = 0 }
func (n *planNav) bottom() { n.cursor = len(n.rows) - 1 }

// rebuild lists the rows again after a fold, keeping the cursor on the same step
// (or the nearest one that is shown, when it is hidden by a fold above).
func (n *planNav) rebuild(keep *plan.Node) {
	n.rows = n.plan.Rows(n.folded)
	n.cursor = min(n.cursor, len(n.rows)-1)

	for i, row := range n.rows {
		if row.Node == keep {
			n.cursor = i

			return
		}
	}

	// the step is hidden: land on the one that hides it
	for parent := keep.Parent; parent != nil; parent = parent.Parent {
		for i, row := range n.rows {
			if row.Node == parent {
				n.cursor = i

				return
			}
		}
	}
}

// fold folds the step under the cursor, or opens it when it is folded. It reports
// false for a step that has nothing below it.
func (n *planNav) fold() bool {
	node := n.current()
	if node == nil || len(node.Children) == 0 {
		return false
	}

	if n.folded[node] {
		delete(n.folded, node)
	} else {
		n.folded[node] = true
	}

	n.rebuild(node)

	return true
}

// reveal opens every step above the node so that it is listed.
func (n *planNav) reveal(node *plan.Node) {
	for parent := node.Parent; parent != nil; parent = parent.Parent {
		delete(n.folded, parent)
	}

	n.rebuild(node)
}

// nextWarning moves the cursor to the next step (in the order of the plan, going
// round at the end) that has a flag that needs a look, or the previous one when
// direction is negative. A step that a fold hides is opened. It reports false
// when no step has such a flag.
func (n *planNav) nextWarning(direction int) bool {
	var order []*plan.Node

	n.plan.Root.Walk(func(node *plan.Node) bool {
		order = append(order, node)

		return true
	})

	current := n.current()
	at := 0

	for i, node := range order {
		if node == current {
			at = i
		}
	}

	for step := 1; step <= len(order); step++ {
		index := ((at+direction*step)%len(order) + len(order)) % len(order)
		node := order[index]

		if node.Flags.Warning() {
			n.reveal(node)

			return true
		}
	}

	return false
}

// follow scrolls so that the cursor is inside a window of height lines.
func (n *planNav) follow(height int) {
	if height < 1 {
		return
	}

	switch {
	case n.cursor < n.offset:
		n.offset = n.cursor
	case n.cursor >= n.offset+height:
		n.offset = n.cursor - height + 1
	}

	n.offset = min(max(n.offset, 0), max(len(n.rows)-height, 0))
}
