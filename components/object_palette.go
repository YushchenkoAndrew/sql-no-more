package components

import (
	"fmt"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/internal/objnav"
)

const pageNameObjects = "ObjectPalette"

// paletteSource is what the palette is made from, so that it can be tested
// without a tree and a database. Everything is called on the goroutine of the
// screen.
type paletteSource struct {
	// objects are the tables and views of the schema that is loaded (no query is
	// made), and whether the objects of a database are all there.
	objects func() ([]objnav.Object, func(database string) bool)
	entries func() []objnav.Entry
	// open runs after the palette has closed. asSelect is Ctrl-L: a SELECT in the
	// editor, for a table too.
	open   func(o objnav.Object, asSelect bool)
	pin    func(o objnav.Object, pinned bool) error
	forget func(key string) error
}

// ObjectPalette is the list of the tables and views for going to one by name. With
// nothing typed it is the favorites, the ones opened last and most; typing looks
// for the characters in order, anywhere in the name (usr finds users). It reads
// the schema the tree already has, and what it remembers of what was opened is the
// store of the connection. An object that was dropped or renamed is shown as such,
// not hidden and not opened.
type ObjectPalette struct {
	*tview.Grid

	pages   *tview.Pages
	src     paletteSource
	now     func() time.Time
	restore tview.Primitive

	input  *tview.InputField
	list   *paletteList
	status *tview.TextView
	frame  *tview.Frame

	rows    []objnav.Row
	at      int
	total   int
	message string
}

// NewObjectPalette makes the palette and ranks what is there.
func NewObjectPalette(pages *tview.Pages, src paletteSource) *ObjectPalette {
	p := &ObjectPalette{pages: pages, src: src, now: time.Now, at: -1}

	p.input = tview.NewInputField()
	p.input.SetLabel(" > ")
	p.input.SetLabelColor(app.Styles.SecondaryTextColor)
	p.input.SetFieldBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	p.input.SetFieldTextColor(app.Styles.PrimaryTextColor)
	p.input.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	p.input.SetPlaceholder("name of a table or view")
	p.input.SetPlaceholderTextColor(app.Styles.TertiaryTextColor)
	p.input.SetChangedFunc(func(string) { p.refresh(true) })
	p.input.SetInputCapture(p.key)

	p.list = &paletteList{Box: tview.NewBox(), palette: p}
	p.list.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)

	p.status = tview.NewTextView().SetDynamicColors(true)
	p.status.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)

	body := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(p.input, 1, 0, true).
		AddItem(p.list, 0, 1, false).
		AddItem(p.status, 1, 0, false)
	body.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)

	p.frame = tview.NewFrame(body)
	p.frame.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	p.frame.SetBorder(true)
	p.frame.SetBorderColor(app.Styles.ActiveBorderColor)
	p.frame.SetBorders(0, 0, 0, 0, 0, 0)
	p.frame.SetTitle(" Objects · Enter open · Ctrl-L SELECT · Ctrl-F favorite · Ctrl-X forget · Esc close ")
	p.frame.SetTitleColor(app.Styles.ActiveBorderColor)

	small := tview.NewGrid().SetRows(1, 0, 1).SetColumns(1, 0, 1).SetMinSize(1, 1)
	small.AddItem(p.frame, 0, 0, 3, 3, 0, 0, true)

	large := tview.NewGrid().SetRows(0, 24, 0).SetColumns(0, 100, 0).SetMinSize(1, 1)
	large.AddItem(p.frame, 1, 1, 1, 1, 0, 0, true)

	p.Grid = tview.NewGrid().SetRows(0).SetColumns(0)
	p.Grid.AddItem(small, 0, 0, 1, 1, 0, 0, true)
	p.Grid.AddItem(large, 0, 0, 1, 1, 0, 100, true)

	p.refresh(false)

	return p
}

// Show puts the palette in front and gives it the keyboard.
func (p *ObjectPalette) Show(restore tview.Primitive) {
	p.restore = restore

	p.pages.RemovePage(pageNameObjects)
	p.pages.AddPage(pageNameObjects, p.Grid, true, true)
	App.SetFocus(p.input)
}

// Hide closes the palette. The keyboard goes back to where it was.
func (p *ObjectPalette) Hide() {
	p.pages.RemovePage(pageNameObjects)

	if p.restore != nil {
		App.SetFocus(p.restore)
	}
}

