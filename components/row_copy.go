package components

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/internal/cellmark"
	"github.com/jorgerojas26/lazysql/lib"
)

const pageNameCopyRowsAs = "CopyRowsAs"

// copyRowIndexes prefers the live visual range, then marked rows, then the cursor.
func (table *ResultsTable) copyRowIndexes(current int) []int {
	var indexes []int
	if table.state.rangeAnchor != 0 {
		start, end := table.state.rangeAnchor, table.state.rangeEnd
		if start > end {
			start, end = end, start
		}
		for row := start; row <= end; row++ {
			indexes = append(indexes, row)
		}
	} else if len(table.state.markedRows) > 0 {
		indexes = table.GetMarkedRowIndexes()
	} else {
		indexes = []int{current}
	}
	valid := make([]int, 0, len(indexes))
	for _, row := range indexes {
		if row > 0 && row < table.GetRowCount() {
			valid = append(valid, row)
		}
	}
	return valid
}

// copyOption is a line of the picker: the name shown, the key that picks it,
// and the format that formatCopyRows knows. The cell has no format of its own.
type copyOption struct {
	name   string
	key    rune
	format string
}

const copyFormatCell = "Cell"

// copyOptions lists what the picker offers. withCell puts the value of the
// cell first, and the rows as plain text after it.
func copyOptions(withCell bool) []copyOption {
	var options []copyOption

	if withCell {
		// The keys are the ones after y: y w, y y.
		options = append(options, copyOption{"Cell value", 'w', copyFormatCell})
		options = append(options, copyOption{"Row as text (tab separated)", 'y', "Text"})
	}

	return append(options,
		copyOption{"SQL (INSERT)", 's', "SQL"},
		copyOption{"Markdown", 'm', "Markdown"},
		copyOption{"JSON", 'j', "JSON"},
		copyOption{"CSV", 'c', "CSV"},
	)
}

// copyPickerTitle says what is about to be copied.
func copyPickerTitle(rows int) string {
	if rows == 1 {
		return " Copy as "
	}

	return fmt.Sprintf(" Copy %d rows as ", rows)
}

// showCopyRowsAs asks in which style to copy: the cell, or the row, the marked
// rows or the selected ones. withCell adds the cell and the plain text.
func (table *ResultsTable) showCopyRowsAs(current, column int, withCell bool) {
	rows := len(table.copyRowIndexes(current))
	if table.Page == nil || rows == 0 {
		return
	}

	options := copyOptions(withCell)

	list := tview.NewList().ShowSecondaryText(false)
	list.SetBorder(true).SetTitle(copyPickerTitle(rows))
	list.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	list.SetBorderColor(app.Styles.ActiveBorderColor)
	list.SetHighlightFullLine(true)
	list.SetMainTextColor(app.Styles.PrimaryTextColor)
	list.SetSelectedStyle(tcell.StyleDefault.Background(app.Styles.SecondaryTextColor).Foreground(app.Styles.ContrastSecondaryTextColor))

	closePicker := func() {
		table.state.copyMenu = nil
		table.Page.RemovePage(pageNameCopyRowsAs)
		App.SetFocus(table.Table)
	}

	for _, option := range options {
		format := option.format

		list.AddItem(option.name, "", option.key, func() {
			var text string

			var err error

			if format == copyFormatCell {
				if cell := table.GetCell(current, column); cell != nil {
					text = cellText(cell)
				}
			} else {
				text, err = table.formatCopyRows(current, format)
			}

			closePicker()

			if err == nil {
				err = lib.NewClipboard().Write(text)
			}

			if err != nil {
				table.SetError(err.Error(), nil)
			} else {
				table.cancelRowRange()
			}
		})
	}

	list.SetDoneFunc(closePicker)
	list.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		if event.Key() == tcell.KeyEscape {
			closePicker()

			return nil
		}

		return event
	})

	modal := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(nil, 0, 1, false).
		AddItem(tview.NewFlex().
			AddItem(nil, 0, 1, false).
			AddItem(list, 36, 0, true).
			AddItem(nil, 0, 1, false), len(options)+2, 0, true).
		AddItem(nil, 0, 1, false)

	table.state.copyMenu = list

	table.Page.AddPage(pageNameCopyRowsAs, modal, true, true)
	App.SetFocus(list)
}

// copyMenuKey gives a key to the menu of formats while it is open, whoever has the
// keyboard: the menu is modal, so a key is for it or for nothing, and it can always be
// closed. It says whether the menu took the key.
func (table *ResultsTable) copyMenuKey(event *tcell.EventKey) bool {
	list := table.state.copyMenu
	if list == nil {
		return false
	}

	if table.Page == nil || !table.Page.HasPage(pageNameCopyRowsAs) {
		table.state.copyMenu = nil

		return false
	}

	if handler := list.InputHandler(); handler != nil {
		handler(event, func(p tview.Primitive) { App.SetFocus(p) })
	}

	// The menu may have closed itself with the key; when it did not, it has the keyboard.
	if table.state.copyMenu != nil && !list.HasFocus() {
		App.SetFocus(list)
	}

	return true
}

