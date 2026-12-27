package components

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/coltype"
	"github.com/jorgerojas26/lazysql/internal/writeguard"
	"github.com/jorgerojas26/lazysql/models"
)

type ResultsTableState struct {
	listOfDBChanges *[]models.DBDMLChange
	error           string
	currentSort     string
	// yankPending says that y was pressed and the key that says what to copy is
	// awaited (see results_yank.go).
	yankPending bool
	// copyMenu is the menu of formats while it is open (see row_copy.go).
	copyMenu *tview.List
	// selectionQuiet says that the table does not have the focus, so the cell of
	// the cursor is drawn quietly (see cell_style.go).
	selectionQuiet bool
	// restyle is how the rows are to be drawn after the last change of focus, and
	// which of them already are (see results_restyle.go).
	restyle restylePlan
	// sortedColumn and sortedDirection are the column and the direction the rows
	// were last sorted by, as the person chose them (currentSort is the SQL).
	sortedColumn, sortedDirection string
	databaseName                  string
	tableName                     string
	primaryKeyColumnNames         []string
	columns                       [][]string
	constraints                   [][]string
	foreignKeys                   [][]string
	indexes                       [][]string
	records                       [][]string
	columnInfo                    []coltype.Column
	// resultSerial changes whenever the rows that are shown are replaced (a
	// new result, a sort, a refresh). A view that was made from the rows
	// before it changed is out of date.
	resultSerial              uint64
	foreignKeyColumns         map[string]bool
	foreignKeyJumpTargets     map[string]foreignKeyJumpTarget
	fkRawCellValues           map[string]string
	queryStatus               string
	lastEditorQuery           string
	lastEditorDatabase        string
	lastEditorQueryReplaySafe bool
	// schema is the columns of the table as the rows have them, and as they
	// were cached, and what differs (see schema_drift.go).
	schema schemaWatch
	// resultPartial says that the rows of the editor result are not all the
	// query gave: the row limit cut them or the query failed part of the way.
	resultPartial bool
	// shownSnapshot is when the snapshot that was put back as the result was
	// kept; it is zero while the result is the one the database gave.
	shownSnapshot         time.Time
	editorResultAvailable bool
	// script are the results of a script, one for each statement.
	script *scriptResults
	// openPlanWhenReady says that the query of this tab is an EXPLAIN that the
	// key E asked for: the tree of its plan opens when it has run.
	openPlanWhenReady bool
	markedRows        map[int]bool
	rangeAnchor       int
	rangeEnd          int
	rangeCells        map[int][]rowCellPresentation
	// rangeFrom and rangeTo are the rows rangeCells has: the rows of the range as
	// it was last drawn (see previewRowRange).
	rangeFrom, rangeTo     int
	isEditing              bool
	isFiltering            bool
	isLoading              bool
	showSidebar            bool
	sidebarStale           bool // the selection moved since the sidebar was built
	loadingCancel          context.CancelFunc
	loadingMu              sync.Mutex
	loadGeneration         uint64
	metadataStates         map[MetadataKind]MetadataState
	metadataErrors         map[MetadataKind]error
	metadataMu             sync.RWMutex
	referencingTables      [][]string
	referencingTablesError error

	// Cells selected sideways in one row (v), and the text last searched for.
	colRangeActive bool
	colRangeAnchor int
	colRangeRow    int
	colRangeCells  map[int]rowCellPresentation
	searchQuery    string
	// searchFull holds every row while the results are narrowed by a search.
	searchFull [][]string
	// searchGeneration numbers the changes of the search, so only the last of
	// a quick series of keys is applied.
	searchGeneration int
}

// rowCellPresentation retains the full rendering state that SetBackgroundColor
// changes, including transparency (normal table cells inherit the table color).
type rowCellPresentation struct {
	style       tcell.Style
	background  tcell.Color
	transparent bool
}

