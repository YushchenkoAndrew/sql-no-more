package plan

// Status is what happened to a step between two plans of the same query.
type Status uint8

const (
	// StatusSame: the step is in both plans.
	StatusSame Status = iota
	// StatusAdded: the step is only in the new plan.
	StatusAdded
)

// Delta is what changed in a step of the new plan.
type Delta struct {
	Status Status
	// Previous is the step of the old plan that this one was matched with, nil for
	// an added step.
	Previous *Node
	// Exclusive and Inclusive are the change in time (or cost), Rows the change in
	// the rows that the step produced, in the new plan minus the old one.
	Exclusive, Inclusive, Rows float64
}

// Comparison is a new plan set against the old one of the same query.
type Comparison struct {
	Previous, Current *Plan
	// Deltas has an entry for every step of the new plan.
	Deltas map[*Node]Delta
	// Removed are the steps of the old plan that the new one does not have.
	Removed []*Node
	// Execution, Planning and Cost are the change in the whole plan: the new
	// minus the old, in milliseconds (zero when one of the two did not say) and
	// in cost.
	Execution, Planning, Cost float64
	// SameBasis is false when one plan was run and the other was not: their
	// times cannot be set against each other.
	SameBasis bool
}

// Compare sets plan against the previous plan of the same query. Steps are
// matched from the root down: the roots are matched whatever they are, and below
// them a step is matched with a step of the same kind that reads the same thing
// (in the order they come); what has no match is added or removed.
func Compare(previous, current *Plan) *Comparison {
	if previous == nil || current == nil || previous.Root == nil || current.Root == nil {
		return nil
	}

	c := &Comparison{
		Previous:  previous,
		Current:   current,
		Deltas:    make(map[*Node]Delta, current.Nodes),
		SameBasis: previous.Basis == current.Basis,
		Cost:      current.Root.TotalCost - previous.Root.TotalCost,
	}

	if previous.Analyzed && current.Analyzed {
		c.Execution = current.Execution - previous.Execution
		c.Planning = current.Planning - previous.Planning
	}

	c.match(previous.Root, current.Root)

	return c
}

// key is what makes two steps the same step in two plans.
func key(n *Node) string {
	return n.Type + "\x00" + n.JoinType + "\x00" + n.Relation + "\x00" + n.Index
}

func (c *Comparison) match(old, now *Node) {
	delta := Delta{Previous: old}

	if c.SameBasis {
		delta.Exclusive = now.Exclusive - old.Exclusive
		delta.Inclusive = now.Inclusive - old.Inclusive
	}

	delta.Rows = now.RowsTotal - old.RowsTotal
	c.Deltas[now] = delta

	used := make([]bool, len(old.Children))

	for _, child := range now.Children {
		found := -1

		for i, candidate := range old.Children {
			if !used[i] && key(candidate) == key(child) {
				found = i

				break
			}
		}

		if found < 0 {
			child.Walk(func(n *Node) bool {
				c.Deltas[n] = Delta{Status: StatusAdded}

				return true
			})

			continue
		}

		used[found] = true
		c.match(old.Children[found], child)
	}

	for i, candidate := range old.Children {
		if !used[i] {
			c.Removed = append(c.Removed, candidate)
		}
	}
}
