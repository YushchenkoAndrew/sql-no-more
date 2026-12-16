package components

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/internal/params"
)

const pageNameParams = "query_params"

// maxValueRows is how many lines of a value the active row shows at most; a longer
// value scrolls inside its field.
const maxValueRows = 8

// ParamsView asks for the values of the parameters of a query: a line for each
// one with its name, its type and the value being typed. It shows a params.Form
// and turns keys into calls on it; what the values mean is in internal/params.
//
// A value is edited in a small text area, so it can be several lines, pasted,
// selected and edited like text in an editor (Home/End, Ctrl-A/Ctrl-E, Shift and the
// arrows, Backspace/Delete, undo). Ctrl-Enter (or Alt-Enter, Ctrl-J, F5, Ctrl-R)
// runs the query, once every value fits its type; Enter is a line break. Esc closes
// it and nothing is run.
//
// While it is open it owns the keyboard (see keyboardOwner): a q is a q, and none
// of the commands of the home page is for it.
type ParamsView struct {
	*tview.Box

	pages    *tview.Pages
	pageName string
	form     *params.Form
	inputs   []*tview.TextArea
	sql      string

	status  string
	restore tview.Primitive
	onRun   func(values map[string]params.Value)
	onClose func()
	closed  bool

	first int // the first row that is shown, when they do not all fit
}

// NewParamsView makes the prompt for the parameters of sql. onRun is called
// with the values when they all fit their types.
func NewParamsView(pages *tview.Pages, sql string, form *params.Form, onRun func(map[string]params.Value)) *ParamsView {
	view := &ParamsView{
		Box:   tview.NewBox(),
		pages: pages,
		form:  form,
		sql:   sql,
		onRun: onRun,
	}

	view.pageName = fmt.Sprintf("%s_%p", pageNameParams, view)
	view.SetBorder(true)
	view.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	view.SetBorderColor(app.Styles.BorderColor)
	view.SetTitle(" Query values · Ctrl-Enter run · Tab next · Ctrl-Y type · Ctrl-N NULL · Esc cancel ")

	fieldStyle := tcell.StyleDefault.Foreground(app.Styles.PrimaryTextColor).Background(app.Styles.ContrastBackgroundColor)
	selectedStyle := tcell.StyleDefault.Foreground(app.Styles.ContrastSecondaryTextColor).Background(app.Styles.SecondaryTextColor)

	for i := range form.Rows {
		field := tview.NewTextArea()
		field.SetWrap(false)
		field.SetMaxLength(params.MaxValueBytes)
		field.SetTextStyle(fieldStyle)
		field.SetSelectedStyle(selectedStyle)
		field.SetBackgroundColor(app.Styles.ContrastBackgroundColor)
		field.SetText(form.Rows[i].Value.Text, true)

		// After the first text, so that putting it there is not an edit.
		row := i
		field.SetChangedFunc(func() {
			view.form.SetText(row, field.GetText())
			view.status = ""
		})

		view.inputs = append(view.inputs, field)
	}

	return view
}

// OwnsKeyboard says that, while the prompt is open, every key is for it and no
// command of the home page is (see keyboardOwner).
func (v *ParamsView) OwnsKeyboard() bool { return !v.closed }

// Show puts the prompt in front of the other pages and gives it the keyboard.
// restore is what gets the keyboard back when it closes without running.
func (v *ParamsView) Show(restore tview.Primitive) {
	v.restore = restore
	v.closed = false

	showPopup(v.pages, v.pageName, v, v)
}

// Hide closes the prompt. The keyboard goes back to where it was unless
// running, which hands it over to the query.
func (v *ParamsView) Hide(giveBack bool) {
	if v.closed {
		return
	}

	v.closed = true
	v.pages.RemovePage(v.pageName)

	if giveBack && v.restore != nil {
		App.SetFocus(v.restore)
	}

	if v.onClose != nil {
		v.onClose()
	}
}

// Focus gives the keyboard to the field of the active row.
func (v *ParamsView) Focus(delegate func(p tview.Primitive)) {
	v.Box.Focus(delegate)
	v.syncFocus()
}

func (v *ParamsView) syncFocus() {
	for i, field := range v.inputs {
		if i == v.form.Active && v.Box.HasFocus() {
			field.Focus(func(tview.Primitive) {})
		} else if field.HasFocus() {
			field.Blur()
		}
	}
}

// HasFocus is true while the prompt has the keyboard, whichever field has it.
func (v *ParamsView) HasFocus() bool {
	if v.Box.HasFocus() {
		return true
	}

	for _, field := range v.inputs {
		if field.HasFocus() {
			return true
		}
	}

	return false
}