type ResultsTable struct {
	*tview.Table
	// txw is the transaction workspace of an editor tab, made when it is first
	// wanted (see tx_table.go).
	txw atomic.Pointer[txWorkspace]
	// The view of the results is shifted by characters (see xscroll.go).
	scrollX      int
	lastSelected int
	firstColumn  int
	spans        []columnSpan
	view         visibleRect
	surface      tableSurface
	bordered     bool
	// cutChars is how many characters of the first column drawn are cut off.
	cutChars int
	// lastElapsed is how long the last query of the editor took (see elapsed.go).
	lastElapsed time.Duration
	// sizer holds the widths of the columns of the rows that are shown (see
	// column_sizing.go). sizerStale says that the next rows are a new result,
	// whose widths are worked out again; sizerKeep, that the rows that are set
	// next are the same ones (sorted), so the widths stay.
	sizer                  *columnSizer
	sizerStale, sizerKeep  bool
	state                  *ResultsTableState
	Page                   *tview.Pages
	Wrapper                *tview.Flex
	Menu                   *ResultsTableMenu
	Filter                 *ResultsTableFilter
	Error                  *tview.Modal
	jsonViewer             *JSONViewer
	previewViewer          *PreviewViewer
	Pagination             *Pagination
	Editor                 *SQLEditor
	EditorPages            *tview.Pages
	ResultsInfo            *tview.TextView
	Tree                   *Tree
	Sidebar                *Sidebar
	SidebarContainer       *tview.Flex
	DBDriver               drivers.Driver
	Home                   *Home
	connectionIdentifier   string
	ConnectionURL          string
	ReadOnly               bool
	metadataCache          *metadataCache
	metadataCacheMu        sync.Mutex
	schemaLoader           *schemaLoader
	schemaLoaderMu         sync.Mutex
	editorSchemaMu         sync.RWMutex
	editorSchemaDatabase   string
	editorSchemaGeneration uint64
	editorSchemaTables     map[string]editorSchemaTable
	// Metadata consumers survive load generations but not table identity changes.
	metadataIdentityMu         sync.RWMutex
	metadataIdentityGeneration uint64
	// Structural metadata has its own identity-scoped lifetime. Records and
	// surface refreshes must not cancel it, while an identity transition does.
	metadataContext           context.Context
	metadataContextCancel     context.CancelFunc
	metadataContextGeneration uint64
	// Serialize identity transitions with metadata mutations after validation.
	metadataApplyMu sync.Mutex
	countMu         sync.Mutex
	countCancel     context.CancelFunc
	countGeneration uint64
	countKey        rowCountKey
	countKeySet     bool
	countAttempted  bool
	countManual     bool
	queryMu         sync.Mutex
	activeQuery     *editorQueryRun
	exportMu        sync.Mutex
	activeExport    *csvExportRun
	columnView      *visibleColumnContent
	// searchHost holds the results of the SQL editor tab; the search bar of
	// "/" is added to it.
	searchHost *tview.Flex
}