// formatCopyRows formats visible result values, not DB-native typed values.
// Only the database's NULL placeholder is treated specially; all other values
// remain strings so values like "001" are never silently converted to numbers.
func (table *ResultsTable) formatCopyRows(current int, format string) (string, error) {
	indexes := table.copyRowIndexes(current)
	if len(indexes) == 0 {
		return "", fmt.Errorf("no rows to copy")
	}
	columns := make([]string, table.GetColumnCount())
	for col := range columns {
		columns[col] = table.getRawCellValue(0, col)
	}
	values := make([][]string, 0, len(indexes))
	for _, row := range indexes {
		cells := make([]string, len(columns))
		for col := range columns {
			cells[col] = table.getRawCellValue(row, col)
		}
		values = append(values, cells)
	}

	switch format {
	case "Text":
		lines := make([]string, len(values))
		for i, row := range values {
			lines[i] = strings.Join(row, "\t")
		}

		return strings.Join(lines, "\n"), nil
	case "CSV":
		var buf bytes.Buffer
		writer := csv.NewWriter(&buf)
		if err := writer.Write(columns); err != nil {
			return "", err
		}
		if err := writer.WriteAll(values); err != nil {
			return "", err
		}
		return buf.String(), nil
	case "Markdown":
		lines := []string{markdownCopyRow(columns)}
		separators := make([]string, len(columns))
		for col := range separators {
			separators[col] = "---"
		}
		lines = append(lines, markdownCopyRow(separators))
		for _, row := range values {
			lines = append(lines, markdownCopyRow(row))
		}
		return strings.Join(lines, "\n"), nil
	case "JSON":
		// Build each object in column order (maps do not preserve column order).
		var buf bytes.Buffer
		buf.WriteString("[\n")
		for i, row := range values {
			if i > 0 {
				buf.WriteString(",\n")
			}
			buf.WriteString("  {")
			for col, value := range row {
				if col > 0 {
					buf.WriteByte(',')
				}
				key, _ := json.Marshal(columns[col])
				buf.WriteString("\n    ")
				buf.Write(key)
				buf.WriteString(": ")
				if table.isCopyNull(indexes[i], col) {
					buf.WriteString("null")
				} else {
					encoded, _ := json.Marshal(value)
					buf.Write(encoded)
				}
			}
			buf.WriteString("\n  }")
		}
		buf.WriteString("\n]")
		return buf.String(), nil
	case "SQL":
		quoted := make([]string, len(columns))
		for col, name := range columns {
			quoted[col] = table.copySQLIdentifier(name)
		}
		rows := make([]string, len(values))
		for i, row := range values {
			literals := make([]string, len(row))
			for col, value := range row {
				if table.isCopyNull(indexes[i], col) {
					literals[col] = "NULL"
				} else {
					literals[col] = "'" + strings.ReplaceAll(value, "'", "''") + "'"
				}
			}
			rows[i] = "(" + strings.Join(literals, ", ") + ")"
		}
		if table.Menu != nil && table.Menu.GetSelectedOption() == 1 && table.GetTableName() != "" {
			parts := strings.Split(table.GetTableName(), ".")
			for i := range parts {
				parts[i] = table.copySQLIdentifier(parts[i])
			}
			return fmt.Sprintf("INSERT INTO %s (%s) VALUES\n%s;", strings.Join(parts, "."), strings.Join(quoted, ", "), strings.Join(rows, ",\n")), nil
		}
		// Ad-hoc editor queries and metadata views have no safe INSERT target.
		return "VALUES\n" + strings.Join(rows, ",\n") + ";", nil
	default:
		return "", fmt.Errorf("unknown copy format: %s", format)
	}
}

func (table *ResultsTable) isCopyNull(row, col int) bool {
	cell := table.GetCell(row, col)
	return cell != nil && cell.GetReference() == cellmark.Null
}

func (table *ResultsTable) copySQLIdentifier(name string) string {
	if table.DBDriver != nil {
		switch table.DBDriver.FormatReference("x") {
		case "`x`":
			return "`" + strings.ReplaceAll(name, "`", "``") + "`"
		case "[x]":
			return "[" + strings.ReplaceAll(name, "]", "]]") + "]"
		}
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func markdownCopyRow(cells []string) string {
	values := make([]string, len(cells))
	for i, cell := range cells {
		cell = strings.ReplaceAll(cell, `\`, `\\`)
		cell = strings.ReplaceAll(cell, "|", `\|`)
		cell = strings.ReplaceAll(cell, "\r\n", "<br>")
		cell = strings.ReplaceAll(cell, "\n", "<br>")
		values[i] = cell
	}
	return "| " + strings.Join(values, " | ") + " |"
}
