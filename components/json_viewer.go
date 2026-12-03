package components

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/internal/telemetry"
)

type JSONViewer struct {
	*tview.Flex
	TextView         *tview.TextView
	Pages            *tview.Pages
	primitiveToFocus tview.Primitive
	wrapEnabled      bool
	// full is true while the popup fills the screen (Ctrl-Z).
	full bool

	// raw is all the JSON, without colors and without folds: what y copies.
	raw string
	// tree holds the folds and the cursor of the JSON that is shown.
	tree *jsonTree
	// rows is how many rows or cells the JSON was made from.
	rows int
	// status is the last thing that was done (a copy), shown in the title.
	status string
	// pageName is the name of the page of this viewer, one for each viewer.
	pageName string
}

func NewJSONViewer(pages *tview.Pages) *JSONViewer {
	wrapEnabled := app.App.Config().JSONViewerWordWrap
	textView := tview.NewTextView().
		SetDynamicColors(true).
		SetScrollable(true).
		SetWrap(wrapEnabled)
	textView.SetBorder(true)

	flex := largePopup(textView)

	jsonViewer := &JSONViewer{
		Flex:        flex,
		TextView:    textView,
		Pages:       pages,
		wrapEnabled: wrapEnabled,
	}

	jsonViewer.updateTitle()

	jsonViewer.pageName = fmt.Sprintf("%s_%p", pageNameJSONViewer, jsonViewer)

	textView.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		command := app.Keymaps.Group(app.JSONViewerGroup).Resolve(event)

		if command != commands.Copy && jsonViewer.status != "" {
			jsonViewer.status = ""
			jsonViewer.updateTitle()
		}

		if event.Key() == tcell.KeyCtrlZ {
			jsonViewer.full = !jsonViewer.full
			layoutLargePopup(jsonViewer.Flex, jsonViewer.TextView, jsonViewer.full)
			app.App.SetFocus(jsonViewer.TextView)

			return nil
		}

		if event.Key() == tcell.KeyRune && event.Rune() == 'c' && event.Modifiers()&tcell.ModAlt == 0 && jsonViewer.toggleFold() {
			return nil
		}

		if event.Key() == tcell.KeyEscape || command == commands.ShowCellJSONViewer || command == commands.ShowRowJSONViewer {
			jsonViewer.Hide()
			return nil
		} else if command == commands.Copy {
			jsonViewer.copy()
			return nil
		} else if command == commands.ToggleJSONViewerWrap {
			jsonViewer.wrapEnabled = !jsonViewer.wrapEnabled
			jsonViewer.TextView.SetWrap(jsonViewer.wrapEnabled)
			return nil
		}
		return event
	})

	return jsonViewer
}

// Show shows one row, or one cell, as JSON.
func (v *JSONViewer) Show(rowData map[string]string, focus tview.Primitive) {
	v.ShowRows([]map[string]string{rowData}, focus)
}

// ShowRows shows the rows, or the cells, as JSON: one row as an object and
// several as a list of objects.
func (v *JSONViewer) ShowRows(rows []map[string]string, focus tview.Primitive) {
	usage.Feature(telemetry.JSONViewer)
	v.primitiveToFocus = focus

	text, err := formatJSONRows(rows)
	if err != nil {
		v.raw = ""
		v.tree = nil
		v.TextView.SetText(tview.Escape(fmt.Sprintf("Error: %v", err)))
	} else {
		v.raw = text
		v.tree = newJSONTree(jsonData(rows))
		v.renderTree()
		v.TextView.ScrollToBeginning()
	}

	v.rows = len(rows)
	v.status = ""
	v.updateTitle()

	showPopup(v.Pages, v.pageName, v.Flex, v.TextView)
}