// refresh ranks what is there for what is typed. When the person typed, the first
// match is chosen; otherwise the object that was chosen stays chosen.
func (p *ObjectPalette) refresh(typed bool) {
	var (
		objects []objnav.Object
		known   func(string) bool
		entries []objnav.Entry
	)

	if p.src.objects != nil {
		objects, known = p.src.objects()
	}

	if p.src.entries != nil {
		entries = p.src.entries()
	}

	chosen := ""
	if p.at >= 0 && p.at < len(p.rows) && p.rows[p.at].IsItem() {
		chosen = p.rows[p.at].Item.Key()
	}

	query := p.input.GetText()
	items := objnav.Rank(query, objects, entries, objnav.Options{Now: p.now(), Known: known})

	p.total = len(objects)
	p.rows = objnav.Rows(items, strings.TrimSpace(query) != "")
	p.at = objnav.First(p.rows)

	if !typed && chosen != "" {
		if at := objnav.Find(p.rows, chosen); at >= 0 {
			p.at = at
		}
	}

	p.message = ""
	p.updateStatus()
}

func (p *ObjectPalette) updateStatus() {
	text := p.message

	if text == "" {
		switch {
		case p.total == 0:
			text = "No tables or views are loaded yet: the tree is still reading the schema, or there are none"
		case objnav.First(p.rows) < 0:
			text = fmt.Sprintf("Nothing matches %q among %s", strings.TrimSpace(p.input.GetText()), plural(p.total, "object", "objects"))
		default:
			text = plural(p.total, "object", "objects") + " in the schema"
		}
	}

	p.status.SetText(" " + escapeText(text))
}

func (p *ObjectPalette) say(text string) {
	p.message = text
	p.updateStatus()
}

func (p *ObjectPalette) chosen() (objnav.Item, bool) {
	if p.at < 0 || p.at >= len(p.rows) || !p.rows[p.at].IsItem() {
		return objnav.Item{}, false
	}

	return p.rows[p.at].Item, true
}

// key is the capture of the field: the keys of the palette are taken, and the rest
// are typed.
func (p *ObjectPalette) key(event *tcell.EventKey) *tcell.EventKey {
	if event.Key() == tcell.KeyEscape {
		p.Hide()

		return nil
	}

	command := app.Keymaps.Group(app.ObjectsGroup).Resolve(event)
	page := max(p.list.height-1, 1)

	// What was said for the last key is not true of this one.
	if command != commands.Noop {
		p.message = ""
	}

	switch command {
	case commands.OpenObjects:
		p.Hide()
	case commands.MoveDown:
		p.at = objnav.Step(p.rows, p.at, 1)
	case commands.MoveUp:
		p.at = objnav.Step(p.rows, p.at, -1)
	case commands.PageNext:
		p.at = objnav.Step(p.rows, p.at, page)
	case commands.PagePrev:
		p.at = objnav.Step(p.rows, p.at, -page)
	case commands.ObjectOpen:
		p.open(false)
	case commands.ObjectQuery:
		p.open(true)
	case commands.ObjectPin:
		p.togglePin()
	case commands.ObjectForget:
		p.forgetChosen()
	default:
		return event
	}

	p.updateStatus()

	return nil
}

func (p *ObjectPalette) open(asSelect bool) {
	item, ok := p.chosen()
	if !ok {
		return
	}

	if item.Missing {
		p.say(item.Label() + " is not in the schema any more: it was dropped or renamed. Ctrl-X forgets it")

		return
	}

	p.Hide()

	if p.src.open != nil {
		p.src.open(item.Object, asSelect)
	}
}

func (p *ObjectPalette) togglePin() {
	item, ok := p.chosen()
	if !ok || p.src.pin == nil {
		return
	}

	if err := p.src.pin(item.Object, !item.Pinned); err != nil {
		p.refresh(false)
		p.say("Not saved: " + err.Error())

		return
	}

	p.refresh(false)

	if item.Pinned {
		p.say(item.Label() + " is not a favorite any more")
	} else {
		p.say(item.Label() + " is a favorite")
	}
}

