package components

import (
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
)

// whichKeyDelay is how long a half typed command has to wait before the box
// with the keys that can follow shows up: a command that is typed quickly,
// like dd, never flashes it.
var whichKeyDelay = 250 * time.Millisecond

// whichKey is a key, or the keys, that can follow, and what they do.
type whichKey struct {
	keys string
	what string
}

var whichKeyOperators = map[string]string{
	"d":  "Delete",
	"c":  "Change",
	"y":  "Yank (copy)",
	">":  "Indent",
	"<":  "Dedent",
	"gu": "Lowercase",
	"gU": "Uppercase",
	"g~": "Toggle case",
}

var whichKeyMotions = []whichKey{
	{"w W", "next word"},
	{"b B", "previous word"},
	{"e E", "end of the word"},
	{"0 ^ $", "line start, first character, line end"},
	{"h l", "one character left, right"},
	{"j k", "this and the line below, above"},
	{"gg G", "up to the start, the end of the text"},
	{"{ }", "previous, next paragraph"},
	{"%", "matching bracket"},
	{"f t", "up to a character, before it"},
	{"F T", "back to a character, after it"},
	{"i a", "inside, around an object"},
}

var whichKeyObjects = []whichKey{
	{"w W", "word"},
	{"\" ' `", "quotes"},
	{"( ) b", "parentheses"},
	{"[ ]", "square brackets"},
	{"{ } B", "curly brackets"},
	{"p", "paragraph"},
}

// whichKeyHints tells which keys can follow the half typed command, and the
// title of the box. The pending keys are the ones the editor shows in its
// status bar, a count included.
func whichKeyHints(pending string) (title string, items []whichKey) {
	command := strings.TrimLeft(strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return -1
		}
		return r
	}, pending), " ")

	if command == "" {
		return "", nil
	}

	if name, ok := whichKeyOperators[command]; ok {
		whole := command[len(command)-1:]
		items = append(items, whichKey{whole, "the whole line"})
		return command + "  " + name + "…", append(items, whichKeyMotions...)
	}

	switch command {
	case "g":
		return "g  go to…", []whichKey{
			{"g", "the start of the text"},
			{"u", "lowercase, then a motion"},
			{"U", "uppercase, then a motion"},
			{"~", "toggle case, then a motion"},
		}
	case "f", "F", "t", "T":
		return command + "  to a character…", []whichKey{{"<char>", "the character to go to"}}
	case "r":
		return "r  replace…", []whichKey{{"<char>", "the new character"}}
	case "q":
		return "q  record a macro…", []whichKey{{"a-z 0-9", "the register to record into (A-Z adds to it)"}}
	case "@":
		return "@  play a macro…", []whichKey{{"a-z 0-9", "the register to play"}, {"@", "the one that was played last"}}
	case "\"":
		return "\"  register…", []whichKey{{"<name>", "there is one register, any name works"}}
	}

	// An operator followed by g, i or a.
	last := command[len(command)-1:]
	operator := command[:len(command)-1]
	if name, ok := whichKeyOperators[operator]; ok {
		switch last {
		case "g":
			return command + "  " + name + "…", []whichKey{{"g", "up to the start of the text"}}
		case "i", "a":
			where := "inside"
			if last == "a" {
				where = "around"
			}
			return command + "  " + name + " " + where + "…", whichKeyObjects
		}
	}

	return "", nil
}

// armWhichKey starts the wait for the box when the pending keys have changed.
func (e *SQLEditor) armWhichKey() {
	pending := e.ed.Pending()
	if pending == e.whichKeyFor {
		return
	}

	e.whichKeyFor = pending
	e.whichKeyAt = time.Now()

	if e.whichKeyTimer != nil {
		e.whichKeyTimer.Stop()
	}

	if pending == "" {
		return
	}

	// Nothing is drawn unless a key arrives, so the box asks for a draw when
	// its time has come.
	// The application is taken now, in the goroutine of the keys, and not when
	// the timer fires: a timer that is left must not read the global later.
	var application *tview.Application
	if app.App != nil {
		application = app.App.Application
	}

	if application == nil {
		return
	}

	e.whichKeyTimer = time.AfterFunc(whichKeyDelay, func() {
		application.QueueUpdateDraw(func() {})
	})
}

