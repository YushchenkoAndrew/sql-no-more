package components

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
)

// hint is one entry of the bottom options bar: "label: key".
type hint struct {
	label string
	// cmd is looked up in the keymap, so the bar follows the user's bindings.
	cmd commands.Command
	// key is shown as is when the key is not a keymap command.
	key string
}

type HelpStatus struct {
	*tview.TextView
}

func NewHelpStatus() HelpStatus {
	status := HelpStatus{tview.NewTextView().SetDynamicColors(true)}

	status.SetTextColor(app.Styles.PrimaryTextColor)
	status.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	status.SetStatusOnTree()

	return status
}

// colorTag turns a color into a tview color tag, "-" resets to the default.
func colorTag(color tcell.Color) string {
	hex := color.Hex()
	if hex < 0 {
		return "[-]"
	}

	return fmt.Sprintf("[#%06x]", hex)
}

// keyFor returns the first key bound to cmd in the groups.
func keyFor(cmd commands.Command, groups ...string) string {
	for _, group := range groups {
		for _, bind := range app.Keymaps.Group(group) {
			if bind.Cmd == cmd {
				return bind.Key.String()
			}
		}
	}

	return ""
}

func (status *HelpStatus) UpdateText(hints []hint, groups ...string) {
	var text strings.Builder

	keyColor := colorTag(app.Styles.SecondaryTextColor)
	resetColor := "[-]"

	for _, h := range hints {
		key := h.key
		if key == "" {
			key = keyFor(h.cmd, groups...)
		}

		// A command without a key (unbound by the user) is not worth showing.
		if key == "" {
			continue
		}

		if text.Len() > 0 {
			text.WriteString("  ")
		}

		text.WriteString(h.label + ": " + keyColor + tview.Escape(key) + resetColor)
	}

	status.SetText(" " + text.String())
}

func (status *HelpStatus) SetStatusOnTree() {
	status.UpdateText([]hint{
		{label: "Open", cmd: commands.Execute},
		{label: "Expand", cmd: commands.ExpandNode},
		{label: "Filter", cmd: commands.Search},
		{label: "Refresh", cmd: commands.Refresh},
		{label: "CREATE TABLE", key: "<Ctrl-/> <D>"},
		{label: "Editor", cmd: commands.FocusEditor},
		{label: "Results", cmd: commands.FocusResults},
		{label: "Zoom", cmd: commands.ZoomPane},
		{label: "Search", cmd: commands.SearchGlobal},
		{label: "Keybindings", cmd: commands.HelpPopup},
		{label: "Quit", cmd: commands.Quit},
	}, app.TreeGroup, app.HomeGroup, app.GlobalGroup)
}

func (status *HelpStatus) SetStatusOnEditorView() {
	status.UpdateText([]hint{
		{label: "Run", cmd: commands.Execute},
		{label: "Complete", key: "<Ctrl-K>"},
		{label: "Analyze", cmd: commands.Analyze},
		{label: "Comment", key: "<Ctrl-/>"},
		{label: "History", cmd: commands.ToggleQueryHistory},
		{label: "Normal mode", key: "<Esc>"},
		{label: "Tabs", key: "[ ]"},
		{label: "Close tab", key: "<Ctrl-W>"},
		{label: "Zoom", cmd: commands.ZoomPane},
		{label: "Tree", cmd: commands.MoveLeft},
	}, app.EditorGroup, app.HomeGroup, app.GlobalGroup)
}

func (status *HelpStatus) SetStatusOnTableView() {
	status.UpdateText([]hint{
		{label: "Search", cmd: commands.Search},
		{label: "Cols", cmd: commands.ColumnRange},
		{label: "UPDATE", cmd: commands.UpdateQuery},
		{label: "DELETE", cmd: commands.DeleteQuery},
		{label: "Analyze", cmd: commands.Analyze},
		{label: "Preview", cmd: commands.PreviewData},
		{label: "Mark row", cmd: commands.RowSelect},
		{label: "Rows", cmd: commands.RowRange},
		{label: "Copy as", cmd: commands.Copy},
		{label: "Tabs", key: "[ ]"},
		{label: "Zoom", cmd: commands.ZoomPane},
		{label: "Save", cmd: commands.Save},
		{label: "Keybindings", cmd: commands.HelpPopup},
	}, app.TableGroup, app.HomeGroup, app.GlobalGroup)
}
