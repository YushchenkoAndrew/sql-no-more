package components

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
)

// The preview of rows is drawn for the width of the window: a table of
// Markdown breaks when its lines are wider than the window, and the lines of a
// row with a long value always are. So the screen gets a list of the columns,
// where a value that does not fit goes on in lines of its own under the value.
// The text that y copies is still the Markdown of rowsMarkdown.

const (
	// previewKeyMax is the most the names of the columns take.
	previewKeyMax = 28
	// previewValueMin is the least a value gets, in a window that is narrow.
	previewValueMin = 12
)

// rowPair is a column of a row, with its value.
type rowPair struct{ name, value string }

// splitRowValues sorts the values of a row: the short ones are listed, the
// long ones, those with lines, and JSON get blocks of their own.
func splitRowValues(headers, row []string) (listed, blocks []rowPair) {
	for i, value := range row {
		name := fmt.Sprintf("column %d", i+1)
		if i < len(headers) {
			name = headers[i]
		}

		if strings.ContainsAny(value, "\n\r") || utf8.RuneCountInString(value) > previewInlineMax || isJSONDocument(value) {
			blocks = append(blocks, rowPair{name, value})
		} else {
			listed = append(listed, rowPair{name, strings.ReplaceAll(value, "\t", "  ")})
		}
	}

	return listed, blocks
}

// listLine is a line of the list of the columns of a row. The first line of a
// column has its name, the lines that follow have none.
type listLine struct {
	name  string
	value string
}

// layoutPairs puts the columns in lines that fit in the width. The names have a
// column of their own, as wide as the longest name (but not wider than a third
// of the width), and the lines of a value that is too long start under its
// first line. It returns the lines and the width of the names.
func layoutPairs(pairs []rowPair, width int) ([]listLine, int) {
	nameWidth := 0
	for _, pair := range pairs {
		nameWidth = max(nameWidth, utf8.RuneCountInString(pair.name))
	}

	nameWidth = min(nameWidth, previewKeyMax, max(width/3, 4))

	valueWidth := max(width-nameWidth-2, previewValueMin)

	var lines []listLine

	for _, pair := range pairs {
		name := truncateText(pair.name, nameWidth)

		for i, part := range wrapText(pair.value, valueWidth) {
			line := listLine{value: part}
			if i == 0 {
				line.name = name
			}

			lines = append(lines, line)
		}
	}

	return lines, nameWidth
}

// truncateText cuts the text to the width, with an ellipsis when it is cut.
func truncateText(text string, width int) string {
	runes := []rune(text)
	if len(runes) <= width {
		return text
	}

	if width <= 1 {
		return string(runes[:max(width, 0)])
	}

	return string(runes[:width-1]) + "…"
}

// wrapText breaks the text in lines of at most width characters: at a space
// when there is one near the end of the line, in the middle of a word when
// there is not. The text is never empty in the result: there is a line.
func wrapText(text string, width int) []string {
	runes := []rune(text)
	if width < 1 || len(runes) <= width {
		return []string{text}
	}

	var lines []string

	for len(runes) > width {
		cut := width

		for i := width; i > width*2/3; i-- {
			if runes[i-1] == ' ' {
				cut = i
				break
			}
		}

		lines = append(lines, strings.TrimRight(string(runes[:cut]), " "))
		runes = runes[cut:]
	}

	return append(lines, string(runes))
}

// rowsView draws the rows for the screen: the same headings and blocks as the
// Markdown, and the list of the columns for the width.
func rowsView(title string, headers []string, rows [][]string, numbers []int, width int) string {
	var out strings.Builder

	heading := func(text string) {
		out.WriteString(coloredText(app.Styles.ActiveBorderColor, "b", tview.Escape(text)) + "\n")
	}

	name := strings.TrimSpace(title)
	label := func(text string) string {
		if name != "" {
			return name + " · " + text
		}

		return text
	}

	switch len(rows) {
	case 0:
		heading("# " + firstNonEmpty(name, "Preview"))
		out.WriteString("\nNo rows.\n")

		return out.String()
	case 1:
		heading("# " + label(fmt.Sprintf("row %d", numbers[0])))
		out.WriteString("\n")
		writeRowView(&out, headers, rows[0], 2, width)
	default:
		heading("# " + label(fmt.Sprintf("%d rows", len(rows))))

		for i, row := range rows {
			out.WriteString("\n")
			heading(fmt.Sprintf("## Row %d", numbers[i]))
			out.WriteString("\n")
			writeRowView(&out, headers, row, 3, width)
		}
	}

	return out.String()
}

func writeRowView(out *strings.Builder, headers, row []string, level, width int) {
	listed, blocks := splitRowValues(headers, row)

	if len(listed) > 0 {
		lines, nameWidth := layoutPairs(listed, width)

		for _, line := range lines {
			key := strings.Repeat(" ", nameWidth)
			if line.name != "" {
				key = coloredText(app.Styles.JSONKeyColor, "", tview.Escape(padRight(line.name, nameWidth)))
			}

			value := tview.Escape(line.value)
			if line.value == "NULL" {
				value = coloredText(app.Styles.SecondaryTextColor, "", value)
			}

			out.WriteString(key + "  " + value + "\n")
		}
	}

	for i, block := range blocks {
		if i > 0 || len(listed) > 0 {
			out.WriteString("\n")
		}

		var markdown strings.Builder

		markdown.WriteString(strings.Repeat("#", level) + " " + block.name + "\n\n")
		writeMarkdownBlock(&markdown, block.value)
		out.WriteString(colorizeMarkdown(markdown.String()))
	}
}
