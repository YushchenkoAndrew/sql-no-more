package components

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/internal/cellmark"
	"github.com/jorgerojas26/lazysql/internal/resultdiff"
)

const (
	pageNameDiff = "diff"

	// inlineCompareRows is how many rows, in the two results together, are
	// compared on the goroutine of the screen: below it the wait is not felt.
	inlineCompareRows = 20000

	diffMaxColumnWidth = 28
	diffMinColumnWidth = 4
	diffWidthSample    = 300
)

// DiffSource is what the comparison view is made from.
type DiffSource struct {
	// Records is the result on the screen, the header first.
	Records [][]string
	// Prefer is the primary key of the table, when there is one.
	Prefer []string
	// Partial: the result on the screen was cut short.
	Partial bool
	// Snapshots are the snapshots of the tab, the newest first; there is at
	// least one.
	Snapshots []resultdiff.Snapshot
	// Drop forgets a snapshot and returns those that are left.
	Drop func(id int) []resultdiff.Snapshot
	// Restore puts a snapshot back as the result and says why it could not
	// (empty text: it did). Nil where that is not possible, and RestoreWhy says why.
	Restore    func(resultdiff.Snapshot) string
	RestoreWhy string
	// Inline makes the comparison run on the calling goroutine whatever the
	// size of the results.
	Inline bool
	// MaxRows bounds the rows compared; zero is the default.
	MaxRows int
}

type diffMode uint8

const (
	diffChanges diffMode = iota
	diffSnapshotRows
)

// DiffView is a result set against a snapshot of it: the rows that are added,
// removed or changed, with the cells that changed marked, and below the row
// under the cursor what it was before. The rows of the snapshot can be read
// there too. What differs is worked out in internal/resultdiff, here are the
// keys and the drawing. The snapshot is old data, so the view says when it was
// kept wherever it shows it.
type DiffView struct {
	*tview.Box

	pages    *tview.Pages
	pageName string
	src      DiffSource
	snaps    []resultdiff.Snapshot
	index    int
	now      func() time.Time

	chosen    []string
	diff      *resultdiff.Diff
	err       error
	computing bool
	// generation numbers the comparisons: only the last one is shown.
	generation int
	entries    []resultdiff.Entry

	mode    diffMode
	changes listCursor
	rows    listCursor
	left    int
	widths  []int

	picking bool
	pick    listCursor
	picked  map[string]bool

	status  string
	restore tview.Primitive
	write   func(text string) error

	bodyHeight int
}

// NewDiffView makes the view, comparing the result with the newest snapshot.
func NewDiffView(pages *tview.Pages, src DiffSource) *DiffView {
	view := &DiffView{
		Box:   tview.NewBox(),
		pages: pages,
		src:   src,
		snaps: src.Snapshots,
		now:   time.Now,
		write: copyText,
	}

	view.pageName = fmt.Sprintf("%s_%p", pageNameDiff, view)
	view.SetBorder(true)
	view.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	view.SetBorderColor(app.Styles.BorderColor)
	view.updateTitle()
	view.recompute()

	return view
}

// Show puts the view in front of the other pages and gives it the keyboard.
func (v *DiffView) Show(restore tview.Primitive) {
	v.restore = restore

	showPopup(v.pages, v.pageName, v, v)
}

// Hide closes the view and gives the keyboard back.
func (v *DiffView) Hide() {
	v.generation++ // a comparison that is still running is not wanted
	v.pages.RemovePage(v.pageName)

	if v.restore != nil {
		App.SetFocus(v.restore)
	}
}

func (v *DiffView) snap() resultdiff.Snapshot { return v.snaps[v.index] }

func (v *DiffView) updateTitle() {
	title := " Compare"

	switch {
	case v.status != "":
		title += " · " + v.status
	case v.picking:
		title += " · j k move · Space choose · Enter compare · Esc back"
	default:
		title += " · j k move · Tab snapshot rows · [ ] snapshots · K key · r restore · x drop · y copy · Esc close"
	}

	v.SetTitle(escapeText(title) + " ")
}

func (v *DiffView) flash(message string) {
	v.status = message
	v.updateTitle()
}

func (v *DiffView) style(foreground tcell.Color) tcell.Style {
	return tcell.StyleDefault.Foreground(foreground).Background(app.Styles.PrimitiveBackgroundColor)
}

