package components

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/internal/plan"
)

const pageNamePlan = "plan"

// PlanView is the plan of a query as a tree: one step to a line with the rows the
// planner expected and the rows that came out, the time the step took by itself
// and its share of the plan, and below it what is known about the step under the
// cursor. The steps that took the most, that scan a whole table, that the planner
// was wrong about or that went to disk stand out; a plan can be set against the
// plan of the same query that came before.
//
// What is true of the plan is worked out in internal/plan and the movement in
// planNav; the view draws them and turns keys into calls.
type PlanView struct {
	*tview.Box

	pages    *tview.Pages
	pageName string
	nav      *planNav
	raw      string

	// previous is the plan of the same query that came before this one, nil when
	// there is none; comparison is the plan set against it, drawn while compare
	// is on.
	previous   *plan.Plan
	comparison *plan.Comparison
	compare    bool

	status  string
	restore tview.Primitive
	onClose func()
	write   func(text string) error

	bodyHeight int
	// rowsWidth is how wide the column of rows is: the longest one of the plan.
	rowsWidth int
}

// NewPlanView makes the view of a plan. raw is the JSON it was read from, kept
// for the clipboard; previous is the plan of the same query before this one, or nil.
func NewPlanView(pages *tview.Pages, current *plan.Plan, raw string, previous *plan.Plan) *PlanView {
	view := &PlanView{
		Box:      tview.NewBox(),
		pages:    pages,
		nav:      newPlanNav(current),
		raw:      raw,
		previous: previous,
		write:    copyText,
	}

	view.pageName = fmt.Sprintf("%s_%p", pageNamePlan, view)
	view.SetBorder(true)
	view.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	view.SetBorderColor(app.Styles.BorderColor)

	if previous != nil {
		view.comparison = plan.Compare(previous, current)
		view.compare = view.comparison != nil
	}

	current.Root.Walk(func(n *plan.Node) bool {
		view.rowsWidth = max(view.rowsWidth, len([]rune(current.RowsText(n))))

		return true
	})

	view.rowsWidth = min(view.rowsWidth, 34)
	view.updateTitle()

	return view
}

// Show puts the view in front of the other pages and gives it the keyboard.
func (v *PlanView) Show(restore tview.Primitive) {
	v.restore = restore

	showPopup(v.pages, v.pageName, v, v)
}

// Hide closes the view and gives the keyboard back.
func (v *PlanView) Hide() {
	v.pages.RemovePage(v.pageName)

	if v.restore != nil {
		App.SetFocus(v.restore)
	}

	if v.onClose != nil {
		v.onClose()
	}
}

func (v *PlanView) updateTitle() {
	title := " Plan"

	if v.status != "" {
		title += " · " + v.status
	} else {
		title += " · j k move · c fold · n N next problem · d compare · y copy · Y copy step · Esc close"
	}

	v.SetTitle(escapeText(title) + " ")
}

func (v *PlanView) flash(message string) {
	v.status = message
	v.updateTitle()
}

func (v *PlanView) base() tcell.Style {
	return tcell.StyleDefault.Foreground(app.Styles.PrimaryTextColor).Background(app.Styles.PrimitiveBackgroundColor)
}

func (v *PlanView) dim() tcell.Style {
	return tcell.StyleDefault.Foreground(app.Styles.TertiaryTextColor).Background(app.Styles.PrimitiveBackgroundColor)
}

func (v *PlanView) warn() tcell.Style {
	return tcell.StyleDefault.Foreground(app.Styles.ErrorColor).Background(app.Styles.PrimitiveBackgroundColor)
}

func (v *PlanView) good() tcell.Style {
	return tcell.StyleDefault.Foreground(app.Styles.SQLStringColor).Background(app.Styles.PrimitiveBackgroundColor)
}

// headline is the first line: what the plan is and how long it took.
func (v *PlanView) headline() string {
	p := v.nav.plan

	parts := []string{fmt.Sprintf("%d steps", p.Nodes)}

	if p.Analyzed {
		parts = append(parts, "run")

		if p.Execution > 0 {
			parts = append(parts, "execution "+plan.Millis(p.Execution))
		}

		if p.Planning > 0 {
			parts = append(parts, "planning "+plan.Millis(p.Planning))
		}
	} else {
		parts = append(parts, "estimated only: the query was not run", "cost "+fmt.Sprintf("%.2f", p.Root.TotalCost))
	}

	switch {
	case v.compare && v.comparison != nil:
		c := v.comparison

		if c.SameBasis && p.Analyzed && c.Execution != 0 {
			parts = append(parts, "against the previous plan: "+signedMillis(c.Execution))
		} else {
			parts = append(parts, fmt.Sprintf("against the previous plan: cost %+.2f", c.Cost))
		}
	case v.previous != nil:
		parts = append(parts, "d compares with the previous plan")
	}

	return strings.Join(parts, " · ")
}

