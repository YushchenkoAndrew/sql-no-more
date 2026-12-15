package components

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/internal/coltype"
	"github.com/jorgerojas26/lazysql/internal/inspector"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

const pageNameInspector = "inspector"

type inspectorPane int

const (
	paneFields inspectorPane = iota
	paneValue
)

// InspectorView is the full-screen Inspector: the fields of one row on the left,
// the value of the field under the cursor on the right. The sidebar is for a
// quick look; this is for reading a value (a long text, a JSON document) and
// for what is known about the column.
//
// The data and the rules are in internal/inspector and inspectorValue; the view
// only draws them and turns keys into calls. It draws only the fields and the
// lines that are on the screen, so a row of a thousand columns and a value of a
// million lines cost what a screen costs.
type InspectorView struct {
	*tview.Box

	pages    *tview.Pages
	pageName string
	model    *inspector.Inspector
	value    inspectorValue
	dialect  sqlstmt.Dialect

	pane       inspectorPane
	listOffset int

	// prompt is the line for the filter of the fields or the search of the
	// value; it is only drawn while it is open.
	prompt     *tview.InputField
	promptOpen bool
	promptFor  inspectorPane

	status string

	// stale says whether the rows that were being inspected have been replaced.
	// A view that is stale does nothing but close.
	stale func() bool

	// restore gets the focus back when the view closes.
	restore tview.Primitive
	// jump follows the foreign key of a field of a row of the result.
	jump func(row int, field inspector.Field) bool
	// onClose is told that the view closed.
	onClose func()
	// write puts text on the clipboard. It is copyText; the tests give it
	// their own.
	write func(text string) error

	// bodyHeight is the lines the panes had in the last frame, so that keys
	// scroll by what is on the screen.
	bodyHeight int
	// valueWidth is the width of the pane of the value, as it was drawn:
	// the lines are laid out for it and not for the width of the whole view.
	valueWidth int
}

// NewInspectorView makes the view for the rows of the source, at the row.
func NewInspectorView(pages *tview.Pages, source inspector.Source, row int, dialect sqlstmt.Dialect) *InspectorView {
	view := &InspectorView{
		Box:     tview.NewBox(),
		pages:   pages,
		model:   inspector.New(source, row),
		dialect: dialect,
		write:   copyText,
		value:   inspectorValue{wrap: app.App.Config().JSONViewerWordWrap},
	}

	view.pageName = fmt.Sprintf("%s_%p", pageNameInspector, view)
	view.SetBorder(true)
	view.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	view.SetBorderColor(app.Styles.BorderColor)

	view.prompt = tview.NewInputField()
	view.prompt.SetFieldBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	view.prompt.SetFieldTextColor(app.Styles.PrimaryTextColor)
	view.prompt.SetLabelColor(app.Styles.SecondaryTextColor)

	view.syncValue()
	view.updateTitle()

	return view
}

// Show puts the view in front of the other pages and gives it the keyboard.
func (v *InspectorView) Show(restore tview.Primitive) {
	v.restore = restore

	// The view fills the screen: the Inspector is for reading, and the width is
	// what a long value needs.
	showPopup(v.pages, v.pageName, v, v)
}

// Hide closes the view and gives the keyboard back.
func (v *InspectorView) Hide() {
	v.pages.RemovePage(v.pageName)

	if v.restore != nil {
		App.SetFocus(v.restore)
	}

	if v.onClose != nil {
		v.onClose()
	}
}

// syncValue shows the field under the cursor in the value pane.
func (v *InspectorView) syncValue() {
	field, ok := v.model.Current()
	if !ok {
		v.value.set(inspector.Field{Text: ""})
		v.value.text = ""

		return
	}

	v.value.set(field)
}

func (v *InspectorView) updateTitle() {
	title := fmt.Sprintf(" Inspector · row %d of %d", v.model.Row()+1, v.model.Rows())

	if filter := v.model.Filter(); filter != "" {
		title += fmt.Sprintf(" · filter %q: %d of %d fields", filter, v.model.Len(), v.model.Total())
	}

	if v.status != "" {
		title += " · " + v.status
	} else {
		title += " · [ ] rows · / filter · Tab pane · y copy · Esc close"
	}

	v.SetTitle(escapeText(title) + " ")
}

// cells is how wide a character is on the screen.
func cells(r rune) int {
	if r < 0x7f {
		if r < 0x20 {
			return 0
		}

		return 1
	}

	return tview.TaggedStringWidth(string(r))
}

