package components

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/internal/colprofile"
)

const (
	pageNameColumnProfile = "ColumnProfile"

	profileWidth = 88
	profileBar   = 24
)

// wholeStat is one figure asked of the database: the text it answered, or why
// it could not.
type wholeStat struct {
	Value string
	Err   string
}

// wholeProfile is what the database says of the whole column (not only of the rows
// that are loaded), asked on request. Each figure is its own question: a type
// that cannot be compared has no MIN and MAX, and that does not take the count
// with it.
type wholeProfile struct {
	Filtered bool

	Rows     wholeStat
	NonNull  wholeStat
	Distinct wholeStat
	Min      wholeStat
	Max      wholeStat
}

// wholeState is what the part of the view for the whole table shows.
type wholeState int

const (
	wholeNone wholeState = iota
	wholeLoading
	wholeDone
	wholeFailed
)

// profileSource is what the window is made from, so that it can be tested
// without a table.
type profileSource struct {
	column  string
	profile colprofile.Profile
	// scope says which rows were read ("the 1,000 rows that are loaded").
	scope string
	// askTable asks the database for the whole column; nil when it cannot be
	// asked (a result of a query, a column name that cannot be quoted).
	askTable func(view *ColumnProfileView)
	// closed is called once, when the window is closed in any way.
	closed func()
}

// ColumnProfileView is the window with what a column of the result holds: the
// counts, the most common values and how the values are spread, for the rows
// that are loaded, and (on request) the figures of the whole table.
type ColumnProfileView struct {
	*tview.Grid

	pages   *tview.Pages
	src     profileSource
	restore tview.Primitive

	text *tview.TextView
	hint *tview.TextView

	whole      wholeState
	wholeData  wholeProfile
	wholeError string

	top    int
	lines  int
	closed bool
}

// NewColumnProfileView makes the window.
func NewColumnProfileView(pages *tview.Pages, src profileSource) *ColumnProfileView {
	v := &ColumnProfileView{pages: pages, src: src}

	v.text = tview.NewTextView().SetDynamicColors(true).SetWrap(false)
	v.text.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	v.text.SetBorderPadding(0, 0, 1, 1)
	v.text.SetInputCapture(v.key)

	v.hint = tview.NewTextView().SetDynamicColors(true)
	v.hint.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	v.hint.SetBorderPadding(0, 0, 1, 1)

	body := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(v.text, 0, 1, true).
		AddItem(v.hint, 1, 0, false)
	body.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)

	frame := tview.NewFrame(body)
	frame.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	frame.SetBorder(true)
	frame.SetBorderColor(app.Styles.ActiveBorderColor)
	frame.SetTitleColor(app.Styles.ActiveBorderColor)
	frame.SetTitle(" Column " + escapeText(ellipsize(src.column, 40)) + " ")

	small := tview.NewGrid().SetRows(1, 0, 1).SetColumns(1, 0, 1).SetMinSize(1, 1)
	small.AddItem(frame, 0, 0, 3, 3, 0, 0, true)

	large := tview.NewGrid().SetRows(1, 0, 1).SetColumns(0, profileWidth, 0).SetMinSize(1, 1)
	large.AddItem(frame, 1, 1, 1, 1, 0, 0, true)

	v.Grid = tview.NewGrid().SetRows(0).SetColumns(0)
	v.Grid.AddItem(small, 0, 0, 1, 1, 0, 0, true)
	v.Grid.AddItem(large, 0, 0, 1, 1, 0, 100, true)

	v.render()

	return v
}

// Show puts the window in front and gives it the keyboard.
func (v *ColumnProfileView) Show(restore tview.Primitive) {
	v.restore = restore

	v.pages.RemovePage(pageNameColumnProfile)
	v.pages.AddPage(pageNameColumnProfile, v.Grid, true, true)
	App.SetFocus(v.text)
}

// Close closes the window, once; the keyboard goes back to where it was.
func (v *ColumnProfileView) Close() {
	if v.closed {
		return
	}

	v.closed = true
	v.pages.RemovePage(pageNameColumnProfile)

	if v.restore != nil {
		App.SetFocus(v.restore)
	}

	if v.src.closed != nil {
		v.src.closed()
	}
}

// Closed says whether the window was closed.
func (v *ColumnProfileView) Closed() bool { return v.closed }

// SetWholeLoading says that the database is being asked.
func (v *ColumnProfileView) SetWholeLoading() {
	if v.closed {
		return
	}

	v.whole = wholeLoading
	v.render()
}

// SetWhole shows what the database said.
func (v *ColumnProfileView) SetWhole(data wholeProfile) {
	if v.closed {
		return
	}

	v.whole, v.wholeData = wholeDone, data
	v.render()
}

// SetWholeFailed says that the database could not be asked.
func (v *ColumnProfileView) SetWholeFailed(reason string) {
	if v.closed {
		return
	}

	v.whole, v.wholeError = wholeFailed, reason
	v.render()
}

// Whole is what the part for the whole table shows.
func (v *ColumnProfileView) Whole() wholeState { return v.whole }

func thousands(n int) string {
	text := fmt.Sprintf("%d", n)

	for i := len(text) - 3; i > 0; i -= 3 {
		text = text[:i] + "," + text[i:]
	}

	return text
}

