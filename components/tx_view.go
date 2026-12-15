package components

import (
	"fmt"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/internal/txn"
)

const pageNameTransaction = "transaction"

// txSource is what the panel is made from, so that it can be tested without a
// table and a database.
type txSource struct {
	summary func() txSummary
	entries func() ([]txn.Entry, int)
	text    func() string
	// begin, commit and rollback ask for the thing and return at once: they wait
	// for the database on a goroutine of their own, and the panel follows what
	// they do by being drawn again.
	begin, commit, rollback func()
	// unavailable is why transactions are not offered, empty when they are.
	unavailable string
}

// TxView is the transaction of an editor tab: its state, the keys to begin, commit
// and roll back, and the log of what ran in it. Commit and roll back ask for a
// second press, because neither can be taken back. What it shows is read every
// time it is drawn, so it follows a transaction that is being worked on from the
// editor behind it.
type TxView struct {
	*tview.Box

	pages    *tview.Pages
	pageName string
	src      txSource
	now      func() time.Time
	write    func(text string) error

	log     listCursor
	follow  bool
	armed   commands.Command
	status  string
	restore tview.Primitive

	bodyHeight int
}

// NewTxView makes the panel.
func NewTxView(pages *tview.Pages, src txSource) *TxView {
	view := &TxView{
		Box:    tview.NewBox(),
		pages:  pages,
		src:    src,
		now:    time.Now,
		write:  copyText,
		follow: true,
	}

	view.pageName = fmt.Sprintf("%s_%p", pageNameTransaction, view)
	view.SetBorder(true)
	view.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	view.SetBorderColor(app.Styles.BorderColor)
	view.updateTitle()

	return view
}

// Show puts the panel in front of the other pages and gives it the keyboard.
func (v *TxView) Show(restore tview.Primitive) {
	v.restore = restore

	showPopup(v.pages, v.pageName, v, v)
}

// Hide closes the panel and gives the keyboard back.
func (v *TxView) Hide() {
	v.pages.RemovePage(v.pageName)

	if v.restore != nil {
		App.SetFocus(v.restore)
	}
}

func (v *TxView) updateTitle() {
	title := " Transaction"

	switch {
	case v.status != "":
		title += " · " + v.status
	case v.armed == commands.TxCommit:
		title += " · press c again to COMMIT · any other key cancels"
	case v.armed == commands.TxRollback:
		title += " · press r again to ROLL BACK · any other key cancels"
	case v.src.unavailable != "":
		title += " · Esc close"
	default:
		title += " · b begin · c commit · r roll back · j k move · y copy log · Esc close"
	}

	v.SetTitle(escapeText(title) + " ")
}

func (v *TxView) flash(message string) {
	v.status = message
	v.updateTitle()
}

func (v *TxView) style(foreground tcell.Color) tcell.Style {
	return tcell.StyleDefault.Foreground(foreground).Background(app.Styles.PrimitiveBackgroundColor)
}

func (v *TxView) base() tcell.Style { return v.style(app.Styles.PrimaryTextColor) }
func (v *TxView) dim() tcell.Style  { return v.style(app.Styles.TertiaryTextColor) }
func (v *TxView) warn() tcell.Style { return v.style(app.Styles.ErrorColor) }
func (v *TxView) good() tcell.Style { return v.style(app.Styles.SQLStringColor) }

// txHeadline says what state the transaction is in.
func txHeadline(s txSummary, unavailable string) string {
	switch {
	case unavailable != "":
		return " Transactions are not available here"
	case s.Busy && s.State == txn.None:
		return " ◆ Beginning a transaction…"
	case s.State == txn.None && s.Last.Reason != 0:
		return fmt.Sprintf(" No transaction is open · the last one was %s at %s (%s, %d that may change data)",
			s.Last.Reason, s.Last.At.Format("15:04:05"), plural(s.Last.Statements, "statement", "statements"), s.Last.Writes)
	case s.State == txn.None:
		return " No transaction is open · b begins one; the statements you run in the editor are then in it"
	}

	text := " ◆ " + transactionText(s)
	if s.Database != "" {
		text += " · in " + s.Database
	}

	return text + " · begun " + s.Began.Format("15:04:05")
}

