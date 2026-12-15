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

// ParamsView asks for the values of the parameters of a query: a line for each
// one with its name, its type and the value being typed. It shows a params.Form
// and turns keys into calls on it; what the values mean is in internal/params.
//
// Nothing is run until Enter, and every value has to fit its type first. Esc
// closes it and nothing is run.
type ParamsView struct {
	*tview.Box

	pages    *tview.Pages
	pageName string
	form     *params.Form
	inputs   []*tview.InputField
	sql      string

	status  string
	restore tview.Primitive
	onRun   func(values map[string]params.Value)
	onClose func()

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
	view.SetTitle(" Query values · Enter run · Tab next · Ctrl-Y type · Ctrl-N NULL · Esc cancel ")

	for i := range form.Rows {
		field := tview.NewInputField()
		field.SetText(form.Rows[i].Value.Text)
		field.SetFieldBackgroundColor(app.Styles.ContrastBackgroundColor)
		field.SetFieldTextColor(app.Styles.PrimaryTextColor)

		row := i
		field.SetChangedFunc(func(text string) {
			view.form.SetText(row, text)
			view.status = ""
		})

		view.inputs = append(view.inputs, field)
	}

	return view
}

// Show puts the prompt in front of the other pages and gives it the keyboard.
// restore is what gets the keyboard back when it closes without running.
func (v *ParamsView) Show(restore tview.Primitive) {
	v.restore = restore

	showPopup(v.pages, v.pageName, v, v)
}

// Hide closes the prompt. The keyboard goes back to where it was unless
// running, which hands it over to the query.
func (v *ParamsView) Hide(giveBack bool) {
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

// PasteHandler gives what is pasted to the field of the active row.
func (v *ParamsView) PasteHandler() func(pastedText string, setFocus func(p tview.Primitive)) {
	return v.WrapPasteHandler(func(text string, setFocus func(p tview.Primitive)) {
		if v.form.Active < len(v.inputs) {
			if handler := v.inputs[v.form.Active].PasteHandler(); handler != nil {
				handler(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", " "), "\n", " "), setFocus)
			}
		}
	})
}

// InputHandler turns keys into calls.
func (v *ParamsView) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	return v.WrapInputHandler(func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
		if event.Key() == tcell.KeyEscape {
			v.Hide(true)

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
			if v.form.Active < len(v.inputs) {
				if handler := v.inputs[v.form.Active].InputHandler(); handler != nil {
					handler(event, setFocus)
				}
			}
		}
	})
}

func (v *ParamsView) move(delta int) {
	v.form.Move(delta)
	v.status = ""
	v.syncFocus()
}

// run checks every value and, when they all fit, closes the prompt and hands
// them over; otherwise it goes to the first one that does not fit and says why.
func (v *ParamsView) run() {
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

	put(screen, x, y, width, " "+firstLine(v.sql), dim)

	labelWidth := 4
	for _, row := range v.form.Rows {
		labelWidth = max(labelWidth, len([]rune(row.Param.Label)))
	}
	labelWidth = min(labelWidth, width/3)
	const kindWidth = 10

	// The last two lines are the problem and the keys.
	visible := max(height-4, 1)
	v.scrollTo(visible)

	for line := 0; line < visible && v.first+line < len(v.form.Rows); line++ {
		i := v.first + line
		row := v.form.Rows[i]
		at := y + 2 + line

		mark, style := "  ", text
		if i == v.form.Active {
			mark = "▸ "
		}
		if row.Problem != "" {
			style = bad
		}

		used := put(screen, x, at, width, mark, style)
		used += put(screen, x+used, at, width-used, fitCell(row.Param.Label, labelWidth)+"  ", style)
		used += put(screen, x+used, at, width-used, fitCell("["+row.Value.Kind.String()+"]", kindWidth)+" ", dim)

		field := v.inputs[i]
		if row.Value.Kind == params.Null {
			put(screen, x+used, at, width-used, "NULL", dim)
			field.SetRect(0, 0, 0, 0)

			continue
		}

		if width-used > 0 {
			field.SetRect(x+used, at, width-used, 1)
			field.Draw(screen)
		}
	}

	if hidden := len(v.form.Rows) - visible; hidden > 0 {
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
	put(screen, x, y+height-1, width, " Ctrl-Y type · Ctrl-N NULL · Enter runs only when every value fits", dim)
}

// scrollTo moves the first shown row so that the active one is shown.
func (v *ParamsView) scrollTo(visible int) {
	switch {
	case v.form.Active < v.first:
		v.first = v.form.Active
	case v.form.Active >= v.first+visible:
		v.first = v.form.Active - visible + 1
	}

	v.first = max(0, min(v.first, max(len(v.form.Rows)-visible, 0)))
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