// profileLines is the text of the window for the rows that are loaded.
func profileLines(p colprofile.Profile, scope string, label, dim string) []string {
	var lines []string

	add := func(name, value string) {
		lines = append(lines, fmt.Sprintf("%s%-10s[-] %s", label, name, value))
	}

	lines = append(lines, fmt.Sprintf("%s%s · %s[-]", dim, escapeText(scope), p.Kind))
	lines = append(lines, "")
	add("Rows", thousands(p.Rows))
	add("NULL", fmt.Sprintf("%s  (%.1f%%)", thousands(p.Nulls), p.NullPercent()))
	add("Empty", thousands(p.Empty))

	if p.Values == 0 {
		lines = append(lines, "", dim+"No values to describe: every one is NULL or empty.[-]")

		return lines
	}

	distinct := thousands(p.Distinct)
	switch {
	case p.Capped:
		distinct = "at least " + distinct + " (counting stopped)"
	case p.Unique:
		distinct += "  (every value is different)"
	default:
		distinct += fmt.Sprintf("  (%.1f%% of the values)", p.DistinctPercent())
	}

	add("Different", distinct)
	add("Smallest", escapeText(ellipsize(peekOneLine(p.Min), 60)))
	add("Largest", escapeText(ellipsize(peekOneLine(p.Max), 60)))

	if p.HasMean {
		add("Mean", fmt.Sprintf("%.6g", p.Mean))
	}

	if p.Kind == colprofile.Text {
		add("Length", fmt.Sprintf("%d – %d characters", p.MinLen, p.MaxLen))
	}

	if len(p.Top) > 0 {
		lines = append(lines, "", label+"Most common[-]")

		most := p.Top[0].Count
		for _, entry := range p.Top {
			lines = append(lines, fmt.Sprintf("  %-28s %s %s  %.1f%%",
				escapeText(ellipsize(peekOneLine(entry.Text), 28)), bar(entry.Count, most), thousands(entry.Count),
				float64(entry.Count)*100/float64(p.Values)))
		}
	}

	if len(p.Spread) > 0 {
		lines = append(lines, "", label+"Spread[-]")

		most := 0
		for _, bucket := range p.Spread {
			most = max(most, bucket.Count)
		}

		for _, bucket := range p.Spread {
			lines = append(lines, fmt.Sprintf("  %-28s %s %s",
				escapeText(ellipsize(bucket.Label, 28)), bar(bucket.Count, most), thousands(bucket.Count)))
		}
	}

	return lines
}

// bar is a bar for the count, as wide as the count is of the most.
func bar(count, most int) string {
	if most <= 0 {
		return strings.Repeat(" ", profileBar)
	}

	width := count * profileBar / most
	if count > 0 && width == 0 {
		width = 1
	}

	return strings.Repeat("█", width) + strings.Repeat(" ", profileBar-width)
}

func (v *ColumnProfileView) wholeLines(label, dim, red string) []string {
	switch v.whole {
	case wholeNone:
		return nil
	case wholeLoading:
		return []string{"", label + "The whole table[-]", dim + "Asking the database… (Esc stops it)[-]"}
	case wholeFailed:
		return []string{"", label + "The whole table[-]", red + escapeText(v.wholeError) + "[-]"}
	}

	d := v.wholeData
	title := "The whole table"

	if d.Filtered {
		title += " (with the filter of the table)"
	}

	stat := func(name string, s wholeStat) string {
		if s.Err != "" {
			return fmt.Sprintf("%s%-10s[-] %s%s[-]", label, name, red, escapeText(ellipsize(s.Err, 70)))
		}

		return fmt.Sprintf("%s%-10s[-] %s", label, name, escapeText(ellipsize(peekOneLine(s.Value), 70)))
	}

	return []string{
		"", label + title + "[-]",
		stat("Rows", d.Rows), stat("Not NULL", d.NonNull), stat("Different", d.Distinct),
		stat("Smallest", d.Min), stat("Largest", d.Max),
	}
}

func (v *ColumnProfileView) render() {
	label := colorTag(app.Styles.SecondaryTextColor)
	dim := colorTag(app.Styles.InverseTextColor)
	red := colorTag(app.Styles.ErrorColor)

	lines := profileLines(v.src.profile, v.src.scope, label, dim)
	lines = append(lines, v.wholeLines(label, dim, red)...)

	v.lines = len(lines)
	v.text.SetText(strings.Join(lines, "\n"))
	v.text.ScrollTo(v.top, 0)

	hint := "j/k scroll · Esc close"
	if v.src.askTable != nil && v.whole != wholeLoading {
		hint = "t ask the database for the whole table · " + hint
	}

	v.hint.SetText(hint)
}

func (v *ColumnProfileView) visibleLines() int {
	if _, _, _, height := v.text.GetInnerRect(); height > 0 {
		return height
	}

	return 12
}

func (v *ColumnProfileView) scrollTo(top int) {
	v.top = max(min(top, v.lines-v.visibleLines()), 0)
	v.text.ScrollTo(v.top, 0)
}

// String is the text of the window, for the tests.
func (v *ColumnProfileView) String() string { return v.text.GetText(true) }

func (v *ColumnProfileView) key(event *tcell.EventKey) *tcell.EventKey {
	if v.closed {
		return nil
	}

	switch app.Keymaps.Group(app.ProfileGroup).Resolve(event) {
	case commands.ProfileClose:
		v.Close()
	case commands.ProfileAskTable:
		if v.src.askTable != nil && v.whole != wholeLoading {
			v.SetWholeLoading()
			v.src.askTable(v)
		}
	case commands.MoveDown:
		v.scrollTo(v.top + 1)
	case commands.MoveUp:
		v.scrollTo(v.top - 1)
	case commands.GotoTop:
		v.scrollTo(0)
	case commands.GotoBottom:
		v.scrollTo(v.lines)
	}

	return nil
}
