package commands

type Command uint8

const (
	Noop Command = iota

	// Views
	SwitchToEditorView
	SwitchToConnectionsView
	HelpPopup
	CheckForUpdates
	ThemePicker
	ToggleQueryHistory
	ToggleTree
	WidenTree
	NarrowTree

	// Movement: Basic
	MoveUp
	MoveDown
	MoveLeft
	MoveRight
	// Movement: Jumps
	GotoNext
	GotoPrev
	GotoStart
	GotoEnd
	GotoTop
	GotoBottom

	// Movement: Page
	PageNext
	PagePrev

	// Menu:
	RecordsMenu
	ColumnsMenu
	ConstraintsMenu
	ForeignKeysMenu
	IndexesMenu

	// Tabs
	TabNext
	TabPrev
	TabFirst
	TabLast
	TabClose

	// Operations
	Refresh
	ExactCount
	UnfocusEditor
	Copy
	CopyRowsAs
	RowSelect
	RowRange
	Edit
	CommitEdit
	DiscardEdit
	Save
	Delete
	Search
	CancelQuery
	SearchGlobal
	Quit
	Execute
	OpenInExternalEditor
	OpenCellInExternalEditor
	AppendNewRow
	DuplicateRow
	SortAsc
	SortDesc
	UnfocusTreeFilter
	CommitTreeFilter
	NextFoundNode
	PreviousFoundNode
	TreeCollapseAll
	ExpandAll
	SetValue
	FocusSidebar
	UnfocusSidebar
	ToggleSidebar
	ShowRowJSONViewer
	ShowCellJSONViewer
	ReverseForeignKeyJump
	ToggleJSONViewerWrap

	// Connection
	NewConnection
	Connect
	TestConnection
	EditConnection
	DeleteConnection

	// Export
	ExportCSV

	// Foreign keys
	ForeignKeyJump

	ColumnVisibility

	// Panes
	FocusEditor
	FocusResults
	ExpandNode
	CollapseNode
	ColumnRange
	UpdateQuery
	DeleteQuery
	Analyze
	PreviewData
	ShowCreateTable
	ZoomPane
	ScrollLeft
	ScrollRight
	DuplicateTab

	// Inspector
	OpenInspector
	InspectorNextRow
	InspectorPrevRow
	InspectorSwitchPane
	InspectorToggleRaw
	InspectorToggleTree
	InspectorFold
	InspectorCopyDisplay
	InspectorCopySQL
	InspectorCopyPath
	InspectorCopyPostgresPath

	// Jump Trail: back to where a Foreign Key Jump was made from, and forward again.
	JumpBack
	JumpForward

	// Plan: the plan of a query as a tree.
	OpenPlan
	PlanFold
	PlanCompare
	PlanCopyNode
	ParamNext
	ParamPrev
	ParamKind
	ParamNull
	ParamRun
	SnapshotTake
	SnapshotCompare
	DiffKey
	DiffMode
	DiffOlder
	DiffNewer
	DiffRestore
	DiffDrop
	DiffPick
	DiffApply

	// Transaction workspace: one open transaction of an editor tab, on a
	// connection of its own.
	OpenTransaction
	TxBegin
	TxCommit
	TxRollback

	// Object palette: tables and views by name, with the recent and favorite ones first.
	OpenObjects
	ObjectOpen
	ObjectQuery
	ObjectPin
	ObjectForget

	// Write guard: the question asked before a statement that changes something.
	GuardRun
	GuardCancel

	// Foreign key peek: the row that a foreign key points to, in a small window.
	PeekGo
	PeekClose

	// Column profile: what a column of the result holds.
	OpenProfile
	ProfileClose
	ProfileAskTable

	// NewEditor opens a new SQL editor tab with a buffer of its own.
	NewEditor

	// The second key of a yank (y): the cell value, the rows as text, or the picker.
	YankCell
	YankRows
	YankChoose
	YankCancel

	// The formats a yank copies at once: y s, y m, y j, y c.
	YankSQL
	YankMarkdown
	YankJSON
	YankCSV

	// ExecuteStatement runs one statement of the editor.
	ExecuteStatement

	// ResultPrev and ResultNext go through the results of a script.
	ResultPrev
	ResultNext
)