// PasteHandler gives what is pasted to the field of the active row, with its line
// breaks: a value may be several lines.
func (v *ParamsView) PasteHandler() func(pastedText string, setFocus func(p tview.Primitive)) {
	return v.WrapPasteHandler(func(text string, setFocus func(p tview.Primitive)) {
		if v.closed || v.form.Active >= len(v.inputs) {
			return
		}

		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")

		if handler := v.inputs[v.form.Active].PasteHandler(); handler != nil {
			handler(text, setFocus)
		}
	})
}

// isRunKey says that the key runs the query: Ctrl-Enter, or Alt-Enter for the
// terminals that cannot tell Ctrl-Enter from Enter. A plain Enter is a line break.
func isRunKey(event *tcell.EventKey) bool {
	return event.Key() == tcell.KeyEnter && event.Modifiers()&(tcell.ModCtrl|tcell.ModAlt) != 0
}

// InputHandler turns keys into calls.
func (v *ParamsView) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	return v.WrapInputHandler(func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
		if v.closed {
			return
		}

		if event.Key() == tcell.KeyEscape {
			v.Hide(true)

			return
		}

		if isRunKey(event) {
			v.run()

			return
		}

		// In a value of several lines the arrows move inside it, until the cursor is
		// on the first or the last line, where they go on to the other values.
		if v.movesInsideValue(event) {
			v.typeInto(event, setFocus)

			return
		}

		switch app.Keymaps.Group(app.ParamsGroup).Resolve(event) {
		case commands.ParamRun:
			v.run()
		case commands.ParamNext:
			v.move(1)
		case commands.ParamPrev:
			v.move(-1)
		case commands.ParamKind:
			v.form.CycleKind(v.form.Active)
			v.status = ""
		case commands.ParamNull:
			v.form.ToggleNull(v.form.Active)
			v.status = ""
		default:
			// Everything else is typing: the field of the active row takes it.
			v.typeInto(event, setFocus)
		}
	})
}

// typeInto gives a key to the text area of the active row.
func (v *ParamsView) typeInto(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	if v.form.Active >= len(v.inputs) {
		return
	}

	if handler := v.inputs[v.form.Active].InputHandler(); handler != nil {
		handler(event, setFocus)
	}
}

// movesInsideValue says that an Up or Down is for the lines of the active value:
// it has more lines in that direction than the cursor has passed.
func (v *ParamsView) movesInsideValue(event *tcell.EventKey) bool {
	if v.form.Active >= len(v.inputs) || event.Modifiers()&tcell.ModAlt != 0 {
		return false
	}

	if row := v.form.Rows[v.form.Active]; row.Value.Kind == params.Null {
		return false
	}

	area := v.inputs[v.form.Active]
	_, from, to := area.GetSelection()
	whole := area.GetText()

	switch event.Key() {
	case tcell.KeyUp:
		return strings.Contains(whole[:min(from, len(whole))], "\n")
	case tcell.KeyDown:
		return strings.Contains(whole[min(to, len(whole)):], "\n")
	}

	return false
}

func (v *ParamsView) move(delta int) {
	v.form.Move(delta)
	v.status = ""
	v.syncFocus()
}

// run checks every value and, when they all fit, closes the prompt and hands
// them over; otherwise it goes to the first one that does not fit and says why.
func (v *ParamsView) run() {
	if v.closed {
		return
	}

	if bad := v.form.FirstInvalid(); bad >= 0 {
		v.form.Active = bad
		v.syncFocus()
		v.status = v.form.Rows[bad].Param.Label + ": " + v.form.Rows[bad].Problem

		return
	}

	values := v.form.Values()
	v.Hide(false)

	if v.onRun != nil {
		v.onRun(values)
	}
}

// valueRows is how many lines the row takes: the active one shows its lines, up to
// room, and the others one.
func (v *ParamsView) valueRows(i, room int) int {
	if i != v.form.Active || v.form.Rows[i].Value.Kind == params.Null {
		return 1
	}

	lines := strings.Count(v.inputs[i].GetText(), "\n") + 1

	return max(1, min(lines, min(maxValueRows, room)))
}

