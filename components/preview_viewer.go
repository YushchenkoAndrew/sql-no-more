package components

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/lib"
)

// PreviewViewer shows the data of the results as something to read: the plan of
// a query as a tree, rows as Markdown. y copies the text.
type PreviewViewer struct {
	*tview.Flex
	TextView         *tview.TextView
	Pages            *tview.Pages
	primitiveToFocus tview.Primitive
	wrapEnabled      bool
	// full is true while the popup fills the screen (Ctrl-Z).
	full bool

	// raw is the text without colors, which y copies.
	raw string
	// kind says what the text is, for the title.
	kind string
	// status is the last thing that was done (a copy), shown in the title.
	status string
	// render draws the text for a width, for the text that depends on the width
	// of the window. lastWidth is the width it was drawn for.
	render    func(width int) string
	lastWidth int
	// pageName is the name of the page of this viewer. Every viewer has a name
	// of its own: with one name for all, the viewer of the tab that was opened
	// last took the page of the others.
	pageName string
}

func NewPreviewViewer(pages *tview.Pages) *PreviewViewer {
	textView := tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetWrap(false)
	textView.SetBorder(true)

	flex := largePopup(textView)

	viewer := &PreviewViewer{Flex: flex, TextView: textView, Pages: pages}
	viewer.pageName = fmt.Sprintf("%s_%p", pageNamePreviewViewer, viewer)

	// The inner rectangle is that of a box with a border; what is learned on
	// the way is the width the text has.
	textView.SetDrawFunc(func(_ tcell.Screen, x, y, width, height int) (int, int, int, int) {
		viewer.fit(width - 2)

		return x + 1, y + 1, max(width-2, 0), max(height-2, 0)
	})
	viewer.updateTitle()

	textView.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		isCopy := event.Key() == tcell.KeyRune && event.Rune() == 'y' && event.Modifiers()&tcell.ModAlt == 0

		if !isCopy && viewer.status != "" {
			viewer.status = ""
			viewer.updateTitle()
		}

		switch {
		case event.Key() == tcell.KeyCtrlZ:
			viewer.full = !viewer.full
			layoutLargePopup(viewer.Flex, viewer.TextView, viewer.full)
			app.App.SetFocus(viewer.TextView)

			return nil
		case event.Key() == tcell.KeyEscape, event.Key() == tcell.KeyRune && event.Rune() == 'q',
			event.Key() == tcell.KeyRune && event.Rune() == 'p', previewKey(event):
			viewer.Hide()
			return nil
		case isCopy:
			viewer.copy()
			return nil
		case event.Key() == tcell.KeyRune && event.Rune() == 'w':
			viewer.wrapEnabled = !viewer.wrapEnabled
			viewer.TextView.SetWrap(viewer.wrapEnabled)

			return nil
		}

		return event
	})

	return viewer
}

// largePopup puts a view in the middle of the screen, with a margin of a few
// cells: about 94% of the width and 92% of the height. The JSON viewer and the
// preview show text that is wide and long, and the small window of before
// clipped them. Ctrl-Z makes it fill the screen (see layoutLargePopup).
func largePopup(view tview.Primitive) *tview.Flex {
	flex := tview.NewFlex()
	layoutLargePopup(flex, view, false)

	return flex
}

// showPopup puts the popup in front of all the pages and gives the keyboard to
// its view. The page is added each time, so that it is the front one whatever
// was added after it, and the focus goes to the view with it: with the page
// only shown, the keys could stay with the table under the popup until it was
// clicked.
func showPopup(pages *tview.Pages, name string, popup, view tview.Primitive) {
	pages.RemovePage(name)
	pages.AddPage(name, popup, true, true)
	App.SetFocus(view)
}

// previewKey tells whether the key is the one that opens the preview, which
// closes it again: Ctrl-V.
func previewKey(event *tcell.EventKey) bool {
	return event.Key() == tcell.KeyCtrlV
}

// Show shows text. The colored text is what is drawn, the raw text is what is
// copied. A tree does not wrap, Markdown does.
func (v *PreviewViewer) Show(kind, raw, colored string, wrap bool, focus tview.Primitive) {
	v.primitiveToFocus = focus
	v.kind = kind
	v.raw = raw
	v.status = ""
	v.wrapEnabled = wrap
	v.render = nil

	v.TextView.SetWrap(wrap)
	v.TextView.SetText(colored)
	v.TextView.ScrollToBeginning()
	v.updateTitle()

	showPopup(v.Pages, v.pageName, v.Flex, v.TextView)
}

// ShowFitted shows text that is drawn for the width of the window, and again
// when the width changes. The raw text is what is copied.
func (v *PreviewViewer) ShowFitted(kind, raw string, render func(width int) string, wrap bool, focus tview.Primitive) {
	v.Show(kind, raw, "", wrap, focus)
	v.render = render
	v.lastWidth = -1
}

// fit draws the text again when the window has another width.
func (v *PreviewViewer) fit(width int) {
	if v.render == nil || width < 1 || width == v.lastWidth {
		return
	}

	v.lastWidth = width
	v.TextView.SetText(v.render(width))
}

func (v *PreviewViewer) Hide() {
	v.Pages.RemovePage(v.pageName)

	if v.primitiveToFocus != nil {
		App.SetFocus(v.primitiveToFocus)
	}
}