func (v *DiffView) base() tcell.Style { return v.style(app.Styles.PrimaryTextColor) }
func (v *DiffView) dim() tcell.Style  { return v.style(app.Styles.TertiaryTextColor) }
func (v *DiffView) warn() tcell.Style { return v.style(app.Styles.ErrorColor) }
func (v *DiffView) good() tcell.Style { return v.style(app.Styles.SQLStringColor) }

// options are how the comparison is made now.
func (v *DiffView) options() resultdiff.Options {
	prefer := v.src.Prefer
	if len(prefer) == 0 {
		prefer = v.snap().Key
	}

	return resultdiff.Options{Key: v.chosen, Prefer: prefer, MaxRows: v.src.MaxRows}
}

// recompute compares the result with the snapshot that is chosen. A big
// comparison runs on a goroutine of its own and the view says so meanwhile.
func (v *DiffView) recompute() {
	v.generation++

	generation := v.generation
	snap, after, opts := v.snap(), v.src.Records, v.options()

	v.diff, v.err, v.entries = nil, nil, nil
	v.widths = nil
	v.changes = listCursor{}
	v.rows = listCursor{}
	v.rows.setCount(len(snap.Rows))

	apply := func(diff *resultdiff.Diff, err error) {
		if generation != v.generation {
			return
		}

		v.computing = false
		v.diff, v.err = diff, err

		if diff != nil {
			v.entries = diff.Entries()
		}

		v.changes.setCount(len(v.entries))
		v.widths = nil
	}

	if v.src.Inline || len(after)+len(snap.Rows) <= inlineCompareRows {
		v.computing = false
		diff, err := resultdiff.Compare(snap, after, opts)
		apply(diff, err)

		return
	}

	v.computing = true

	go func() {
		diff, err := resultdiff.Compare(snap, after, opts)

		App.QueueUpdateDraw(func() { apply(diff, err) })
	}()
}

// diffCellText is a cell as it is shown: a NULL, an empty text and a default
// are words, apart from a text that says the same, and a text is on one line.
func diffCellText(cell string) (text string, dim bool) {
	text, kind := cellmark.Decode(cell)

	switch kind {
	case cellmark.IsNull:
		return "NULL", true
	case cellmark.IsEmpty:
		return "''", true
	case cellmark.IsDefault:
		return "DEFAULT", true
	}

	if text == "" {
		return "''", true
	}

	return strings.NewReplacer("\r\n", "⏎", "\n", "⏎", "\r", "⏎", "\t", " ").Replace(text), false
}

func diffCellPlain(cell string) string {
	text, _ := diffCellText(cell)

	return text
}

// clipTo cuts text to a width, with an ellipsis where it was cut.
func clipTo(text string, width int) string {
	if width <= 0 {
		return ""
	}

	used := 0

	for i, r := range text {
		w := cells(r)
		if used+w > width {
			// The last cell is the ellipsis.
			cut := []rune(text[:i])
			for used > width-1 && len(cut) > 0 {
				used -= cells(cut[len(cut)-1])
				cut = cut[:len(cut)-1]
			}

			return string(cut) + "…"
		}

		used += w
	}

	return text
}

func textWidth(text string) int {
	n := 0
	for _, r := range text {
		n += cells(r)
	}

	return n
}

// columnNames are the columns that the list shows now.
func (v *DiffView) columnNames() []string {
	if v.mode == diffSnapshotRows || v.diff == nil {
		return v.snap().Columns
	}

	return v.diff.Columns
}

// lineCount is how many lines the list has.
func (v *DiffView) lineCount() int {
	if v.mode == diffSnapshotRows {
		return len(v.snap().Rows)
	}

	return len(v.entries)
}

// line is the line at an index: its sign, its cells, the cells that changed
// and the entry it is of.
func (v *DiffView) line(at int) (mark string, row []string, hot map[int]bool, kind resultdiff.Kind) {
	if v.mode == diffSnapshotRows {
		return " ", v.snap().Rows[at], nil, resultdiff.Modified
	}

	entry := v.entries[at]

	if entry.Kind == resultdiff.Modified {
		hot = map[int]bool{}
		for _, c := range entry.Cols {
			hot[c] = true
		}
	}

	return entry.Kind.Mark(), v.diff.Row(entry), hot, entry.Kind
}