// Draw shows the lines of the parameters.
func (v *ParamsView) Draw(screen tcell.Screen) {
	v.Box.DrawForSubclass(screen, v)

	x, y, width, height := v.GetInnerRect()
	if width < 20 || height < 4 {
		return
	}

	text := tcell.StyleDefault.Foreground(app.Styles.PrimaryTextColor).Background(app.Styles.PrimitiveBackgroundColor)
	dim := tcell.StyleDefault.Foreground(app.Styles.TertiaryTextColor).Background(app.Styles.PrimitiveBackgroundColor)
	bad := tcell.StyleDefault.Foreground(app.Styles.ErrorColor).Background(app.Styles.PrimitiveBackgroundColor)
	accent := tcell.StyleDefault.Foreground(app.Styles.SecondaryTextColor).Background(app.Styles.PrimitiveBackgroundColor).Bold(true)
	field := tcell.StyleDefault.Foreground(app.Styles.PrimaryTextColor).Background(app.Styles.ContrastBackgroundColor)

	put(screen, x, y, width, " "+firstLine(v.sql), dim)

	labelWidth := 4
	for _, row := range v.form.Rows {
		labelWidth = max(labelWidth, len([]rune(row.Param.Label)))
	}
	labelWidth = min(labelWidth, width/3)
	const kindWidth = 10

	// The last two lines are the problem and the keys.
	room := max(height-4, 1)
	v.scrollTo(room)

	at := y + 2
	end := at + room
	shown := 0

	for i := v.first; i < len(v.form.Rows) && at < end; i++ {
		shown++
		row := v.form.Rows[i]
		rows := min(v.valueRows(i, end-at), end-at)
		active := i == v.form.Active

		mark, style := "  ", text
		if active {
			mark, style = "▸ ", accent
		}
		if row.Problem != "" {
			style = bad
		}

		used := put(screen, x, at, width, mark, style)
		used += put(screen, x+used, at, width-used, fitCell(row.Param.Label, labelWidth)+"  ", style)
		used += put(screen, x+used, at, width-used, fitCell("["+row.Value.Kind.String()+"]", kindWidth)+" ", dim)

		area := v.inputs[i]

		switch {
		case row.Value.Kind == params.Null:
			put(screen, x+used, at, width-used, "NULL", dim)
			area.SetRect(0, 0, 0, 0)
		case active && width-used > 0:
			area.SetRect(x+used, at, width-used, rows)

			// Typing while the area had no room scrolled it; with room for every line, show them from the first.
			if _, column := area.GetOffset(); strings.Count(area.GetText(), "\n")+1 <= rows {
				area.SetOffset(0, column)
			}

			area.Draw(screen)
		case width-used > 0:
			// A value that is not being edited: its first line, and a mark when there are more.
			put(screen, x+used, at, width-used, fitCell(valueSummary(area.GetText()), width-used), field)
			area.SetRect(0, 0, 0, 0)
		}

		at += rows
	}

	if v.first > 0 || v.first+shown < len(v.form.Rows) {
		put(screen, x+width-12, y, 12, fmt.Sprintf("%d of %d", v.form.Active+1, len(v.form.Rows)), dim)
	}

	message, style := v.status, bad
	if message == "" && v.form.Active < len(v.form.Rows) {
		if row := v.form.Rows[v.form.Active]; row.Problem != "" {
			message = row.Param.Label + ": " + row.Problem
		}
	}
	if message == "" {
		message, style = "The values are sent apart from the query; they are never part of its text", dim
	}

	put(screen, x, y+height-2, width, " "+message, style)
	put(screen, x, y+height-1, width, " Ctrl-Enter runs when every value fits · Enter new line · Tab/↑↓ next · Ctrl-Y type · Ctrl-N NULL", dim)
}

// valueSummary is the first line of a value, with a mark when it has more lines.
func valueSummary(value string) string {
	first, rest, more := strings.Cut(value, "\n")
	if !more {
		return strings.ReplaceAll(first, "\t", " ")
	}

	return strings.ReplaceAll(first, "\t", " ") + fmt.Sprintf(" ↵ +%d", strings.Count(rest, "\n")+1)
}

// scrollTo moves the first shown row so that the active one is shown whole.
func (v *ParamsView) scrollTo(room int) {
	last := len(v.form.Rows) - 1
	v.first = max(0, min(v.first, last))

	if v.form.Active < v.first {
		v.first = v.form.Active
	}

	// The rows from the first one to the active one, with the lines of the active one,
	// have to fit.
	for v.first < v.form.Active && v.form.Active-v.first+v.valueRows(v.form.Active, room) > room {
		v.first++
	}
}

func firstLine(sql string) string {
	sql = strings.TrimSpace(sql)
	if i := strings.IndexAny(sql, "\r\n"); i >= 0 {
		sql = sql[:i] + " …"
	}

	return sql
}

func fitCell(text string, width int) string {
	n := len([]rune(text))
	if n >= width {
		return string([]rune(text)[:width])
	}

	return text + strings.Repeat(" ", width-n)
}
