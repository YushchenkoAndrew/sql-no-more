package components

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// This file makes the texts of the data preview: a tree for the plan of a
// query, and Markdown for rows. The functions here know nothing of the screen;
// the colors are put on by the caller.

// ---------------------------------------------------------------------------
// Rows as Markdown
// ---------------------------------------------------------------------------

// previewInlineMax is the length up to which a value stays in the table of a
// row. A longer value, or one with several lines, gets a block of its own.
const previewInlineMax = 60

// rowsMarkdown writes the rows as a Markdown document. One row is a table of
// its columns; several are a table each, under a heading with the number of the
// row. The values that are long or hold lines are written below as blocks, in
// full, and a block of JSON is indented.
func rowsMarkdown(title string, headers []string, rows [][]string, numbers []int) string {
	var out strings.Builder

	name := strings.TrimSpace(title)

	switch len(rows) {
	case 0:
		return "# " + firstNonEmpty(name, "Preview") + "\n\nNo rows.\n"
	case 1:
		label := fmt.Sprintf("row %d", numbers[0])
		if name != "" {
			label = name + " · " + label
		}

		out.WriteString("# " + label + "\n\n")
		writeRowMarkdown(&out, headers, rows[0], 2)
	default:
		label := fmt.Sprintf("%d rows", len(rows))
		if name != "" {
			label = name + " · " + label
		}

		out.WriteString("# " + label + "\n")

		for i, row := range rows {
			fmt.Fprintf(&out, "\n## Row %d\n\n", numbers[i])
			writeRowMarkdown(&out, headers, row, 3)
		}
	}

	return out.String()
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}

	return ""
}

// writeRowMarkdown writes the table of a row, and then the long values.
func writeRowMarkdown(out *strings.Builder, headers, row []string, level int) {
	var names, values []string

	type block struct{ name, value string }

	var blocks []block

	for i, value := range row {
		name := fmt.Sprintf("column %d", i+1)
		if i < len(headers) {
			name = headers[i]
		}

		if strings.ContainsAny(value, "\n\r") || utf8.RuneCountInString(value) > previewInlineMax || isJSONDocument(value) {
			blocks = append(blocks, block{name, value})
			continue
		}

		names = append(names, markdownCell(name))
		values = append(values, markdownCell(value))
	}

	if len(names) > 0 {
		writeMarkdownTable(out, []string{"Column", "Value"}, names, values)
	}

	for i, b := range blocks {
		if i > 0 || len(names) > 0 {
			out.WriteString("\n")
		}

		out.WriteString(strings.Repeat("#", level) + " " + b.name + "\n\n")
		writeMarkdownBlock(out, b.value)
	}
}

// isJSONDocument tells whether a value is a JSON object or list, which is
// easier to read indented in a block than squeezed in a cell.
func isJSONDocument(value string) bool {
	trimmed := strings.TrimSpace(value)

	return (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) && json.Valid([]byte(trimmed))
}

// markdownCell makes a value fit in a cell of a Markdown table.
func markdownCell(value string) string {
	value = strings.ReplaceAll(value, "|", `\|`)
	return strings.ReplaceAll(value, "\t", "  ")
}

// writeMarkdownTable writes a table of two columns, padded so that it reads
// well as plain text too.
func writeMarkdownTable(out *strings.Builder, head []string, left, right []string) {
	leftWidth, rightWidth := utf8.RuneCountInString(head[0]), utf8.RuneCountInString(head[1])

	for i := range left {
		leftWidth = max(leftWidth, utf8.RuneCountInString(left[i]))
		rightWidth = max(rightWidth, utf8.RuneCountInString(right[i]))
	}

	line := func(a, b string) {
		out.WriteString("| " + padRight(a, leftWidth) + " | " + padRight(b, rightWidth) + " |\n")
	}

	line(head[0], head[1])
	line(strings.Repeat("-", leftWidth), strings.Repeat("-", rightWidth))

	for i := range left {
		line(left[i], right[i])
	}
}

func padRight(text string, width int) string {
	if gap := width - utf8.RuneCountInString(text); gap > 0 {
		return text + strings.Repeat(" ", gap)
	}

	return text
}

// writeMarkdownBlock writes a value as a fenced block: JSON is indented, any
// other text is as it is.
func writeMarkdownBlock(out *strings.Builder, value string) {
	language := "text"

	trimmed := strings.TrimSpace(value)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var indented bytes.Buffer
		if json.Valid([]byte(trimmed)) && json.Indent(&indented, []byte(trimmed), "", "  ") == nil {
			value, language = indented.String(), "json"
		}
	}

	fence := "```"
	for strings.Contains(value, fence) {
		fence += "`"
	}

	out.WriteString(fence + language + "\n" + strings.TrimRight(value, "\r\n") + "\n" + fence + "\n")
}

// ---------------------------------------------------------------------------
// The plan of a query as a tree
// ---------------------------------------------------------------------------