func (p *ObjectPalette) forgetChosen() {
	item, ok := p.chosen()
	if !ok || p.src.forget == nil {
		return
	}

	if item.Count == 0 && !item.Pinned && item.Last.IsZero() {
		p.say("Nothing is kept of " + item.Label() + ": it has not been opened or made a favorite")

		return
	}

	if err := p.src.forget(item.Key()); err != nil {
		p.say("Not saved: " + err.Error())

		return
	}

	p.refresh(false)
	p.say("Forgot " + item.Label())
}

// paletteList draws the rows.
type paletteList struct {
	*tview.Box

	palette *ObjectPalette
	top     int
	height  int
}

func (l *paletteList) style(foreground tcell.Color) tcell.Style {
	return tcell.StyleDefault.Foreground(foreground).Background(app.Styles.PrimitiveBackgroundColor)
}

func (l *paletteList) Draw(screen tcell.Screen) {
	l.Box.DrawForSubclass(screen, l)

	x, y, width, height := l.GetInnerRect()
	l.height = height

	p := l.palette
	if width < 12 || height < 1 {
		return
	}

	// Keep the chosen row in the window, and show the heading above the first row of
	// its group when the window starts there.
	if p.at >= 0 {
		if p.at < l.top {
			l.top = p.at
		}

		if p.at >= l.top+height {
			l.top = p.at - height + 1
		}

		if p.at == l.top+0 && l.top > 0 && !p.rows[l.top-1].IsItem() {
			l.top--
		}
	}

	l.top = min(max(l.top, 0), max(len(p.rows)-height, 0))

	now := p.now()

	for line := 0; line < height; line++ {
		at := l.top + line
		if at >= len(p.rows) {
			break
		}

		row := p.rows[at]

		if !row.IsItem() {
			put(screen, x, y+line, width, " "+row.Heading, l.style(app.Styles.TertiaryTextColor).Bold(true))

			continue
		}

		l.drawItem(screen, x, y+line, width, row.Item, at == p.at, now)
	}
}

func (l *paletteList) drawItem(screen tcell.Screen, x, y, width int, item objnav.Item, selected bool, now time.Time) {
	base := l.style(app.Styles.PrimaryTextColor)

	switch {
	case item.Missing:
		base = l.style(app.Styles.TertiaryTextColor)
	case item.View:
		base = l.style(app.Styles.SecondaryTextColor)
	}

	if selected {
		base = base.Reverse(true)
	}

	// The whole line takes the style, so that the selection is a bar.
	for column := 0; column < width; column++ {
		screen.SetContent(x+column, y, ' ', nil, base)
	}

	star := "  "
	if item.Pinned {
		star = "★ "
	}

	// The right side: what it is, where, and how it was used. It gives way when
	// there is no room.
	var right []string

	switch {
	case item.Missing:
		right = append(right, "not in the schema · Ctrl-X forgets")
	default:
		if item.View {
			right = append(right, "view")
		}

		if item.Database != "" {
			right = append(right, item.Database)
		}

		if item.Count > 0 {
			right = append(right, fmt.Sprintf("%d× · %s", item.Count, ago(now, item.Last)))
		}
	}

	info := strings.Join(right, " · ")
	infoWidth := textWidth(info)

	labelRoom := width - 3 - textWidth(star)
	if infoWidth > 0 && labelRoom-infoWidth-2 >= 12 {
		labelRoom -= infoWidth + 2
	} else {
		info, infoWidth = "", 0
	}

	pointer := " "
	if selected {
		pointer = ">"
	}

	put(screen, x, y, 2, pointer, base)
	put(screen, x+1, y, textWidth(star), star, base.Bold(item.Pinned))

	label := clipTo(item.Label(), labelRoom)
	matched := map[int]bool{}

	for _, position := range item.Positions {
		matched[position] = true
	}

	column := x + 1 + textWidth(star)
	for i, r := range []rune(label) {
		style := base
		if matched[i] {
			style = base.Bold(true).Underline(true)
		}

		if column+cells(r) > x+width {
			break
		}

		screen.SetContent(column, y, r, nil, style)
		column += cells(r)
	}

	if info != "" {
		style := l.style(app.Styles.TertiaryTextColor)
		if item.Missing {
			style = l.style(app.Styles.ErrorColor)
		}

		if selected {
			style = style.Reverse(true)
		}

		put(screen, x+width-infoWidth-1, y, infoWidth, info, style)
	}
}