// renderTree draws the lines of the tree. The dots of a folded array and the
// note about it are dim.
func (v *JSONViewer) renderTree() {
	var text strings.Builder

	for _, line := range v.tree.lines {
		text.WriteString(colorizeJSON(tview.Escape(line.head)))

		if line.dots != "" {
			text.WriteString(coloredText(app.Styles.TertiaryTextColor, "b", line.dots))
		}

		text.WriteString(colorizeJSON(tview.Escape(line.tail)))

		if line.note != "" {
			text.WriteString(coloredText(app.Styles.SecondaryTextColor, "", tview.Escape(line.note)))
		}

		text.WriteString("\n")
	}

	v.TextView.SetText(strings.TrimRight(text.String(), "\n"))
}

// toggleFold folds the long arrays or opens them. It reports whether the key
// was used.
func (v *JSONViewer) toggleFold() bool {
	if v.tree == nil || !v.tree.toggle() {
		return false
	}

	v.renderTree()
	v.updateTitle()

	return true
}

// formatJSONRows makes the text of the viewer. The text of a cell that is JSON
// becomes part of the document, any other text stays a string.
func formatJSONRows(rows []map[string]string) (string, error) {
	data := jsonData(rows)

	var buffer bytes.Buffer

	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")

	if err := encoder.Encode(data); err != nil {
		return "", err
	}

	return strings.TrimRight(buffer.String(), "\n"), nil
}

// jsonData is what the viewer shows: one row as an object, several as a list.
func jsonData(rows []map[string]string) any {
	var data any

	switch len(rows) {
	case 0:
		data = map[string]any{}
	case 1:
		data = jsonRow(rows[0])

		// For single cell view, show the JSON content directly without
		// wrapping it under the column name, which would add incorrect extra
		// nesting.
		if row := data.(map[string]any); len(row) == 1 {
			for _, value := range row {
				if _, isString := value.(string); !isString {
					data = value
				}
			}
		}
	default:
		// Several rows make a list. A row of one cell is just the value.
		list := make([]any, 0, len(rows))

		for _, row := range rows {
			parsed := jsonRow(row)

			if len(parsed) == 1 {
				for _, value := range parsed {
					list = append(list, value)
				}

				continue
			}

			list = append(list, parsed)
		}

		data = list
	}

	return data
}

func jsonRow(row map[string]string) map[string]any {
	parsed := make(map[string]any, len(row))

	for key, value := range row {
		if data, ok := parseJSONText(value); ok {
			parsed[key] = data
		} else {
			parsed[key] = value
		}
	}

	return parsed
}

// parseJSONText reads text that is JSON. The numbers stay as they were written,
// so a big number or a price is not changed on the way.
func parseJSONText(text string) (any, bool) {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()

	var data any
	if err := decoder.Decode(&data); err != nil {
		return nil, false
	}

	if _, err := decoder.Token(); err != io.EOF {
		return nil, false
	}

	return data, true
}

// copy puts the JSON on the clipboard. When there is no clipboard tool the
// terminal is asked to do it.
func (v *JSONViewer) copy() {
	if v.raw == "" {
		return
	}

	err := copyText(v.raw)
	if err != nil {
		logger.Error("Error copying JSON to clipboard", map[string]any{"error": err.Error()})
	}

	if err != nil {
		v.status = "copy failed: " + err.Error()
	} else {
		v.status = "copied"
	}

	v.updateTitle()
}

// updateTitle shows what the viewer holds and the keys it knows.
func (v *JSONViewer) updateTitle() {
	title := " JSON Viewer"

	if v.rows > 1 {
		title += fmt.Sprintf(" · %d rows", v.rows)
	}

	if v.status != "" {
		title += " · " + v.status
	} else {
		title += " · "

		if v.tree != nil && v.tree.longArrays > 0 {
			if v.tree.folded {
				title += "c open arrays · "
			} else {
				title += "c fold arrays · "
			}
		}

		title += "y copy · w wrap · Esc close"
	}

	v.TextView.SetTitle(tview.Escape(title) + " ")
}