// columnWidths fits the columns to what is in the first lines.
func (v *DiffView) columnWidths() []int {
	if v.widths != nil {
		return v.widths
	}

	names := v.columnNames()
	widths := make([]int, len(names))

	for i, name := range names {
		widths[i] = textWidth(name)
	}

	for at := 0; at < min(v.lineCount(), diffWidthSample); at++ {
		_, row, _, _ := v.line(at)

		for i := range names {
			if i < len(row) {
				text, _ := diffCellText(row[i])
				widths[i] = max(widths[i], textWidth(text))
			}
		}
	}

	for i := range widths {
		widths[i] = min(max(widths[i], diffMinColumnWidth), diffMaxColumnWidth)
	}

	v.widths = widths

	return widths
}

func ago(now, then time.Time) string {
	d := now.Sub(then)

	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}

	return fmt.Sprintf("%d days ago", int(d.Hours()/24))
}

func (v *DiffView) headline() string {
	snap := v.snap()

	text := fmt.Sprintf(" vs snapshot %d of %d · kept %s (%s)", v.index+1, len(v.snaps),
		snap.Taken.Local().Format("15:04:05"), ago(v.now(), snap.Taken))

	if snap.Label != "" {
		text += " · " + strings.Join(strings.Fields(snap.Label), " ")
	}

	return text
}

func (v *DiffView) summaryLine() string {
	switch {
	case v.computing:
		return " Comparing…"
	case v.err != nil:
		return " The results were not compared"
	}

	text := " " + v.diff.Summary()

	if len(v.diff.KeyColumns) > 0 {
		text += " · matched by " + strings.Join(v.diff.KeyColumns, ", ") + " (" + v.diff.Source.String() + ")"
	} else {
		text += " · no key: rows are matched as a whole"
	}

	return text
}

// notes are what the person should know before trusting the numbers.
func (v *DiffView) notes() []string {
	var out []string

	if v.snap().Partial {
		out = append(out, "the snapshot is partial")
	}

	if v.src.Partial {
		out = append(out, "this result is partial")
	}

	if len(out) > 0 {
		out = append(out, "rows that were not read show as added or removed")
	}

	if v.diff == nil {
		return out
	}

	if n := len(v.diff.Duplicates); n > 0 {
		out = append(out, plural(n, "key is", "keys are")+" not unique (rows with them are marked ?)")
	}

	if n := v.diff.NullKeys.Before + v.diff.NullKeys.After; n > 0 {
		out = append(out, plural(n, "row has", "rows have")+" a NULL key and are compared as a whole")
	}

	if len(v.diff.ColumnsAdded) > 0 {
		out = append(out, "columns only in this result: "+strings.Join(v.diff.ColumnsAdded, ", "))
	}

	if len(v.diff.ColumnsRemoved) > 0 {
		out = append(out, "columns only in the snapshot: "+strings.Join(v.diff.ColumnsRemoved, ", "))
	}

	return out
}

// wrapNotes puts the notes on lines no wider than width, up to a few lines; what
// does not fit ends the last one with an ellipsis. A note is not broken
// unless it is wider than a line by itself.
func wrapNotes(notes []string, width, lines int) []string {
	const separator = " · "

	if len(notes) == 0 || width < 8 {
		return nil
	}

	var out []string

	line := ""

	for i, note := range notes {
		note = clipTo(note, width)

		switch {
		case line == "":
			line = note
		case textWidth(line)+len(separator)+textWidth(note) <= width:
			line += separator + note
		default:
			out = append(out, line)
			line = note
		}

		if len(out) == lines {
			break
		}

		if i == len(notes)-1 {
			out = append(out, line)
			line = ""
		}
	}

	if len(out) > lines {
		out = out[:lines]
	}

	if len(out) == lines && len(notes) > 0 && line != "" {
		out[lines-1] = clipTo(out[lines-1]+separator+"…", width)
	}

	return out
}