func NewResultsTable(listOfDBChanges *[]models.DBDMLChange, tree *Tree, dbdriver drivers.Driver, home *Home, connectionIdentifier string, connectionURL string, readOnly bool) *ResultsTable {
	state := &ResultsTableState{
		records:               [][]string{},
		columns:               [][]string{},
		constraints:           [][]string{},
		foreignKeys:           [][]string{},
		indexes:               [][]string{},
		foreignKeyColumns:     map[string]bool{},
		foreignKeyJumpTargets: map[string]foreignKeyJumpTarget{},
		fkRawCellValues:       map[string]string{},
		markedRows:            map[int]bool{},
		metadataStates:        newMetadataStates(),
		metadataErrors:        map[MetadataKind]error{},
		isEditing:             false,
		isLoading:             false,
		listOfDBChanges:       listOfDBChanges,
		showSidebar:           false,
	}

	wrapper := tview.NewFlex()
	wrapper.SetDirection(tview.FlexColumnCSS)

	errorModal := tview.NewModal()
	errorModal.AddButtons([]string{"Ok"})
	errorModal.SetText("An error occurred")
	errorModal.SetBackgroundColor(app.Styles.ErrorColor)
	// Light text is hard to read on a red or pink background.
	errorModal.SetTextColor(app.ContrastTextColor(app.Styles.ErrorColor))
	errorModal.SetButtonStyle(tcell.StyleDefault.Foreground(app.Styles.PrimaryTextColor).Background(app.Styles.PrimitiveBackgroundColor))
	errorModal.SetFocus(0)

	pages := tview.NewPages()
	pages.AddPage(pageNameTable, wrapper, true, true)
	pages.AddPage(pageNameTableError, errorModal, true, false)

	pagination := NewPagination()

	sidebar := NewSidebar(dbdriver.GetProvider(), readOnly)

	table := &ResultsTable{
		Table:      tview.NewTable(),
		state:      state,
		Page:       pages,
		Wrapper:    wrapper,
		Error:      errorModal,
		Pagination: pagination,
		Editor:     nil,
		Tree:       tree,
		DBDriver:   dbdriver,
		Home:       home,
		Sidebar:    sidebar,
		// SidebarContainer is only used when AppConfig.SidebarOverlay is false.
		SidebarContainer:     tview.NewFlex(),
		connectionIdentifier: connectionIdentifier,
		ConnectionURL:        connectionURL,
		ReadOnly:             readOnly,
		metadataCache:        metadataCacheForHome(home),
	}

	table.initColumnVisibility()
	table.jsonViewer = NewJSONViewer(pages)
	table.previewViewer = NewPreviewViewer(pages)

	// When AppConfig.SidebarOverlay is true, the sidebar is added as a page to the table.Page.
	// When AppConfig.SidebarOverlay is false, the sidebar is added to the table.SidebarContainer.
	table.Page.AddPage(pageNameSidebar, table.Sidebar, false, false)

	table.SetSelectable(true, true)
	// No lines between the cells: with them a row takes two rows of the screen
	// and every column two more columns. The columns are told apart by the gap
	// between them, and the selected cell by its color.
	table.SetBorders(false)
	table.SetDrawFunc(table.shiftView)
	table.SetFixed(1, 0)
	table.SetInputCapture(table.tableInputCapture)
	table.SetSelectedStyle(tcell.StyleDefault.Background(app.Styles.SecondaryTextColor).Foreground(tview.Styles.ContrastSecondaryTextColor))

	table.SetSelectionChangedFunc(func(row, column int) {
		table.previewRowRange(row)
		table.previewColumnRange(row, column)
		if table.GetShowSidebar() {
			// The sidebar is built for the frame, not for every move: a spin of
			// the wheel moves the selection many times before a frame is drawn,
			// and a field is made for every column each time. It is built on
			// the UI goroutine, in Draw, which comes before the sidebar is
			// drawn, so it is in step with the selection.
			table.state.sidebarStale = true
		}
	})

	go table.subscribeToTreeChanges()
	go table.subscribeToSidebarChanges()

	return table
}

func (table *ResultsTable) WithFilter() *ResultsTable {
	menu := NewResultsTableMenu()
	filter := NewResultsFilter()
	filter.accept = func(where string) bool {
		err := writeguard.CheckFilter(table.dialect(), where)
		if err != nil {
			table.SetError("Filter refused: "+err.Error(), nil)
		}
		return err == nil
	}

	table.Menu = menu
	table.Filter = filter

	if App.Config().SidebarOverlay {
		table.Wrapper.AddItem(menu, 3, 0, false)
		table.Wrapper.AddItem(filter, 3, 0, false)
		table.Wrapper.AddItem(table, 0, 1, true)
		table.Wrapper.AddItem(table.Pagination, 3, 0, false)
	} else {
		tableContainer := tview.NewFlex().SetDirection(tview.FlexColumnCSS)
		tableContainer.AddItem(menu, 3, 0, false)
		tableContainer.AddItem(filter, 3, 0, false)
		tableContainer.AddItem(table, 0, 1, true)
		tableContainer.AddItem(table.Pagination, 3, 0, false)
		tableContainer.SetBorder(true)
		tableContainer.SetBorderColor(quietBorder(app.Styles.BorderColor, false))

		if table.ReadOnly {
			tableContainer.SetTitle(" [READ-ONLY] ")
			tableContainer.SetTitleColor(app.Styles.ReadOnlyColor)
		}

		table.SidebarContainer.AddItem(tableContainer, 0, 4, true)

		table.Wrapper.AddItem(table.SidebarContainer, 0, 1, true)
	}

	go table.subscribeToFilterChanges()

	return table
}

