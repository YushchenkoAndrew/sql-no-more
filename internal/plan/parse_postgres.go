package plan

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Limits on what is read: a plan is small, so a document that is not is not one.
const (
	maxDocument = 32 << 20
	maxDepth    = 400
	maxNodes    = 200000
	maxNumber   = 1e15
)

// ParserFor is the parser of the plans of a database, by the name of its provider
// ("postgres"). The second result is false when there is none.
func ParserFor(provider string) (func(text string) (*Plan, error), bool) {
	switch provider {
	case "postgres", "postgresql":
		return ParsePostgres, true
	}

	return nil, false
}

// LooksLikePostgres says whether text may be the JSON plan of PostgreSQL. It is
// a quick look, for a cell that may be one; ParsePostgres says for certain.
func LooksLikePostgres(text string) bool {
	text = strings.TrimSpace(text)
	if len(text) < 8 || len(text) > maxDocument {
		return false
	}

	return (text[0] == '[' || text[0] == '{') && strings.Contains(text, `"Plan"`) && strings.Contains(text, `"Node Type"`)
}

// ParsePostgres reads the result of EXPLAIN (FORMAT JSON) of PostgreSQL, with or
// without ANALYZE, and works out the rest (see Analyze).
func ParsePostgres(text string) (*Plan, error) {
	return ParsePostgresWith(text, DefaultOptions())
}

// ParsePostgresWith is ParsePostgres with limits of its own.
func ParsePostgresWith(text string, options Options) (*Plan, error) {
	if len(text) > maxDocument {
		return nil, errors.New("the plan is too large to read")
	}

	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()

	var document any
	if err := decoder.Decode(&document); err != nil {
		return nil, fmt.Errorf("not a JSON plan: %w", err)
	}

	// EXPLAIN gives an array with one object for the statement.
	if list, ok := document.([]any); ok {
		if len(list) == 0 {
			return nil, errors.New("the plan is empty")
		}

		document = list[0]
	}

	top, ok := document.(map[string]any)
	if !ok {
		return nil, errors.New("not a plan: expected an object")
	}

	root, ok := top["Plan"].(map[string]any)
	if !ok {
		return nil, errors.New(`not a plan: there is no "Plan"`)
	}

	plan := &Plan{Source: "postgres"}
	plan.Planning = number(top["Planning Time"])
	plan.Execution = number(top["Execution Time"])

	nodes := 0

	var err error

	plan.Root, err = postgresNode(root, nil, 0, &nodes)
	if err != nil {
		return nil, err
	}

	plan.Nodes = nodes
	plan.Analyzed = plan.Root.Actual

	plan.Analyze(options)

	return plan, nil
}

// postgresNode reads one node and the ones below it.
func postgresNode(object map[string]any, parent *Node, depth int, count *int) (*Node, error) {
	if depth > maxDepth {
		return nil, errors.New("the plan is nested too deeply to read")
	}

	*count++
	if *count > maxNodes {
		return nil, errors.New("the plan has too many steps to read")
	}

	node := &Node{Parent: parent}
	node.Type = text(object["Node Type"])

	if node.Type == "" {
		return nil, errors.New(`not a plan: a step has no "Node Type"`)
	}

	relation := text(object["Relation Name"])
	if schema := text(object["Schema"]); schema != "" && relation != "" {
		relation = schema + "." + relation
	}

	if relation == "" {
		// A CTE scan or a function scan names what it reads another way.
		relation = firstText(object, "CTE Name", "Function Name")
	}

	node.Relation = relation
	node.Alias = text(object["Alias"])
	node.Index = text(object["Index Name"])
	node.JoinType = text(object["Join Type"])
	node.Strategy = text(object["Strategy"])
	node.Relationship = text(object["Parent Relationship"])
	node.SubplanName = text(object["Subplan Name"])

	node.StartupCost = number(object["Startup Cost"])
	node.TotalCost = number(object["Total Cost"])
	node.PlanRows = number(object["Plan Rows"])
	node.PlanWidth = int(number(object["Plan Width"]))

	if _, ok := object["Actual Total Time"]; ok {
		node.Actual = true
		node.ActualRows = number(object["Actual Rows"])
		node.ActualStartup = number(object["Actual Startup Time"])
		node.ActualTotal = number(object["Actual Total Time"])
		node.Loops = number(object["Actual Loops"])
	}

	node.WorkersPlanned = int(number(object["Workers Planned"]))
	node.WorkersLaunched = int(number(object["Workers Launched"]))

	node.Filter = text(object["Filter"])
	node.IndexCond = text(object["Index Cond"])
	node.RecheckCond = text(object["Recheck Cond"])
	node.JoinFilter = text(object["Join Filter"])
	node.HashCond = text(object["Hash Cond"])
	node.MergeCond = text(object["Merge Cond"])
	node.RowsRemovedByFilter = number(object["Rows Removed by Filter"]) + number(object["Rows Removed by Join Filter"])

	node.SpillsToDisk = text(object["Sort Space Type"]) == "Disk" ||
		number(object["Hash Batches"]) > 1 ||
		strings.Contains(strings.ToLower(text(object["Sort Method"])), "external")

	node.Details = postgresDetails(object)

	if plans, ok := object["Plans"].([]any); ok {
		for _, entry := range plans {
			childObject, ok := entry.(map[string]any)
			if !ok {
				continue
			}

			child, err := postgresNode(childObject, node, depth+1, count)
			if err != nil {
				return nil, err
			}

			node.Children = append(node.Children, child)
		}
	}

	return node, nil
}