// txNotes are the things that need a look, the most important first.
func txNotes(s txSummary, unavailable string) []string {
	var notes []string

	if unavailable != "" {
		return []string{unavailable}
	}

	if s.State == txn.Failed {
		notes = append(notes, "The transaction has failed: the database refuses every statement until it is rolled back (r), or until ROLLBACK TO SAVEPOINT")
	}

	if s.Idle {
		notes = append(notes, fmt.Sprintf("Nothing has run in it for %s. It still holds its locks and keeps rows from being cleaned up: commit or roll back. It is not rolled back for you", idleText(s.IdleFor)))
	}

	if s.State != txn.None {
		notes = append(notes, "It is on a connection of its own: the tree, other tabs and the tables you open do not see what it changed until it is committed")
	}

	return notes
}

// txEntryLine is one statement of the log, in a line.
func txEntryLine(e txn.Entry) string {
	status := "ok"
	if !e.OK {
		status = "ERR"
	}

	rows := ""
	if e.Rows >= 0 {
		rows = plural(int(e.Rows), "row", "rows")
	}

	return fmt.Sprintf("%3d  %s  %-3s  %-9s  %s", e.Seq, e.At.Format("15:04:05"), status, rows, strings.Join(strings.Fields(e.SQL), " "))
}

func (v *TxView) Draw(screen tcell.Screen) {
	v.Box.DrawForSubclass(screen, v)

	x, y, width, height := v.GetInnerRect()
	if width < 24 || height < 8 {
		return
	}

	summary := txSummary{}
	if v.src.summary != nil {
		summary = v.src.summary()
	}

	headStyle := v.base().Bold(true)
	if summary.State == txn.Failed || summary.Idle {
		headStyle = v.warn().Bold(true)
	}

	put(screen, x, y, width, txHeadline(summary, v.src.unavailable), headStyle)

	// Each note has its own lines, so that a long one does not push the next out.
	var notes []string

	for _, note := range txNotes(summary, v.src.unavailable) {
		for i, line := range wrapWords(note, width-4, 3) {
			prefix := "   "
			if i == 0 {
				prefix = " ⚠ "
			}

			notes = append(notes, prefix+line)
		}
	}

	notes = notes[:min(len(notes), 7)]

	for i, line := range notes {
		style := v.warn()
		if summary.State == txn.Active && !summary.Idle {
			style = v.dim()
		}

		put(screen, x, y+1+i, width, line, style)
	}

	if v.src.unavailable != "" || v.src.entries == nil {
		return
	}

	entries, dropped := v.src.entries()
	top := y + 1 + len(notes)

	detailHeight := min(max(height/4, 3), 7)
	bodyHeight := height - (top - y) - detailHeight - 1

	if bodyHeight < 3 {
		return
	}

	v.bodyHeight = bodyHeight - 1

	v.log.setCount(len(entries))
	if v.follow {
		v.log.last()
	}

	v.log.follow(max(v.bodyHeight, 1))

	head := " Seq  Time      OK   Rows       Statement"
	if dropped > 0 {
		head = fmt.Sprintf(" %s older are not in the log · %s", plural(dropped, "statement", "statements"), strings.TrimSpace(head))
	}

	put(screen, x, top, width, head, v.dim())

	if len(entries) == 0 {
		put(screen, x, top+1, width, " Nothing has run in it yet.", v.dim())
	}

	for row := 0; row < bodyHeight-1; row++ {
		at := v.log.top + row
		if at >= len(entries) {
			break
		}

		style := v.base()
		if !entries[at].OK {
			style = v.warn()
		}

		pointer := " "
		if at == v.log.at {
			pointer = ">"
			style = style.Bold(true).Reverse(true)
		}

		put(screen, x, top+1+row, width, pointer+txEntryLine(entries[at]), style)
	}

	for column := 0; column < width; column++ {
		screen.SetContent(x+column, top+bodyHeight, tview.Borders.Horizontal, nil, v.style(app.Styles.BorderColor))
	}

	if v.log.at < len(entries) {
		v.drawDetails(screen, x, top+bodyHeight+1, width, detailHeight, entries[v.log.at])
	}
}