// Draw draws the fields and the value that are on the screen.
func (v *InspectorView) Draw(screen tcell.Screen) {
	v.Box.DrawForSubclass(screen, v)

	x, y, width, height := v.GetInnerRect()
	if width < 10 || height < 3 {
		return
	}

	bodyHeight := height - 1 // the last line is the prompt or the status
	v.bodyHeight = bodyHeight

	listWidth := min(max(width/3, 24), 48)
	if listWidth > width-12 {
		listWidth = width / 2
	}

	v.drawFields(screen, x, y, listWidth, bodyHeight)

	for row := 0; row < bodyHeight; row++ {
		screen.SetContent(x+listWidth, y+row, tview.Borders.Vertical, nil, tcell.StyleDefault.Foreground(app.Styles.BorderColor).Background(app.Styles.PrimitiveBackgroundColor))
	}

	v.valueWidth = width - listWidth - 1
	v.drawValue(screen, x+listWidth+1, y, v.valueWidth, bodyHeight)
	v.drawFooter(screen, x, y+bodyHeight, width)
}

func (v *InspectorView) base() tcell.Style {
	return tcell.StyleDefault.Foreground(app.Styles.PrimaryTextColor).Background(app.Styles.PrimitiveBackgroundColor)
}

func (v *InspectorView) dim() tcell.Style {
	return tcell.StyleDefault.Foreground(app.Styles.TertiaryTextColor).Background(app.Styles.PrimitiveBackgroundColor)
}

// put writes text at the place, up to the width, and returns the columns used.
func put(screen tcell.Screen, x, y, width int, text string, style tcell.Style) int {
	used := 0

	for _, r := range text {
		w := cells(r)
		if used+w > width {
			break
		}

		if r < 0x20 {
			r = '·'
			w = 1
		}

		if w > 0 {
			screen.SetContent(x+used, y, r, nil, style)
		}

		used += w
	}

	return used
}

// fieldLabel is what is written for a field in the list: flags for the keys,
// the name, and the state of the value.
func fieldLabel(field inspector.Field) (flags, state string) {
	switch {
	case field.PrimaryKey && field.ForeignKey != nil:
		flags = "PF"
	case field.PrimaryKey:
		flags = "PK"
	case field.ForeignKey != nil:
		flags = "FK"
	}

	switch field.State() {
	case inspector.StateNull:
		state = "NULL"
	case inspector.StateEmpty:
		state = "empty"
	}

	return flags, state
}

func (v *InspectorView) drawFields(screen tcell.Screen, x, y, width, height int) {
	v.listOffset = v.model.Follow(v.listOffset, height-1)

	header := fmt.Sprintf("Fields %d/%d", v.model.Len(), v.model.Total())
	style := v.base().Bold(true)

	if v.pane == paneFields {
		style = style.Underline(true)
	}

	put(screen, x, y, width, header, style)

	for i, item := range v.model.Window(v.listOffset, height-1) {
		row := y + 1 + i
		line := v.base()

		if item.Position == v.model.Cursor() {
			line = line.Reverse(v.pane == paneFields).Bold(v.pane != paneFields)
		}

		// clear the line, so the selection is a bar
		for column := 0; column < width; column++ {
			screen.SetContent(x+column, row, ' ', nil, line)
		}

		flags, state := fieldLabel(item.Field)
		stateWidth := utf8.RuneCountInString(state)
		used := 0

		if flags != "" {
			used += put(screen, x, row, width, flags+" ", line.Bold(true))
		} else {
			used += put(screen, x, row, width, "   ", line)
		}

		nameWidth := max(width-used-stateWidth-1, 1)
		put(screen, x+used, row, nameWidth, item.Field.Name, line)

		if state != "" {
			put(screen, x+width-stateWidth, row, stateWidth, state, line.Italic(true))
		}
	}
}

