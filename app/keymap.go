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
	InspectorGroup    = "inspector"
	PlanGroup         = "plan"
	ParamsGroup       = "params"
	DiffGroup         = "diff"
	TxGroup           = "tx"
	ObjectsGroup      = "objects"
	GuardGroup        = "guard"
	PeekGroup         = "peek"
	ProfileGroup      = "profile"
	YankGroup         = "yank"
)

// Define a global KeymapSystem object with default keybinds
var Keymaps = KeymapSystem{
	Global: Map{
		Bind{Key: Key{Code: tcell.KeyF9}, Cmd: cmd.ThemePicker, Description: "Choose color theme"},
		Bind{Key: Key{Code: tcell.KeyF10}, Cmd: cmd.CheckForUpdates, Description: "Check for updates / upgrade LazySQL"},
	},
	Groups: map[string]Map{
		HomeGroup: {
			Bind{Key: Key{Code: tcell.KeyCtrlH}, Cmd: cmd.MoveLeft, Description: "Focus tree (while typing in the SQL editor this key deletes a word)"},
			Bind{Key: Key{Code: tcell.KeyCtrlL}, Cmd: cmd.FocusEditor, Description: "Focus SQL editor (from the tree: open a new one)"},
			Bind{Key: Key{Code: tcell.KeyCtrlK}, Cmd: cmd.FocusEditor, Description: "Focus SQL editor"},
			Bind{Key: Key{Code: tcell.KeyCtrlT}, Cmd: cmd.NewEditor, Description: "Open a new SQL editor tab (works in the SQL editor too)"},
			Bind{Key: Key{Code: tcell.KeyCtrlJ}, Cmd: cmd.FocusResults, Description: "Focus results"},
			Bind{Key: Key{Code: tcell.KeyCtrlE}, Cmd: cmd.SwitchToEditorView, Description: "Open SQL editor"},
			Bind{Key: Key{Code: tcell.KeyCtrlZ}, Cmd: cmd.ZoomPane, Description: "Maximise the window in focus (again to put it back)"},
			Bind{Key: Key{Code: tcell.KeyCtrlS}, Cmd: cmd.Save, Description: "Execute pending changes"},
			Bind{Key: Key{Char: 'q'}, Cmd: cmd.Quit, Description: "Quit"},
			Bind{Key: Key{Char: '?'}, Cmd: cmd.HelpPopup, Description: "Help"},
			Bind{Key: Key{Code: tcell.KeyCtrlP}, Cmd: cmd.SearchGlobal, Description: "Global search"},
			Bind{Key: Key{Code: tcell.KeyF4}, Cmd: cmd.ToggleQueryHistory, Description: "Toggle query history modal (works in the SQL editor too)"},
			Bind{Key: Key{Code: tcell.KeyF3}, Cmd: cmd.OpenObjects, Description: "Go to a table or view by name: recent and favorite ones first (works in the SQL editor too)"},
			Bind{Key: Key{Code: tcell.KeyF6}, Cmd: cmd.OpenTransaction, Description: "Transaction: begin, commit or roll back, and the log of what ran in it (works in the SQL editor too)"},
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
			Bind{Key: Key{Code: tcell.KeyCtrlL}, Cmd: cmd.NewEditor, Description: "Open a new SQL editor, with a SELECT of the table or view that is selected (every press makes another)"},
		},
		TreeFilterGroup: {
			Bind{Key: Key{Code: tcell.KeyEscape}, Cmd: cmd.UnfocusTreeFilter, Description: "Unfocus tree filter"},
			Bind{Key: Key{Code: tcell.KeyEnter}, Cmd: cmd.CommitTreeFilter, Description: "Commit tree filter search"},
		},
		TableGroup: {
			Bind{Key: Key{Char: 'P'}, Cmd: cmd.OpenPlan, Description: "The plan of the query as a tree: where the time went, what the planner got wrong (PostgreSQL)"},
			Bind{Key: Key{Char: 'm'}, Cmd: cmd.SnapshotTake, Description: "Keep a snapshot of this result, to compare a later run with it"},
			Bind{Key: Key{Char: 'M'}, Cmd: cmd.SnapshotCompare, Description: "Compare this result with a snapshot: rows added, removed and changed"},
			Bind{Key: Key{Code: tcell.KeyCtrlO}, Cmd: cmd.JumpBack, Description: "Back to where the last foreign key jump was made from, with the row and the scroll it had"},
			Bind{Key: Key{Code: tcell.KeyTab}, Cmd: cmd.JumpForward, Description: "Forward again after Ctrl-O (Tab and Ctrl-I are the same key in a terminal)"},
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
			Bind{Key: Key{Char: 'y'}, Cmd: cmd.Copy, Description: "Copy: y w the cell value, y y the row (or the marked rows) as text, y Enter to choose a format"},
			Bind{Key: Key{Char: 'Y'}, Cmd: cmd.CopyRowsAs, Description: "Copy marked rows (or current row) as SQL, Markdown, JSON, CSV"},
			Bind{Key: Key{Char: 'v'}, Cmd: cmd.ColumnRange, Description: "Select cells sideways in the row; Esc cancels"},
			Bind{Key: Key{Char: 'V'}, Cmd: cmd.RowRange, Description: "Select a live row range downwards; Esc cancels"},
			Bind{Key: Key{Char: ' '}, Cmd: cmd.RowSelect, Description: "Toggle row or commit visual range"},
			Bind{Key: Key{Char: '('}, Cmd: cmd.ResultPrev, Description: "The result of the statement before, after a script"},
			Bind{Key: Key{Char: ')'}, Cmd: cmd.ResultNext, Description: "The result of the statement after, after a script"},
			Bind{Key: Key{Char: 'o'}, Cmd: cmd.AppendNewRow, Description: "Append new row"},
			Bind{Key: Key{Char: 'O'}, Cmd: cmd.DuplicateRow, Description: "Duplicate row"},
			Bind{Key: Key{Char: 'J'}, Cmd: cmd.SortDesc, Description: "Sort descending"},
			Bind{Key: Key{Char: '-'}, Cmd: cmd.SortDesc, Description: "Sort the column of the cursor, descending"},
			Bind{Key: Key{Char: '='}, Cmd: cmd.SortAsc, Description: "Sort the column of the cursor, ascending"},
			Bind{Key: Key{Char: 'R'}, Cmd: cmd.Refresh, Description: "Refresh the current table (the schema too, when it has changed)"},
			Bind{Key: Key{Char: '#'}, Cmd: cmd.ExactCount, Description: "Calculate or cancel exact row count"},
			Bind{Key: Key{Char: 'K'}, Cmd: cmd.SortAsc, Description: "Sort ascending (on a foreign key that has a value: peek at the row it points to)"},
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
			Bind{Key: Key{Char: 'I'}, Cmd: cmd.OpenInspector, Description: "Open the Inspector: every field of the row, with its type, keys and value"},
			Bind{Key: Key{Char: 'A'}, Cmd: cmd.OpenProfile, Description: "Profile the column of the cursor: NULLs, different values, smallest and largest, the most common values and their spread"},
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
			Bind{Key: Key{Code: tcell.KeyCtrlR}, Cmd: cmd.Execute, Description: "Execute query (only the selected text, when there is a selection)"},
			Bind{Key: Key{Code: tcell.KeyF8}, Cmd: cmd.ExecuteStatement, Description: "Execute only the statement under the cursor (or the selection)"},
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
		PlanGroup: {
			Bind{Key: Key{Char: 'P'}, Cmd: cmd.OpenPlan, Description: "Close the plan"},
			Bind{Key: Key{Char: 'j'}, Cmd: cmd.MoveDown, Description: "Next step"},
			Bind{Key: Key{Code: tcell.KeyDown}, Cmd: cmd.MoveDown, Description: "Next step"},
			Bind{Key: Key{Char: 'k'}, Cmd: cmd.MoveUp, Description: "Previous step"},
			Bind{Key: Key{Code: tcell.KeyUp}, Cmd: cmd.MoveUp, Description: "Previous step"},
			Bind{Key: Key{Char: 'g'}, Cmd: cmd.GotoTop, Description: "First step"},
			Bind{Key: Key{Char: 'G'}, Cmd: cmd.GotoBottom, Description: "Last step"},
			Bind{Key: Key{Char: 'c'}, Cmd: cmd.PlanFold, Description: "Fold or open the steps below this one"},
			Bind{Key: Key{Code: tcell.KeyEnter}, Cmd: cmd.PlanFold, Description: "Fold or open the steps below this one"},
			Bind{Key: Key{Char: 'n'}, Cmd: cmd.NextFoundNode, Description: "Next step that needs a look (the slowest, a table scan, a wrong estimate, disk)"},
			Bind{Key: Key{Char: 'N'}, Cmd: cmd.PreviousFoundNode, Description: "Previous step that needs a look"},
			Bind{Key: Key{Char: 'd'}, Cmd: cmd.PlanCompare, Description: "Compare with the previous plan of the same query"},
			Bind{Key: Key{Char: 'y'}, Cmd: cmd.Copy, Description: "Copy the plan as text"},
			Bind{Key: Key{Char: 'Y'}, Cmd: cmd.PlanCopyNode, Description: "Copy the details of the step"},
		},
		DiffGroup: {
			Bind{Key: Key{Char: 'M'}, Cmd: cmd.SnapshotCompare, Description: "Close the comparison"},
			Bind{Key: Key{Char: 'j'}, Cmd: cmd.MoveDown, Description: "Next change (or row)"},
			Bind{Key: Key{Code: tcell.KeyDown}, Cmd: cmd.MoveDown, Description: "Next change (or row)"},
			Bind{Key: Key{Char: 'k'}, Cmd: cmd.MoveUp, Description: "Previous change (or row)"},
			Bind{Key: Key{Code: tcell.KeyUp}, Cmd: cmd.MoveUp, Description: "Previous change (or row)"},
			Bind{Key: Key{Char: 'g'}, Cmd: cmd.GotoTop, Description: "First change"},
			Bind{Key: Key{Char: 'G'}, Cmd: cmd.GotoBottom, Description: "Last change"},
			Bind{Key: Key{Char: 'h'}, Cmd: cmd.ScrollLeft, Description: "Scroll the snapshot left"},
			Bind{Key: Key{Char: 'l'}, Cmd: cmd.ScrollRight, Description: "Scroll the snapshot right"},
			Bind{Key: Key{Code: tcell.KeyTab}, Cmd: cmd.DiffMode, Description: "Switch between the changes and the rows of the snapshot"},
			Bind{Key: Key{Char: '['}, Cmd: cmd.DiffOlder, Description: "Compare with an older snapshot"},
			Bind{Key: Key{Char: ']'}, Cmd: cmd.DiffNewer, Description: "Compare with a newer snapshot"},
			Bind{Key: Key{Char: 'K'}, Cmd: cmd.DiffKey, Description: "Choose the key columns that rows are matched by"},
			Bind{Key: Key{Char: 'r'}, Cmd: cmd.DiffRestore, Description: "Put the snapshot back as the result (the results of the editor only)"},
			Bind{Key: Key{Char: 'x'}, Cmd: cmd.DiffDrop, Description: "Drop this snapshot"},
			Bind{Key: Key{Char: ' '}, Cmd: cmd.DiffPick, Description: "In the key chooser: choose or unchoose the column"},
			Bind{Key: Key{Code: tcell.KeyEnter}, Cmd: cmd.DiffApply, Description: "In the key chooser: compare again by the chosen columns"},
			Bind{Key: Key{Char: 'y'}, Cmd: cmd.Copy, Description: "Copy the changes as text"},
		},
		TxGroup: {
			Bind{Key: Key{Code: tcell.KeyF6}, Cmd: cmd.OpenTransaction, Description: "Close the transaction panel"},
			Bind{Key: Key{Char: 'b'}, Cmd: cmd.TxBegin, Description: "Begin a transaction on a connection of its own"},
			Bind{Key: Key{Char: 'c'}, Cmd: cmd.TxCommit, Description: "Commit (press twice: the first press asks)"},
			Bind{Key: Key{Char: 'r'}, Cmd: cmd.TxRollback, Description: "Roll back (press twice: the first press asks)"},
			Bind{Key: Key{Char: 'j'}, Cmd: cmd.MoveDown, Description: "Next statement of the log"},
			Bind{Key: Key{Code: tcell.KeyDown}, Cmd: cmd.MoveDown, Description: "Next statement of the log"},
			Bind{Key: Key{Char: 'k'}, Cmd: cmd.MoveUp, Description: "Previous statement of the log"},
			Bind{Key: Key{Code: tcell.KeyUp}, Cmd: cmd.MoveUp, Description: "Previous statement of the log"},
			Bind{Key: Key{Char: 'g'}, Cmd: cmd.GotoTop, Description: "First statement"},
			Bind{Key: Key{Char: 'G'}, Cmd: cmd.GotoBottom, Description: "Last statement"},
			Bind{Key: Key{Char: 'y'}, Cmd: cmd.Copy, Description: "Copy the log as text"},
		},
		ObjectsGroup: {
			Bind{Key: Key{Code: tcell.KeyF3}, Cmd: cmd.OpenObjects, Description: "Close the object palette"},
			Bind{Key: Key{Code: tcell.KeyEnter}, Cmd: cmd.ObjectOpen, Description: "Open the table (a view opens as a SELECT in the editor)"},
			Bind{Key: Key{Code: tcell.KeyCtrlL}, Cmd: cmd.ObjectQuery, Description: "Open it as a SELECT in the editor"},
			Bind{Key: Key{Code: tcell.KeyCtrlF}, Cmd: cmd.ObjectPin, Description: "Make it a favorite, or not"},
			Bind{Key: Key{Code: tcell.KeyCtrlX}, Cmd: cmd.ObjectForget, Description: "Forget what is kept of it (how often it was opened, the favorite)"},
			Bind{Key: Key{Code: tcell.KeyDown}, Cmd: cmd.MoveDown, Description: "Next"},
			Bind{Key: Key{Code: tcell.KeyCtrlN}, Cmd: cmd.MoveDown, Description: "Next"},
			Bind{Key: Key{Code: tcell.KeyTab}, Cmd: cmd.MoveDown, Description: "Next"},
			Bind{Key: Key{Code: tcell.KeyUp}, Cmd: cmd.MoveUp, Description: "Previous"},
			Bind{Key: Key{Code: tcell.KeyCtrlP}, Cmd: cmd.MoveUp, Description: "Previous"},
			Bind{Key: Key{Code: tcell.KeyBacktab}, Cmd: cmd.MoveUp, Description: "Previous"},
			Bind{Key: Key{Code: tcell.KeyPgDn}, Cmd: cmd.PageNext, Description: "A page down"},
			Bind{Key: Key{Code: tcell.KeyPgUp}, Cmd: cmd.PagePrev, Description: "A page up"},
		},
		GuardGroup: {
			Bind{Key: Key{Char: 'y'}, Cmd: cmd.GuardRun, Description: "Run it (when the name of the connection has to be typed: Enter, once it is typed)"},
			Bind{Key: Key{Code: tcell.KeyEscape}, Cmd: cmd.GuardCancel, Description: "Do not run it"},
			Bind{Key: Key{Char: 'n'}, Cmd: cmd.GuardCancel, Description: "Do not run it"},
		},
		ProfileGroup: {
			Bind{Key: Key{Code: tcell.KeyEscape}, Cmd: cmd.ProfileClose, Description: "Close the profile (and stop what it is asking the database)"},
			Bind{Key: Key{Char: 'q'}, Cmd: cmd.ProfileClose, Description: "Close the profile"},
			Bind{Key: Key{Char: 'A'}, Cmd: cmd.ProfileClose, Description: "Close the profile"},
			Bind{Key: Key{Char: 't'}, Cmd: cmd.ProfileAskTable, Description: "Ask the database for the whole table: rows, not NULL, different, smallest, largest"},
			Bind{Key: Key{Char: 'j'}, Cmd: cmd.MoveDown, Description: "Scroll down"},
			Bind{Key: Key{Code: tcell.KeyDown}, Cmd: cmd.MoveDown, Description: "Scroll down"},
			Bind{Key: Key{Char: 'k'}, Cmd: cmd.MoveUp, Description: "Scroll up"},
			Bind{Key: Key{Code: tcell.KeyUp}, Cmd: cmd.MoveUp, Description: "Scroll up"},
			Bind{Key: Key{Char: 'g'}, Cmd: cmd.GotoTop, Description: "Top"},
			Bind{Key: Key{Char: 'G'}, Cmd: cmd.GotoBottom, Description: "Bottom"},
		},
		YankGroup: {
			Bind{Key: Key{Char: 'w'}, Cmd: cmd.YankCell, Description: "Copy the value of the cell"},
			Bind{Key: Key{Char: 'y'}, Cmd: cmd.YankRows, Description: "Copy the row (the marked or selected rows) as text, tab separated"},
			Bind{Key: Key{Char: 's'}, Cmd: cmd.YankSQL, Description: "Copy the row (the marked or selected rows) as SQL INSERT"},
			Bind{Key: Key{Char: 'm'}, Cmd: cmd.YankMarkdown, Description: "Copy the row (the marked or selected rows) as Markdown"},
			Bind{Key: Key{Char: 'j'}, Cmd: cmd.YankJSON, Description: "Copy the row (the marked or selected rows) as JSON"},
			Bind{Key: Key{Char: 'c'}, Cmd: cmd.YankCSV, Description: "Copy the row (the marked or selected rows) as CSV"},
			Bind{Key: Key{Code: tcell.KeyEnter}, Cmd: cmd.YankChoose, Description: "Choose a format from a menu"},
			Bind{Key: Key{Code: tcell.KeyEscape}, Cmd: cmd.YankCancel, Description: "Cancel the copy"},
		},
		PeekGroup: {
			Bind{Key: Key{Code: tcell.KeyEnter}, Cmd: cmd.PeekGo, Description: "Go to the row: open the table filtered to it"},
			Bind{Key: Key{Code: tcell.KeyEscape}, Cmd: cmd.PeekClose, Description: "Close the peek"},
			Bind{Key: Key{Char: 'K'}, Cmd: cmd.PeekClose, Description: "Close the peek"},
			Bind{Key: Key{Char: 'q'}, Cmd: cmd.PeekClose, Description: "Close the peek"},
			Bind{Key: Key{Char: 'j'}, Cmd: cmd.MoveDown, Description: "Scroll down"},
			Bind{Key: Key{Code: tcell.KeyDown}, Cmd: cmd.MoveDown, Description: "Scroll down"},
			Bind{Key: Key{Char: 'k'}, Cmd: cmd.MoveUp, Description: "Scroll up"},
			Bind{Key: Key{Code: tcell.KeyUp}, Cmd: cmd.MoveUp, Description: "Scroll up"},
			Bind{Key: Key{Char: 'g'}, Cmd: cmd.GotoTop, Description: "First field"},
			Bind{Key: Key{Char: 'G'}, Cmd: cmd.GotoBottom, Description: "Last field"},
		},
		ParamsGroup: {
			Bind{Key: Key{Code: tcell.KeyEnter, Mod: tcell.ModAlt}, Cmd: cmd.ParamRun, Description: "Run the query with these values (Alt-Enter; Ctrl-Enter always does)"},
			Bind{Key: Key{Code: tcell.KeyCtrlJ}, Cmd: cmd.ParamRun, Description: "Run the query with these values (Ctrl-Enter, in terminals that send it as Ctrl-J)"},
			Bind{Key: Key{Code: tcell.KeyF5}, Cmd: cmd.ParamRun, Description: "Run the query with these values"},
			Bind{Key: Key{Code: tcell.KeyCtrlR}, Cmd: cmd.ParamRun, Description: "Run the query with these values"},
			Bind{Key: Key{Code: tcell.KeyTab}, Cmd: cmd.ParamNext, Description: "Next value"},
			Bind{Key: Key{Code: tcell.KeyDown}, Cmd: cmd.ParamNext, Description: "Next value"},
			Bind{Key: Key{Code: tcell.KeyBacktab}, Cmd: cmd.ParamPrev, Description: "Previous value"},
			Bind{Key: Key{Code: tcell.KeyUp}, Cmd: cmd.ParamPrev, Description: "Previous value"},
			Bind{Key: Key{Code: tcell.KeyCtrlY}, Cmd: cmd.ParamKind, Description: "Next type of the value: auto, text, integer, float, decimal, boolean, timestamp, json, NULL"},
			Bind{Key: Key{Code: tcell.KeyCtrlN}, Cmd: cmd.ParamNull, Description: "Make the value NULL, or give back its type"},
		},
		InspectorGroup: {
			Bind{Key: Key{Char: 'I'}, Cmd: cmd.OpenInspector, Description: "Close the Inspector"},
			Bind{Key: Key{Char: 'j'}, Cmd: cmd.MoveDown, Description: "Next field (or line of the value)"},
			Bind{Key: Key{Code: tcell.KeyDown}, Cmd: cmd.MoveDown, Description: "Next field (or line of the value)"},
			Bind{Key: Key{Char: 'k'}, Cmd: cmd.MoveUp, Description: "Previous field (or line of the value)"},
			Bind{Key: Key{Code: tcell.KeyUp}, Cmd: cmd.MoveUp, Description: "Previous field (or line of the value)"},
			Bind{Key: Key{Char: 'g'}, Cmd: cmd.GotoTop, Description: "First field (or line)"},
			Bind{Key: Key{Char: 'G'}, Cmd: cmd.GotoBottom, Description: "Last field (or line)"},
			Bind{Key: Key{Char: ']'}, Cmd: cmd.InspectorNextRow, Description: "Next row, without closing the Inspector"},
			Bind{Key: Key{Char: '['}, Cmd: cmd.InspectorPrevRow, Description: "Previous row, without closing the Inspector"},
			Bind{Key: Key{Code: tcell.KeyTab}, Cmd: cmd.InspectorSwitchPane, Description: "Switch between the fields and the value"},
			Bind{Key: Key{Char: '/'}, Cmd: cmd.Search, Description: "Filter the fields by name (fields), search the value (value)"},
			Bind{Key: Key{Char: 'n'}, Cmd: cmd.NextFoundNode, Description: "Next match in the value"},
			Bind{Key: Key{Char: 'N'}, Cmd: cmd.PreviousFoundNode, Description: "Previous match in the value"},
			Bind{Key: Key{Char: 'r'}, Cmd: cmd.InspectorToggleRaw, Description: "Show the value raw or formatted"},
			Bind{Key: Key{Char: 't'}, Cmd: cmd.InspectorToggleTree, Description: "Show a JSON value as a tree"},
			Bind{Key: Key{Char: 'c'}, Cmd: cmd.InspectorFold, Description: "Fold or open the long arrays of the tree"},
			Bind{Key: Key{Char: 'w'}, Cmd: cmd.ToggleJSONViewerWrap, Description: "Toggle word wrap"},
			Bind{Key: Key{Char: 'y'}, Cmd: cmd.Copy, Description: "Copy the raw value"},
			Bind{Key: Key{Char: 'Y'}, Cmd: cmd.InspectorCopyDisplay, Description: "Copy the value as it is shown"},
			Bind{Key: Key{Char: 'S'}, Cmd: cmd.InspectorCopySQL, Description: "Copy the value as a SQL literal"},
			Bind{Key: Key{Char: 'p'}, Cmd: cmd.InspectorCopyPath, Description: "Copy the JSON path of the line of the tree"},
			Bind{Key: Key{Char: 'P'}, Cmd: cmd.InspectorCopyPostgresPath, Description: "Copy the JSON path as a PostgreSQL #>> path"},
			Bind{Key: Key{Code: tcell.KeyEnter}, Cmd: cmd.ForeignKeyJump, Description: "Foreign Key Jump from the field"},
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
