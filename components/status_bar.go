package components

import (
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/internal/writeguard"
)

// The bottom line has two sides. On the left are the keys that work where the
// cursor is (HelpStatus). On the right is what is true of where you are:
//
//	[query state] · [position in the results] · ● PostgreSQL · host:5432 · db · READ ONLY
//
// Only what applies is shown: the position of the cursor in the results only
// while the results have the focus, the state of a query only in an editor
// tab, and a connection that is not fine says so with a word and a color.
// The editor draws its own mode and line and column, so they are not here.

// chipColors are the color tags of the parts of the connection chip.
type chipColors struct {
	ok, warn, bad, readOnly, dim string
}

func themeChipColors() chipColors {
	return chipColors{
		ok:       colorTag(app.Styles.SecondaryTextColor),
		warn:     colorTag(app.Styles.TertiaryTextColor),
		bad:      colorTag(app.Styles.ErrorColor),
		readOnly: colorTag(app.Styles.ReadOnlyColor),
		dim:      colorTag(app.Styles.InverseTextColor),
	}
}

// renderChip draws the connection in at most width columns:
//
//	● PostgreSQL · localhost:5432 · focalpoint · READ ONLY
//
// The dot is the state of the link. A link that is not fine also says so in
// words, which are never dropped, and neither is READ ONLY: the other parts
// give way to them when there is no room. database is the one of the tree; when
// it is empty the one of the connection is shown.
func renderChip(info connectionInfo, database string, state connState, width int, colors chipColors) string {
	const (
		reset     = "[-]"
		separator = " · "
	)

	var dot, stateTag string

	switch state {
	case connDisconnected:
		dot = colors.bad + "●" + reset
		stateTag = colors.bad + "DISCONNECTED" + reset
	case connReconnecting:
		dot = colors.warn + "●" + reset
		stateTag = colors.warn + "RECONNECTING…" + reset
	default:
		dot = colors.ok + "●" + reset
	}

	var tags []string

	// The environment comes first: it is what a person looks for before they act.
	envTag := environmentTag(info.Env, colors)
	if envTag != "" {
		tags = append(tags, envTag)
	}

	if stateTag != "" {
		tags = append(tags, stateTag)
	}

	if info.ReadOnly {
		tags = append(tags, colors.readOnly+"READ ONLY"+reset)
	}

	tagsText := strings.Join(tags, separator)
	tagsWidth := tview.TaggedStringWidth(tagsText)

	// From the most to the least that can be said; the first that fits is shown.
	// The words about a connection that is not fine and READ ONLY outlast the
	// name of the host and of the database.
	var variants []string

	if tagsWidth > 0 {
		if room := width - 2 - tagsWidth - len(separator); room > 0 {
			if body := fitParts(info.parts(database), room); body != "" {
				variants = append(variants, dot+" "+escapeText(body)+separator+tagsText)
			}
		}

		variants = append(variants, dot+" "+tagsText, tagsText)

		// Of the words, the environment and the link are the ones to keep.
		if envTag != "" && stateTag != "" {
			variants = append(variants, envTag+separator+stateTag)
		}

		if stateTag != "" {
			variants = append(variants, stateTag)
		}

		if envTag != "" {
			variants = append(variants, envTag)
		}

		variants = append(variants, colors.readOnly+"READ"+reset)
	} else if room := width - 2; room > 0 {
		if body := fitParts(info.parts(database), room); body != "" {
			variants = append(variants, dot+" "+escapeText(body))
		}
	}

	variants = append(variants, dot)

	for _, variant := range variants {
		if tview.TaggedStringWidth(variant) <= width {
			return variant
		}
	}

	return ""
}

// environmentTag is the tag of the connection in the bar: production in the error
// color and in reverse video, so that it cannot be taken for any other word; the
// others in a quieter color.
func environmentTag(env writeguard.Env, colors chipColors) string {
	switch env.Kind {
	case writeguard.None:
		return ""
	case writeguard.Production:
		return reverseTag(colors.bad) + " " + env.Short() + " " + "[-:-:-]"
	case writeguard.Staging:
		return colors.warn + env.Short() + "[-]"
	}

	return colors.ok + escapeText(env.Short()) + "[-]"
}

// reverseTag is a color tag with the reverse video attribute added: "[#ff0000]"
// becomes "[#ff0000::r]".
func reverseTag(tag string) string {
	if len(tag) < 2 || tag[len(tag)-1] != ']' {
		return tag
	}

	return tag[:len(tag)-1] + "::r]"
}

// positionText is where the cursor is in the results: "Row 12/300 · Col 3/8".
// A table that has no rows shows nothing.
func positionText(row, rows, column, columns int) string {
	if rows <= 0 || columns <= 0 || row < 1 || column < 0 {
		return ""
	}

	return "Row " + itoa(row) + "/" + itoa(rows) + " · Col " + itoa(column+1) + "/" + itoa(columns)
}

// queryStateText is what the bar says of the query of an editor tab: that it
// is running, that it failed, or how long the last one took.
func queryStateText(running, failed bool, elapsed time.Duration) string {
	switch {
	case running:
		return markRunning + " running"
	case failed:
		return markFailed + " failed"
	case elapsed > 0:
		return formatElapsed(elapsed)
	}

	return ""
}

// statusRow is the bottom line: the keys on the left and the state on the right.
type statusRow struct {
	*tview.Box

	hints *HelpStatus
	// right returns the right side of the bar, in at most the width given.
	right func(width int) string
}

func newStatusRow(hints *HelpStatus, right func(width int) string) *statusRow {
	row := &statusRow{Box: tview.NewBox(), hints: hints, right: right}
	row.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)

	return row
}

// splitStatus shares a bar of width columns between the keys and the state. The
// state takes what it needs, but never more than half of what is left after the
// gap unless the
// keys leave the rest unused: the keys, which are how the program is learned,
// keep at least the other half.
func splitStatus(width, keysNeed, stateNeed int) (keys, state int) {
	const gap = 2

	if width <= 0 {
		return 0, 0
	}

	if stateNeed <= 0 {
		return width, 0
	}

	state = min(stateNeed, max((width-gap)/2, width-keysNeed-gap))
	keys = max(width-state-gap, 0)

	return keys, state
}

// Draw draws the keys and the state.
func (row *statusRow) Draw(screen tcell.Screen) {
	row.Box.DrawForSubclass(screen, row)

	x, y, width, height := row.GetInnerRect()
	if width <= 0 || height <= 0 {
		return
	}

	// Ask for the state as wide as it would like to be, and then for the room
	// that it gets.
	stateNeed := 0
	if row.right != nil {
		stateNeed = tview.TaggedStringWidth(row.right(width))
	}

	keysRoom, stateRoom := splitStatus(width, row.hints.NeededWidth(), stateNeed)

	right := ""
	if row.right != nil && stateRoom > 0 {
		right = row.right(stateRoom)
	}

	rightWidth := tview.TaggedStringWidth(right)
	if rightWidth > stateRoom {
		// The chip fits itself; this is for a state that is too wide anyway.
		right, rightWidth = "", 0
	}

	// What the state did not use goes back to the keys.
	if rightWidth > 0 {
		keysRoom = max(width-rightWidth-2, 0)
	} else {
		keysRoom = width
	}

	row.hints.Fit(keysRoom)

	if keysRoom > 0 {
		row.hints.SetRect(x, y, keysRoom, 1)
		row.hints.Draw(screen)
	}

	if rightWidth > 0 {
		tview.Print(screen, right, x+width-rightWidth, y, rightWidth, tview.AlignLeft, app.Styles.PrimaryTextColor)
	}
}