func (v *InspectorView) drawValue(screen tcell.Screen, x, y, width, height int) {
	if width < 4 {
		return
	}

	if v.model.Len() == 0 {
		put(screen, x, y, width, "no field matches the filter", v.dim().Italic(true))

		return
	}

	field := v.value.field

	// the head: name, type, flags
	head := field.Name

	if label := field.TypeLabel(); label != "" {
		head += " · " + label
	}

	if field.PrimaryKey {
		head += " · primary key"
	}

	if field.ForeignKey != nil {
		head += fmt.Sprintf(" · → %s(%s)", field.ForeignKey.Table, strings.Join(field.ForeignKey.Columns, ", "))
	}

	if field.Type.Nullable == coltype.NotNull {
		head += " · not null"
	}

	headStyle := v.base().Bold(true)
	if v.pane == paneValue {
		headStyle = headStyle.Underline(true)
	}

	put(screen, x, y, width, head, headStyle)

	if height < 2 {
		return
	}

	// the numbers of the lines
	v.value.ensureLayout(max(width-numberWidth(v.value.lines)-2, 4), cells)

	gutter := numberWidth(v.value.lines) + 1
	textWidth := max(width-gutter-1, 1)
	v.value.follow(height - 1)

	empty := field.State() == inspector.StateEmpty && v.value.text == ""

	for i := 0; i < height-1; i++ {
		index := v.value.top + i
		if index >= len(v.value.lines) {
			break
		}

		line := v.value.lines[index]
		row := y + 1 + i

		style := v.base()
		if index == v.value.cursor && v.pane == paneValue {
			for column := 0; column < width; column++ {
				screen.SetContent(x+column, row, ' ', nil, style.Reverse(true))
			}

			style = style.Reverse(true)
		}

		if !line.Cont {
			put(screen, x, row, gutter-1, fmt.Sprintf("%*d", gutter-1, line.No), v.dim())
		}

		if empty {
			put(screen, x+gutter, row, textWidth, "(empty string)", v.dim().Italic(true))

			continue
		}

		if field.Null {
			put(screen, x+gutter, row, textWidth, "NULL", v.dim().Italic(true))

			continue
		}

		v.drawLine(screen, x+gutter, row, textWidth, v.value.text[line.Start:line.End], line.Start, style)
	}
}

// numberWidth is how many characters the biggest line number needs.
func numberWidth(lines []inspector.Line) int {
	number := 1
	if len(lines) > 0 {
		number = lines[len(lines)-1].No
	}

	return len(fmt.Sprint(number))
}

// drawLine draws a line of the value; the matches of the search are underlined
// and the current one is bold and reversed.
func (v *InspectorView) drawLine(screen tcell.Screen, x, y, width int, text string, offset int, style tcell.Style) {
	used := 0

	next := v.firstMatchAfter(offset)

	for at := 0; at < len(text); {
		r, size := utf8.DecodeRuneInString(text[at:])
		pos := offset + at

		cell := style

		for next < len(v.value.matches) && v.value.matches[next].Offset+v.value.matches[next].Len <= pos {
			next++
		}

		if next < len(v.value.matches) {
			match := v.value.matches[next]
			if pos >= match.Offset && pos < match.Offset+match.Len {
				cell = cell.Underline(true)

				if next == v.value.matchIndex {
					cell = cell.Reverse(true).Bold(true)
				}
			}
		}

		if r == '\t' {
			stop := 4 - used%4
			for i := 0; i < stop && used < width; i++ {
				screen.SetContent(x+used, y, ' ', nil, cell)
				used++
			}

			at += size

			continue
		}

		w := cells(r)
		if r < 0x20 {
			r, w = '·', 1
		}

		if used+w > width {
			break
		}

		if w > 0 {
			screen.SetContent(x+used, y, r, nil, cell)
		}

		used += w
		at += size
	}
}

// firstMatchAfter is the index of the first match that ends after the offset.
func (v *InspectorView) firstMatchAfter(offset int) int {
	low, high := 0, len(v.value.matches)

	for low < high {
		middle := (low + high) / 2
		if v.value.matches[middle].Offset+v.value.matches[middle].Len <= offset {
			low = middle + 1
		} else {
			high = middle
		}
	}

	return low
}

func (v *InspectorView) drawFooter(screen tcell.Screen, x, y, width int) {
	for column := 0; column < width; column++ {
		screen.SetContent(x+column, y, ' ', nil, v.base())
	}

	switch {
	case v.promptOpen:
		v.prompt.SetRect(x, y, width, 1)
		v.prompt.Draw(screen)
	case v.stale != nil && v.stale():
		put(screen, x, y, width, "The result changed since this was opened: press any key to close", v.base().Bold(true))
	default:
		put(screen, x, y, width, v.footer(), v.dim())
	}
}