func (v *JSONViewer) Hide() {
	v.Pages.RemovePage(v.pageName)
	if v.primitiveToFocus != nil {
		App.SetFocus(v.primitiveToFocus)
	}
}

func colorizeJSON(jsonString string) string {
	var sb strings.Builder
	inString := false

	for i := 0; i < len(jsonString); i++ {
		char := jsonString[i]

		if inString {
			switch char {
			case '\\':
				err := sb.WriteByte(char)
				if err != nil {
					return sb.String()
				}

				if i+1 < len(jsonString) {
					err := sb.WriteByte(jsonString[i+1])
					if err != nil {
						return sb.String()
					}
					i++
				}
			case '"':
				err := sb.WriteByte(char)
				if err != nil {
					return sb.String()
				}
				inString = false
				_, err = sb.WriteString("[-]")
				if err != nil {
					return sb.String()
				}
			default:
				err := sb.WriteByte(char)
				if err != nil {
					return sb.String()
				}
			}
			continue
		}

		switch char {
		case '"':
			inString = true

			// Find the closing quote of the current string
			endQuoteIndex := -1
			for j := i + 1; j < len(jsonString); j++ {
				if jsonString[j] == '"' {
					// Count preceding backslashes to check if quote is escaped
					slashes := 0
					for k := j - 1; k > i; k-- {
						if jsonString[k] == '\\' {
							slashes++
						} else {
							break
						}
					}
					if slashes%2 == 0 {
						endQuoteIndex = j
						break
					}
				}
			}

			isKey := false
			if endQuoteIndex != -1 {
				// Look for a colon after the string
				for j := endQuoteIndex + 1; j < len(jsonString); j++ {
					if unicode.IsSpace(rune(jsonString[j])) {
						continue
					}
					if jsonString[j] == ':' {
						isKey = true
					}
					break
				}
			}

			if isKey {
				_, err := fmt.Fprintf(&sb, "[%s]", app.Styles.JSONKeyColor)
				if err != nil {
					return sb.String()
				}
			} else {
				_, err := fmt.Fprintf(&sb, "[%s]", app.Styles.JSONStringColor)
				if err != nil {
					return sb.String()
				}
			}
			err := sb.WriteByte(char)
			if err != nil {
				return sb.String()
			}

		case 't', 'f': // true, false
			if strings.HasPrefix(jsonString[i:], "true") {
				_, err := fmt.Fprintf(&sb, "[%s]true[-]", app.Styles.JSONBooleanColor)
				if err != nil {
					return sb.String()
				}
				i += 3
			} else if strings.HasPrefix(jsonString[i:], "false") {
				_, err := fmt.Fprintf(&sb, "[%s]false[-]", app.Styles.JSONBooleanColor)
				if err != nil {
					return sb.String()
				}
				i += 4
			} else {
				err := sb.WriteByte(char)
				if err != nil {
					return sb.String()
				}
			}
		case 'n': // null
			if strings.HasPrefix(jsonString[i:], "null") {
				_, err := fmt.Fprintf(&sb, "[%s]null[-]", app.Styles.JSONNullColor)
				if err != nil {
					return sb.String()
				}
				i += 3
			} else {
				err := sb.WriteByte(char)
				if err != nil {
					return sb.String()
				}
			}
		case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9', '-':
			start := i
			for i+1 < len(jsonString) && (unicode.IsDigit(rune(jsonString[i+1])) || jsonString[i+1] == '.') {
				i++
			}
			_, err := fmt.Fprintf(&sb, "[%s]", app.Styles.JSONNumberColor)
			if err != nil {
				return sb.String()
			}
			_, err = sb.WriteString(jsonString[start : i+1])
			if err != nil {
				return sb.String()
			}
			_, err = sb.WriteString("[-]")
			if err != nil {
				return sb.String()
			}
		default:
			err := sb.WriteByte(char)
			if err != nil {
				return sb.String()
			}
		}
	}

	return sb.String()
}
