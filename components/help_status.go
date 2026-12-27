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

// HelpStatus is the list of keys of the bar at the bottom. It keeps the keys
// and fits as many of them as the width of the bar allows.
type HelpStatus struct {
	*tview.TextView

	state *hintState
}

// hintState is what the bar remembers between draws.
type hintState struct {
	entries []hintEntry
	// width is the room that the keys have; 0 means all that they need.
	width int
	shown string
}

// hintEntry is one key of the bar as it is drawn.
type hintEntry struct {
	text  string
	width int
	// pinned keys stay when the bar is too narrow for all of them.
	pinned bool
}

func NewHelpStatus() HelpStatus {
	status := HelpStatus{TextView: tview.NewTextView().SetDynamicColors(true), state: &hintState{}}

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
	keyColor := colorTag(app.Styles.SecondaryTextColor)
	resetColor := "[-]"

	entries := make([]hintEntry, 0, len(hints))

	for _, h := range hints {
		key := h.key
		if key == "" {
			key = keyFor(h.cmd, groups...)
		}

		// A command without a key (unbound by the user) is not worth showing.
		if key == "" {
			continue
		}

		entries = append(entries, hintEntry{
			text:   h.label + ": " + keyColor + escapeText(key) + resetColor,
			width:  plainWidth(h.label + ": " + key),
			pinned: h.cmd == commands.HelpPopup && h.key == "",
		})
	}

	status.state.entries = entries
	status.render()
}

// hintSeparator is what is put between two keys of the bar.
const hintSeparator = "  "

// NeededWidth is how wide the bar is with all its keys.
func (status *HelpStatus) NeededWidth() int {
	return 1 + joinedWidth(status.state.entries)
}

func joinedWidth(entries []hintEntry) int {
	width := 0

	for i, entry := range entries {
		if i > 0 {
			width += len(hintSeparator)
		}

		width += entry.width
	}

	return width
}

// Fit gives the keys the room that they have. The keys that come last are the
// first to go; the key of the help stays.
func (status *HelpStatus) Fit(width int) {
	if status.state.width == width {
		return
	}

	status.state.width = width
	status.render()
}

// fitHints keeps the entries that fit in width (the blank at the start of the
// line included). It drops the last ones first, and never a pinned one.
func fitHints(entries []hintEntry, width int) []hintEntry {
	if width <= 0 || 1+joinedWidth(entries) <= width {
		return entries
	}

	kept := append([]hintEntry(nil), entries...)

	for 1+joinedWidth(kept) > width {
		drop := -1

		for i := len(kept) - 1; i >= 0; i-- {
			if !kept[i].pinned {
				drop = i

				break
			}
		}

		if drop < 0 {
			break
		}

		kept = append(kept[:drop], kept[drop+1:]...)
	}

	return kept
}

func (status *HelpStatus) render() {
	kept := fitHints(status.state.entries, status.state.width)

	texts := make([]string, len(kept))
	for i, entry := range kept {
		texts[i] = entry.text
	}

	text := " " + strings.Join(texts, hintSeparator)
	if text == status.state.shown {
		return
	}

	status.state.shown = text
	status.SetText(text)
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
		{label: "Go to", cmd: commands.OpenObjects},
		{label: "Keybindings", cmd: commands.HelpPopup},
		{label: "Quit", cmd: commands.Quit},
	}, app.TreeGroup, app.HomeGroup, app.GlobalGroup)
}

func (status *HelpStatus) SetStatusOnEditorView() {
	status.UpdateText([]hint{
		{label: "Run", cmd: commands.Execute},
		{label: "Run one", cmd: commands.ExecuteStatement},
		{label: "Complete", key: "<Ctrl-K>"},
		{label: "Analyze", cmd: commands.Analyze},
		{label: "Comment", key: "<Ctrl-/>"},
		{label: "History", cmd: commands.ToggleQueryHistory},
		{label: "Go to table", cmd: commands.OpenObjects},
		{label: "Transaction", cmd: commands.OpenTransaction},
		{label: "Normal mode", key: "<Esc>"},
		{label: "Tabs", key: "[ ]"},
		{label: "Close tab", key: "<Ctrl-W>"},
		{label: "Duplicate tab", key: keyFor(commands.DuplicateTab, app.TableGroup)},
		{label: "Zoom", cmd: commands.ZoomPane},
		{label: "Tree", cmd: commands.MoveLeft},
	}, app.EditorGroup, app.HomeGroup, app.GlobalGroup)
}

// SetStatusOnYank shows what can follow the y of a copy.
func (status *HelpStatus) SetStatusOnYank() {
	status.UpdateText([]hint{
		{label: "Cell value", cmd: commands.YankCell},
		{label: "Row as text", cmd: commands.YankRows},
		{label: "SQL", cmd: commands.YankSQL},
		{label: "Markdown", cmd: commands.YankMarkdown},
		{label: "JSON", cmd: commands.YankJSON},
		{label: "CSV", cmd: commands.YankCSV},
		{label: "Menu", cmd: commands.YankChoose},
		{label: "Cancel", cmd: commands.YankCancel},
	}, app.YankGroup)
}

func (status *HelpStatus) SetStatusOnTableView() {
	status.UpdateText([]hint{
		{label: "Search", cmd: commands.Search},
		{label: "Cols", cmd: commands.ColumnRange},
		{label: "UPDATE", cmd: commands.UpdateQuery},
		{label: "DELETE", cmd: commands.DeleteQuery},
		{label: "Analyze", cmd: commands.Analyze},
		{label: "Plan", cmd: commands.OpenPlan},
		{label: "Compare", cmd: commands.SnapshotCompare},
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
