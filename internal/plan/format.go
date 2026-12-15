package plan

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Row is a step as a line of the tree: the node and the lines that join it to its
// parent.
type Row struct {
	Node *Node
	// Prefix is the drawing before the label ("│  ├─ ").
	Prefix string
	Depth  int
	// Folded says the step has children that are not listed.
	Folded bool
}

// Rows is the steps of the plan as the lines of a tree, parents first, leaving
// out what is below a step that is folded.
func (p *Plan) Rows(folded map[*Node]bool) []Row {
	if p == nil || p.Root == nil {
		return nil
	}

	var rows []Row

	var walk func(n *Node, prefix, childPrefix string, depth int)

	walk = func(n *Node, prefix, childPrefix string, depth int) {
		hidden := folded[n] && len(n.Children) > 0
		rows = append(rows, Row{Node: n, Prefix: prefix, Depth: depth, Folded: hidden})

		if hidden {
			return
		}

		for i, child := range n.Children {
			if i == len(n.Children)-1 {
				walk(child, childPrefix+"└─ ", childPrefix+"   ", depth+1)
			} else {
				walk(child, childPrefix+"├─ ", childPrefix+"│  ", depth+1)
			}
		}
	}

	walk(p.Root, "", "", 0)

	return rows
}

// Millis is a time in milliseconds as a person reads it.
func Millis(ms float64) string {
	switch {
	case ms <= 0:
		return "0 ms"
	case ms < 0.01:
		return "<0.01 ms"
	case ms < 10:
		return strconv.FormatFloat(ms, 'f', 2, 64) + " ms"
	case ms < 100:
		return strconv.FormatFloat(ms, 'f', 1, 64) + " ms"
	case ms < 1000:
		return strconv.FormatFloat(ms, 'f', 0, 64) + " ms"
	case ms < 60000:
		return strconv.FormatFloat(ms/1000, 'f', 2, 64) + " s"
	}

	seconds := int(math.Round(ms / 1000))

	return fmt.Sprintf("%d min %d s", seconds/60, seconds%60)
}

// Count is a number of rows with its thousands apart.
func Count(n float64) string {
	if n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
		return "?"
	}

	if n >= 1e15 {
		return strconv.FormatFloat(n, 'g', 3, 64)
	}

	digits := strconv.FormatInt(int64(math.Round(n)), 10)

	var out strings.Builder

	for i, digit := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			out.WriteByte(',')
		}

		out.WriteRune(digit)
	}

	return out.String()
}

// Percent is a share as a percentage, with a decimal for a small one.
func Percent(share float64) string {
	switch {
	case share <= 0:
		return "0%"
	case share < 0.001:
		return "<0.1%"
	case share < 0.1:
		return strconv.FormatFloat(share*100, 'f', 1, 64) + "%"
	}

	return strconv.FormatFloat(share*100, 'f', 0, 64) + "%"
}

// Times is by how many times the planner was wrong, as "×12".
func Times(ratio float64) string {
	if ratio >= 100 {
		return "×" + Count(ratio)
	}

	return "×" + strconv.FormatFloat(ratio, 'f', 1, 64)
}

// RowsText says the rows of a step: what the planner expected and, when the plan
// was run, what came out.
func (p *Plan) RowsText(n *Node) string {
	if p.Basis != BasisTime || !n.Actual {
		return "rows ~" + Count(n.PlanRows)
	}

	if n.Loops <= 0 {
		return "never run"
	}

	text := "rows " + Count(n.PlanRows) + " → " + Count(n.ActualRows)

	if n.Ratio >= 2 {
		if n.Under {
			text += " (" + Times(n.Ratio) + " more)"
		} else {
			text += " (" + Times(n.Ratio) + " fewer)"
		}
	}

	return text
}

// Summary is the numbers of a step in one line: rows, time and share.
func (p *Plan) Summary(n *Node) string {
	parts := []string{p.RowsText(n)}

	if p.Basis == BasisTime {
		if n.Actual && n.Loops > 0 {
			parts = append(parts, Millis(n.Exclusive))
		}
	} else {
		parts = append(parts, "cost "+strconv.FormatFloat(n.Exclusive, 'f', 2, 64))
	}

	if n.Share > 0 {
		parts = append(parts, Percent(n.Share))
	}

	if n.Actual && n.Loops > 1 {
		parts = append(parts, "×"+Count(n.Loops)+" loops")
	}

	return strings.Join(parts, " · ")
}