// fields that have a place of their own, and are not details.
var postgresStructured = map[string]bool{
	"Node Type": true, "Relation Name": true, "Schema": true, "Alias": true, "Index Name": true,
	"Join Type": true, "Strategy": true, "Parent Relationship": true, "Subplan Name": true,
	"Startup Cost": true, "Total Cost": true, "Plan Rows": true, "Plan Width": true,
	"Actual Startup Time": true, "Actual Total Time": true, "Actual Rows": true, "Actual Loops": true,
	"Workers Planned": true, "Workers Launched": true, "Plans": true, "CTE Name": true, "Function Name": true,
	"Filter": true, "Index Cond": true, "Recheck Cond": true, "Join Filter": true, "Hash Cond": true, "Merge Cond": true,
	"Rows Removed by Filter": true,
}

// postgresFirst are the details worth reading first, in the order to show them.
var postgresFirst = []string{
	"Output", "Sort Key", "Group Key", "Sort Method", "Sort Space Used", "Sort Space Type",
	"Hash Batches", "Original Hash Batches", "Peak Memory Usage", "Rows Removed by Index Recheck",
	"Rows Removed by Join Filter", "Heap Fetches", "Exact Heap Blocks", "Lossy Heap Blocks",
	"Shared Hit Blocks", "Shared Read Blocks", "Shared Dirtied Blocks", "Shared Written Blocks",
	"Temp Read Blocks", "Temp Written Blocks", "Scan Direction", "Parallel Aware", "Async Capable",
}

// postgresDetails is the properties of a node that have no field, the ones in
// postgresFirst first and the others by name.
func postgresDetails(object map[string]any) []Detail {
	var details []Detail

	taken := map[string]bool{}

	add := func(name string) {
		value, ok := object[name]
		if !ok || taken[name] || postgresStructured[name] {
			return
		}

		taken[name] = true

		if shown := detailText(value); shown != "" {
			details = append(details, Detail{Name: name, Value: shown})
		}
	}

	for _, name := range postgresFirst {
		add(name)
	}

	var rest []string

	for name := range object {
		if !taken[name] && !postgresStructured[name] {
			rest = append(rest, name)
		}
	}

	sort.Strings(rest)

	for _, name := range rest {
		add(name)
	}

	return details
}

// detailText is a property as a line of text: numbers without noise, lists joined.
func detailText(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case json.Number:
		return v.String()
	case []any:
		parts := make([]string, 0, len(v))

		for _, item := range v {
			if shown := detailText(item); shown != "" {
				parts = append(parts, shown)
			}
		}

		return strings.Join(parts, ", ")
	default:
		var buffer bytes.Buffer

		encoder := json.NewEncoder(&buffer)
		encoder.SetEscapeHTML(false)

		if err := encoder.Encode(v); err != nil {
			return ""
		}

		return strings.TrimSpace(buffer.String())
	}
}

func text(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case []any:
		return detailText(v)
	}

	return ""
}

func firstText(object map[string]any, names ...string) string {
	for _, name := range names {
		if shown := text(object[name]); shown != "" {
			return shown
		}
	}

	return ""
}

// number is a JSON number as a float; anything else is 0, and so is a value that
// is not finite. A value beyond what a plan can hold (more than 1e15 rows or
// milliseconds) is cut there, so that working with it cannot overflow.
func number(value any) float64 {
	n, ok := value.(json.Number)
	if !ok {
		return 0
	}

	f, err := n.Float64()
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}

	return math.Max(math.Min(f, maxNumber), -maxNumber)
}