func (c Command) String() string {
	switch c {
	case Noop:
		return "Noop"
	// Views
	case SwitchToEditorView:
		return "SwitchToEditorView"
	case SwitchToConnectionsView:
		return "SwitchToConnectionsView"
	case HelpPopup:
		return "HelpPopup"
	case CheckForUpdates:
		return "CheckForUpdates"
	case ThemePicker:
		return "ThemePicker"
	case ToggleQueryHistory:
		return "ToggleQueryHistory"
	case ToggleTree:
		return "ToggleLeftWrapper"
	case WidenTree:
		return "WidenTree"
	case NarrowTree:
		return "NarrowTree"

	// Movement: Basic
	case MoveUp:
		return "MoveUp"
	case MoveDown:
		return "MoveDown"
	case MoveLeft:
		return "MoveLeft"
	case MoveRight:
		return "MoveRight"
	// Movement: Jumps
	case GotoNext:
		return "GotoNext"
	case GotoPrev:
		return "GotoPrev"
	case GotoStart:
		return "GotoStart"
	case GotoEnd:
		return "GotoEnd"
	case GotoTop:
		return "GotoTop"
	case GotoBottom:
		return "GotoBottom"

	// Movement: Page
	case PageNext:
		return "PageNext"
	case PagePrev:
		return "PagePrev"

	// Tabs
	case TabNext:
		return "TabNext"
	case TabPrev:
		return "TabPrev"
	case TabFirst:
		return "TabFirst"
	case TabLast:
		return "TabLast"
	case TabClose:
		return "TabClose"

	// Operations
	case Copy:
		return "Copy"
	case RowSelect:
		return "RowSelect"
	case RowRange:
		return "RowRange"
	case CopyRowsAs:
		return "CopyRowsAs"
	case Edit:
		return "Edit"
	case Save:
		return "Save"
	case Delete:
		return "Delete"
	case Search:
		return "Search"
	case CancelQuery:
		return "CancelQuery"
	case SearchGlobal:
		return "SearchGlobal"
	case Quit:
		return "Quit"
	case ResultPrev:
		return "ResultPrev"
	case ResultNext:
		return "ResultNext"
	case ExecuteStatement:
		return "ExecuteStatement"
	case Execute:
		return "Execute"
	case OpenInExternalEditor:
		return "OpenInExternalEditor"
	case OpenCellInExternalEditor:
		return "OpenCellInExternalEditor"
	case AppendNewRow:
		return "AppendNewRow"
	case DuplicateRow:
		return "DuplicateRow"
	case SortAsc:
		return "SortAsc"
	case SortDesc:
		return "SortDesc"
	case NewConnection:
		return "NewConnection"
	case Connect:
		return "Connect"
	case TestConnection:
		return "TestConnection"
	case EditConnection:
		return "EditConnection"
	case DeleteConnection:
		return "DeleteConnection"
	case Refresh:
		return "Refresh"
	case ExactCount:
		return "ExactCount"
	case UnfocusEditor:
		return "UnfocusEditor"
	case RecordsMenu:
		return "RecordsMenu"
	case ColumnsMenu:
		return "ColumnsMenu"
	case ConstraintsMenu:
		return "ConstraintsMenu"
	case ForeignKeysMenu:
		return "ForeignKeysMenu"
	case IndexesMenu:
		return "IndexesMenu"
	case UnfocusTreeFilter:
		return "UnfocusTreeFilter"
	case CommitTreeFilter:
		return "CommitTreeFilter"
	case NextFoundNode:
		return "NextFoundNode"
	case PreviousFoundNode:
		return "PreviousFoundNode"
	case TreeCollapseAll:
		return "TreeCollapseAll"
	case ExpandAll:
		return "ExpandAll"
	case SetValue:
		return "SetValue"
	case FocusSidebar:
		return "FocusSidebar"
	case ToggleSidebar:
		return "ToggleSidebar"
	case UnfocusSidebar:
		return "UnfocusSidebar"
	case CommitEdit:
		return "CommitEdit"
	case DiscardEdit:
		return "DiscardEdit"
	case ShowRowJSONViewer:
		return "ShowRowJSONViewer"
	case ShowCellJSONViewer:
		return "ShowCellJSONViewer"
	case ReverseForeignKeyJump:
		return "ReverseForeignKeyJump"
	case ToggleJSONViewerWrap:
		return "ToggleJSONViewerWrap"
	case ExportCSV:
		return "ExportCSV"
	case ForeignKeyJump:
		return "ForeignKeyJump"
	case ColumnVisibility:
		return "ColumnVisibility"
	case FocusEditor:
		return "FocusEditor"
	case FocusResults:
		return "FocusResults"
	case ExpandNode:
		return "ExpandNode"
	case CollapseNode:
		return "CollapseNode"
	case ColumnRange:
		return "ColumnRange"
	case UpdateQuery:
		return "UpdateQuery"
	case DeleteQuery:
		return "DeleteQuery"
	case Analyze:
		return "Analyze"
	case PreviewData:
		return "PreviewData"
	case ShowCreateTable:
		return "ShowCreateTable"
	case ZoomPane:
		return "ZoomPane"
	case ScrollLeft:
		return "ScrollLeft"
	case ScrollRight:
		return "ScrollRight"
	case DuplicateTab:
		return "DuplicateTab"
	case OpenInspector:
		return "OpenInspector"
	case InspectorNextRow:
		return "InspectorNextRow"
	case InspectorPrevRow:
		return "InspectorPrevRow"
	case InspectorSwitchPane:
		return "InspectorSwitchPane"
	case InspectorToggleRaw:
		return "InspectorToggleRaw"
	case InspectorToggleTree:
		return "InspectorToggleTree"
	case InspectorFold:
		return "InspectorFold"
	case InspectorCopyDisplay:
		return "InspectorCopyDisplay"
	case InspectorCopySQL:
		return "InspectorCopySQL"
	case InspectorCopyPath:
		return "InspectorCopyPath"
	case InspectorCopyPostgresPath:
		return "InspectorCopyPostgresPath"
	case JumpBack:
		return "JumpBack"
	case JumpForward:
		return "JumpForward"
	case OpenPlan:
		return "OpenPlan"
	case PlanFold:
		return "PlanFold"
	case PlanCompare:
		return "PlanCompare"
	case PlanCopyNode:
		return "PlanCopyNode"
	case ParamNext:
		return "ParamNext"
	case ParamPrev:
		return "ParamPrev"
	case ParamKind:
		return "ParamKind"
	case ParamNull:
		return "ParamNull"
	case ParamRun:
		return "ParamRun"
	case SnapshotTake:
		return "SnapshotTake"
	case SnapshotCompare:
		return "SnapshotCompare"
	case DiffKey:
		return "DiffKey"
	case DiffMode:
		return "DiffMode"
	case DiffOlder:
		return "DiffOlder"
	case DiffNewer:
		return "DiffNewer"
	case DiffRestore:
		return "DiffRestore"
	case DiffDrop:
		return "DiffDrop"
	case DiffPick:
		return "DiffPick"
	case DiffApply:
		return "DiffApply"
	case OpenTransaction:
		return "OpenTransaction"
	case TxBegin:
		return "TxBegin"
	case TxCommit:
		return "TxCommit"
	case TxRollback:
		return "TxRollback"
	case OpenObjects:
		return "OpenObjects"
	case ObjectOpen:
		return "ObjectOpen"
	case ObjectQuery:
		return "ObjectQuery"
	case ObjectPin:
		return "ObjectPin"
	case ObjectForget:
		return "ObjectForget"
	case GuardRun:
		return "GuardRun"
	case GuardCancel:
		return "GuardCancel"
	case PeekGo:
		return "PeekGo"
	case PeekClose:
		return "PeekClose"
	case OpenProfile:
		return "OpenProfile"
	case ProfileClose:
		return "ProfileClose"
	case ProfileAskTable:
		return "ProfileAskTable"
	case NewEditor:
		return "NewEditor"
	case YankCell:
		return "YankCell"
	case YankRows:
		return "YankRows"
	case YankChoose:
		return "YankChoose"
	case YankCancel:
		return "YankCancel"
	case YankSQL:
		return "YankSQL"
	case YankMarkdown:
		return "YankMarkdown"
	case YankJSON:
		return "YankJSON"
	case YankCSV:
		return "YankCSV"
	}

	return "Unknown"
}