func (table *ResultsTable) WithEditor() *ResultsTable {
	editor := NewSQLEditor(table.ConnectionURL)
	editor.SetDialect(table.dialect())
	editorPages := tview.NewPages()

	editor.SetFocusFunc(func() {
		table.SetIsEditing(true)
	})

	editor.SetBlurFunc(func() {
		table.SetIsEditing(false)
	})

	table.Editor = editor
	editor.SetQueryCancelFunc(table.CancelActiveQuery)
	editor.SetColumnCompletionLoader(table.requestEditorColumns)
	editor.SetOnLeave(table.leaveEditor)
	editor.SetOnEffect(table.carryOutEditorEffect)

	table.Wrapper.Clear()

	table.Wrapper.AddItem(editor, 14, 0, true)
	table.SetBorder(true)
	table.bordered = true
	table.SetElapsed(0)
	table.SetTitleAlign(tview.AlignLeft)

	tableWrapper := tview.NewFlex().SetDirection(tview.FlexColumnCSS)
	tableWrapper.AddItem(table, 0, 1, false)
	tableWrapper.AddItem(table.Pagination, 3, 0, false)
	table.searchHost = tableWrapper

	resultsInfoWrapper := tview.NewFlex().SetDirection(tview.FlexColumnCSS)
	resultsInfoText := tview.NewTextView()
	resultsInfoText.SetBorder(true)
	resultsInfoText.SetBorderColor(app.Styles.PrimaryTextColor)
	resultsInfoText.SetTextColor(app.Styles.PrimaryTextColor)
	resultsInfoWrapper.AddItem(resultsInfoText, 3, 0, false)

	editorPages.AddPage(pageNameTableEditorTable, tableWrapper, true, false)
	editorPages.AddPage(pageNameTableEditorResultsInfo, resultsInfoWrapper, true, true)

	table.EditorPages = editorPages
	table.ResultsInfo = resultsInfoText

	table.Wrapper.AddItem(editorPages, 0, 1, true)

	go table.subscribeToEditorChanges()

	return table
}

func (table *ResultsTable) subscribeToTreeChanges() {
	ch := table.Tree.Subscribe()

	for stateChange := range ch {
		if stateChange.Key == eventTreeSelectedDatabase {
			table.SetDatabaseName(stateChange.Value.(string))
		}
	}
}

func (table *ResultsTable) AddRows(rows [][]string) {
	table.addRowsFrom(rows, 0)
}

// addRowsFrom makes the cells of rows[first:] and puts them in the table at
// the place of their rows; rows[0] is the header. The rows before first are
// not touched, so more rows can be added to a table that is shown.
func (table *ResultsTable) addRowsFrom(rows [][]string, first int) {
	if first == 0 {
		// The cells are made again, in the style they are made in.
		table.forgetRestyle()
	}

	var marked []bool
	if len(rows) > 0 {
		marked = table.foreignKeyMarkedColumns(len(rows[0]))
	}

	// The width of every column is settled before its cells are made, from
	// the rows that are given (and, for the rows that follow, widened).
	table.sizeColumns(rows, first)

	var info []coltype.Column
	if len(rows) > 0 {
		info = columnInfoFor(table.state.columnInfo, rows[0])
	}

	for i := first; i < len(rows); i++ {
		row := rows[i]
		for j, cell := range row {
			// The header is the name of a column, whatever it looks like. A cell of
			// a row is text, NULL, an empty string or DEFAULT (see cell_style.go
			// for how each is drawn and internal/cellmark for what they are).
			face := faceOf(cell, i == 0)
			text, marker := face.value, face.reference != ""
			tableCell := tview.NewTableCell(face.text)
			tableCell.SetTextColor(app.Styles.PrimaryTextColor)

			if marker {
				tableCell.SetReference(face.reference)
				styleCell(tableCell, face.kind, table.state.selectionQuiet)
			}

			tableCell.SetSelectable(i > 0)
			tableCell.SetMaxWidth(table.cellLimit(j))

			// Numbers are drawn to the right, when the driver says that the
			// column is one. The header stays on the left.
			if i > 0 {
				tableCell.SetAlign(alignOf(kindAt(info, j)))
			}

			if i == 0 {
				tableCell.SetAttributes(tcell.AttrBold)
			}

			if i == 0 && table.shouldShowForeignKeyHeaderMarker(j) {
				tableCell.SetStyle(tcell.StyleDefault.Bold(true).Underline(true))
			}

			if i > 0 && j < len(marked) && marked[j] && table.foreignKeyCellMarked(i, j, foreignKeyValueNavigable(text, marker)) {
				tableCell.SetStyle(tcell.StyleDefault.Underline(true))
			}

			table.SetCell(i, j, tableCell)
		}
	}
}