func (v *DiffView) Draw(screen tcell.Screen) {
	v.Box.DrawForSubclass(screen, v)

	x, y, width, height := v.GetInnerRect()
	if width < 24 || height < 8 {
		return
	}

	put(screen, x, y, width, v.headline(), v.base().Bold(true))
	put(screen, x, y+1, width, v.summaryLine(), v.base())

	notes := wrapNotes(v.notes(), width-4, 3)
	for i, line := range notes {
		prefix := "   "
		if i == 0 {
			prefix = " ⚠ "
		}

		put(screen, x, y+2+i, width, prefix+line, v.warn())
	}

	detailHeight := min(max(height/4, 3), 7)
	bodyTop := y + 2 + len(notes)
	bodyHeight := height - (bodyTop - y) - detailHeight - 1 // the line between the list and the details

	v.bodyHeight = bodyHeight - 1 // the first line is the head of the columns

	switch {
	case v.picking:
		v.drawPicker(screen, x, bodyTop, width, bodyHeight)
	case v.computing:
		put(screen, x, bodyTop, width, " The results are being compared; Esc closes this and the comparison is dropped.", v.dim())
	case v.err != nil:
		v.drawProblem(screen, x, bodyTop, width, bodyHeight)
	case v.mode == diffChanges && len(v.entries) == 0:
		put(screen, x, bodyTop, width, " No row differs: every row of this result is in the snapshot, as it was.", v.good())
	default:
		v.drawList(screen, x, bodyTop, width, bodyHeight)
	}

	for column := 0; column < width; column++ {
		screen.SetContent(x+column, bodyTop+bodyHeight, tview.Borders.Horizontal, nil, v.style(app.Styles.BorderColor))
	}

	v.drawDetails(screen, x, bodyTop+bodyHeight+1, width, detailHeight)
}

func (v *DiffView) drawProblem(screen tcell.Screen, x, y, width, height int) {
	lines := []string{" " + v.err.Error()}

	var missing *resultdiff.KeyMissingError

	switch {
	case errors.As(v.err, &missing):
		lines = append(lines, " K chooses other key columns; the key can also be left empty to match rows as a whole.")
	case errors.Is(v.err, resultdiff.ErrNoCommon):
		lines = append(lines, " [ and ] choose another snapshot, Tab shows the rows of this one.")
	case errors.Is(v.err, resultdiff.ErrTooLarge):
		lines = append(lines, " Narrow the query, or keep fewer rows, and compare again.")
	}

	for i, line := range lines {
		if i < height {
			put(screen, x, y+i, width, line, v.warn())
		}
	}
}

// drawList draws the head of the columns and the lines under it.
func (v *DiffView) drawList(screen tcell.Screen, x, y, width, height int) {
	names := v.columnNames()
	widths := v.columnWidths()

	cursor := &v.changes
	if v.mode == diffSnapshotRows {
		cursor = &v.rows
	}

	v.left = min(max(v.left, 0), max(len(names)-1, 0))
	cursor.follow(max(v.bodyHeight, 1))

	keys := map[string]bool{}
	if v.diff != nil && v.mode == diffChanges {
		for _, name := range v.diff.KeyColumns {
			keys[name] = true
		}
	}

	const gutter = 4

	// The head: key columns are underlined.
	column := x + gutter
	for i := v.left; i < len(names) && column < x+width; i++ {
		style := v.base().Bold(true)
		if keys[names[i]] {
			style = style.Underline(true)
		}

		put(screen, column, y, x+width-column, clipTo(names[i], widths[i]), style)

		column += widths[i] + 2
	}

	if v.left > 0 {
		put(screen, x, y, gutter, " ‹ ", v.dim())
	}

	for row := 0; row < height-1; row++ {
		at := cursor.top + row
		if at >= v.lineCount() {
			break
		}

		mark, cellsOfRow, hot, kind := v.line(at)
		selected := at == cursor.at

		rowStyle := v.base()

		switch {
		case v.mode == diffSnapshotRows:
		case kind == resultdiff.Added:
			rowStyle = v.good()
		case kind == resultdiff.Removed:
			rowStyle = v.warn()
		}

		if selected {
			rowStyle = rowStyle.Bold(true)
		}

		line := y + 1 + row
		pointer := " "

		if selected {
			pointer = ">"
		}

		if v.mode == diffChanges && v.entries[at].Ambiguous {
			mark += "?"
		}

		put(screen, x, line, gutter, pointer+mark, rowStyle)

		column := x + gutter

		for i := v.left; i < len(names) && column < x+width; i++ {
			text, dim := "", false
			if i < len(cellsOfRow) {
				text, dim = diffCellText(cellsOfRow[i])
			}

			style := rowStyle
			if dim {
				style = v.dim()
				if selected {
					style = style.Bold(true)
				}
			}

			if hot[i] {
				style = rowStyle.Reverse(true)
			}

			put(screen, column, line, x+width-column, clipTo(text, widths[i]), style)

			column += widths[i] + 2
		}
	}
}

