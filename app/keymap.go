package app

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"

	cmd "github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/keymap"
	"github.com/jorgerojas26/lazysql/models"
)

// local alias added for clarity purpose
type (
	Bind = keymap.Bind
	Key  = keymap.Key
	Map  = keymap.Map
)

// KeymapSystem is the actual key mapping system.
// A map can have several groups. But it always has a "Global" one.
type KeymapSystem struct {
	Groups map[string]Map
	Global Map
}

func (c KeymapSystem) Group(name string) Map {
	// Lookup the group
	if group, ok := c.Groups[name]; ok {
		return group
	}

	// Did not find any maps. Return a empty one
	return Map{}
}

// Resolve translates a tcell.EventKey into a command based on the mappings in
// the global group
func (c KeymapSystem) Resolve(event *tcell.EventKey) cmd.Command {
	return c.Global.Resolve(event)
}

const (
	GlobalGroup       = "global"
	HomeGroup         = "home"
	TreeGroup         = "tree"
	TreeFilterGroup   = "treefilter"
	TableGroup        = "table"
	EditorGroup       = "editor"
	ConnectionGroup   = "connection"
	SidebarGroup      = "sidebar"
	QueryPreviewGroup = "querypreview"
	QueryHistoryGroup = "queryhistory"
	TabbedMenuGroup   = "tabbedmenu"
	JSONViewerGroup   = "jsonviewer"
)