// signedMillis is a change in time with its sign.
func signedMillis(ms float64) string {
	switch {
	case ms > 0:
		return "+" + plan.Millis(ms)
	case ms < 0:
		return "-" + plan.Millis(-ms)
	}

	return "no change"
}

// Draw draws the tree and the details of the step under the cursor.
func (v *PlanView) Draw(screen tcell.Screen) {
	v.Box.DrawForSubclass(screen, v)

	x, y, width, height := v.GetInnerRect()
	if width < 20 || height < 6 {
		return
	}

	detailHeight := min(max(height/3, 4), 12)
	treeHeight := height - detailHeight - 2 // the head, the line between, and the details

	v.bodyHeight = treeHeight - 1 // the first line of the tree is the head of its columns

	put(screen, x, y, width, v.headline(), v.base().Bold(true))

	v.nav.follow(max(v.bodyHeight, 1))
	v.drawTree(screen, x, y+1, width, treeHeight)

	for column := 0; column < width; column++ {
		screen.SetContent(x+column, y+1+treeHeight, tview.Borders.Horizontal, nil, tcell.StyleDefault.Foreground(app.Styles.BorderColor).Background(app.Styles.PrimitiveBackgroundColor))
	}

	v.drawDetails(screen, x, y+2+treeHeight, width, detailHeight)
}

// planColumns says which columns of the numbers fit next to the labels.
type planColumns struct {
	rows, time, share, bar, change int
}

func (v *PlanView) columns(width int) planColumns {
	columns := planColumns{time: 9, share: 5}

	if v.nav.plan.Basis == plan.BasisCost {
		columns.time = 9
	}

	if v.compare {
		columns.change = 11
	}

	if width >= 70 {
		columns.rows = v.rowsWidth
	}

	if width >= 100 {
		columns.bar = 8
	}

	return columns
}

func (c planColumns) total() int {
	sum := 0

	for _, w := range []int{c.rows, c.time, c.share, c.bar, c.change} {
		if w > 0 {
			sum += w + 2
		}
	}

	return sum
}

func (v *PlanView) drawTree(screen tcell.Screen, x, y, width, height int) {
	columns := v.columns(width)
	labelWidth := max(width-columns.total(), 12)

	// the heads of the columns
	right := x + labelWidth

	head := v.dim().Bold(true)
	put(screen, x, y, labelWidth, "Step", head)

	place := func(w int, title string, alignRight bool) {
		if w == 0 {
			return
		}

		right += 2

		text := title
		if alignRight {
			text = fmt.Sprintf("%*s", w, title)
		}

		put(screen, right, y, w, text, head)
		right += w
	}

	timeTitle := "Time"
	if v.nav.plan.Basis == plan.BasisCost {
		timeTitle = "Cost"
	}

	place(columns.rows, "Rows (expected → got)", false)
	place(columns.time, timeTitle, true)
	place(columns.share, "Share", true)
	place(columns.bar, "", false)
	place(columns.change, "Change", true)

	end := min(v.nav.offset+max(v.bodyHeight, 0), len(v.nav.rows))

	for i := v.nav.offset; i < end; i++ {
		v.drawRow(screen, x, y+1+i-v.nav.offset, labelWidth, columns, v.nav.rows[i], i == v.nav.cursor)
	}
}

// stepStyle is how the label of a step is drawn: what is wrong is red, an index
// is green.
func (v *PlanView) stepStyle(n *plan.Node) tcell.Style {
	switch {
	case n.Flags.Has(plan.FlagHottest) || n.Flags.Has(plan.FlagHot) || n.Flags.Has(plan.FlagSeqScan) || n.Flags.Has(plan.FlagSpill) || n.Flags.Has(plan.FlagWasted):
		return v.warn().Bold(n.Flags.Has(plan.FlagHottest))
	case n.Flags.Has(plan.FlagIndex):
		return v.good()
	}

	return v.base()
}