// drawDetails shows the statement under the cursor whole, and how it ended.
func (v *TxView) drawDetails(screen tcell.Screen, x, y, width, height int, e txn.Entry) {
	var lines []string

	lines = append(lines, wrapWords(strings.Join(strings.Fields(e.SQL), " "), width-2, max(height-2, 1))...)

	meta := fmt.Sprintf("took %s", e.Elapsed.Round(time.Millisecond))
	if e.Rows >= 0 {
		meta += " · " + plural(int(e.Rows), "row", "rows")
	}

	lines = append(lines, meta)

	if e.Err != "" {
		lines = append(lines, "error: "+e.Err)
	}

	if e.Note != "" {
		lines = append(lines, "note: "+e.Note)
	}

	for i, line := range lines {
		if i >= height {
			break
		}

		style := v.base()

		switch {
		case strings.HasPrefix(line, "error: "), strings.HasPrefix(line, "note: "):
			style = v.warn()
		case line == meta:
			style = v.dim()
		}

		put(screen, x, y+i, width, " "+line, style)
	}
}

func (v *TxView) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	return v.WrapInputHandler(func(event *tcell.EventKey, _ func(p tview.Primitive)) {
		v.key(event)
	})
}

func (v *TxView) key(event *tcell.EventKey) {
	command := app.Keymaps.Group(app.TxGroup).Resolve(event)

	if v.status != "" {
		v.status = ""
	}

	armed := v.armed
	v.armed = commands.Noop
	v.updateTitle()

	if event.Key() == tcell.KeyEscape || command == commands.OpenTransaction {
		v.Hide()

		return
	}

	page := max(v.bodyHeight-1, 1)

	switch event.Key() {
	case tcell.KeyPgDn:
		v.log.move(page)
		v.follow = v.log.at >= v.log.count-1
	case tcell.KeyPgUp:
		v.log.move(-page)
		v.follow = false
	}

	switch command {
	case commands.MoveDown:
		v.log.move(1)
		v.follow = v.log.at >= v.log.count-1
	case commands.MoveUp:
		v.log.move(-1)
		v.follow = false
	case commands.GotoTop:
		v.log.first()
		v.follow = false
	case commands.GotoBottom:
		v.log.last()
		v.follow = true
	case commands.Copy:
		v.copyLog()
	case commands.TxBegin, commands.TxCommit, commands.TxRollback:
		v.act(command, armed)
	}
}

// act is a key that changes the transaction. Commit and roll back are made by the
// second press of the same key.
func (v *TxView) act(command, armed commands.Command) {
	if v.src.unavailable != "" {
		v.flash(v.src.unavailable)

		return
	}

	s := v.src.summary()

	switch {
	case s.Busy:
		v.flash("wait: the transaction is being begun or ended")

		return
	case command == commands.TxBegin && s.State != txn.None:
		v.flash("a transaction is already open")

		return
	case command != commands.TxBegin && s.State == txn.None:
		v.flash("no transaction is open")

		return
	}

	switch command {
	case commands.TxBegin:
		v.src.begin()
		v.flash("beginning…")
	case commands.TxCommit:
		if armed != commands.TxCommit {
			v.armed = commands.TxCommit
			v.updateTitle()

			return
		}

		v.src.commit()
		v.flash("committing…")
	case commands.TxRollback:
		if armed != commands.TxRollback {
			v.armed = commands.TxRollback
			v.updateTitle()

			return
		}

		v.src.rollback()
		v.flash("rolling back…")
	}
}

func (v *TxView) copyLog() {
	text := ""
	if v.src.text != nil {
		text = v.src.text()
	}

	if strings.TrimSpace(text) == "" {
		v.flash("nothing to copy yet")

		return
	}

	if err := v.write(text); err != nil {
		logger.Error("Error copying the log of the transaction", map[string]any{"error": err.Error()})
		v.flash("copy failed: " + err.Error())

		return
	}

	v.flash("log copied")
}

// wrapWords breaks text into at most maxLines lines of at most width columns: what
// does not fit ends the last line with an ellipsis.
func wrapWords(text string, width, maxLines int) []string {
	if width < 4 || maxLines < 1 {
		return nil
	}

	lines := wrapText(text, width)
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = clipTo(lines[maxLines-1]+" …", width)
	}

	return lines
}