func (table *ResultsTable) UpdateRows(rows [][]string) {
	table.state.fkRawCellValues = map[string]string{}
	table.clearRowMarks()
	table.scrollX = 0
	table.Clear()
	table.AddRows(rows)
	table.refreshColumnVisibility()
	App.ForceDraw()
	table.Select(1, 0)
}

func (table *ResultsTable) UpdateRowsColor(headerColor tcell.Color, rowColor tcell.Color) {
	columns := table.GetColumnCount()
	count := table.GetRowCount()

	plan := &table.state.restyle
	seen := plan.seen

	if cap(seen) < count {
		seen = make([]uint32, count)
	} else {
		seen = seen[:count]
	}

	*plan = restylePlan{
		header: headerColor,
		row:    rowColor,
		quiet:  table.state.selectionQuiet,
		marked: table.foreignKeyMarkedColumns(columns),
		epoch:  plan.epoch + 1,
		rows:   count,
		serial: table.state.resultSerial,
		seen:   seen,
		valid:  true,
	}

	// The header is always shown; the rows are put in their style where they can
	// be seen now, and the others when they come into view (see results_restyle.go).
	if count > 0 {
		table.restyleRow(0, plan)
	}

	table.restyleWanted(func(row int) {
		if plan.seen[row] != plan.epoch {
			table.restyleRow(row, plan)
			plan.seen[row] = plan.epoch
		}
	})
}

func (table *ResultsTable) RemoveHighlightTable() {
	table.SetBorderColor(quietBorder(app.Styles.InverseTextColor, false))
	table.SetBordersColor(app.Styles.InverseTextColor)
	table.SetTitleColor(app.Styles.InverseTextColor)
	// The data stays readable and the selection stays visible, only quieter:
	// a table that does not have focus must not compete with the one that has.
	table.state.selectionQuiet = true
	table.SetSelectedStyle(tableSelectedStyle(true))
	table.UpdateRowsColor(app.Styles.ActiveBorderColor, tview.Styles.PrimaryTextColor)
}

func (table *ResultsTable) RemoveHighlightAll() {
	table.RemoveHighlightTable()
	if table.Menu != nil {
		table.Menu.SetBlur()
	}
	if table.Filter != nil {
		table.Filter.RemoveHighlight()
	}
}

func (table *ResultsTable) HighlightTable() {
	table.SetBorderColor(quietBorder(app.Styles.ActiveBorderColor, true))
	table.SetBordersColor(app.Styles.PrimaryTextColor)
	table.SetTitleColor(app.Styles.ActiveBorderColor)
	table.state.selectionQuiet = false
	table.SetSelectedStyle(tableSelectedStyle(false))
	table.UpdateRowsColor(app.Styles.ActiveBorderColor, tview.Styles.PrimaryTextColor)
}

func (table *ResultsTable) HighlightAll() {
	table.HighlightTable()
	if table.Menu != nil {
		table.Menu.SetFocus()
	}
	if table.Filter != nil {
		table.Filter.Highlight()
	}
}

// Getters

// Setters

// scrollRows moves the selected row by delta rows, staying on the rows of
// data. The view follows the selection.
func (table *ResultsTable) scrollRows(delta int) {
	last := table.GetRowCount() - 1
	if last < 1 {
		return
	}

	row, column := table.GetSelection()
	table.Select(min(max(row+delta, 1), last), column)
}

func (table *ResultsTable) GetItalicStyle() tcell.Style {
	return tcell.StyleDefault.Foreground(tview.Styles.InverseTextColor).Italic(true)
}

func (table *ResultsTable) GetPrimitive() tview.Primitive {
	return table.Page
}
