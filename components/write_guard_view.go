package components

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/internal/writeguard"
)

const pageNameWriteGuard = "WriteGuard"

// guardSource is what the question is made from, so that it can be tested
// without a table.
type guardSource struct {
	verdict writeguard.Verdict
	env     writeguard.Env
	// run is called, on the goroutine of the screen, when the person says yes. It
	// must not wait for anything. cancel is called when they say no.
	run, cancel func()
}

// WriteGuardView is the question that is asked before a script that changes
// something is run: what in it is the matter, and where, and either y to run it or,
// for what is dangerous on production, the name of the connection to be typed. It
// is on the main pages, so nothing behind it gets a key. Esc and n are no. Nothing
// is run unless the answer is given by the person: there is no timeout and no key
// that answers by default.
type WriteGuardView struct {
	*tview.Grid

	pages   *tview.Pages
	src     guardSource
	restore tview.Primitive

	text   *tview.TextView
	input  *tview.InputField
	hint   *tview.TextView
	frame  *tview.Frame
	typed  bool
	answer bool
}

// NewWriteGuardView makes the question for a verdict that is not Allow.
func NewWriteGuardView(pages *tview.Pages, src guardSource) *WriteGuardView {
	v := &WriteGuardView{pages: pages, src: src, typed: src.verdict.Action == writeguard.ConfirmTyped}

	v.text = tview.NewTextView().SetDynamicColors(true).SetWrap(true).SetWordWrap(true)
	v.text.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	v.text.SetBorderPadding(1, 0, 1, 1)

	v.hint = tview.NewTextView().SetDynamicColors(true)
	v.hint.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	v.hint.SetBorderPadding(0, 0, 1, 1)

	body := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(v.text, 0, 1, !v.typed)

	if v.typed {
		v.input = tview.NewInputField()
		v.input.SetLabel(" Type " + escapeText(src.verdict.Phrase) + " to run it: ")
		v.input.SetLabelColor(app.Styles.ErrorColor)
		v.input.SetFieldBackgroundColor(app.Styles.PrimitiveBackgroundColor)
		v.input.SetFieldTextColor(app.Styles.PrimaryTextColor)
		v.input.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
		v.input.SetInputCapture(v.key)
		v.input.SetChangedFunc(func(string) { v.updateHint("") })
		body.AddItem(v.input, 1, 0, true)
	}

	body.AddItem(v.hint, 1, 0, false)
	body.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	v.text.SetInputCapture(v.key)

	v.frame = tview.NewFrame(body)
	v.frame.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	v.frame.SetBorder(true)
	v.frame.SetBorders(0, 0, 0, 0, 0, 0)

	color := app.Styles.TertiaryTextColor
	if src.env.Production() || src.verdict.Action == writeguard.ConfirmTyped {
		color = app.Styles.ErrorColor
	}

	v.frame.SetBorderColor(color)
	v.frame.SetTitleColor(color)
	v.frame.SetTitle(" " + titleFor(src) + " ")

	height := min(len(src.verdict.Reasons)*2+9, 30)
	if v.typed {
		height++
	}

	small := tview.NewGrid().SetRows(1, 0, 1).SetColumns(1, 0, 1).SetMinSize(1, 1)
	small.AddItem(v.frame, 0, 0, 3, 3, 0, 0, true)

	large := tview.NewGrid().SetRows(0, height, 0).SetColumns(0, 100, 0).SetMinSize(1, 1)
	large.AddItem(v.frame, 1, 1, 1, 1, 0, 0, true)

	v.Grid = tview.NewGrid().SetRows(0).SetColumns(0)
	v.Grid.AddItem(small, 0, 0, 1, 1, 0, 0, true)
	v.Grid.AddItem(large, 0, 0, 1, 1, 0, 100, true)

	v.render()
	v.updateHint("")

	return v
}

func titleFor(src guardSource) string {
	if src.env.Tagged() {
		return "Write guard · " + src.env.Short()
	}

	return "Write guard"
}

// Show puts the question in front and gives it the keyboard.
func (v *WriteGuardView) Show(restore tview.Primitive) {
	v.restore = restore

	v.pages.RemovePage(pageNameWriteGuard)
	v.pages.AddPage(pageNameWriteGuard, v.Grid, true, true)

	if v.typed {
		App.SetFocus(v.input)
	} else {
		App.SetFocus(v.text)
	}
}

// Hide closes the question; the keyboard goes back to where it was.
func (v *WriteGuardView) Hide() {
	v.pages.RemovePage(pageNameWriteGuard)

	if v.restore != nil {
		App.SetFocus(v.restore)
	}
}

// render writes what the question is about.
func (v *WriteGuardView) render() {
	verdict := v.src.verdict
	red := colorTag(app.Styles.ErrorColor)
	warn := colorTag(app.Styles.TertiaryTextColor)
	dim := colorTag(app.Styles.InverseTextColor)

	var b strings.Builder

	b.WriteString(fmt.Sprintf("[::b]%s[::-]\n\n", escapeText(verdict.Title)))

	for _, reason := range verdict.Reasons {
		color := warn
		if reason.Destructive {
			color = red
		}

		position := ""
		if reason.Of > 1 {
			position = fmt.Sprintf("%d/%d  ", reason.Statement, reason.Of)
		}

		b.WriteString(fmt.Sprintf("%s%s%s[-]\n", color, position, escapeText(reason.Text)))
		b.WriteString(fmt.Sprintf("%s    %s[-]\n", dim, escapeText(reason.Excerpt)))
	}

	if verdict.More > 0 {
		b.WriteString(fmt.Sprintf("%s…and %s more[-]\n", dim, plural(verdict.More, "statement", "statements")))
	}

	if verdict.Rollback {
		b.WriteString("\nIt is in a transaction: you can still roll it back (F6).\n")
	}

	v.text.SetText(b.String())
}

// updateHint writes the line of keys, or what is wrong with the typed name.
func (v *WriteGuardView) updateHint(problem string) {
	text := ""

	switch {
	case problem != "":
		text = colorTag(app.Styles.ErrorColor) + problem + "[-]"
	case v.typed:
		text = "Enter run (when the name is right) · Esc cancel"
	default:
		text = "y run · n or Esc cancel"
	}

	v.hint.SetText(text)
}

// key is the keyboard of the question. A key that is not an answer is not passed on
// to what is behind it, but in the typed question the letters belong to the field.
func (v *WriteGuardView) key(event *tcell.EventKey) *tcell.EventKey {
	command := app.Keymaps.Group(app.GuardGroup).Resolve(event)

	if v.typed {
		switch {
		case event.Key() == tcell.KeyRune:
			return event
		case command == commands.GuardCancel:
			v.finish(false)

			return nil
		case event.Key() == tcell.KeyEnter:
			if strings.TrimSpace(v.input.GetText()) != v.src.verdict.Phrase {
				v.updateHint("That is not the name of the connection")

				return nil
			}

			v.finish(true)

			return nil
		}

		return event
	}

	switch command {
	case commands.GuardRun:
		v.finish(true)
	case commands.GuardCancel:
		v.finish(false)
	}

	return nil
}

// finish closes the question and tells what was answered, once.
func (v *WriteGuardView) finish(run bool) {
	if v.answer {
		return
	}

	v.answer = true
	v.Hide()

	switch {
	case run && v.src.run != nil:
		v.src.run()
	case !run && v.src.cancel != nil:
		v.src.cancel()
	}
}