// Define a global KeymapSystem object with default keybinds
var Keymaps = KeymapSystem{
	Global: Map{
		Bind{Key: Key{Code: tcell.KeyCtrlT}, Cmd: cmd.ThemePicker, Description: "Choose color theme"},
		Bind{Key: Key{Code: tcell.KeyF10}, Cmd: cmd.CheckForUpdates, Description: "Check for updates / upgrade LazySQL"},
	},
	Groups: map[string]Map{
		HomeGroup: {
			Bind{Key: Key{Code: tcell.KeyCtrlH}, Cmd: cmd.MoveLeft, Description: "Focus tree"},
			Bind{Key: Key{Code: tcell.KeyCtrlL}, Cmd: cmd.FocusEditor, Description: "Focus SQL editor"},
			Bind{Key: Key{Code: tcell.KeyCtrlK}, Cmd: cmd.FocusEditor, Description: "Focus SQL editor"},
			Bind{Key: Key{Code: tcell.KeyCtrlJ}, Cmd: cmd.FocusResults, Description: "Focus results"},
			Bind{Key: Key{Code: tcell.KeyCtrlE}, Cmd: cmd.SwitchToEditorView, Description: "Open SQL editor"},
			Bind{Key: Key{Code: tcell.KeyCtrlZ}, Cmd: cmd.ZoomPane, Description: "Maximise the window in focus (again to put it back)"},
			Bind{Key: Key{Code: tcell.KeyCtrlS}, Cmd: cmd.Save, Description: "Execute pending changes"},
			Bind{Key: Key{Char: 'q'}, Cmd: cmd.Quit, Description: "Quit"},
			Bind{Key: Key{Char: '?'}, Cmd: cmd.HelpPopup, Description: "Help"},
			Bind{Key: Key{Code: tcell.KeyCtrlP}, Cmd: cmd.SearchGlobal, Description: "Global search"},
			Bind{Key: Key{Code: tcell.KeyCtrlUnderscore}, Cmd: cmd.ToggleQueryHistory, Description: "Toggle query history modal"},
			Bind{Key: Key{Code: tcell.KeyF4}, Cmd: cmd.ToggleQueryHistory, Description: "Toggle query history modal (works in the SQL editor too)"},
			Bind{Key: Key{Char: 'T'}, Cmd: cmd.ToggleTree, Description: "Toggle file tree"},
			Bind{Key: Key{Char: '+'}, Cmd: cmd.WidenTree, Description: "Widen tree"},
			Bind{Key: Key{Char: '='}, Cmd: cmd.WidenTree, Description: "Widen tree"},
			Bind{Key: Key{Char: '-'}, Cmd: cmd.NarrowTree, Description: "Narrow tree"},
		},
		ConnectionGroup: {
			Bind{Key: Key{Char: 'n'}, Cmd: cmd.NewConnection, Description: "Create a new database connection"},
			Bind{Key: Key{Char: 'c'}, Cmd: cmd.Connect, Description: "Connect to database"},
			Bind{Key: Key{Code: tcell.KeyEnter}, Cmd: cmd.Connect, Description: "Connect to database"},
			Bind{Key: Key{Char: 'e'}, Cmd: cmd.EditConnection, Description: "Edit a database connection"},
			Bind{Key: Key{Char: 'd'}, Cmd: cmd.DeleteConnection, Description: "Delete a database connection"},
			Bind{Key: Key{Char: 'q'}, Cmd: cmd.Quit, Description: "Quit"},
		},
		TreeGroup: {
			Bind{Key: Key{Char: '<'}, Cmd: cmd.ScrollLeft, Description: "Scroll left, to see a long name"},
			Bind{Key: Key{Char: '>'}, Cmd: cmd.ScrollRight, Description: "Scroll right, to see a long name"},
			Bind{Key: Key{Char: 'g'}, Cmd: cmd.GotoTop, Description: "Go to top"},
			Bind{Key: Key{Char: 'G'}, Cmd: cmd.GotoBottom, Description: "Go to bottom"},
			Bind{Key: Key{Code: tcell.KeyEnter}, Cmd: cmd.Execute, Description: "Open"},
			Bind{Key: Key{Char: 'l'}, Cmd: cmd.ExpandNode, Description: "Expand node, open a table"},
			Bind{Key: Key{Char: 'L'}, Cmd: cmd.ExpandNode, Description: "Expand node, open a table"},
			Bind{Key: Key{Code: tcell.KeyRight}, Cmd: cmd.ExpandNode, Description: "Expand node, open a table"},
			Bind{Key: Key{Char: 'h'}, Cmd: cmd.CollapseNode, Description: "Collapse node"},
			Bind{Key: Key{Char: 'H'}, Cmd: cmd.CollapseNode, Description: "Collapse node"},
			Bind{Key: Key{Code: tcell.KeyLeft}, Cmd: cmd.CollapseNode, Description: "Collapse node"},
			Bind{Key: Key{Char: 'j'}, Cmd: cmd.MoveDown, Description: "Go down"},
			Bind{Key: Key{Code: tcell.KeyDown}, Cmd: cmd.MoveDown, Description: "Go down"},
			Bind{Key: Key{Code: tcell.KeyCtrlU}, Cmd: cmd.PagePrev, Description: "Go page up"},
			Bind{Key: Key{Code: tcell.KeyCtrlD}, Cmd: cmd.PageNext, Description: "Go page down"},
			Bind{Key: Key{Char: 'k'}, Cmd: cmd.MoveUp, Description: "Go up"},
			Bind{Key: Key{Code: tcell.KeyUp}, Cmd: cmd.MoveUp, Description: "Go up"},
			Bind{Key: Key{Char: '/'}, Cmd: cmd.Search, Description: "Search"},
			Bind{Key: Key{Char: 'n'}, Cmd: cmd.NextFoundNode, Description: "Go to next found node"},
			Bind{Key: Key{Char: 'N'}, Cmd: cmd.PreviousFoundNode, Description: "Go to previous found node"},
			Bind{Key: Key{Char: 'p'}, Cmd: cmd.PreviousFoundNode, Description: "Go to previous found node"},
			Bind{Key: Key{Char: 'P'}, Cmd: cmd.NextFoundNode, Description: "Go to next found node"},
			Bind{Key: Key{Char: 'c'}, Cmd: cmd.TreeCollapseAll, Description: "Collapse all"},
			Bind{Key: Key{Char: 'e'}, Cmd: cmd.ExpandAll, Description: "Expand all"},
			Bind{Key: Key{Char: 'R'}, Cmd: cmd.Refresh, Description: "Refresh tree"},
			Bind{Key: Key{Code: tcell.KeyCtrlUnderscore}, Cmd: cmd.ShowCreateTable, Description: "Open the CREATE TABLE statement of the selected table in an editor (Ctrl-/)"},
			Bind{Key: Key{Char: 'D'}, Cmd: cmd.ShowCreateTable, Description: "Open the CREATE TABLE statement of the selected table in an editor"},
		},
		TreeFilterGroup: {
			Bind{Key: Key{Code: tcell.KeyEscape}, Cmd: cmd.UnfocusTreeFilter, Description: "Unfocus tree filter"},
			Bind{Key: Key{Code: tcell.KeyEnter}, Cmd: cmd.CommitTreeFilter, Description: "Commit tree filter search"},
		},
		TableGroup: {
			Bind{Key: Key{Code: tcell.KeyCtrlV}, Cmd: cmd.PreviewData, Description: "Preview the data: the plan as a tree, rows as Markdown (y copies it)"},
			Bind{Key: Key{Char: 'x'}, Cmd: cmd.ColumnVisibility, Description: "Choose visible columns (saved per table)"},
			Bind{Key: Key{Char: '/'}, Cmd: cmd.Search, Description: "Search the results (the WHERE filter of a table)"},
			Bind{Key: Key{Char: 'n'}, Cmd: cmd.NextFoundNode, Description: "Go to the next search match"},
			Bind{Key: Key{Char: 'N'}, Cmd: cmd.PreviousFoundNode, Description: "Go to the previous search match"},
			Bind{Key: Key{Char: 'c'}, Cmd: cmd.UpdateQuery, Description: "Open a new tab with an UPDATE query for the cell (or the selected cells)"},
			Bind{Key: Key{Char: 'i'}, Cmd: cmd.Edit, Description: "Change cell in place"},
			Bind{Key: Key{Code: tcell.KeyCtrlA}, Cmd: cmd.Analyze, Description: "Open a new tab that runs EXPLAIN ANALYZE on the query"},
			Bind{Key: Key{Char: 'p'}, Cmd: cmd.PreviewData, Description: "Preview the data: the plan as a tree, rows as Markdown (y copies it)"},
			Bind{Key: Key{Char: 'd'}, Cmd: cmd.DeleteQuery, Description: "Open a new tab with a DELETE query for the row (or the marked rows)"},
			Bind{Key: Key{Char: 'D'}, Cmd: cmd.Delete, Description: "Mark the row as deleted (Ctrl-S applies)"},
			Bind{Key: Key{Char: 'w'}, Cmd: cmd.GotoNext, Description: "Go to next cell"},
			Bind{Key: Key{Char: 'b'}, Cmd: cmd.GotoPrev, Description: "Go to previous cell"},
			Bind{Key: Key{Char: '$'}, Cmd: cmd.GotoEnd, Description: "Go to last cell"},
			Bind{Key: Key{Char: '0'}, Cmd: cmd.GotoStart, Description: "Go to first cell"},
			Bind{Key: Key{Char: 'y'}, Cmd: cmd.Copy, Description: "Copy cell value to clipboard (or marked rows if any)"},
			Bind{Key: Key{Char: 'Y'}, Cmd: cmd.CopyRowsAs, Description: "Copy marked rows (or current row) as SQL, Markdown, JSON, CSV"},
			Bind{Key: Key{Char: 'v'}, Cmd: cmd.ColumnRange, Description: "Select cells sideways in the row; Esc cancels"},
			Bind{Key: Key{Char: 'V'}, Cmd: cmd.RowRange, Description: "Select a live row range downwards; Esc cancels"},
			Bind{Key: Key{Char: ' '}, Cmd: cmd.RowSelect, Description: "Toggle row or commit visual range"},
			Bind{Key: Key{Char: 'o'}, Cmd: cmd.AppendNewRow, Description: "Append new row"},
			Bind{Key: Key{Char: 'O'}, Cmd: cmd.DuplicateRow, Description: "Duplicate row"},
			Bind{Key: Key{Char: 'J'}, Cmd: cmd.SortDesc, Description: "Sort descending"},
			Bind{Key: Key{Char: '-'}, Cmd: cmd.SortDesc, Description: "Sort the column of the cursor, descending"},
			Bind{Key: Key{Char: '='}, Cmd: cmd.SortAsc, Description: "Sort the column of the cursor, ascending"},
			Bind{Key: Key{Char: 'R'}, Cmd: cmd.Refresh, Description: "Refresh the current table"},
			Bind{Key: Key{Char: '#'}, Cmd: cmd.ExactCount, Description: "Calculate or cancel exact row count"},
			Bind{Key: Key{Char: 'K'}, Cmd: cmd.SortAsc, Description: "Sort ascending"},
			Bind{Key: Key{Char: 'C'}, Cmd: cmd.SetValue, Description: "Toggle value menu to put values like NULL, EMPTY or DEFAULT"},
			// Tabs
			Bind{Key: Key{Char: '['}, Cmd: cmd.TabPrev, Description: "Switch to previous tab"},
			Bind{Key: Key{Char: ']'}, Cmd: cmd.TabNext, Description: "Switch to next tab"},
			Bind{Key: Key{Char: '{'}, Cmd: cmd.TabFirst, Description: "Switch to first tab"},
			Bind{Key: Key{Char: '}'}, Cmd: cmd.TabLast, Description: "Switch to last tab"},
			Bind{Key: Key{Char: 'X'}, Cmd: cmd.TabClose, Description: "Close tab"},
			Bind{Key: Key{Code: tcell.KeyCtrlW}, Cmd: cmd.TabClose, Description: "Close tab (works while typing in the editor)"},
			Bind{Key: Key{Code: tcell.KeyCtrlG}, Cmd: cmd.DuplicateTab, Description: "Duplicate the editor tab: same query and cursor, in a new tab (works while typing)"},
			// Pages
			Bind{Key: Key{Char: '>'}, Cmd: cmd.PageNext, Description: "Switch to next page"},
			Bind{Key: Key{Char: '<'}, Cmd: cmd.PagePrev, Description: "Switch to previous page"},
			Bind{Key: Key{Char: '1'}, Cmd: cmd.RecordsMenu, Description: "Switch to records menu"},
			Bind{Key: Key{Char: '2'}, Cmd: cmd.ColumnsMenu, Description: "Switch to columns menu"},
			Bind{Key: Key{Char: '3'}, Cmd: cmd.ConstraintsMenu, Description: "Switch to constraints menu"},
			Bind{Key: Key{Char: '4'}, Cmd: cmd.ForeignKeysMenu, Description: "Switch to foreign keys menu"},
			Bind{Key: Key{Char: '5'}, Cmd: cmd.IndexesMenu, Description: "Switch to indexes menu"},
			// Sidebar
			Bind{Key: Key{Char: 'S'}, Cmd: cmd.ToggleSidebar, Description: "Toggle sidebar"},
			Bind{Key: Key{Char: 's'}, Cmd: cmd.FocusSidebar, Description: "Focus sidebar"},
			Bind{Key: Key{Char: 'Z'}, Cmd: cmd.ShowRowJSONViewer, Description: "Toggle JSON viewer for row"},
			Bind{Key: Key{Char: 'z'}, Cmd: cmd.ShowCellJSONViewer, Description: "Toggle JSON viewer for cell"},
			// Foreign keys
			Bind{Key: Key{Char: 'f'}, Cmd: cmd.ReverseForeignKeyJump, Description: "Jump to a table referencing the current row"},
			// Export
			Bind{Key: Key{Char: 'E'}, Cmd: cmd.ExportCSV, Description: "Export to CSV"},
			// External editor
			Bind{Key: Key{Char: 'e'}, Cmd: cmd.OpenCellInExternalEditor, Description: "Edit cell in external editor"},
			// Foreign keys
			Bind{Key: Key{Code: tcell.KeyEnter}, Cmd: cmd.ForeignKeyJump, Description: "Jump to the referenced row (foreign key)"},
		},
		EditorGroup: {
			Bind{Key: Key{Code: tcell.KeyCtrlR}, Cmd: cmd.Execute, Description: "Execute query"},
			Bind{Key: Key{Code: tcell.KeyF5}, Cmd: cmd.Execute, Description: "Execute query"},
			Bind{Key: Key{Code: tcell.KeyCtrlJ}, Cmd: cmd.Execute, Description: "Execute query (Ctrl-Enter, in terminals that send it as Ctrl-J)"},
			Bind{Key: Key{Code: tcell.KeyCtrlA}, Cmd: cmd.Analyze, Description: "Open a new tab that runs EXPLAIN ANALYZE on a copy of the query"},
			Bind{Key: Key{Code: tcell.KeyEscape}, Cmd: cmd.CancelQuery, Description: "Cancel active query; otherwise unfocus editor"},
			Bind{Key: Key{Code: tcell.KeyCtrlSpace}, Cmd: cmd.OpenInExternalEditor, Description: "Open in external editor"},
		},
		SidebarGroup: {
			Bind{Key: Key{Char: 's'}, Cmd: cmd.UnfocusSidebar, Description: "Focus table"},
			Bind{Key: Key{Char: 'S'}, Cmd: cmd.ToggleSidebar, Description: "Toggle sidebar"},
			Bind{Key: Key{Char: 'j'}, Cmd: cmd.MoveDown, Description: "Focus next field"},
			Bind{Key: Key{Char: 'k'}, Cmd: cmd.MoveUp, Description: "Focus previous field"},
			Bind{Key: Key{Char: 'g'}, Cmd: cmd.GotoStart, Description: "Focus first field"},
			Bind{Key: Key{Char: 'G'}, Cmd: cmd.GotoEnd, Description: "Focus last field"},
			Bind{Key: Key{Char: 'c'}, Cmd: cmd.Edit, Description: "Edit field"},
			Bind{Key: Key{Code: tcell.KeyEnter}, Cmd: cmd.CommitEdit, Description: "Add edit to pending changes"},
			Bind{Key: Key{Code: tcell.KeyEscape}, Cmd: cmd.DiscardEdit, Description: "Discard edit"},
			Bind{Key: Key{Char: 'C'}, Cmd: cmd.SetValue, Description: "Toggle value menu to put values like NULL, EMPTY or DEFAULT"},
			Bind{Key: Key{Char: 'y'}, Cmd: cmd.Copy, Description: "Copy value to clipboard"},
		},
		QueryPreviewGroup: {
			Bind{Key: Key{Code: tcell.KeyCtrlS}, Cmd: cmd.Save, Description: "Execute queries"},
			Bind{Key: Key{Char: 'q'}, Cmd: cmd.Quit, Description: "Quit"},
			Bind{Key: Key{Char: 'y'}, Cmd: cmd.Copy, Description: "Copy query to clipboard"},
			Bind{Key: Key{Char: 'd'}, Cmd: cmd.Delete, Description: "Delete query"},
		},
		QueryHistoryGroup: {
			Bind{Key: Key{Char: 's'}, Cmd: cmd.Save, Description: "Save query"},
			Bind{Key: Key{Char: 'd'}, Cmd: cmd.Delete, Description: "Delete query"},
			Bind{Key: Key{Char: 'q'}, Cmd: cmd.Quit, Description: "Quit"},
			Bind{Key: Key{Char: 'y'}, Cmd: cmd.Copy, Description: "Copy query to clipboard"},
			Bind{Key: Key{Char: '/'}, Cmd: cmd.Search, Description: "Search"},
			Bind{Key: Key{Code: tcell.KeyCtrlUnderscore}, Cmd: cmd.ToggleQueryHistory, Description: "Toggle query history modal"},
			Bind{Key: Key{Code: tcell.KeyF4}, Cmd: cmd.ToggleQueryHistory, Description: "Toggle query history modal"},
			Bind{Key: Key{Char: '['}, Cmd: cmd.TabPrev, Description: "Switch to previous tab"},
			Bind{Key: Key{Char: ']'}, Cmd: cmd.TabNext, Description: "Switch to next tab"},
		},
		JSONViewerGroup: {
			Bind{Key: Key{Char: 'Z'}, Cmd: cmd.ShowRowJSONViewer, Description: "Toggle JSON viewer"},
			Bind{Key: Key{Char: 'z'}, Cmd: cmd.ShowCellJSONViewer, Description: "Toggle JSON viewer"},
			Bind{Key: Key{Char: 'y'}, Cmd: cmd.Copy, Description: "Copy value to clipboard"},
			Bind{Key: Key{Char: 'w'}, Cmd: cmd.ToggleJSONViewerWrap, Description: "Toggle word wrap"},
		},
	},
}

