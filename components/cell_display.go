package components

import (
	"strings"
	"unicode/utf8"

	"github.com/rivo/tview"
)

// A cell is drawn for the width of its column, 32 characters by default, but
// tview measures the whole text of every visible cell in every frame, and a
// column of JSON or long text holds kilobytes in each of them. What is drawn
// is a copy of the cell whose text is cut to a little more than the width
// can show; the cell itself, which every command reads, is left as it is.

// displayBytes is how much of a text can be shown in a cell that is width
// characters wide. A character takes at most a few bytes, and a sequence of
// emoji joined together takes about a dozen for each character shown, so
// this is more than enough for the width.
func displayBytes(width int) int {
	return width*16 + 128
}

// cutText cuts text to at most limit bytes, at the start of a character.
func cutText(text string, limit int) string {
	if len(text) <= limit {
		return text
	}

	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}

	return text[:limit]
}

// displayCell is the cell as it is drawn: the cell itself when its text is
// short, and a copy with the text cut when it is long. The copy is kept for
// the frame, so the one that is measured is the one that is drawn, and its
// position on the screen can be asked for (see cellPosition).
func (content *visibleColumnContent) displayCell(cell *tview.TableCell) *tview.TableCell {
	if cell == nil || cell.MaxWidth <= 0 {
		return cell
	}

	limit := displayBytes(cell.MaxWidth)
	if len(cell.Text) <= limit {
		return cell
	}

	if shown, ok := content.shown[cell]; ok {
		return shown
	}

	if content.shown == nil {
		content.shown = map[*tview.TableCell]*tview.TableCell{}
	}

	shown := *cell
	shown.Text = cutText(cell.Text, limit)
	content.shown[cell] = &shown

	return &shown
}

// forgetShown drops the copies of the last frame. It runs before a frame is
// drawn, so the copies never show what a cell was before it was changed.
func (content *visibleColumnContent) forgetShown() {
	clear(content.shown)
	clear(content.cut)
	clear(content.padded)
}

// cutLeft is the text without its first cut characters of width. A wide
// character that is cut in half leaves a space for the half that is shown.
// The text is escaped for tview, so it is unescaped to be cut and escaped
// again.
func cutLeft(text string, cut int) string {
	if cut <= 0 {
		return text
	}

	plain := unescapeText(text)
	skipped := 0

	for i, r := range plain {
		if skipped >= cut {
			return escapeText(plain[i:])
		}

		width := 1
		if r >= 0x80 || r < 0x20 {
			width = tview.TaggedStringWidth(string(r))
		}

		skipped += width

		if skipped > cut {
			rest := plain[i+utf8.RuneLen(r):]

			return escapeText(strings.Repeat(" ", skipped-cut) + rest)
		}
	}

	return ""
}

// cutCell is the cell of the column that is cut off on the left, as it is
// drawn: the displayed cell without its first characters, and as much less
// wide. The copy is kept for the frame like the ones of displayCell, and is
// the one that cellPosition finds.
func (content *visibleColumnContent) cutCell(cell *tview.TableCell) *tview.TableCell {
	if cell == nil {
		return cell
	}

	if cut, ok := content.cut[cell]; ok {
		return cut
	}

	if content.cut == nil {
		content.cut = map[*tview.TableCell]*tview.TableCell{}
	}

	cut := *content.displayCell(cell)
	cut.Text = cutLeft(cut.Text, content.cutChars)

	if cut.MaxWidth > 0 {
		cut.MaxWidth -= content.cutChars

		if cut.MaxWidth <= 0 {
			// A width of 0 would mean no limit.
			cut.Text, cut.MaxWidth = "", 1
		}
	}

	content.cut[cell] = &cut

	return &cut
}

// cellPosition is where the cell was drawn last: x, y and width on the screen.
func (table *ResultsTable) cellPosition(cell *tview.TableCell) (x, y, width int) {
	if table.columnView != nil {
		if padded, ok := table.columnView.padded[cell]; ok {
			cell = padded
		}

		if cut, ok := table.columnView.cut[cell]; ok {
			return cut.GetLastPosition()
		}

		if shown, ok := table.columnView.shown[cell]; ok {
			return shown.GetLastPosition()
		}
	}

	return cell.GetLastPosition()
}