// drawPicker lists the columns that can be the key.
func (v *DiffView) drawPicker(screen tcell.Screen, x, y, width, height int) {
	columns := v.pickColumns()

	put(screen, x, y, width, " Rows are matched by the columns that are chosen; with none chosen the primary key is used when there is one, and otherwise whole rows are compared.", v.dim())

	v.pick.setCount(len(columns))
	v.pick.follow(max(height-2, 1))

	for row := 0; row < height-2; row++ {
		at := v.pick.top + row
		if at >= len(columns) {
			break
		}

		box := "[ ] "
		if v.picked[columns[at]] {
			box = "[x] "
		}

		pointer := "  "
		style := v.base()

		if at == v.pick.at {
			pointer, style = "> ", style.Bold(true)
		}

		put(screen, x, y+2+row, width, pointer+box+columns[at], style)
	}
}

// pickColumns are the columns that are in the result and in the snapshot under
// one name; a name that two columns have cannot be told apart, so it is left out.
func (v *DiffView) pickColumns() []string {
	if len(v.src.Records) == 0 {
		return nil
	}

	count := func(names []string) map[string]int {
		m := map[string]int{}
		for _, n := range names {
			m[n]++
		}

		return m
	}

	after, before := v.src.Records[0], count(v.snap().Columns)
	seen := count(after)

	var out []string

	for _, name := range after {
		if before[name] == 1 && seen[name] == 1 {
			out = append(out, name)
		}
	}

	return out
}

// drawDetails says what is known of the line under the cursor.
func (v *DiffView) drawDetails(screen tcell.Screen, x, y, width, height int) {
	var lines []string

	switch {
	case v.picking || v.computing || v.err != nil || v.diff == nil:
		return
	case v.mode == diffSnapshotRows:
		if n := len(v.snap().Rows); n > 0 {
			lines = append(lines, fmt.Sprintf("Row %d of %d of the snapshot. Tab goes back to the changes.", v.rows.at+1, n))
		} else {
			lines = append(lines, "The snapshot has no rows.")
		}
	case len(v.entries) == 0:
		return
	default:
		lines = v.entryLines(v.entries[v.changes.at])
	}

	for i, line := range lines {
		if i >= height {
			break
		}

		if i == height-1 && len(lines) > height {
			line = fmt.Sprintf("… and %d more lines (y copies all of them)", len(lines)-height+1)
		}

		put(screen, x+1, y+i, width-1, line, v.base())
	}
}

// entryLines says what is different about one changed row.
func (v *DiffView) entryLines(e resultdiff.Entry) []string {
	var lines []string

	if len(v.diff.KeyColumns) > 0 && len(e.Key) == len(v.diff.KeyColumns) {
		parts := make([]string, len(e.Key))
		for i, k := range e.Key {
			parts[i] = v.diff.KeyColumns[i] + " = " + diffCellPlain(k)
		}

		lines = append(lines, strings.Join(parts, ", "))
	}

	switch e.Kind {
	case resultdiff.Added:
		lines = append(lines, "only in this result: the snapshot has no such row")
	case resultdiff.Removed:
		lines = append(lines, "only in the snapshot: this result has no such row any more")
	default:
		old := v.diff.Old(e)
		row := v.diff.Row(e)

		for _, c := range e.Cols {
			lines = append(lines, fmt.Sprintf("%s: %s → %s", v.diff.Columns[c], diffCellPlain(old[c]), diffCellPlain(row[c])))
		}
	}

	if e.Ambiguous {
		lines = append(lines, "the key is not unique here, so this row could not be matched with certainty")
	}

	return lines
}

func (v *DiffView) InputHandler() func(event *tcell.EventKey, setFocus func(p tview.Primitive)) {
	return v.WrapInputHandler(func(event *tcell.EventKey, _ func(p tview.Primitive)) {
		v.key(event)
	})
}