func parseKeyString(s string) (Key, error) {
	return keymap.Parse(s)
}

func setBindings(bindings map[string]string, group Map, groupName string) (Map, error) {
	for cmdName, keyStr := range bindings {
		key, err := parseKeyString(keyStr)
		if err != nil {
			return nil, fmt.Errorf("invalid key %q for command %s in group %s: %w", keyStr, cmdName, groupName, err)
		}

		found := false
		for index, bind := range group {
			if bind.Cmd.String() == cmdName {
				group[index].Key = key
				found = true
				break
			}
		}

		if !found {
			return nil, fmt.Errorf("command %s not found in group %s", cmdName, groupName)
		}
	}

	return group, nil
}

func ApplyKeymapConfig(keymaps models.KeymapConfig) error {
	if len(keymaps) == 0 {
		return nil
	}

	for groupName, bindings := range keymaps {
		groupKey := strings.ToLower(groupName)
		if groupKey == GlobalGroup {
			updated, err := setBindings(bindings, Keymaps.Global, groupName)
			if err != nil {
				return err
			}
			Keymaps.Global = updated
			continue
		}

		group, ok := Keymaps.Groups[groupKey]
		if !ok {
			return fmt.Errorf("unknown keymap group: %s", groupName)
		}

		updated, err := setBindings(bindings, group, groupName)
		if err != nil {
			return err
		}

		Keymaps.Groups[groupKey] = updated
	}

	return nil
}