// stopWhichKey drops the timer that asks for a draw, for an editor that is
// done with: a timer that is left runs once more, after its owner is gone.
func (e *SQLEditor) stopWhichKey() {
	if e == nil {
		return
	}

	if e.whichKeyTimer != nil {
		e.whichKeyTimer.Stop()
	}

	e.whichKeyFor = ""
}

// drawWhichKey draws the box in the lower right corner of the text.
func (e *SQLEditor) drawWhichKey(screen tcell.Screen, x, y, width, height int) {
	if e.whichKeyFor == "" || time.Since(e.whichKeyAt) < whichKeyDelay {
		return
	}

	title, items := whichKeyHints(e.whichKeyFor)
	if len(items) == 0 {
		return
	}

	// Fill columns of the height that is free.
	perColumn := min(len(items), max(height-2, 1))
	columns := (len(items) + perColumn - 1) / perColumn

	keyWidth, whatWidth := 0, 0
	for _, item := range items {
		keyWidth = max(keyWidth, visibleLen(item.keys, editorTabWidth))
		whatWidth = max(whatWidth, visibleLen(item.what, editorTabWidth))
	}

	columnWidth := keyWidth + 2 + whatWidth
	boxWidth := min(columns*columnWidth+(columns-1)*2+4, width)
	boxHeight := perColumn + 2
	if boxWidth < 8 || boxHeight > height {
		return
	}

	left := x + width - boxWidth
	top := y + height - boxHeight

	border := tcell.StyleDefault.Foreground(app.Styles.ActiveBorderColor).Background(app.Styles.AutocompleteBackgroundColor)
	text := tcell.StyleDefault.Foreground(app.Styles.AutocompleteTextColor).Background(app.Styles.AutocompleteBackgroundColor)
	keyStyle := tcell.StyleDefault.Foreground(app.Styles.SQLKeywordColor).Background(app.Styles.AutocompleteBackgroundColor).Bold(true)
	whatStyle := tcell.StyleDefault.Foreground(app.Styles.AutocompleteDescriptionColor).Background(app.Styles.AutocompleteBackgroundColor)

	for row := 0; row < boxHeight; row++ {
		for col := 0; col < boxWidth; col++ {
			ch := ' '
			style := text

			switch {
			case row == 0 && col == 0:
				ch, style = '╭', border
			case row == 0 && col == boxWidth-1:
				ch, style = '╮', border
			case row == boxHeight-1 && col == 0:
				ch, style = '╰', border
			case row == boxHeight-1 && col == boxWidth-1:
				ch, style = '╯', border
			case row == 0 || row == boxHeight-1:
				ch, style = tcell.RuneHLine, border
			case col == 0 || col == boxWidth-1:
				ch, style = tcell.RuneVLine, border
			}

			screen.SetContent(left+col, top+row, ch, nil, style)
		}
	}

	whichKeyPut(screen, left+2, top, left+boxWidth-2, " "+title+" ", border.Bold(true))

	for i, item := range items {
		column, row := i/perColumn, i%perColumn
		itemX := left + 2 + column*(columnWidth+2)
		itemY := top + 1 + row
		limit := left + boxWidth - 2

		whichKeyPut(screen, itemX, itemY, limit, item.keys, keyStyle)
		whichKeyPut(screen, itemX+keyWidth+2, itemY, limit, item.what, whatStyle)
	}
}

// whichKeyPut writes the text from x on, and stops before limit.
func whichKeyPut(screen tcell.Screen, x, y, limit int, text string, style tcell.Style) {
	for _, ch := range text {
		if x >= limit {
			return
		}

		screen.SetContent(x, y, ch, nil, style)
		x += max(runeWidth(ch), 1)
	}
}