func (v *PlanView) drawRow(screen tcell.Screen, x, y, labelWidth int, columns planColumns, row plan.Row, selected bool) {
	node := row.Node
	p := v.nav.plan

	line := v.stepStyle(node)
	numbers := v.base()

	if selected {
		line, numbers = line.Reverse(true), numbers.Reverse(true)

		for column := 0; column < labelWidth+columns.total(); column++ {
			screen.SetContent(x+column, y, ' ', nil, numbers)
		}
	}

	label := row.Prefix + node.Label()
	if row.Folded {
		label += " ▸ …"
	}

	if v.compare && v.comparison != nil {
		if delta, ok := v.comparison.Deltas[node]; ok && delta.Status == plan.StatusAdded {
			label += "  (new)"
		}
	}

	used := put(screen, x, y, labelWidth, label, line)

	// the marks of what is wrong, after the label, when there is room
	if marks := planMarks(node); marks != "" && used+1+len([]rune(marks)) <= labelWidth {
		put(screen, x+used+1, y, labelWidth-used-1, marks, numbers.Foreground(app.Styles.SecondaryTextColor))
	}

	right := x + labelWidth

	next := func(w int) int {
		right += 2
		at := right
		right += w

		return at
	}

	if columns.rows > 0 {
		style := numbers.Foreground(app.Styles.TertiaryTextColor)
		if node.Flags.Has(plan.FlagUnderestimate) || node.Flags.Has(plan.FlagOverestimate) {
			style = numbers.Foreground(app.Styles.ErrorColor)
		}

		put(screen, next(columns.rows), y, columns.rows, p.RowsText(node), style)
	}

	timeText := "—"

	switch {
	case p.Basis == plan.BasisCost:
		timeText = fmt.Sprintf("%.1f", node.Exclusive)
	case node.Actual && node.Loops > 0:
		timeText = plan.Millis(node.Exclusive)
	}

	at := next(columns.time)
	put(screen, at, y, columns.time, fmt.Sprintf("%*s", columns.time, timeText), numbers)

	shareStyle := numbers
	if node.Flags.Has(plan.FlagHot) {
		shareStyle = numbers.Foreground(app.Styles.ErrorColor).Bold(true)
	}

	at = next(columns.share)
	put(screen, at, y, columns.share, fmt.Sprintf("%*s", columns.share, plan.Percent(node.Share)), shareStyle)

	if columns.bar > 0 {
		filled := int(node.Share*float64(columns.bar) + 0.5)
		bar := strings.Repeat("█", min(filled, columns.bar))
		put(screen, next(columns.bar), y, columns.bar, bar, shareStyle)
	}

	if columns.change > 0 {
		v.drawChange(screen, next(columns.change), y, columns.change, node, numbers)
	}
}

// planMarks are the short words after a step that say why it stands out.
func planMarks(n *plan.Node) string {
	var marks []string

	for _, flag := range []plan.Flag{plan.FlagUnderestimate, plan.FlagOverestimate, plan.FlagWasted, plan.FlagSpill, plan.FlagLoops} {
		if n.Flags.Has(flag) {
			marks = append(marks, plan.FlagNames(plan.Flags(flag))[0])
		}
	}

	if len(marks) == 0 {
		return ""
	}

	return "⚠ " + strings.Join(marks, ", ")
}

// drawChange draws how a step changed against the previous plan: faster is
// green, slower is red.
func (v *PlanView) drawChange(screen tcell.Screen, x, y, width int, node *plan.Node, style tcell.Style) {
	if v.comparison == nil {
		return
	}

	delta, ok := v.comparison.Deltas[node]
	if !ok {
		return
	}

	text := ""

	switch {
	case delta.Status == plan.StatusAdded:
		text = "new"
	case !v.comparison.SameBasis:
		text = "—"
	case delta.Exclusive == 0:
		text = "="
	default:
		text = signedMillis(delta.Exclusive)

		if delta.Exclusive > 0 {
			style = style.Foreground(app.Styles.ErrorColor)
		} else {
			style = style.Foreground(app.Styles.SQLStringColor)
		}
	}

	put(screen, x, y, width, fmt.Sprintf("%*s", width, text), style)
}

// stepLines are the lines of the pane of details for a step: what it is, the numbers,
// why it stands out, the conditions and every other property, and what changed.
func (v *PlanView) stepLines(n *plan.Node) []planLine {
	p := v.nav.plan

	lines := []planLine{
		{text: n.Label(), style: v.base().Bold(true)},
		{text: p.Summary(n), style: v.dim()},
	}

	for _, reason := range p.Flagged(n) {
		style := v.warn()
		if reason.Name == "index" {
			style = v.good()
		}

		lines = append(lines, planLine{text: "● " + reason.Name + ": " + reason.Value, style: style})
	}

	if v.compare && v.comparison != nil {
		lines = append(lines, v.changeLines(n)...)
	}

	for _, condition := range n.Conditions() {
		lines = append(lines, planLine{text: condition.Name + ": " + condition.Value, style: v.base()})
	}

	if n.RowsRemovedByFilter > 0 {
		lines = append(lines, planLine{text: "Rows removed by filter: " + plan.Count(n.RowsRemovedByFilter) + " per loop", style: v.base()})
	}

	for _, detail := range n.Details {
		lines = append(lines, planLine{text: detail.Name + ": " + detail.Value, style: v.dim()})
	}

	return lines
}