// footer says what the value pane is showing.
func (v *InspectorView) footer() string {
	parts := make([]string, 0, 6)

	if v.value.raw {
		parts = append(parts, "raw")
	} else {
		parts = append(parts, "formatted")
	}

	if v.value.tree {
		parts = append(parts, "tree")
	}

	if v.value.wrap && v.value.jtree == nil {
		parts = append(parts, "wrapped")
	}

	if v.value.query != "" {
		count := fmt.Sprintf("%d matches", len(v.value.matches))
		if v.value.moreMatch {
			count = fmt.Sprintf("%d+ matches", inspector.MaxMatches)
		}

		if len(v.value.matches) > 0 {
			count = fmt.Sprintf("%d of %s", v.value.matchIndex+1, count)
		}

		parts = append(parts, fmt.Sprintf("/%s: %s", v.value.query, count))
	}

	if path, ok := v.value.treePath(); ok {
		parts = append(parts, inspector.JSONPath(path))
	}

	if field, ok := v.model.Current(); ok {
		if len(field.ReferencedBy) > 0 {
			shown := field.ReferencedBy[:min(len(field.ReferencedBy), 3)]
			label := "← " + strings.Join(shown, ", ")

			if more := len(field.ReferencedBy) - len(shown); more > 0 {
				label += fmt.Sprintf(" +%d", more)
			}

			parts = append(parts, label)
		}

		switch field.State() {
		case inspector.StateNull:
			parts = append(parts, "NULL")
		case inspector.StateEmpty:
			parts = append(parts, "empty string")
		default:
			parts = append(parts, fmt.Sprintf("%d bytes", len(field.Text)))
		}
	}

	return strings.Join(parts, " · ")
}

// InputHandler turns keys into calls. The prompt takes the keys while it is open.
func (v *InspectorView) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	return v.WrapInputHandler(func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
		if v.stale != nil && v.stale() {
			v.Hide()

			return
		}

		if v.promptOpen {
			v.promptKey(event, setFocus)

			return
		}

		v.key(event)
	})
}

func (v *InspectorView) promptKey(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	switch event.Key() {
	case tcell.KeyEscape:
		// Escape leaves the prompt and drops what was typed in it.
		v.closePrompt(false)
	case tcell.KeyEnter:
		v.closePrompt(true)
	default:
		if handler := v.prompt.InputHandler(); handler != nil {
			handler(event, setFocus)
		}

		// The filter of the fields works as it is typed.
		if v.promptFor == paneFields {
			v.model.SetFilter(v.prompt.GetText())
			v.syncValue()
			v.updateTitle()
		}
	}
}

func (v *InspectorView) openPrompt(pane inspectorPane) {
	v.promptOpen, v.promptFor = true, pane

	if pane == paneFields {
		v.prompt.SetLabel("filter fields: ")
		v.prompt.SetText(v.model.Filter())
	} else {
		v.prompt.SetLabel("search value: ")
		v.prompt.SetText(v.value.query)
	}
}

// closePrompt closes the prompt. A search is made when it is accepted; the
// filter of the fields was applied while it was typed, and Escape puts it back.
func (v *InspectorView) closePrompt(accept bool) {
	v.promptOpen = false

	if v.promptFor == paneFields {
		if !accept {
			v.model.SetFilter("")
			v.syncValue()
			v.updateTitle()
		}

		return
	}

	if !accept {
		return
	}

	query := v.prompt.GetText()
	v.value.ensureLayout(max(v.valueWidth-numberWidth(v.value.lines)-2, 4), cells)

	if query == "" {
		v.value.search("")
		v.status = ""
	} else if count := v.value.search(query); count == 0 {
		v.status = "no match"
	} else {
		v.status = ""

		v.value.step(0, v.bodyHeight-1)
	}

	v.updateTitle()
}

