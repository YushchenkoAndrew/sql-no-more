package components

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// The marks that a tab of an editor can carry in front of its name.
const (
	markRunning  = "▶"
	markFailed   = "✗"
	markModified = "●"
	// markTransaction is a tab that has a transaction open (see tx_table.go).
	markTransaction = "◆"
)

// transactionMark is the mark of a tab that has a transaction open. A query that
// is running keeps its own mark, because it is what changes the result in front
// of you; every other mark gives way to the transaction, because what it holds is
// lost if the tab is closed.
func transactionMark(open bool, mark string) string {
	if open && mark != markRunning {
		return markTransaction
	}

	return mark
}

// tabMark chooses the one mark of a tab. A query that is running comes first,
// because it is what changes the result in front of you; then a run that
// failed, which is what needs a look; then text that has not been run.
func tabMark(running, failed, modified bool) string {
	switch {
	case running:
		return markRunning
	case failed:
		return markFailed
	case modified:
		return markModified
	}

	return ""
}

// tabBadger is implemented by the content of a tab that can carry a mark.
type tabBadger interface {
	tabBadge() (slot bool, mark string)
}

// tabLabel is the text of a tab: the mark, or a blank that keeps its place, and
// the name. The place is always there, so that a tab does not change its width
// (and move the others) every time its mark does.
func tabLabel(name, mark string, slot bool) string {
	if !slot {
		return name
	}

	if mark == "" {
		mark = " "
	}

	return mark + " " + name
}

// tabHeaderWidth is the width of the cell of a tab: its text and a blank on
// each side.
func tabHeaderWidth(name string, slot bool) int {
	width := plainWidth(name) + 2
	if slot {
		width += 2
	}

	return width
}

// Header is the title of a tab. Its text follows the state of the tab at the
// moment it is drawn, so no other part of the program has to remember to
// update it.
type Header struct {
	*tview.TextView

	tab   *Tab
	shown string
}

// Draw updates the mark of the tab, when it has changed, and draws the title.
func (header *Header) Draw(screen tcell.Screen) {
	if header.tab != nil {
		if badger, ok := header.tab.Content.(tabBadger); ok {
			slot, mark := badger.tabBadge()
			if label := tabLabel(header.tab.Name, mark, slot); label != header.shown {
				header.shown = label
				header.SetText(tview.Escape(label))
			}
		}
	}

	header.TextView.Draw(screen)
}