// planStep is a step of the plan of a query.
type planStep struct {
	title    string
	kind     planKind
	indent   int
	details  []string
	children []*planStep

	// What the plan says of the step. The times are in milliseconds.
	hasCost    bool
	cost       float64
	estRows    float64
	hasActual  bool
	actualTime float64 // for one run
	actualRows float64 // for one run
	loops      float64
	never      bool

	total     float64 // actualTime for all the runs
	exclusive float64 // total without the steps below
	slowest   bool
}

var (
	planCostPattern   = regexp.MustCompile(`\(cost=(\d+(?:\.\d+)?)(?:\.\.(\d+(?:\.\d+)?))? rows=(\d+)(?: width=\d+)?\)`)
	planActualPattern = regexp.MustCompile(`\(actual time=(\d+(?:\.\d+)?)\.\.(\d+(?:\.\d+)?) rows=(\d+(?:\.\d+)?) loops=(\d+)\)`)
)

// newPlanStep reads the numbers of a step out of its text.
func newPlanStep(text string, kind planKind, indent int) *planStep {
	step := &planStep{title: text, kind: kind, indent: indent, loops: 1}

	if m := planCostPattern.FindStringSubmatch(text); m != nil {
		step.hasCost = true
		step.cost = parseFloat(firstNonEmpty(m[2], m[1]))
		step.estRows = parseFloat(m[3])
	}

	if m := planActualPattern.FindStringSubmatch(text); m != nil {
		step.hasActual = true
		step.actualTime = parseFloat(m[2])
		step.actualRows = parseFloat(m[3])
		step.loops = max(parseFloat(m[4]), 0)
	}

	step.never = strings.Contains(text, "(never executed)")

	// The title is what comes before the numbers.
	for _, marker := range []string{"(cost=", "(actual time=", "(never executed)"} {
		if i := strings.Index(step.title, marker); i >= 0 {
			step.title = step.title[:i]
		}
	}

	step.title = strings.TrimSpace(step.title)
	step.total = step.actualTime * step.loops

	return step
}

func parseFloat(text string) float64 {
	value, _ := strconv.ParseFloat(text, 64)
	return value
}

// parseTextPlan reads the plan that PostgreSQL and MySQL write: a line a step,
// the steps below one another marked with "->", the lines that belong to a step
// below it. The lines of the end (the times) come back as the footer. The
// second result is false when there is no step.
func parseTextPlan(lines []string) (*planStep, []string, bool) {
	var (
		root     *planStep
		stack    []*planStep
		footer   []string
		inFooter bool
	)

	for _, line := range lines {
		text := strings.TrimSpace(line)
		if text == "" {
			continue
		}

		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		arrow := strings.HasPrefix(text, "->")

		// The times at the end of the plan, and the lines under them.
		if !arrow && root != nil && (inFooter || planLineKind(line) == planSummary) {
			inFooter = true

			footer = append(footer, text)

			continue
		}

		if !arrow && root != nil {
			last := stack[len(stack)-1]
			last.details = append(last.details, text)

			continue
		}

		if arrow {
			text = strings.TrimSpace(strings.TrimPrefix(text, "->"))
		}

		step := newPlanStep(text, planLineKind(line), indent)

		for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}

		switch {
		case root == nil:
			root = step
		case len(stack) > 0:
			stack[len(stack)-1].children = append(stack[len(stack)-1].children, step)
		default:
			root.children = append(root.children, step)
			step.indent = root.indent + 1
		}

		stack = append(stack, step)
	}

	return root, footer, root != nil
}

// parseSqlitePlan reads the rows of EXPLAIN QUERY PLAN, which hold the id of a
// step and the id of the step it belongs to. The rows come with their header.
func parseSqlitePlan(rows [][]string) (*planStep, bool) {
	if len(rows) < 2 {
		return nil, false
	}

	root := &planStep{title: "QUERY PLAN", loops: 1}
	depths := sqlitePlanDepths(rows)
	stack := []*planStep{root}

	for i := 1; i < len(rows); i++ {
		if len(rows[i]) < 4 {
			continue
		}

		step := &planStep{title: rows[i][3], kind: planNode, loops: 1}

		switch {
		case strings.HasPrefix(step.title, "SCAN"):
			step.kind = planSlow
		case strings.HasPrefix(step.title, "SEARCH"):
			step.kind = planFast
		}

		depth := depths[i] + 1
		for len(stack) > depth {
			stack = stack[:len(stack)-1]
		}

		parent := stack[len(stack)-1]
		parent.children = append(parent.children, step)
		stack = append(stack, step)
	}

	return root, len(root.children) > 0
}