// key handles a key of the view.
func (v *InspectorView) key(event *tcell.EventKey) {
	command := app.Keymaps.Group(app.InspectorGroup).Resolve(event)

	// The message of the last thing that was done goes away with the next key.
	if v.status != "" {
		v.status = ""
		v.updateTitle()
	}

	if event.Key() == tcell.KeyEscape && v.pane == paneValue && v.value.query != "" {
		// The first Escape ends the search, the next one closes the view.
		v.value.search("")

		return
	}

	if event.Key() == tcell.KeyEscape || command == commands.OpenInspector {
		v.Hide()

		return
	}

	height := max(v.bodyHeight-1, 1)

	switch command {
	case commands.MoveDown, commands.MoveUp, commands.GotoTop, commands.GotoBottom:
		v.moveCursor(command, height)
	case commands.InspectorNextRow:
		v.stepRow(1)
	case commands.InspectorPrevRow:
		v.stepRow(-1)
	case commands.InspectorSwitchPane:
		v.pane = 1 - v.pane
	case commands.Search:
		v.openPrompt(v.pane)
	case commands.NextFoundNode:
		v.stepMatch(1, height)
	case commands.PreviousFoundNode:
		v.stepMatch(-1, height)
	case commands.InspectorToggleRaw:
		v.value.setMode(!v.value.raw, v.value.tree && v.value.raw, v.value.wrap)
	case commands.InspectorToggleTree:
		if v.value.canTree() {
			v.value.setMode(v.value.raw, !v.value.tree, v.value.wrap)
		} else {
			v.flash("not JSON")
		}
	case commands.InspectorFold:
		if !v.value.fold() {
			v.flash("nothing to fold")
		}
	case commands.ToggleJSONViewerWrap:
		v.value.setMode(v.value.raw, v.value.tree, !v.value.wrap)
	case commands.Copy:
		v.copyField(inspector.CopyRaw)
	case commands.InspectorCopyDisplay:
		v.copyField(inspector.CopyDisplay)
	case commands.InspectorCopySQL:
		v.copyField(inspector.CopySQL)
	case commands.InspectorCopyPath:
		v.copyPath(false)
	case commands.InspectorCopyPostgresPath:
		v.copyPath(true)
	case commands.ForeignKeyJump:
		v.followForeignKey()
	}
}

func (v *InspectorView) flash(message string) {
	v.status = message
	v.updateTitle()
}

func (v *InspectorView) moveCursor(command commands.Command, height int) {
	if v.pane == paneFields {
		switch command {
		case commands.MoveDown:
			v.model.Move(1)
		case commands.MoveUp:
			v.model.Move(-1)
		case commands.GotoTop:
			v.model.SetCursor(0)
		case commands.GotoBottom:
			v.model.SetCursor(v.model.Len() - 1)
		}

		v.syncValue()

		return
	}

	v.value.ensureLayout(max(v.valueWidth-numberWidth(v.value.lines)-2, 4), cells)

	switch command {
	case commands.MoveDown:
		v.value.move(1, height)
	case commands.MoveUp:
		v.value.move(-1, height)
	case commands.GotoTop:
		v.value.toLine(0, height)
	case commands.GotoBottom:
		v.value.toLine(len(v.value.lines)-1, height)
	}
}

// stepRow goes to the next or the previous row, without closing the view.
func (v *InspectorView) stepRow(delta int) {
	if !v.model.Step(delta) {
		v.flash("no more rows")

		return
	}

	v.syncValue()
	v.updateTitle()
}

func (v *InspectorView) stepMatch(delta, height int) {
	v.value.ensureLayout(max(v.valueWidth-numberWidth(v.value.lines)-2, 4), cells)

	if v.value.query == "" {
		v.flash("no search: / to search the value")

		return
	}

	if !v.value.step(delta, height) {
		v.flash("no match")
	}
}

func (v *InspectorView) copyField(kind inspector.CopyKind) {
	field, ok := v.model.Current()
	if !ok {
		return
	}

	v.copy(field.Copy(kind, v.dialect))
}

func (v *InspectorView) copyPath(postgres bool) {
	steps, ok := v.value.treePath()
	if !ok {
		v.flash("the path is of a line of the tree: t shows the value as a tree")

		return
	}

	if postgres {
		v.copy(inspector.PostgresPath(steps))

		return
	}

	v.copy(inspector.JSONPath(steps))
}

func (v *InspectorView) copy(text string) {
	if err := v.write(text); err != nil {
		logger.Error("Error copying from the Inspector", map[string]any{"error": err.Error()})
		v.flash("copy failed: " + err.Error())

		return
	}

	v.flash("copied")
}

// followForeignKey closes the view and follows the foreign key of the field.
func (v *InspectorView) followForeignKey() {
	field, ok := v.model.Current()
	if !ok || field.ForeignKey == nil {
		v.flash("not a foreign key")

		return
	}

	row := v.model.Row()

	if v.jump == nil || !foreignKeyValueNavigable(field.Text, field.Null) {
		v.flash("this value points nowhere")

		return
	}

	v.Hide()
	v.jump(row, field)
}
