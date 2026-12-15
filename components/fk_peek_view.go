package components

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
)

const (
	pageNameForeignKeyPeek = "ForeignKeyPeek"

	peekWidth = 84
)

// peekState is what the window shows.
type peekState int

const (
	peekLoading peekState = iota
	peekFound
	peekMissing
	peekFailed
)

// peekSource is what the window is made from, so that it can be tested without
// a table. Both functions are called on the goroutine of the screen.
type peekSource struct {
	// title says which row it is: the table, and the values looked for.
	title string
	// goTo opens the table at the row. It is not called when there is no row.
	goTo func()
	// closed is called once, when the window is closed in any way. It is what
	// stops the query that is still running.
	closed func()
}

// ForeignKeyPeekView is the small window with the row that a foreign key points to. It
// opens at once with "Loading": the row is fetched on another goroutine, and what
// comes after the window was closed is not shown (see ResultsTable.peekForeignKey).
// It is on the pages of the table, and takes the keys while it is open.
type ForeignKeyPeekView struct {
	*tview.Grid

	pages   *tview.Pages
	src     peekSource
	restore tview.Primitive

	frame *tview.Frame
	text  *tview.TextView
	hint  *tview.TextView

	state  peekState
	fields []peekField
	more   bool
	reason string

	top    int
	lines  int
	closed bool
}

// NewForeignKeyPeekView makes the window, loading.
func NewForeignKeyPeekView(pages *tview.Pages, src peekSource) *ForeignKeyPeekView {
	v := &ForeignKeyPeekView{pages: pages, src: src}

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

	v.frame = tview.NewFrame(body)
	v.frame.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	v.frame.SetBorder(true)
	v.frame.SetBorders(0, 0, 0, 0, 0, 0)
	v.frame.SetBorderColor(app.Styles.ActiveBorderColor)
	v.frame.SetTitleColor(app.Styles.ActiveBorderColor)
	v.frame.SetTitle(" " + escapeText(src.title) + " ")

	v.Grid = tview.NewGrid()
	v.arrange()

	v.render()

	return v
}

// arrange places the window: small enough for a narrow terminal, and not taller
// than its rows need.
func (v *ForeignKeyPeekView) arrange() {
	height := 6
	if v.state == peekFound {
		height = min(len(v.fields)+3, 20)
		if v.more {
			height = min(height+1, 20)
		}
	}

	small := tview.NewGrid().SetRows(1, 0, 1).SetColumns(1, 0, 1).SetMinSize(1, 1)
	small.AddItem(v.frame, 0, 0, 3, 3, 0, 0, true)

	large := tview.NewGrid().SetRows(0, height, 0).SetColumns(0, peekWidth, 0).SetMinSize(1, 1)
	large.AddItem(v.frame, 1, 1, 1, 1, 0, 0, true)

	v.Grid.Clear()
	v.Grid.SetRows(0).SetColumns(0)
	v.Grid.AddItem(small, 0, 0, 1, 1, 0, 0, true)
	v.Grid.AddItem(large, 0, 0, 1, 1, 0, 100, true)
}

// Show puts the window in front and gives it the keyboard.
func (v *ForeignKeyPeekView) Show(restore tview.Primitive) {
	v.restore = restore

	v.pages.RemovePage(pageNameForeignKeyPeek)
	v.pages.AddPage(pageNameForeignKeyPeek, v.Grid, true, true)
	App.SetFocus(v.text)
}

// Close closes the window, once: the keyboard goes back to where it was.
func (v *ForeignKeyPeekView) Close() {
	if v.closed {
		return
	}

	v.closed = true
	v.pages.RemovePage(pageNameForeignKeyPeek)

	if v.restore != nil {
		App.SetFocus(v.restore)
	}

	if v.src.closed != nil {
		v.src.closed()
	}
}

// Closed says whether the window was closed.
func (v *ForeignKeyPeekView) Closed() bool { return v.closed }

// SetRow shows the row that was found. more says that others match too (a
// foreign key that does not point to a unique key), and the first is shown.
func (v *ForeignKeyPeekView) SetRow(header, row []string, more bool) {
	if v.closed {
		return
	}

	v.state = peekFound
	v.fields = peekFields(header, row)
	v.more = more
	v.top = 0

	v.arrange()
	v.render()
}

// SetMissing says that the table has no such row: the foreign key points to
// nothing (a constraint that is not enforced, or a row that was deleted since).
func (v *ForeignKeyPeekView) SetMissing(reason string) {
	if v.closed {
		return
	}

	v.state = peekMissing
	v.reason = reason

	v.arrange()
	v.render()
}

// SetFailed says that the row could not be read.
func (v *ForeignKeyPeekView) SetFailed(reason string) {
	if v.closed {
		return
	}

	v.state = peekFailed
	v.reason = reason

	v.arrange()
	v.render()
}

// State is what the window shows now.
func (v *ForeignKeyPeekView) State() peekState { return v.state }

// render writes the lines of the window.
func (v *ForeignKeyPeekView) render() {
	name := colorTag(app.Styles.SecondaryTextColor)
	dim := colorTag(app.Styles.InverseTextColor)
	red := colorTag(app.Styles.ErrorColor)

	var b strings.Builder

	switch v.state {
	case peekLoading:
		b.WriteString(dim + "Loading the row…[-]")
		v.lines = 1
	case peekMissing:
		b.WriteString(red + "No such row[-]\n\n")
		b.WriteString(escapeText(v.reason))
		v.lines = 3
	case peekFailed:
		b.WriteString(red + "The row could not be read[-]\n\n")
		b.WriteString(escapeText(v.reason))
		v.lines = 3
	case peekFound:
		nameWidth := peekNameWidth(v.fields, 28)
		width := peekWidth - 4

		for i, field := range v.fields {
			if i > 0 {
				b.WriteString("\n")
			}

			b.WriteString(peekLine(field, nameWidth, width, name, dim))
		}

		v.lines = len(v.fields)

		if v.more {
			b.WriteString("\n" + dim + "More than one row matches: this is the first[-]")
			v.lines++
		}
	}

	v.text.SetText(b.String())
	v.text.ScrollTo(v.top, 0)
	v.updateHint()
}

func (v *ForeignKeyPeekView) updateHint() {
	hint := "Esc close"

	if v.state == peekFound {
		hint = "Enter go to the row · j/k scroll · Esc close"
	}

	v.hint.SetText(hint)
}

// visibleLines is how many lines the text shows.
func (v *ForeignKeyPeekView) visibleLines() int {
	if _, _, _, height := v.text.GetInnerRect(); height > 0 {
		return height
	}

	return 12
}

func (v *ForeignKeyPeekView) scrollTo(top int) {
	v.top = max(min(top, v.lines-v.visibleLines()), 0)
	v.text.ScrollTo(v.top, 0)
}

// key is the keyboard of the window. Nothing that is not its own gets to what is
// behind it.
func (v *ForeignKeyPeekView) key(event *tcell.EventKey) *tcell.EventKey {
	if v.closed {
		return nil
	}

	switch app.Keymaps.Group(app.PeekGroup).Resolve(event) {
	case commands.PeekGo:
		if v.state != peekFound {
			return nil
		}

		goTo := v.src.goTo

		v.Close()

		if goTo != nil {
			goTo()
		}
	case commands.PeekClose:
		v.Close()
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

// String is the text of the window, for the tests.
func (v *ForeignKeyPeekView) String() string {
	return fmt.Sprint(v.text.GetText(true))
}