// measurePlan finds the time each step takes by itself and marks the step that
// takes the most.
func measurePlan(root *planStep) {
	var worst *planStep

	var walk func(step *planStep)
	walk = func(step *planStep) {
		below := 0.0

		for _, child := range step.children {
			walk(child)

			if child.hasActual {
				below += child.total
			}
		}

		step.exclusive = max(step.total-below, 0)

		if step.hasActual && (worst == nil || step.exclusive > worst.exclusive) {
			worst = step
		}
	}
	walk(root)

	if worst != nil && worst.exclusive > 0 {
		worst.slowest = true
	}
}

// planStyle puts a style on the parts of the tree. The plain one leaves the
// text as it is.
type planStyle struct {
	// kind styles the title of a step by what it does.
	kind func(kind planKind, text string) string
	// dim styles the lines of the tree and the numbers.
	dim func(text string) string
	// warn styles what to look at.
	warn func(text string) string
	// escape makes text safe to show.
	escape func(text string) string
}

var plainPlanStyle = planStyle{
	kind:   func(_ planKind, text string) string { return text },
	dim:    func(text string) string { return text },
	warn:   func(text string) string { return text },
	escape: func(text string) string { return text },
}

// renderPlan draws the tree.
func renderPlan(root *planStep, footer []string, style planStyle) string {
	measurePlan(root)

	var out strings.Builder

	var draw func(step *planStep, prefix, connector string, last bool)
	draw = func(step *planStep, prefix, connector string, last bool) {
		out.WriteString(style.dim(prefix+connector) + step.line(style) + "\n")

		body := prefix
		switch {
		case connector == "":
		case last:
			body += "   "
		default:
			body += "│  "
		}

		detail := "   "
		if len(step.children) > 0 {
			detail = "│  "
		}

		for _, line := range step.details {
			out.WriteString(style.dim(body+detail) + style.kind(planDetail, style.escape(line)) + "\n")
		}

		for i, child := range step.children {
			end := i == len(step.children)-1

			next := "├─ "
			if end {
				next = "└─ "
			}

			draw(child, body, next, end)
		}
	}
	draw(root, "", "", true)

	if len(footer) > 0 {
		out.WriteString("\n")

		for _, line := range footer {
			out.WriteString(style.kind(planSummary, style.escape(line)) + "\n")
		}
	}

	return out.String()
}

// line is the title of a step and what the plan says of it.
func (step *planStep) line(style planStyle) string {
	text := style.kind(step.kind, style.escape(step.title))

	var facts []string

	switch {
	case step.never:
		facts = append(facts, "never executed")
	case step.hasActual:
		time := formatMillis(step.actualTime)
		if step.loops != 1 {
			time += " × " + formatCount(step.loops)
		}

		facts = append(facts, time, formatCount(step.actualRows)+" rows")

		if step.hasCost && step.estRows >= 1 && step.actualRows >= 1 {
			ratio := step.actualRows / step.estRows
			if ratio >= 10 || ratio <= 0.1 {
				facts = append(facts, style.warn("estimated "+formatCount(step.estRows)))
			}
		}
	case step.hasCost:
		facts = append(facts, "cost "+formatCount(step.cost), "~"+formatCount(step.estRows)+" rows")
	}

	if len(facts) > 0 {
		text += style.dim("  · " + strings.Join(facts, " · "))
	}

	if step.slowest {
		text += "  " + style.warn("◀ takes the most time")
	}

	return text
}

// formatMillis writes a time in milliseconds the shortest way that is exact enough.
func formatMillis(value float64) string {
	switch {
	case value >= 1000:
		return strconv.FormatFloat(value/1000, 'f', 2, 64) + " s"
	case value >= 10:
		return strconv.FormatFloat(value, 'f', 1, 64) + " ms"
	}

	return strconv.FormatFloat(value, 'f', 3, 64) + " ms"
}

// formatCount writes a count of rows or a cost, without a tail of zeros.
func formatCount(value float64) string {
	if value >= 100 || value == float64(int64(value)) {
		return strconv.FormatInt(int64(value+0.5), 10)
	}

	return strconv.FormatFloat(value, 'f', 2, 64)
}

// planPreview draws the plan in the records of an EXPLAIN. The second result is
// false when the records are not a plan this knows how to draw.
func planPreview(records [][]string, style planStyle) (string, bool) {
	if len(records) < 2 || len(records[0]) == 0 {
		return "", false
	}

	switch {
	case len(records[0]) == 4 && records[0][3] == "detail":
		root, ok := parseSqlitePlan(records)
		if !ok {
			return "", false
		}

		return renderPlan(root, nil, style), true
	case len(records[0]) == 1:
		lines := make([]string, 0, len(records)-1)

		for _, row := range records[1:] {
			if len(row) == 1 {
				// One cell can hold the whole plan.
				lines = append(lines, strings.Split(strings.TrimRight(row[0], "\r\n"), "\n")...)
			}
		}

		root, footer, ok := parseTextPlan(lines)
		if !ok {
			return "", false
		}

		return renderPlan(root, footer, style), true
	}

	return "", false
}