type planLine struct {
	text  string
	style tcell.Style
}

// changeLines say what a step did against the previous plan.
func (v *PlanView) changeLines(n *plan.Node) []planLine {
	delta, ok := v.comparison.Deltas[n]
	if !ok {
		return nil
	}

	if delta.Status == plan.StatusAdded {
		return []planLine{{text: "↔ new in this plan: the previous plan had no such step", style: v.base().Bold(true)}}
	}

	previous := delta.Previous
	text := fmt.Sprintf("↔ before: %s", v.previous.RowsText(previous))

	if v.comparison.SameBasis && v.previous.Basis == plan.BasisTime {
		text += " · " + plan.Millis(previous.Exclusive) + " alone → " + plan.Millis(n.Exclusive) + " (" + signedMillis(delta.Exclusive) + ")"
	}

	lines := []planLine{{text: text, style: v.base().Bold(true)}}

	if len(v.comparison.Removed) > 0 && n == v.nav.plan.Root {
		for _, removed := range v.comparison.Removed {
			lines = append(lines, planLine{text: "↔ gone since the previous plan: " + removed.Label(), style: v.dim()})
		}
	}

	return lines
}

func (v *PlanView) drawDetails(screen tcell.Screen, x, y, width, height int) {
	node := v.nav.current()
	if node == nil {
		return
	}

	for i, line := range v.stepLines(node) {
		if i >= height {
			// the rest is in the copy of the step
			put(screen, x+width-8, y+height-1, 8, "  … Y →", v.dim())

			break
		}

		put(screen, x, y+i, width, line.text, line.style)
	}
}

// InputHandler turns keys into calls.
func (v *PlanView) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	return v.WrapInputHandler(func(event *tcell.EventKey, _ func(p tview.Primitive)) {
		v.key(event)
	})
}

func (v *PlanView) key(event *tcell.EventKey) {
	command := app.Keymaps.Group(app.PlanGroup).Resolve(event)

	if v.status != "" {
		v.status = ""
		v.updateTitle()
	}

	if event.Key() == tcell.KeyEscape || command == commands.OpenPlan {
		v.Hide()

		return
	}

	page := max(v.bodyHeight-1, 1)

	switch {
	case event.Key() == tcell.KeyPgDn:
		v.nav.move(page)
	case event.Key() == tcell.KeyPgUp:
		v.nav.move(-page)
	}

	switch command {
	case commands.MoveDown:
		v.nav.move(1)
	case commands.MoveUp:
		v.nav.move(-1)
	case commands.GotoTop:
		v.nav.top()
	case commands.GotoBottom:
		v.nav.bottom()
	case commands.PlanFold:
		if !v.nav.fold() {
			v.flash("this step has nothing below it")
		}
	case commands.NextFoundNode:
		if !v.nav.nextWarning(1) {
			v.flash("nothing in this plan needs a look")
		}
	case commands.PreviousFoundNode:
		if !v.nav.nextWarning(-1) {
			v.flash("nothing in this plan needs a look")
		}
	case commands.PlanCompare:
		v.toggleCompare()
	case commands.Copy:
		v.copy(v.nav.plan.Text(v.nav.folded), "plan copied")
	case commands.PlanCopyNode:
		if node := v.nav.current(); node != nil {
			lines := v.stepLines(node)

			text := make([]string, 0, len(lines))
			for _, line := range lines {
				text = append(text, line.text)
			}

			v.copy(strings.Join(text, "\n")+"\n", "step copied")
		}
	}
}

func (v *PlanView) toggleCompare() {
	switch {
	case v.previous == nil:
		v.flash("no earlier plan of this query to compare with")
	case v.comparison == nil:
		v.flash("the plans cannot be compared")
	default:
		v.compare = !v.compare
	}
}

func (v *PlanView) copy(text, done string) {
	if err := v.write(text); err != nil {
		logger.Error("Error copying from the plan", map[string]any{"error": err.Error()})
		v.flash("copy failed: " + err.Error())

		return
	}

	v.flash(done)
}