func (v *PreviewViewer) copy() {
	if v.raw == "" {
		return
	}

	if err := copyText(v.raw); err != nil {
		logger.Error("Error copying the preview to the clipboard", map[string]any{"error": err.Error()})
		v.status = "copy failed: " + err.Error()
	} else {
		v.status = "copied"
	}

	v.updateTitle()
}

// updateTitle shows what the viewer holds and the keys it knows.
func (v *PreviewViewer) updateTitle() {
	title := " Preview"

	if v.kind != "" {
		title += " · " + v.kind
	}

	if v.status != "" {
		title += " · " + v.status
	} else {
		title += " · y copy · w wrap · Esc close"
	}

	v.TextView.SetTitle(tview.Escape(title) + " ")
}

// copyText puts the text on the clipboard (see lib.Clipboard.Write).
func copyText(text string) error {
	return lib.NewClipboard().Write(text)
}

// colored makes a tview style tag around the text.
func coloredText(color fmt.Stringer, attributes, text string) string {
	return fmt.Sprintf("[%s::%s]%s[-:-:-]", color, attributes, text)
}

// previewPlanStyle colors the plan tree with the theme.
func previewPlanStyle() planStyle {
	return planStyle{
		kind: func(kind planKind, text string) string {
			switch kind {
			case planSlow:
				return coloredText(app.Styles.ErrorColor, "b", text)
			case planFast:
				return coloredText(app.Styles.SQLStringColor, "", text)
			case planDetail:
				return coloredText(app.Styles.TertiaryTextColor, "", text)
			case planSummary:
				return coloredText(app.Styles.ActiveBorderColor, "b", text)
			}

			return coloredText(app.Styles.PrimaryTextColor, "", text)
		},
		dim:    func(text string) string { return coloredText(app.Styles.SecondaryTextColor, "", tview.Escape(text)) },
		warn:   func(text string) string { return coloredText(app.Styles.ErrorColor, "b", tview.Escape(text)) },
		escape: tview.Escape,
	}
}

// colorizeMarkdown colors the Markdown of rowsMarkdown: the headings, the
// tables and the blocks of code, where JSON gets the colors of the JSON viewer.
func colorizeMarkdown(markdown string) string {
	var (
		out     strings.Builder
		block   []string
		fence   string
		lang    string
		inTable bool
	)

	flush := func() {
		text := strings.Join(block, "\n")
		block = nil

		if lang == "json" {
			out.WriteString(colorizeJSON(tview.Escape(text)))
		} else {
			out.WriteString(coloredText(app.Styles.PrimaryTextColor, "", tview.Escape(text)))
		}

		out.WriteString("\n")
	}

	for _, line := range strings.Split(strings.TrimRight(markdown, "\n"), "\n") {
		trimmed := strings.TrimSpace(line)

		switch {
		case fence != "":
			if trimmed == fence {
				flush()

				out.WriteString(coloredText(app.Styles.SecondaryTextColor, "", fence) + "\n")

				fence = ""

				continue
			}

			block = append(block, line)
		case strings.HasPrefix(trimmed, "```"):
			fence = strings.TrimRight(trimmed, "abcdefghijklmnopqrstuvwxyz")
			lang = strings.TrimPrefix(trimmed, fence)

			out.WriteString(coloredText(app.Styles.SecondaryTextColor, "", tview.Escape(trimmed)) + "\n")
		case strings.HasPrefix(trimmed, "#"):
			inTable = false

			out.WriteString(coloredText(app.Styles.ActiveBorderColor, "b", tview.Escape(line)) + "\n")
		case strings.HasPrefix(trimmed, "|"):
			out.WriteString(colorizeMarkdownRow(line, !inTable) + "\n")

			inTable = true
		default:
			inTable = false

			out.WriteString(tview.Escape(line) + "\n")
		}
	}

	// A block that was never closed is still shown.
	if fence != "" {
		flush()
	}

	return out.String()
}

// colorizeMarkdownRow colors a row of a table: the head and the rule are dim,
// the names of the columns have their own color.
func colorizeMarkdownRow(line string, head bool) string {
	cells := splitMarkdownRow(line)
	pipe := coloredText(app.Styles.SecondaryTextColor, "", "|")

	rule := len(cells) > 0
	for _, cell := range cells {
		if strings.Trim(strings.TrimSpace(cell), "-") != "" {
			rule = false
		}
	}

	var out strings.Builder

	for i, cell := range cells {
		out.WriteString(pipe)

		text := tview.Escape(strings.ReplaceAll(cell, `\|`, "|"))

		switch {
		case rule:
			text = coloredText(app.Styles.SecondaryTextColor, "", text)
		case head:
			text = coloredText(app.Styles.TertiaryTextColor, "b", text)
		case i == 0:
			text = coloredText(app.Styles.JSONKeyColor, "", text)
		}

		out.WriteString(text)
	}

	return out.String() + pipe
}

// splitMarkdownRow splits a row of a table at the bars that are not escaped.
func splitMarkdownRow(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")

	var (
		cells   []string
		current strings.Builder
	)

	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		switch {
		case runes[i] == '\\' && i+1 < len(runes) && runes[i+1] == '|':
			current.WriteString(`\|`)

			i++
		case runes[i] == '|':
			cells = append(cells, current.String())
			current.Reset()
		default:
			current.WriteRune(runes[i])
		}
	}

	if strings.TrimSpace(current.String()) != "" {
		cells = append(cells, current.String())
	}

	return cells
}