func (v *DiffView) key(event *tcell.EventKey) {
	command := app.Keymaps.Group(app.DiffGroup).Resolve(event)

	if v.status != "" {
		v.status = ""
		v.updateTitle()
	}

	if v.picking {
		v.pickKey(event, command)

		return
	}

	if event.Key() == tcell.KeyEscape || command == commands.SnapshotCompare {
		v.Hide()

		return
	}

	cursor := &v.changes
	if v.mode == diffSnapshotRows {
		cursor = &v.rows
	}

	page := max(v.bodyHeight-1, 1)

	switch event.Key() {
	case tcell.KeyPgDn:
		cursor.move(page)
	case tcell.KeyPgUp:
		cursor.move(-page)
	}

	switch command {
	case commands.MoveDown:
		cursor.move(1)
	case commands.MoveUp:
		cursor.move(-1)
	case commands.GotoTop:
		cursor.first()
	case commands.GotoBottom:
		cursor.last()
	case commands.ScrollLeft:
		v.left = max(v.left-1, 0)
	case commands.ScrollRight:
		v.left = min(v.left+1, max(len(v.columnNames())-1, 0))
	case commands.DiffMode:
		v.toggleMode()
	case commands.DiffOlder:
		v.choose(v.index + 1)
	case commands.DiffNewer:
		v.choose(v.index - 1)
	case commands.DiffKey:
		v.startPicking()
	case commands.DiffRestore:
		v.restoreSnapshot()
	case commands.DiffDrop:
		v.dropSnapshot()
	case commands.Copy:
		v.copyChanges()
	}
}

func (v *DiffView) toggleMode() {
	if v.mode == diffChanges {
		v.mode = diffSnapshotRows
	} else {
		v.mode = diffChanges
	}

	v.widths = nil
	v.left = 0
}

// choose compares with another snapshot.
func (v *DiffView) choose(index int) {
	if index < 0 || index >= len(v.snaps) {
		v.flash("there is no snapshot that way")

		return
	}

	v.index = index
	v.recompute()
}

func (v *DiffView) startPicking() {
	v.picking = true
	v.picked = map[string]bool{}

	switch {
	case len(v.chosen) > 0:
		for _, c := range v.chosen {
			v.picked[c] = true
		}
	case v.diff != nil:
		for _, c := range v.diff.KeyColumns {
			v.picked[c] = true
		}
	}

	v.pick = listCursor{}
	v.updateTitle()
}

func (v *DiffView) pickKey(event *tcell.EventKey, command commands.Command) {
	columns := v.pickColumns()

	if event.Key() == tcell.KeyEscape || command == commands.DiffKey {
		v.picking = false
		v.updateTitle()

		return
	}

	switch command {
	case commands.MoveDown:
		v.pick.move(1)
	case commands.MoveUp:
		v.pick.move(-1)
	case commands.GotoTop:
		v.pick.first()
	case commands.GotoBottom:
		v.pick.last()
	case commands.DiffPick:
		if v.pick.at < len(columns) {
			name := columns[v.pick.at]
			v.picked[name] = !v.picked[name]
		}
	case commands.DiffApply:
		v.chosen = nil

		for _, name := range columns {
			if v.picked[name] {
				v.chosen = append(v.chosen, name)
			}
		}

		v.picking = false
		v.updateTitle()
		v.recompute()
	}
}

func (v *DiffView) restoreSnapshot() {
	if v.src.Restore == nil {
		v.flash(v.src.RestoreWhy)

		return
	}

	if why := v.src.Restore(v.snap()); why != "" {
		v.flash(why)

		return
	}

	v.Hide()
}

func (v *DiffView) dropSnapshot() {
	if v.src.Drop == nil {
		return
	}

	left := v.src.Drop(v.snap().ID)
	if len(left) == 0 {
		v.Hide()

		return
	}

	v.snaps = left
	v.index = min(v.index, len(left)-1)
	v.flash("snapshot dropped")
	v.recompute()
}

func (v *DiffView) copyChanges() {
	if v.diff == nil {
		v.flash("nothing to copy yet")

		return
	}

	if err := v.write(v.diff.Text(diffCellPlain)); err != nil {
		logger.Error("Error copying from the comparison", map[string]any{"error": err.Error()})
		v.flash("copy failed: " + err.Error())

		return
	}

	v.flash("changes copied")
}