// FlagReason says why a step has a flag, in a sentence.
func (p *Plan) FlagReason(n *Node, flag Flag) string {
	switch flag {
	case FlagSeqScan:
		return "reads the whole table"
	case FlagIndex:
		return "uses an index"
	case FlagHot:
		return "took " + Percent(n.Share) + " of the " + p.basisName() + " by itself"
	case FlagHottest:
		return "took the most of the " + p.basisName() + ", by itself"
	case FlagUnderestimate:
		return "the planner expected " + Count(n.PlanRows) + " rows and got " + Count(n.ActualRows) + " (" + Times(n.Ratio) + " more)"
	case FlagOverestimate:
		return "the planner expected " + Count(n.PlanRows) + " rows and got " + Count(n.ActualRows) + " (" + Times(n.Ratio) + " fewer)"
	case FlagWasted:
		return "read " + Count(n.RowsRemovedByFilter*n.Loops+n.RowsTotal) + " rows and threw " + Count(n.RowsRemovedByFilter*n.Loops) + " away"
	case FlagSpill:
		return "used disk: it did not fit in memory"
	case FlagLoops:
		return "ran " + Count(n.Loops) + " times"
	}

	return ""
}

func (p *Plan) basisName() string {
	if p.Basis == BasisTime {
		return "time"
	}

	return "cost"
}

// flagOrder is the order flags are told in: what matters most first.
var flagOrder = []Flag{FlagHottest, FlagHot, FlagUnderestimate, FlagOverestimate, FlagWasted, FlagSpill, FlagLoops, FlagSeqScan, FlagIndex}

// FlagNames is the short words for the flags of a step, most important first.
func FlagNames(flags Flags) []string {
	var names []string

	for _, flag := range flagOrder {
		if !flags.Has(flag) {
			continue
		}

		switch flag {
		case FlagHottest:
			names = append(names, "hottest")
		case FlagHot:
			names = append(names, "hot")
		case FlagUnderestimate:
			names = append(names, "underestimate")
		case FlagOverestimate:
			names = append(names, "overestimate")
		case FlagWasted:
			names = append(names, "wasted rows")
		case FlagSpill:
			names = append(names, "disk")
		case FlagLoops:
			names = append(names, "many loops")
		case FlagSeqScan:
			names = append(names, "seq scan")
		case FlagIndex:
			names = append(names, "index")
		}
	}

	return names
}

// Flagged says the flags of a step in the order they are told, as pairs of the word
// and its reason.
func (p *Plan) Flagged(n *Node) []Detail {
	var out []Detail

	for _, flag := range flagOrder {
		if n.Flags.Has(flag) {
			out = append(out, Detail{Name: FlagNames(Flags(flag))[0], Value: p.FlagReason(n, flag)})
		}
	}

	return out
}

// Conditions are the conditions of a step that the database wrote, with their
// names, for the pane of details.
func (n *Node) Conditions() []Detail {
	var out []Detail

	for _, entry := range []Detail{
		{"Index Cond", n.IndexCond}, {"Recheck Cond", n.RecheckCond}, {"Filter", n.Filter},
		{"Join Filter", n.JoinFilter}, {"Hash Cond", n.HashCond}, {"Merge Cond", n.MergeCond},
	} {
		if entry.Value != "" {
			out = append(out, entry)
		}
	}

	return out
}

// Text is the plan as plain text for the clipboard: the tree, one step to a line,
// with the numbers of each, and the totals under it.
func (p *Plan) Text(folded map[*Node]bool) string {
	var out strings.Builder

	for _, row := range p.Rows(folded) {
		out.WriteString(row.Prefix)
		out.WriteString(row.Node.Label())

		if row.Folded {
			out.WriteString(" …")
		}

		out.WriteString("  (" + p.Summary(row.Node) + ")")

		if names := FlagNames(row.Node.Flags &^ Flags(FlagIndex)); len(names) > 0 {
			out.WriteString("  [" + strings.Join(names, ", ") + "]")
		}

		out.WriteByte('\n')
	}

	if p.Planning > 0 {
		out.WriteString("Planning: " + Millis(p.Planning) + "\n")
	}

	if p.Execution > 0 {
		out.WriteString("Execution: " + Millis(p.Execution) + "\n")
	}

	return out.String()
}
