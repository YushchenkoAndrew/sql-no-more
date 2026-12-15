package components

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/google/uuid"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/helpers"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/internal/history"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
	"github.com/jorgerojas26/lazysql/internal/telemetry"
	"github.com/jorgerojas26/lazysql/lib"
	"github.com/jorgerojas26/lazysql/models"
)

type ResultsTableState struct {
	listOfDBChanges           *[]models.DBDMLChange
	error                     string
	currentSort               string
	databaseName              string
	tableName                 string
	primaryKeyColumnNames     []string
	columns                   [][]string
	constraints               [][]string
	foreignKeys               [][]string
	indexes                   [][]string
	records                   [][]string
	foreignKeyColumns         map[string]bool
	foreignKeyJumpTargets     map[string]foreignKeyJumpTarget
	fkRawCellValues           map[string]string
	queryStatus               string
	lastEditorQuery           string
	lastEditorDatabase        string
	lastEditorQueryReplaySafe bool
	editorResultAvailable     bool
	markedRows                map[int]bool
	rangeAnchor               int
	rangeEnd                  int
	rangeCells                map[int][]rowCellPresentation
	isEditing                 bool
	isFiltering               bool
	isLoading                 bool
	showSidebar               bool
	sidebarStale              bool // the selection moved since the sidebar was built
	loadingCancel             context.CancelFunc
	loadingMu                 sync.Mutex
	loadGeneration            uint64
	metadataStates            map[MetadataKind]MetadataState
	metadataErrors            map[MetadataKind]error
	metadataMu                sync.RWMutex
	referencingTables         [][]string
	referencingTablesError    error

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

type foreignKeyJumpTarget struct {
	ReferencedTable  string
	ReferencedColumn string
}

type editorQueryRun struct {
	database              string
	generation            uint64
	cancel                context.CancelFunc
	cancelRequested       bool
	started               time.Time
	firstUsefulResultOnce sync.Once
}

type csvExportRun struct {
	ctx        context.Context
	cancel     context.CancelFunc
	generation uint64
	finalPath  string

	mu           sync.Mutex
	rowsWritten  int
	wasCancelled bool
}

func (run *csvExportRun) setRowsWritten(rows int) {
	run.mu.Lock()
	if rows > run.rowsWritten {
		run.rowsWritten = rows
	}
	run.mu.Unlock()
}

func (run *csvExportRun) rows() int {
	run.mu.Lock()
	defer run.mu.Unlock()
	return run.rowsWritten
}

func (run *csvExportRun) cancelAndGetRows() int {
	run.mu.Lock()
	run.wasCancelled = true
	rows := run.rowsWritten
	run.mu.Unlock()
	return rows
}

func (run *csvExportRun) canceled() bool {
	run.mu.Lock()
	defer run.mu.Unlock()
	return run.wasCancelled
}

type ResultsTable struct {
	*tview.Table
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

// loadEditorSchema publishes visible table names first, then lets the shared
// schema loader progressively enrich autocomplete with columns.
func (table *ResultsTable) loadEditorSchema() {
	ctx := app.App.Context()
	dbName := table.GetDatabaseName()
	if dbName == "" || table.DBDriver == nil {
		return
	}

	loader := table.schemaMetadataLoader()
	tablesMap, err := loader.loadTables(ctx, dbName)
	if err != nil {
		logger.Error("Failed to load tables for editor autocomplete", map[string]any{"error": err.Error()})
		return
	}

	schemas := []string(nil)
	if table.Tree != nil {
		schemas = table.Tree.Schemas
	}
	tableList := loader.visibleTables(dbName, tablesMap, schemas)
	generation := table.setEditorSchemaTables(dbName, tableList)
	allTables := editorTableNames(tableList)

	// This update is intentionally queued before any column work. The editor is
	// useful as soon as the table catalog is available, even for a large schema.
	app.App.QueueUpdateDraw(func() {
		if table.editorSchemaIsCurrent(dbName, generation) && table.Editor != nil {
			table.Editor.SetTables(allTables)
		}
	})

	go loader.preloadEditorColumns(ctx, dbName, tableList, schemaBulkLoadThreshold(), func(schemaTable editorSchemaTable, columnNames []string) {
		table.publishEditorColumns(dbName, generation, schemaTable, columnNames)
	})
}

func (table *ResultsTable) schemaMetadataLoader() *schemaLoader {
	if table.Home != nil && table.Home.schemaLoader != nil {
		return table.Home.schemaLoader
	}
	if table.Tree != nil && table.Tree.schemaLoader != nil {
		return table.Tree.schemaLoader
	}

	table.schemaLoaderMu.Lock()
	defer table.schemaLoaderMu.Unlock()
	if table.schemaLoader == nil {
		table.schemaLoader = newSchemaLoader(table.DBDriver, table.metadataCacheForTable())
	}
	return table.schemaLoader
}

func (table *ResultsTable) setEditorSchemaTables(database string, tables []editorSchemaTable) uint64 {
	table.editorSchemaMu.Lock()
	defer table.editorSchemaMu.Unlock()

	table.editorSchemaGeneration++
	table.editorSchemaDatabase = database
	table.editorSchemaTables = make(map[string]editorSchemaTable, len(tables)*2)
	bareCounts := make(map[string]int, len(tables))
	for _, schemaTable := range tables {
		bareCounts[strings.ToLower(schemaTable.bareName)]++
	}
	for _, schemaTable := range tables {
		table.editorSchemaTables[strings.ToLower(schemaTable.qualifiedName)] = schemaTable
		if bareCounts[strings.ToLower(schemaTable.bareName)] == 1 {
			table.editorSchemaTables[strings.ToLower(schemaTable.bareName)] = schemaTable
		}
	}
	return table.editorSchemaGeneration
}

func (table *ResultsTable) editorSchemaTableForHint(hint string) (editorSchemaTable, string, uint64, bool) {
	table.editorSchemaMu.RLock()
	defer table.editorSchemaMu.RUnlock()

	schemaTable, ok := table.editorSchemaTables[strings.ToLower(strings.TrimSpace(hint))]
	currentDatabase := ""
	if table.state != nil {
		currentDatabase = table.GetDatabaseName()
	}
	if !ok || (currentDatabase != "" && currentDatabase != table.editorSchemaDatabase) {
		return editorSchemaTable{}, "", table.editorSchemaGeneration, false
	}
	return schemaTable, table.editorSchemaDatabase, table.editorSchemaGeneration, true
}

func (table *ResultsTable) editorSchemaIsCurrent(database string, generation uint64) bool {
	table.editorSchemaMu.RLock()
	defer table.editorSchemaMu.RUnlock()
	if table.editorSchemaDatabase != database || table.editorSchemaGeneration != generation {
		return false
	}
	if table.state == nil {
		return true
	}
	currentDatabase := table.GetDatabaseName()
	return currentDatabase == "" || currentDatabase == database
}

func (table *ResultsTable) requestEditorColumns(hint string) {
	schemaTable, database, generation, ok := table.editorSchemaTableForHint(hint)
	if !ok || database == "" || table.DBDriver == nil {
		return
	}

	loader := table.schemaMetadataLoader()
	key, done := loader.requestColumns(app.App.Context(), database, schemaTable.qualifiedName)
	if done == nil {
		status, value, err := loader.cache.result(key)
		if err == nil && status == MetadataReady {
			// The completion callback runs on the editor's UI event loop. Apply
			// a ready cache hit directly rather than queueing onto that same loop.
			table.applyEditorColumns(database, generation, schemaTable, editorColumnNames(value))
		}
		return
	}

	go func() {
		<-done
		status, value, err := loader.cache.result(key)
		if err == nil && status == MetadataReady {
			table.publishEditorColumns(database, generation, schemaTable, editorColumnNames(value))
		}
	}()
}

func (table *ResultsTable) publishEditorColumns(database string, generation uint64, schemaTable editorSchemaTable, columnNames []string) {
	app.App.QueueUpdateDraw(func() {
		table.applyEditorColumns(database, generation, schemaTable, columnNames)
	})
}

func (table *ResultsTable) applyEditorColumns(database string, generation uint64, schemaTable editorSchemaTable, columnNames []string) {
	if !table.editorSchemaIsCurrent(database, generation) || table.Editor == nil {
		return
	}
	table.Editor.SetColumns(schemaTable.qualifiedName, columnNames)
	if schemaTable.qualifiedName == schemaTable.bareName || table.editorBareTableIsUnique(schemaTable) {
		table.Editor.SetColumns(schemaTable.bareName, columnNames)
	}
}

func (table *ResultsTable) editorBareTableIsUnique(schemaTable editorSchemaTable) bool {
	table.editorSchemaMu.RLock()
	defer table.editorSchemaMu.RUnlock()
	mapped, ok := table.editorSchemaTables[strings.ToLower(schemaTable.bareName)]
	return ok && mapped.qualifiedName == schemaTable.qualifiedName
}

func schemaBulkLoadThreshold() int {
	if App == nil || App.Config() == nil {
		return 0
	}
	return App.Config().SchemaBulkLoadThreshold
}

func (table *ResultsTable) subscribeToTreeChanges() {
	ch := table.Tree.Subscribe()

	for stateChange := range ch {
		if stateChange.Key == eventTreeSelectedDatabase {
			table.SetDatabaseName(stateChange.Value.(string))
		}
	}
}

func (table *ResultsTable) subscribeToSidebarChanges() {
	ch := table.Sidebar.Subscribe()

	for stateChange := range ch {
		switch stateChange.Key {
		case eventSidebarEditing:
			editing := stateChange.Value.(bool)
			table.SetIsEditing(editing)
		case eventSidebarUnfocusing:
			App.QueueUpdateDraw(func() {
				App.SetFocus(table)
			})
		case eventSidebarToggling:
			App.QueueUpdateDraw(func() {
				table.ShowSidebar(false)
			})
		case eventSidebarCommitEditing:
			params := stateChange.Value.(models.SidebarEditingCommitParams)

			App.QueueUpdateDraw(func() {
				table.SetInputCapture(table.tableInputCapture)
				table.SetIsEditing(false)

				row, _ := table.GetSelection()
				changedColumnIndex := table.GetColumnIndexByName(params.ColumnName)
				tableCell := table.GetCell(row, changedColumnIndex)

				tableCell.SetText(escapeText(params.NewValue))

				cellValue := models.CellValue{
					Type:             params.Type,
					Column:           params.ColumnName,
					Value:            params.NewValue,
					TableColumnIndex: changedColumnIndex,
					TableRowIndex:    row,
				}

				logger.Info("eventSidebarCommitEditing", map[string]any{"cellValue": cellValue, "params": params, "rowIndex": row, "changedColumnIndex": changedColumnIndex})
				err := table.AppendNewChange(models.DMLUpdateType, row, changedColumnIndex, cellValue)
				if err != nil {
					table.SetError(err.Error(), nil)
				}
			})
		case eventSidebarError:
			errorMessage := stateChange.Value.(string)
			App.QueueUpdateDraw(func() {
				table.SetError(errorMessage, nil)
			})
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
	var marked []bool
	if len(rows) > 0 {
		marked = table.foreignKeyMarkedColumns(len(rows[0]))
	}

	// The width of every column is settled before its cells are made, from
	// the rows that are given (and, for the rows that follow, widened).
	table.sizeColumns(rows, first)

	for i := first; i < len(rows); i++ {
		row := rows[i]
		for j, cell := range row {
			displayText := cell
			if i > 0 {
				displayText = escapeText(cell)
			}
			tableCell := tview.NewTableCell(displayText)
			tableCell.SetTextColor(app.Styles.PrimaryTextColor)

			if cell == "EMPTY&" || cell == "NULL&" || cell == "DEFAULT&" {
				tableCell.SetText(strings.Replace(cell, "&", "", 1))
				tableCell.SetStyle(table.GetItalicStyle())
				tableCell.SetReference(cell)
			}

			tableCell.SetSelectable(i > 0)
			tableCell.SetMaxWidth(table.cellLimit(j))

			if i == 0 {
				tableCell.SetAttributes(tcell.AttrBold)
			}

			if i == 0 && table.shouldShowForeignKeyHeaderMarker(j) {
				tableCell.SetStyle(tcell.StyleDefault.Bold(true).Underline(true))
			}

			if i > 0 && j < len(marked) && marked[j] && table.foreignKeyCellMarked(i, j, cell) {
				tableCell.SetStyle(tcell.StyleDefault.Underline(true))
			}

			table.SetCell(i, j, tableCell)
		}
	}
}

func (table *ResultsTable) AddInsertedRows() {
	inserts := make([]models.DBDMLChange, 0)

	for _, change := range *table.state.listOfDBChanges {
		if change.Type == models.DMLInsertType {
			inserts = append(inserts, change)
		}
	}

	rows := make([][]models.CellValue, len(inserts))

	if len(inserts) > 0 {
		for i, insert := range inserts {
			if insert.Table == table.GetTableName() {
				rows[i] = insert.Values
			}
		}
	}

	rowCount := table.GetRowCount()
	for i, row := range rows {
		rowIndex := rowCount + i

		for j, cell := range row {
			tableCell := tview.NewTableCell(escapeText(cell.Value.(string)))
			tableCell.SetMaxWidth(table.cellLimit(j))
			tableCell.SetReference(inserts[i].PrimaryKeyInfo[0].Value)

			tableCell.SetTextColor(app.Styles.PrimaryTextColor)
			tableCell.SetBackgroundColor(app.Styles.TableInsertColor)

			table.SetCell(rowIndex, j, tableCell)
		}
	}
}

func (table *ResultsTable) AppendNewRow(cells []models.CellValue, index int, UUID string) {
	for i, cell := range cells {
		tableCell := tview.NewTableCell(escapeText(cell.Value.(string)))
		tableCell.SetMaxWidth(table.cellLimit(i))
		// Appended rows have a reference to the row UUID so we can identify them later
		// Also, rows that have columns marked to be UPDATED will have a reference to the type of the new value (NULL, EMPTY, DEFAULT)
		// So, the cell reference will be used to determine if the row/column is an inserted row or if it's an UPDATED row
		// there might be a better way to do this, but it works for now
		tableCell.SetReference(UUID)
		tableCell.SetTextColor(app.Styles.PrimaryTextColor)
		tableCell.SetBackgroundColor(app.Styles.TableInsertColor)

		switch cell.Type {
		case models.Null, models.Empty, models.Default:
			tableCell.SetText(strings.Replace(cell.Value.(string), "&", "", 1))
			tableCell.SetStyle(table.GetItalicStyle())
			// tableCell.SetText("")

			tableCell.SetTextColor(app.Styles.InverseTextColor)
		}

		tableCell.SetBackgroundColor(app.Styles.TableInsertColor)
		table.SetCell(index, i, tableCell)
	}

	table.Select(index, 0)
	App.ForceDraw()
}

func (table *ResultsTable) tableInputCapture(event *tcell.EventKey) *tcell.EventKey {
	if event.Key() == tcell.KeyEscape && table.state.rangeAnchor != 0 {
		table.cancelRowRange()
		return nil
	}
	if event.Key() == tcell.KeyEscape && table.state.colRangeActive {
		table.cancelColumnRange()
		return nil
	}
	if event.Key() == tcell.KeyEscape && table.state.searchFull != nil {
		table.clearSearch()
		return nil
	}
	if event.Key() == tcell.KeyEscape && (table.CancelActiveQuery() || table.CancelExport()) {
		return nil
	}

	selectedRowIndex, selectedColumnIndex := table.GetSelection()
	colCount := table.GetColumnCount()
	rowCount := table.GetRowCount()

	eventKey := event.Rune()

	command := app.Keymaps.Group(app.TableGroup).Resolve(event)
	if command == commands.CancelQuery && (table.CancelActiveQuery() || table.CancelExport()) {
		return nil
	}

	if command == commands.ColumnVisibility {
		table.showColumnVisibility()
		return nil
	}

	menuCommands := []commands.Command{commands.RecordsMenu, commands.ColumnsMenu, commands.ConstraintsMenu, commands.ForeignKeysMenu, commands.IndexesMenu}

	if helpers.ContainsCommand(menuCommands, command) {
		table.Select(1, 0)
	}

	if table.Menu != nil {
		switch command {
		case commands.RecordsMenu:
			table.Menu.SetSelectedOption(1)
			table.UpdateRows(table.GetRecords())
			table.colorChangedCells()
			table.AddInsertedRows()
			table.UpdateRowsColor(app.Styles.PrimaryTextColor, tview.Styles.PrimaryTextColor)
		case commands.ColumnsMenu:
			table.Menu.SetSelectedOption(2)
			table.showMetadataSurface(MetadataColumns)
		case commands.ConstraintsMenu:
			table.Menu.SetSelectedOption(3)
			table.showMetadataSurface(MetadataConstraints)
		case commands.ForeignKeysMenu:
			table.Menu.SetSelectedOption(4)
			table.showMetadataSurface(MetadataForeignKeys)
		case commands.IndexesMenu:
			table.Menu.SetSelectedOption(5)
			table.showMetadataSurface(MetadataIndexes)
		case commands.Refresh:
			table.RefreshActiveSurface()
		}
	}

	if command == commands.ExactCount {
		if table.Menu != nil && table.Menu.GetSelectedOption() == 1 {
			table.ToggleExactCount()
			return nil
		}
	}

	switch command {
	case commands.AppendNewRow:
		if table.ReadOnly {
			table.SetError("Cannot modify data: Connection is in read-only mode", nil)
			return nil
		}
		if table.Menu != nil && table.Menu.GetSelectedOption() == 1 {
			table.appendNewRow()
		}
	case commands.DuplicateRow:
		if table.ReadOnly {
			table.SetError("Cannot modify data: Connection is in read-only mode", nil)
			return nil
		}
		if table.Menu != nil && table.Menu.GetSelectedOption() == 1 {
			table.duplicateRow()
		}
	case commands.Search:
		table.search()
	case commands.NextFoundNode:
		table.searchStep(1)
	case commands.PreviousFoundNode:
		table.searchStep(-1)
	}

	if rowCount == 1 || colCount == 0 {
		return nil
	}

	if command == commands.Edit {
		if table.ReadOnly {
			table.SetError("Cannot modify data: Connection is in read-only mode", nil)
			return nil
		}
		if table.Editor == nil {
			table.StartEditingCell(selectedRowIndex, selectedColumnIndex, func(_ string, _, _ int) {
				if table.GetShowSidebar() {
					table.UpdateSidebar()
				}
			})
		}
	} else if command == commands.GotoNext {
		if next := table.adjacentVisibleColumn(selectedColumnIndex, 1); next >= 0 {
			table.Select(selectedRowIndex, next)
		}
	} else if command == commands.GotoPrev {
		if previous := table.adjacentVisibleColumn(selectedColumnIndex, -1); previous >= 0 {
			table.Select(selectedRowIndex, previous)
		}
	} else if command == commands.GotoEnd {
		table.Select(selectedRowIndex, colCount-1)
	} else if command == commands.GotoStart {
		table.Select(selectedRowIndex, 0)
	} else if command == commands.GotoBottom {
		go table.Select(1, selectedColumnIndex)
	} else if command == commands.GotoTop {
		go table.Select(rowCount-1, selectedColumnIndex)
	} else if eventKey == 4 { // Ctrl + D
		if selectedRowIndex+7 > rowCount-1 {
			go table.Select(rowCount-1, selectedColumnIndex)
		} else {
			go table.Select(selectedRowIndex+7, selectedColumnIndex)
		}
	} else if eventKey == 21 { // Ctrl + U
		if selectedRowIndex-7 < 1 {
			go table.Select(1, selectedColumnIndex)
		} else {
			go table.Select(selectedRowIndex-7, selectedColumnIndex)
		}
	} else if command == commands.Delete {
		if table.ReadOnly {
			table.SetError("Cannot modify data: Connection is in read-only mode", nil)
			return nil
		}
		if table.Menu != nil && table.Menu.GetSelectedOption() == 1 && table.Editor == nil {

			isAnInsertedRow, indexOfInsertedRow := table.isAnInsertedRow(selectedRowIndex)

			if isAnInsertedRow {
				*table.state.listOfDBChanges = append((*table.state.listOfDBChanges)[:indexOfInsertedRow], (*table.state.listOfDBChanges)[indexOfInsertedRow+1:]...)
				table.RemoveRow(selectedRowIndex)
				if selectedRowIndex-1 != 0 {
					table.Select(selectedRowIndex-1, 0)
				} else {
					if selectedRowIndex+1 < rowCount {
						table.Select(selectedRowIndex+1, 0)
					}
				}
			} else {
				err := table.AppendNewChange(models.DMLDeleteType, selectedRowIndex, -1, models.CellValue{TableColumnIndex: -1, TableRowIndex: selectedRowIndex, Column: table.GetColumnNameByIndex(selectedColumnIndex)})
				if err != nil {
					table.SetError(err.Error(), nil)
				}
			}

		}
	} else if command == commands.SetValue {
		if table.ReadOnly {
			table.SetError("Cannot modify data: Connection is in read-only mode", nil)
			return nil
		}
		if table.Editor == nil {
			table.SetIsEditing(true)
			table.SetInputCapture(nil)

			cell := table.GetCell(selectedRowIndex, selectedColumnIndex)
			x, y, _ := table.cellPosition(cell)

			list := NewSetValueList(table.DBDriver.GetProvider())

			list.OnFinish(func(selection models.CellValueType, value string) {
				table.FinishSettingValue()

				if selection >= 0 {
					err := table.AppendNewChange(models.DMLUpdateType, selectedRowIndex, selectedColumnIndex, models.CellValue{Type: selection, Value: value, Column: table.GetColumnNameByIndex(selectedColumnIndex)})
					if err != nil {
						table.SetError(err.Error(), nil)
					}
				}
			})

			list.Show(x, y, 30)
		}
	} else if command == commands.ToggleSidebar {
		if table.Editor == nil {
			table.ShowSidebar(!table.GetShowSidebar())
		}
	} else if command == commands.FocusSidebar {
		if table.GetShowSidebar() {
			App.SetFocus(table.Sidebar)
		}
	} else if command == commands.ShowRowJSONViewer {
		table.handleShowJSONViewer(commands.ShowRowJSONViewer)
		return nil
	} else if command == commands.ShowCellJSONViewer {
		table.handleShowJSONViewer(commands.ShowCellJSONViewer)
		return nil
	} else if command == commands.ForeignKeyJump || event.Key() == tcell.KeyEnter {
		if table.handleForeignKeyEnter(selectedRowIndex, selectedColumnIndex) {
			return nil
		}
		if event.Key() == tcell.KeyEnter && app.App.Config().EnterOpensJSONViewer {
			table.handleShowJSONViewer(commands.ShowCellJSONViewer)
			return nil
		}
	} else if command == commands.ReverseForeignKeyJump {
		table.handleReverseForeignKeyJump(selectedRowIndex)
		return nil
	} else if command == commands.ColumnRange {
		if table.state.colRangeActive {
			table.cancelColumnRange()
		} else if selectedRowIndex > 0 {
			table.startColumnRange(selectedRowIndex, selectedColumnIndex)
		}
		return nil
	} else if command == commands.Analyze {
		table.openAnalyze(table.analyzedQuery())
		return nil
	} else if command == commands.PreviewData {
		table.handlePreviewData()
		return nil
	} else if command == commands.UpdateQuery {
		table.openUpdateQuery(selectedRowIndex, selectedColumnIndex)
		return nil
	} else if command == commands.DeleteQuery {
		table.openDeleteQuery(selectedRowIndex)
		return nil
	} else if command == commands.RowRange {
		if table.state.rangeAnchor != 0 {
			table.cancelRowRange()
		} else if selectedRowIndex > 0 {
			table.state.rangeAnchor = selectedRowIndex
			table.previewRowRange(selectedRowIndex)
		}
		return nil
	} else if command == commands.RowSelect {
		if table.state.rangeAnchor != 0 {
			start, end := table.state.rangeAnchor, table.state.rangeEnd
			table.cancelRowRange()
			table.markRowRange(start, end)
		} else {
			table.toggleRowMark(selectedRowIndex)
		}
		return nil
	} else if command == commands.CopyRowsAs {
		table.showCopyRowsAs(selectedRowIndex, selectedColumnIndex, false)
		return nil
	} else if command == commands.Copy {
		clipboard := lib.NewClipboard()

		if table.state.colRangeActive {
			if err := clipboard.Write(table.columnRangeToText(selectedRowIndex, selectedColumnIndex)); err != nil {
				table.SetError(err.Error(), nil)
			}
			table.cancelColumnRange()
		} else if table.Page != nil && selectedRowIndex > 0 {
			// y asks in which style to copy; the cell is its first line.
			table.showCopyRowsAs(selectedRowIndex, selectedColumnIndex, true)
			return nil
		} else {
			selectedCell := table.GetCell(selectedRowIndex, selectedColumnIndex)
			if selectedCell != nil {
				if err := clipboard.Write(cellText(selectedCell)); err != nil {
					table.SetError(err.Error(), nil)
				}
			}
		}
	} else if command == commands.OpenCellInExternalEditor {
		if table.ReadOnly {
			table.SetError("Cannot modify data: Connection is in read-only mode", nil)
			return nil
		}
		if table.Editor == nil && (runtime.GOOS == "linux" || runtime.GOOS == "darwin") {
			selectedCell := table.GetCell(selectedRowIndex, selectedColumnIndex)
			if selectedCell != nil {
				originalText := cellText(selectedCell)
				var newText string
				app.App.Suspend(func() {
					newText = openCellInExternalEditor(originalText)
				})
				// Strip trailing newline that editors typically add
				newText = strings.TrimSuffix(newText, "\n")
				if newText != originalText {
					selectedCell.SetText(escapeText(newText))
					columnName := table.GetColumnNameByIndex(selectedColumnIndex)
					err := table.AppendNewChange(models.DMLUpdateType, selectedRowIndex, selectedColumnIndex, models.CellValue{
						Type:             models.String,
						Value:            newText,
						Column:           columnName,
						TableColumnIndex: selectedColumnIndex,
						TableRowIndex:    selectedRowIndex,
					})
					if err != nil {
						table.SetError(err.Error(), nil)
					}
					if table.GetShowSidebar() {
						table.UpdateSidebar()
					}
				}
			}
		}
		return nil
	} else if command == commands.ExportCSV {
		table.showCSVExportModal()
		return nil
	}

	if len(table.GetRecords()) > 0 && (command == commands.SortDesc || command == commands.SortAsc) {
		direction := "ASC"
		if command == commands.SortDesc {
			direction = "DESC"
		}

		switch {
		case table.Editor != nil:
			// The result of a query has no table to ask for a sorted page.
			table.sortResults(selectedColumnIndex, direction)
		case table.GetTableName() != "" && (table.Menu == nil || table.Menu.GetSelectedOption() == 1):
			table.Pagination.SetOffset(0)
			table.SetSortedBy(table.GetColumnNameByIndex(selectedColumnIndex), direction)
		}
	}

	return event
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
	marked := table.foreignKeyMarkedColumns(columns)

	// The styles do not change from cell to cell; they were made again for
	// each of them.
	plain := tcell.StyleDefault
	underlined := tcell.StyleDefault.Underline(true)
	italic := table.GetItalicStyle()

	for i := 0; i < table.GetRowCount(); i++ {
		for j := 0; j < columns; j++ {
			cell := table.GetCell(i, j)
			if i == 0 && headerColor != 0 {
				if table.shouldShowForeignKeyHeaderMarker(j) {
					cell.SetStyle(tcell.StyleDefault.Bold(true).Underline(true))
					cell.SetTextColor(headerColor)
				} else {
					cell.SetStyle(tcell.StyleDefault.Bold(true))
					cell.SetTextColor(headerColor)
				}

				continue
			}

			cellReference := cell.GetReference()

			switch {
			case cellReference != nil && (cellReference == "EMPTY&" || cellReference == "NULL&" || cellReference == "DEFAULT&") && (cell.BackgroundColor != app.Styles.TableDeleteColor && cell.BackgroundColor != app.Styles.TableChangeColor && cell.BackgroundColor != app.Styles.TableInsertColor):
				cell.SetStyle(italic)
			case marked[j] && table.foreignKeyCellMarked(i, j, cellText(cell)):
				cell.SetStyle(underlined)
				cell.SetTextColor(rowColor)
			default:
				cell.SetStyle(plain)
				cell.SetTextColor(rowColor)
			}
		}
	}
}

func (table *ResultsTable) shouldShowForeignKeyHeaderMarker(columnIndex int) bool {
	if table.Menu != nil && table.Menu.GetSelectedOption() != 1 {
		return false
	}

	if !table.IsForeignKeyJumpSupportedProvider() {
		return false
	}

	columnName := table.GetColumnNameByIndex(columnIndex)
	if columnName == "" || !table.isForeignKeyColumn(columnName) {
		return false
	}

	_, ok := table.getForeignKeyJumpTarget(columnName)
	return ok
}

func (table *ResultsTable) RemoveHighlightTable() {
	table.SetBorderColor(quietBorder(app.Styles.InverseTextColor, false))
	table.SetBordersColor(app.Styles.InverseTextColor)
	table.SetTitleColor(app.Styles.InverseTextColor)
	// The data stays readable and the selection stays visible, only quieter:
	// a table that does not have focus must not compete with the one that has.
	table.SetSelectedStyle(tcell.StyleDefault.Background(app.Styles.GraphicsColor).Foreground(tview.Styles.PrimaryTextColor))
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
	table.SetSelectedStyle(tcell.StyleDefault.Background(app.Styles.SecondaryTextColor).Foreground(tview.Styles.ContrastSecondaryTextColor))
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

func (table *ResultsTable) subscribeToFilterChanges() {
	ch := table.Filter.Subscribe()

	for stateChange := range ch {
		switch stateChange.Key {
		case eventResultsTableFiltering:
			if stateChange.Value != "" {
				table.FetchRecords(nil, func() {
					records := table.GetRecords()
					if len(records) > 0 {
						table.Menu.SetSelectedOption(1)
						table.SetIsFiltering(false)
						App.SetFocus(table)
						table.HighlightTable()
						table.Filter.HighlightLocal()
						table.SetInputCapture(table.tableInputCapture)
					}
				})
			} else {
				table.FetchRecords(nil, func() {
					table.SetIsFiltering(false)
					table.SetInputCapture(table.tableInputCapture)
					App.SetFocus(table)
					table.HighlightTable()
					table.Filter.HighlightLocal()
				})
			}
		}
	}
}

func (table *ResultsTable) subscribeToEditorChanges() {
	ch := table.Editor.Subscribe()

	for stateChange := range ch {
		switch stateChange.Key {
		case eventSQLEditorQuery:
			query := stateChange.Value.(string)
			if strings.TrimSpace(query) == "" {
				continue
			}
			usage.Feature(telemetry.QueryExecute)

			// Validate before starting a load or recording history. A CTE such as
			// "WITH ... INSERT" starts with "with" and must still be rejected on
			// a read-only connection before it reaches the driver.
			if table.ReadOnly {
				if err := drivers.ValidateQueryForReadOnly(query); err != nil {
					table.Editor.NoteRunResult(true)
					App.QueueUpdateDraw(func() {
						table.SetError("Cannot execute mutation query: Connection is in read-only mode", nil)
						table.SetLoading(false)
					})
					continue
				}
			}

			isSelect := queryReturnsRows(query, table.DBDriver.GetProvider())

			// Clear existing records immediately for SQL editor queries and start
			// a cancellable loading cycle on the UI goroutine. The active query is
			// registered in the same update so Escape cannot observe a gap between
			// loading and query state.
			var ctx context.Context
			var generation uint64
			var run *editorQueryRun
			App.QueueUpdateDraw(func() {
				ctx, generation = table.startLoad()
				table.state.lastEditorQuery = ""
				table.state.lastEditorQueryReplaySafe = false
				table.state.editorResultAvailable = false
				if isSelect {
					table.state.lastEditorQuery = query
					table.state.lastEditorDatabase = table.GetDatabaseName()
					table.state.lastEditorQueryReplaySafe = isReplaySafeQuery(query)
				}
				table.SetRecords([][]string{})
				table.Pagination.SetOffset(0)
				table.Pagination.ClearCount()
				table.Pagination.SetPageInfo(0, true)
				table.SetQueryStatus("Running query… [Esc cancel]")
				run = table.beginEditorQuery(generation)
			})

			if isSelect {
				go table.runEditorStreamQuery(ctx, run, query)
			} else {
				go table.runEditorDMLQuery(ctx, run, query)
			}

		case eventSQLEditorAnalyze:
			query := stateChange.Value.(string)
			App.QueueUpdateDraw(func() {
				table.openAnalyze(query)
			})

		case eventSQLEditorEscape:
			// The editor invokes CancelActiveQuery directly for an active query
			// and leaves through its leave callback, so this event is only a
			// fallback for editors without one.
			App.QueueUpdateDraw(table.leaveEditor)
		}
	}
}

// leaveEditor hands focus from the SQL editor to the results table. The editor
// calls it from inside the Escape key event, so the next key already goes to
// the table.
func (table *ResultsTable) leaveEditor() {
	table.SetIsFiltering(false)
	App.SetFocus(table)
	table.HighlightTable()
	table.Editor.SetBlur()
	table.SetInputCapture(table.tableInputCapture)
}

func leadingQueryVerb(query string) string {
	runes := []rune(query)
	for _, token := range tokenize(query) {
		if token.Type == TokenComment || token.Type == TokenWhitespace {
			continue
		}
		if token.Type == TokenKeyword || token.Type == TokenIdentifier {
			return strings.ToUpper(string(runes[token.Start:token.End]))
		}
		// Do not look beyond other syntax.
		return ""
	}
	return ""
}

// isSchemaMutatingQuery identifies the leading DDL verb independently of
// whether the statement is eligible for automatic export replay.
func isSchemaMutatingQuery(query string) bool {
	switch leadingQueryVerb(query) {
	case "ALTER", "COMMENT", "CREATE", "DROP", "GRANT", "RENAME", "REVOKE", "TRUNCATE":
		return true
	default:
		return false
	}
}

func (table *ResultsTable) beginEditorQuery(generation uint64) *editorQueryRun {
	run := &editorQueryRun{generation: generation, started: time.Now(), database: table.GetDatabaseName()}
	table.state.loadingMu.Lock()
	if table.state.loadGeneration == generation {
		run.cancel = table.state.loadingCancel
	}
	table.state.loadingMu.Unlock()

	table.queryMu.Lock()
	table.activeQuery = run
	table.queryMu.Unlock()
	return run
}

func (table *ResultsTable) invalidateEditorQuery() {
	table.queryMu.Lock()
	table.activeQuery = nil
	table.queryMu.Unlock()
}

func (table *ResultsTable) isCurrentEditorQuery(run *editorQueryRun) bool {
	if run == nil {
		return false
	}
	table.queryMu.Lock()
	defer table.queryMu.Unlock()
	return table.activeQuery == run
}

func (table *ResultsTable) finishEditorQuery(run *editorQueryRun) bool {
	if run == nil {
		return false
	}
	table.queryMu.Lock()
	if table.activeQuery != run {
		table.queryMu.Unlock()
		return false
	}
	table.activeQuery = nil
	table.queryMu.Unlock()

	table.state.loadingMu.Lock()
	if table.state.loadGeneration == run.generation {
		table.state.loadingCancel = nil
	}
	table.state.loadingMu.Unlock()
	return true
}

// IsQueryActive reports whether an interactive SQL result query is currently
// running. It is intentionally separate from the generic table loading state.
func (table *ResultsTable) IsQueryActive() bool {
	table.queryMu.Lock()
	defer table.queryMu.Unlock()
	return table.activeQuery != nil
}

// CancelActiveQuery cancels only an active SQL-editor result query. It returns
// false when Escape should retain its normal editor/table behavior.
func (table *ResultsTable) CancelActiveQuery() bool {
	table.queryMu.Lock()
	run := table.activeQuery
	if run == nil {
		table.queryMu.Unlock()
		return false
	}
	if run.cancelRequested {
		table.queryMu.Unlock()
		return true
	}
	run.cancelRequested = true
	// Stop accepting batches immediately. The stream's context is still
	// canceled below, while already rendered rows remain in the table.
	table.activeQuery = nil
	table.queryMu.Unlock()

	table.CancelExactCount()
	table.state.loadingMu.Lock()
	var cancel context.CancelFunc
	if table.state.loadGeneration == run.generation {
		cancel = table.state.loadingCancel
		table.state.loadingCancel = nil
		table.state.loadGeneration++
	}
	table.state.loadingMu.Unlock()
	if cancel != nil {
		cancel()
	}
	// The captured cancel is idempotent and protects against a load transition
	// racing with this cancellation request.
	if run.cancel != nil {
		run.cancel()
	}
	table.SetLoading(false)
	count := table.editorQueryRowCount()
	if count == 0 {
		table.SetQueryStatus("Query canceled")
	} else {
		table.SetQueryStatus(fmt.Sprintf("%d rows — partial result: query canceled", count))
	}
	return true
}

// CancelQuery is an alias for callers that use the shorter command-oriented
// name.
func (table *ResultsTable) CancelQuery() bool {
	return table.CancelActiveQuery()
}

func (table *ResultsTable) editorQueryRowCount() int {
	records := table.GetRecords()
	if len(records) == 0 {
		return 0
	}
	return len(records) - 1
}

func (table *ResultsTable) SetQueryStatus(status string) {
	table.state.queryStatus = status
	if table.Pagination != nil {
		table.Pagination.SetResultStatus(status)
	}
}

func (table *ResultsTable) GetQueryStatus() string {
	return table.state.queryStatus
}

func (table *ResultsTable) appendEditorQueryBatch(batch drivers.QueryBatch) {
	records := table.GetRecords()

	// The batches that follow the first one only add rows. The rows that are
	// shown stay as they are: building every cell again for every batch made a
	// result of a thousand rows take seconds to arrive, and put the selection
	// back on the first row each time, so the view could not be scrolled while
	// the rows came in.
	if len(records) > 0 && table.state.searchFull == nil {
		if len(batch.Rows) == 0 {
			return
		}

		first := len(records)
		records = append(records, batch.Rows...)
		table.state.records = records
		if table.Editor != nil {
			table.state.editorResultAvailable = true
		}
		table.addRowsFrom(records, first)
		if first == 1 {
			// Only the header was there, so nothing could be selected yet.
			table.Select(1, 0)
		}
		table.stylePlan()

		return
	}

	if len(records) == 0 && len(batch.Columns) > 0 {
		columns := append([]string(nil), batch.Columns...)
		records = append(records, columns)
	}
	if len(batch.Rows) > 0 {
		records = append(records, batch.Rows...)
	}
	if len(records) > 0 {
		table.SetRecords(records)
	}
}

func (table *ResultsTable) showEditorQueryResults() {
	table.SetIsFiltering(false)
	closeQuitConfirmation()
	table.HighlightTable()
	if table.Editor != nil {
		table.Editor.SetBlur()
	}
	table.SetInputCapture(table.tableInputCapture)
	if table.EditorPages != nil {
		table.EditorPages.SwitchToPage(pageNameTableEditorTable)
	}
	App.SetFocus(table)
}

func (table *ResultsTable) maxInteractiveQueryRows() int {
	config := App.Config()
	if config == nil {
		return models.DefaultMaxQueryRows
	}
	if config.MaxQueryRows < 0 {
		return models.DefaultMaxQueryRows
	}
	return config.MaxQueryRows
}

func (table *ResultsTable) renderEditorQueryBatch(ctx context.Context, run *editorQueryRun, batch drivers.QueryBatch) error {
	if ctx == nil || ctx.Err() != nil || !table.isCurrentEditorQuery(run) {
		return context.Canceled
	}

	applied := false
	App.QueueUpdateDraw(func() {
		if ctx.Err() != nil || !table.isCurrentEditorQuery(run) {
			return
		}
		firstPaint := len(table.GetRecords()) == 0
		table.appendEditorQueryBatch(batch)
		if len(batch.Columns) > 0 || len(batch.Rows) > 0 {
			table.state.editorResultAvailable = true
		}
		table.Pagination.SetPageInfo(table.editorQueryRowCount(), true)
		if firstPaint {
			table.showEditorQueryResults()
			run.firstUsefulResultOnce.Do(func() {
				logFirstUsefulResult("query_editor", run.started, map[string]any{
					"connection":          table.connectionIdentifier,
					"rows_in_first_batch": len(batch.Rows),
				})
			})
		}
		applied = true
	})
	if !applied {
		return context.Canceled
	}
	return nil
}

func (table *ResultsTable) streamEditorQuery(ctx context.Context, run *editorQueryRun, query string) (drivers.QueryStreamResult, error) {
	started := time.Now()
	onBatch := func(batch drivers.QueryBatch) error {
		return table.renderEditorQueryBatch(ctx, run, batch)
	}

	if streamer, ok := table.DBDriver.(drivers.QueryStreamer); ok {
		result, err := streamer.StreamQuery(ctx, run.database, query, table.maxInteractiveQueryRows(), onBatch)
		logDatabaseOperation(ctx, "stream_query", started, map[string]any{
			"connection": table.connectionIdentifier,
			"rows":       result.Rows,
			"truncated":  result.Truncated,
			"streaming":  true,
		}, err)
		return result, err
	}

	// Drivers without the optional streaming capability still use the final
	// context-aware query contract as a cancellable fallback.
	rows, count, err := table.DBDriver.ExecuteQuery(ctx, run.database, query)
	result := drivers.QueryStreamResult{Rows: count}
	if err != nil {
		logDatabaseOperation(ctx, "execute_query", started, map[string]any{
			"connection": table.connectionIdentifier,
			"rows":       result.Rows,
			"streaming":  false,
		}, err)
		return result, err
	}
	if len(rows) > 0 {
		result.Columns = append([]string(nil), rows[0]...)
		data := rows[1:]
		maxRows := table.maxInteractiveQueryRows()
		if maxRows > 0 && len(data) > maxRows {
			result.Truncated = true
			data = data[:maxRows]
		}
		result.Rows = len(data)
		if err := onBatch(drivers.QueryBatch{Columns: result.Columns, Rows: data}); err != nil {
			logDatabaseOperation(ctx, "execute_query", started, map[string]any{
				"connection": table.connectionIdentifier,
				"rows":       result.Rows,
				"truncated":  result.Truncated,
				"streaming":  false,
			}, err)
			return result, err
		}
	}
	logDatabaseOperation(ctx, "execute_query", started, map[string]any{
		"connection": table.connectionIdentifier,
		"rows":       result.Rows,
		"truncated":  result.Truncated,
		"streaming":  false,
	}, nil)
	return result, nil
}

func (table *ResultsTable) addEditorQueryToHistory(query string) {
	if err := history.AddQueryToHistory(table.connectionIdentifier, query); err != nil {
		logger.Error("Failed to add dispatched SQL-editor query to history", map[string]any{"error": err, "query": query, "connection": table.connectionIdentifier})
	}
}

// noteConnection tells the monitor of the connection how a use of the database
// ended, so that the bar can show a connection that is lost.
func (table *ResultsTable) noteConnection(err error) {
	if table.Home != nil {
		table.Home.connMonitor.Note(err)
	}
}

// tabBadge is what the tab of this table says about it: whether it has a place
// for a mark at all (only the tabs of editors do), and the mark. The mark is
// chosen by tabMark.
func (table *ResultsTable) tabBadge() (slot bool, mark string) {
	if table.Editor == nil || table.Editor.ed == nil {
		return false, ""
	}

	return true, tabMark(table.IsQueryActive(), table.Editor.RunFailed(), table.Editor.Modified())
}

// recordEditorOutcome tells the history how a query from the editor ended: the
// status, how long it took, and the rows it gave (a negative count is "not
// known", as for a statement that changes data).
func (table *ResultsTable) recordEditorOutcome(canceled bool, query string, err error, rows int, elapsed time.Duration) {
	outcome := models.QueryOutcome{Status: models.QueryStatusOK, Duration: elapsed}

	switch {
	case canceled || errors.Is(err, context.Canceled):
		outcome.Status = models.QueryStatusCanceled
	case err != nil:
		outcome.Status = models.QueryStatusError
		outcome.Error = err.Error()
	}

	// A failed or canceled query may still have shown some rows; a count of
	// zero says nothing there.
	if rows > 0 || (rows == 0 && outcome.Status == models.QueryStatusOK) {
		outcome.Rows = &rows
	}

	if table.Editor != nil {
		table.Editor.NoteRunResult(outcome.Status == models.QueryStatusError)
	}

	// A canceled query says nothing about the link.
	if outcome.Status != models.QueryStatusCanceled {
		table.noteConnection(err)
	}

	if recordErr := history.RecordQueryOutcome(table.connectionIdentifier, query, outcome); recordErr != nil {
		logger.Error("Failed to record the outcome of a SQL-editor query", map[string]any{"error": recordErr, "query": query, "connection": table.connectionIdentifier})
	}
}

func (table *ResultsTable) runEditorStreamQuery(ctx context.Context, run *editorQueryRun, query string) {
	if run != nil && run.cancel != nil {
		defer run.cancel()
	}
	if ctx == nil || ctx.Err() != nil || !table.isCurrentEditorQuery(run) {
		return
	}

	// The invocation below is the dispatch boundary. Recording immediately
	// before it captures completed, truncated, canceled, and post-dispatch
	// failed queries while validation failures never reach history.
	table.addEditorQueryToHistory(query)
	result, err := table.streamEditorQuery(ctx, run, query)
	elapsed := time.Since(run.started)
	// It runs when the function ends, after the result has been handed to the
	// UI, so that writing the history file never delays the first rows.
	// The context is asked now: it is canceled again when the function ends.
	defer table.recordEditorOutcome(ctx.Err() != nil, query, err, result.Rows, elapsed)
	if !table.isCurrentEditorQuery(run) {
		return
	}
	App.QueueUpdateDraw(func() {
		if !table.isCurrentEditorQuery(run) {
			return
		}

		table.finishEditorQuery(run)
		table.SetElapsed(elapsed)
		if len(table.GetRecords()) == 0 && len(result.Columns) > 0 {
			table.appendEditorQueryBatch(drivers.QueryBatch{Columns: result.Columns})
			table.state.editorResultAvailable = true
			run.firstUsefulResultOnce.Do(func() {
				logFirstUsefulResult("query_editor", run.started, map[string]any{
					"connection":          table.connectionIdentifier,
					"rows_in_first_batch": 0,
				})
			})
		}

		rowCount := table.editorQueryRowCount()
		canceled := errors.Is(err, context.Canceled) || ctx.Err() != nil
		if canceled {
			table.Pagination.SetPageInfo(rowCount, true)
			table.SetLoading(false)
			if rowCount == 0 {
				table.SetQueryStatus("Query canceled")
			} else {
				table.SetQueryStatus(fmt.Sprintf("%d rows — partial result: query canceled", rowCount))
			}
			if rowCount > 0 || len(result.Columns) > 0 {
				table.showEditorQueryResults()
			}
			return
		}

		if err != nil {
			table.SetLoading(false)
			if rowCount == 0 {
				table.SetQueryStatus(fmt.Sprintf("Query failed: %s", err.Error()))
				table.SetError(err.Error(), nil)
				return
			}
			table.Pagination.SetPageInfo(rowCount, true)
			table.SetQueryStatus(fmt.Sprintf("%d rows — partial result: %s", rowCount, err.Error()))
			table.showEditorQueryResults()
			return
		}

		table.Pagination.SetLimit(rowCount)
		if result.Truncated {
			table.Pagination.SetPageInfo(rowCount, true)
			table.SetQueryStatus(fmt.Sprintf("%d rows shown — result truncated (maximum %d)", rowCount, table.maxInteractiveQueryRows()))
		} else {
			table.Pagination.SetPageInfo(rowCount, false)
			table.SetQueryStatus("")
		}
		table.SetLoading(false)
		table.showEditorQueryResults()
	})
}

func (table *ResultsTable) runEditorDMLQuery(ctx context.Context, run *editorQueryRun, query string) {
	generation := run.generation
	if run.cancel != nil {
		defer run.cancel()
	}
	if ctx == nil || ctx.Err() != nil || !table.isCurrentLoad(ctx, generation) {
		return
	}

	table.addEditorQueryToHistory(query)
	result, err := table.DBDriver.ExecuteDMLStatement(ctx, run.database, query)
	elapsed := time.Since(run.started)
	defer table.recordEditorOutcome(ctx.Err() != nil, query, err, -1, elapsed)
	ddl := isSchemaMutatingQuery(query)
	if err == nil && ddl {
		if table.Home != nil {
			database := run.database
			home := table.Home
			home.refreshSchemaAfterDDL(database)
		} else {
			// Standalone ResultsTable instances used by integrations still need
			// their connection-scoped metadata cache invalidated even though no
			// visible Home/tree is available to rebuild.
			table.metadataCacheForTable().invalidateAll()
		}
	}
	if ctx.Err() != nil {
		return
	}

	App.QueueUpdateDraw(func() {
		if !table.isCurrentLoad(ctx, generation) {
			return
		}

		table.finishEditorQuery(run)
		if err != nil {
			table.SetLoading(false)
			table.SetQueryStatus(fmt.Sprintf("Query failed: %s", err.Error()))
			table.SetError(err.Error(), nil)
			return
		}

		table.SetResultsInfo(result)
		table.SetQueryStatus("")
		table.SetLoading(false)
		table.SetElapsed(elapsed)
		// Clear filtering state before closing the quit confirmation: closing it
		// can synchronously trigger Home.focusTab, which re-focuses the editor
		// while filtering is still active.
		table.SetIsFiltering(false)
		closeQuitConfirmation()
		table.HighlightTable()
		table.Editor.SetBlur()
		table.SetInputCapture(table.tableInputCapture)
		table.EditorPages.SwitchToPage(pageNameTableEditorTable)
		App.SetFocus(table)

		// Arbitrary editor DML has no reliable table identity, so it must not
		// refresh whichever Records table happens to be open. Successful DDL
		// already started its cache invalidation/tree rebuild immediately after
		// the driver committed it, independent of this load generation.
	})
}

// Getters

func (table *ResultsTable) GetRecords() [][]string {
	return table.state.records
}

func (table *ResultsTable) GetIndexes() [][]string {
	return table.state.indexes
}

func (table *ResultsTable) GetColumns() [][]string {
	return table.state.columns
}

func (table *ResultsTable) GetConstraints() [][]string {
	return table.state.constraints
}

func (table *ResultsTable) GetForeignKeys() [][]string {
	return table.state.foreignKeys
}

func (table *ResultsTable) GetTableName() string {
	table.metadataIdentityMu.RLock()
	defer table.metadataIdentityMu.RUnlock()
	return table.state.tableName
}

func (table *ResultsTable) GetDatabaseName() string {
	table.metadataIdentityMu.RLock()
	defer table.metadataIdentityMu.RUnlock()
	return table.state.databaseName
}

func (table *ResultsTable) GetDatabaseAndTableName() string {
	return fmt.Sprintf("%s.%s", table.GetDatabaseName(), table.GetTableName())
}

func (table *ResultsTable) GetIsEditing() bool {
	return table.state.isEditing
}

func (table *ResultsTable) GetCurrentSort() string {
	return table.state.currentSort
}

func (table *ResultsTable) GetColumnNameByIndex(index int) string {
	columns := table.GetColumns()

	for i, col := range columns {
		if i > 0 && i == index+1 && len(col) > 0 {
			return col[0]
		}
	}

	records := table.GetRecords()
	if len(records) > 0 && index >= 0 && index < len(records[0]) {
		return records[0][index]
	}

	return ""
}

func (table *ResultsTable) GetColumnIndexByName(columnName string) int {
	cols := table.GetColumns()

	for i, col := range cols {
		if i > 0 && len(col) > 0 && col[0] == columnName {
			return i - 1 // Because the first column is the column names
		}
	}

	records := table.GetRecords()
	if len(records) > 0 {
		for i, name := range records[0] {
			if name == columnName {
				return i
			}
		}
	}

	return -1
}

func (table *ResultsTable) GetIsLoading() bool {
	return table.state.isLoading
}

func (table *ResultsTable) GetIsFiltering() bool {
	return table.state.isFiltering
}

func (table *ResultsTable) GetShowSidebar() bool {
	return table.state.showSidebar
}

func (table *ResultsTable) GetPrimaryKeyColumnNames() []string {
	return table.state.primaryKeyColumnNames
}

// GetPrimaryKeySort returns an ORDER BY clause using primary key columns.
// Returns empty string if no primary key columns are available.
func (table *ResultsTable) GetPrimaryKeySort() string {
	pkColumnNames := table.GetPrimaryKeyColumnNames()
	if len(pkColumnNames) == 0 {
		return ""
	}
	// Use first primary key column for sorting
	return fmt.Sprintf("%s ASC", pkColumnNames[0])
}

// Setters

func (table *ResultsTable) SetRecords(rows [][]string) {
	// New rows are not the ones that were searched.
	table.state.searchFull = nil
	table.state.searchQuery = ""
	table.state.records = rows
	// These are a new result, whose columns get their widths again, unless
	// they are the rows that were shown, sorted.
	table.sizerStale = !table.sizerKeep
	table.sizerKeep = false
	if table.Editor != nil && len(rows) > 0 {
		table.state.editorResultAvailable = true
	}
	table.UpdateRows(rows)
	table.colorChangedCells()
	table.stylePlan()
}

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

func (table *ResultsTable) SetColumns(columns [][]string) {
	table.state.columns = columns
	table.applyColumnTypes()
}

func (table *ResultsTable) SetConstraints(constraints [][]string) {
	table.state.constraints = constraints
}

func (table *ResultsTable) SetForeignKeys(foreignKeys [][]string) {
	table.state.foreignKeys = foreignKeys
	table.rebuildForeignKeyJumpMetadata()
}

// SetReferencingTables stores the reverse foreign key lookup (see
// drivers.Driver.GetReferencingTables) for the currently loaded table.
func (table *ResultsTable) SetReferencingTables(referencingTables [][]string, err error) {
	table.state.referencingTables = referencingTables
	table.state.referencingTablesError = err
}

func (table *ResultsTable) SetIndexes(indexes [][]string) {
	table.state.indexes = indexes
}

func (table *ResultsTable) SetDatabaseName(databaseName string) {
	table.metadataApplyMu.Lock()
	table.metadataIdentityMu.Lock()
	if table.state.databaseName == databaseName {
		table.metadataIdentityMu.Unlock()
		table.metadataApplyMu.Unlock()
		return
	}
	table.state.databaseName = databaseName
	table.metadataIdentityGeneration++
	table.metadataIdentityMu.Unlock()
	table.cancelMetadataContextLocked()
	table.metadataApplyMu.Unlock()
	table.invalidateRowCount()
}

func (table *ResultsTable) SetTableName(tableName string) {
	table.metadataApplyMu.Lock()
	table.metadataIdentityMu.Lock()
	if table.state.tableName == tableName {
		table.metadataIdentityMu.Unlock()
		table.metadataApplyMu.Unlock()
		return
	}
	table.state.tableName = tableName
	table.metadataIdentityGeneration++
	table.metadataIdentityMu.Unlock()
	table.cancelMetadataContextLocked()
	table.metadataApplyMu.Unlock()
	table.invalidateRowCount()
}

func (table *ResultsTable) SetError(err string, done func()) {
	table.state.error = err

	table.Error.SetText(err)
	table.Error.SetDoneFunc(func(_ int, _ string) {
		table.state.error = ""
		table.Page.HidePage(pageNameTableError)
		closeQuitConfirmation()
		if table.GetIsFiltering() {
			if table.Editor != nil {
				App.SetFocus(table.Editor)
			} else {
				App.SetFocus(table.Filter.Input)
			}
		} else {
			App.SetFocus(table)
		}
		if done != nil {
			done()
		}
	})
	table.Page.ShowPage(pageNameTableError)
	App.SetFocus(table.Error)
	App.ForceDraw()
}

func (table *ResultsTable) SetResultsInfo(text string) {
	table.ResultsInfo.SetText(text)
}

func (table *ResultsTable) SetLoading(show bool) {
	table.state.isLoading = show
	table.Pagination.SetLoading(show)

	if show {
		// The time belongs to the results that are going to be replaced.
		table.SetElapsed(0)
	}
}

func (table *ResultsTable) invalidateCSVExport() {
	table.exportMu.Lock()
	run := table.activeExport
	table.activeExport = nil
	table.exportMu.Unlock()

	if run != nil {
		run.cancelAndGetRows()
		if run.cancel != nil {
			run.cancel()
		}
	}
}

func (table *ResultsTable) beginCSVExport() *csvExportRun {
	// A full export has its own lifecycle; do not wait for or share an
	// interactive exact-count operation.
	table.CancelExactCount()
	ctx, generation := table.startLoad()
	run := &csvExportRun{ctx: ctx, cancel: func() {}, generation: generation}

	// startLoad owns the cancellation stored in ResultsTableState. Capture it
	// for a dedicated export cancellation path without exposing generic load
	// state to the CSV worker.
	table.state.loadingMu.Lock()
	if table.state.loadGeneration == generation && table.state.loadingCancel != nil {
		run.cancel = table.state.loadingCancel
	}
	table.state.loadingMu.Unlock()

	table.exportMu.Lock()
	table.activeExport = run
	table.exportMu.Unlock()
	if table.Pagination != nil {
		table.Pagination.ClearResultStatus()
	}
	return run
}

func (table *ResultsTable) isCurrentCSVExport(run *csvExportRun) bool {
	if run == nil || run.canceled() {
		return false
	}
	table.exportMu.Lock()
	defer table.exportMu.Unlock()
	return table.activeExport == run
}

func (table *ResultsTable) updateCSVExportProgress(run *csvExportRun, rows int) {
	if run == nil || !table.isCurrentCSVExport(run) {
		return
	}
	run.setRowsWritten(rows)
	App.QueueUpdateDraw(func() {
		if !table.isCurrentCSVExport(run) || table.Pagination == nil {
			return
		}
		table.Pagination.SetResultStatus(fmt.Sprintf("Exporting… %d rows written", run.rows()))
	})
}

// finishCSVExport applies the terminal state for an export. It must run on
// the UI goroutine so a canceled or superseded worker can never show a stale
// success modal.
func (table *ResultsTable) finishCSVExport(run *csvExportRun, exportErr error) bool {
	if run == nil {
		return false
	}

	table.exportMu.Lock()
	if table.activeExport != run {
		table.exportMu.Unlock()
		return false
	}
	table.activeExport = nil
	rows := run.rows()
	canceled := run.canceled() || run.ctx.Err() != nil || errors.Is(exportErr, context.Canceled)
	table.exportMu.Unlock()

	table.state.loadingMu.Lock()
	if table.state.loadGeneration == run.generation {
		table.state.loadingCancel = nil
	}
	table.state.loadingMu.Unlock()
	table.SetLoading(false)

	if canceled {
		if table.Pagination != nil {
			table.Pagination.SetResultStatus(fmt.Sprintf("Export canceled after %d rows written", rows))
		}
		return true
	}
	if exportErr != nil {
		if table.Pagination != nil {
			table.Pagination.ClearResultStatus()
		}
		table.SetError("Failed to export CSV: "+exportErr.Error(), nil)
		return true
	}

	if table.Pagination != nil {
		table.Pagination.ClearResultStatus()
	}
	table.showExportSuccessModal(run.finalPath, rows)
	return true
}

// CancelExport cancels the active CSV export, including the database context
// used by a full table or query export. It returns false when no export is
// running.
func (table *ResultsTable) CancelExport() bool {
	table.exportMu.Lock()
	run := table.activeExport
	if run == nil {
		table.exportMu.Unlock()
		return false
	}
	table.activeExport = nil
	rows := run.cancelAndGetRows()
	table.exportMu.Unlock()

	if run.cancel != nil {
		run.cancel()
	}
	table.state.loadingMu.Lock()
	if table.state.loadGeneration == run.generation {
		table.state.loadingCancel = nil
		table.state.loadGeneration++
	}
	table.state.loadingMu.Unlock()
	table.SetLoading(false)
	if table.Pagination != nil {
		table.Pagination.SetResultStatus(fmt.Sprintf("Export canceled after %d rows written", rows))
	}
	return true
}

// CancelActiveExport is the explicit alias used by callers that distinguish
// an export operation from ordinary table loading.
func (table *ResultsTable) CancelActiveExport() bool {
	return table.CancelExport()
}

func (table *ResultsTable) CancelLoading() bool {
	if table.CancelExport() {
		table.cancelMetadataContext()
		return true
	}

	table.CancelExactCount()

	table.state.loadingMu.Lock()
	cancel := table.state.loadingCancel
	table.state.loadingCancel = nil
	table.state.loadGeneration++
	table.state.loadingMu.Unlock()

	if cancel != nil {
		cancel()
		table.cancelMetadataContext()
		table.SetLoading(false)
		return true
	}
	return false
}

func (table *ResultsTable) startLoad() (context.Context, uint64) {
	// Any new operation supersedes an interactive result stream or export.
	// Clearing each consumer before canceling its context prevents late
	// batches from touching the new table state.
	table.invalidateCSVExport()
	table.invalidateEditorQuery()

	ctx, cancel := context.WithCancel(app.App.Context())

	table.state.loadingMu.Lock()
	previousCancel := table.state.loadingCancel
	table.state.loadingCancel = cancel
	table.state.loadGeneration++
	generation := table.state.loadGeneration
	table.state.loadingMu.Unlock()

	if previousCancel != nil {
		previousCancel()
	}

	table.SetLoading(true)
	table.SetQueryStatus("")
	return ctx, generation
}

func (table *ResultsTable) StartLoad() context.Context {
	ctx, _ := table.startLoad()
	return ctx
}

func (table *ResultsTable) isCurrentLoad(ctx context.Context, generation uint64) bool {
	if ctx == nil || ctx.Err() != nil {
		return false
	}

	table.state.loadingMu.Lock()
	defer table.state.loadingMu.Unlock()
	return table.state.loadGeneration == generation && table.state.loadingCancel != nil
}

func (table *ResultsTable) SetIsEditing(editing bool) {
	table.state.isEditing = editing
}

func (table *ResultsTable) SetIsFiltering(filtering bool) {
	table.state.isFiltering = filtering
}

func (table *ResultsTable) SetCurrentSort(sort string) {
	table.state.currentSort = sort
}

func (table *ResultsTable) SetSortedBy(column string, direction string) {
	sort := fmt.Sprintf("%s %s", column, direction)
	if table.GetCurrentSort() == sort {
		return
	}

	previousRow, previousColumn := table.GetSelection()
	table.fetchRecords(sort, nil, func() {
		table.SetCurrentSort(sort)
		table.Select(previousRow, previousColumn)
		table.updateSortHeader(column, direction)
		App.ForceDraw()
	})
}

func (table *ResultsTable) SetPrimaryKeyColumnNames(primaryKeyColumnNames []string) {
	table.state.primaryKeyColumnNames = primaryKeyColumnNames
}

func (table *ResultsTable) FetchRecords(onError func(), onSuccess func()) {
	table.fetchRecords(table.GetCurrentSort(), onError, onSuccess)
}

// FetchRecordsPage runs the production Records page orchestration without
// requiring a ResultsTable UI. It preserves the driver's lookahead contract
// while returning only the rows that belong on the visible page.
func FetchRecordsPage(
	ctx context.Context,
	driver drivers.Driver,
	database, table, where, sort string,
	offset, limit int,
) (drivers.PageResult, [][]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if driver == nil {
		return drivers.PageResult{}, nil, errors.New("database driver is nil")
	}

	page, err := driver.GetRecords(ctx, database, table, where, sort, offset, limit)
	if err != nil {
		return page, nil, err
	}
	return page, trimRecordsToPage(page.Rows, limit), nil
}

func (table *ResultsTable) fetchRecords(sort string, onError func(), onSuccess func(), metadataToLoad ...MetadataKind) {
	databaseName := table.GetDatabaseName()
	tableName := table.GetTableName()
	where := ""
	if table.Filter != nil {
		where = table.Filter.GetCurrentFilter()
	}
	countKey := rowCountKey{database: databaseName, table: tableName, where: where}
	table.prepareRowCountIdentity(countKey)
	offset := table.Pagination.GetOffset()
	pageSize := table.Pagination.GetLimit()
	ctx, generation := table.startLoad()
	started := time.Now()

	go func() {
		if !table.isCurrentLoad(ctx, generation) {
			return
		}

		page, visibleRows, err := FetchRecordsPage(ctx, table.DBDriver, databaseName, tableName, where, sort, offset, pageSize)
		elapsed := time.Since(started)
		// A load that is no longer wanted still tells whether the link works.
		table.noteConnection(err)
		logDatabaseOperation(ctx, "fetch_records", started, map[string]any{
			"database": databaseName,
			"table":    tableName,
			"offset":   offset,
			"limit":    pageSize,
			"rows":     max(len(page.Rows)-1, 0),
		}, err)
		if !table.isCurrentLoad(ctx, generation) {
			return
		}

		if err != nil {
			App.QueueUpdateDraw(func() {
				if !table.isCurrentLoad(ctx, generation) {
					return
				}
				table.SetError(err.Error(), onError)
				table.SetLoading(false)
			})
			return
		}

		App.QueueUpdateDraw(func() {
			if !table.isCurrentLoad(ctx, generation) {
				return
			}

			if where != "" && page.Query != "" {
				if err := history.AddQueryToHistory(table.connectionIdentifier, page.Query); err != nil {
					logger.Error("Failed to add filter query to history", map[string]any{"error": err, "query": page.Query, "connection": table.connectionIdentifier})
				}
			}

			table.SetRecords(visibleRows)
			table.Select(1, 0)
			table.Pagination.SetPageInfo(max(len(visibleRows)-1, 0), page.HasNextPage)
			table.SetLoading(false)
			table.SetElapsed(elapsed)
			logFirstUsefulResult("records", started, map[string]any{
				"database": databaseName,
				"table":    tableName,
				"rows":     max(len(visibleRows)-1, 0),
			})

			if onSuccess != nil {
				onSuccess()
			}
			if table.Menu != nil {
				table.startAutomaticRowCount(countKey)
			}
		})

		// QueueUpdateDraw returns only after the page has been rendered, so
		// structural metadata and row counts cannot delay the first useful
		// Records paint.
		go table.loadRecordsMetadata(ctx, generation, databaseName, tableName, metadataToLoad...)
	}()
}

func trimRecordsToPage(rows [][]string, pageSize int) [][]string {
	if pageSize <= 0 {
		pageSize = drivers.DefaultRowLimit
	}
	if len(rows) <= 1 || len(rows)-1 <= pageSize {
		return rows
	}

	visibleRows := make([][]string, 0, pageSize+1)
	visibleRows = append(visibleRows, rows[0])
	visibleRows = append(visibleRows, rows[1:pageSize+1]...)
	return visibleRows
}

func (table *ResultsTable) updateSortHeader(column, direction string) {
	var columnNames []string
	columns := table.GetColumns()
	for i := 1; i < len(columns); i++ {
		if len(columns[i]) > 0 {
			columnNames = append(columnNames, columns[i][0])
		}
	}

	if len(columnNames) == 0 {
		records := table.GetRecords()
		if len(records) > 0 {
			columnNames = records[0]
		}
	}

	iconDirection := "▲"
	if direction == "DESC" {
		iconDirection = "▼"
	}

	for i, columnName := range columnNames {
		tableCell := tview.NewTableCell(columnName)
		tableCell.SetSelectable(false)
		tableCell.SetMaxWidth(table.cellLimit(i))
		tableCell.SetAttributes(tcell.AttrBold)
		tableCell.SetTextColor(app.Styles.PrimaryTextColor)
		if columnName == column {
			tableCell.SetText(fmt.Sprintf("%s %s", columnName, iconDirection))
		}
		table.SetCell(0, i, tableCell)
	}
}

func (table *ResultsTable) loadRecordsMetadata(ctx context.Context, generation uint64, databaseName, tableName string, kinds ...MetadataKind) {
	if !table.isCurrentLoad(ctx, generation) {
		return
	}
	if len(kinds) == 0 {
		kinds = metadataKinds
	}

	// Records refreshes pass only PrimaryKeys here. A valid local PK result is
	// already sufficient, while an unloaded/failed result may be retried.
	if len(kinds) == 1 && kinds[0] == MetadataPrimaryKeys && table.GetMetadataState(MetadataPrimaryKeys) == MetadataReady {
		return
	}

	// Each requested metadata kind has its own cache entry and worker. Starting
	// them without waiting preserves Records as the only operation on the
	// critical path and allows independent metadata calls to overlap.
	for _, kind := range kinds {
		table.loadMetadataKind(ctx, generation, databaseName, tableName, kind)
	}
}

func (table *ResultsTable) updateMetadataRows(menuOption int, rows [][]string) {
	if table.Menu != nil && table.Menu.GetSelectedOption() == menuOption {
		table.UpdateRows(rows)
	}
}

func (table *ResultsTable) StartEditingCell(row int, col int, callback func(newValue string, row, col int)) {
	table.SetIsEditing(true)
	table.SetInputCapture(nil)

	cell := table.GetCell(row, col)
	inputField := tview.NewInputField()
	inputField.SetText(cellText(cell))
	inputField.SetFieldBackgroundColor(app.Styles.PrimaryTextColor)
	inputField.SetFieldTextColor(app.Styles.PrimitiveBackgroundColor)
	inputField.SetBorder(true)

	initialText := cell.Text

	inputField.SetDoneFunc(func(key tcell.Key) {
		table.SetIsEditing(false)
		currentValue := cellText(cell)
		newValue := inputField.GetText()
		columnName := table.GetCell(0, col).Text

		// Remove the sorting icon from the column name
		columnName = strings.ReplaceAll(columnName, " ▼", "")
		columnName = strings.ReplaceAll(columnName, " ▲", "")

		var appendErr error

		if key != tcell.KeyEscape {
			cell.SetText(escapeText(newValue))

			if currentValue != newValue {
				appendErr = table.AppendNewChange(models.DMLUpdateType, row, col, models.CellValue{Type: models.String, Value: newValue, Column: columnName, TableColumnIndex: col, TableRowIndex: row})
			}

			switch key {
			case tcell.KeyTab:
				nextEditableColumnIndex := table.adjacentVisibleColumn(col, 1)

				if nextEditableColumnIndex >= 0 {
					table.Select(row, nextEditableColumnIndex)

					table.StartEditingCell(row, nextEditableColumnIndex, callback)

				}
			case tcell.KeyBacktab:
				nextEditableColumnIndex := table.adjacentVisibleColumn(col, -1)

				if nextEditableColumnIndex >= 0 {
					table.Select(row, nextEditableColumnIndex)

					table.StartEditingCell(row, nextEditableColumnIndex, callback)

				}
			}

		}

		if key == tcell.KeyEnter || key == tcell.KeyEscape {
			if appendErr != nil {
				cell.Text = initialText
			}

			table.SetInputCapture(table.tableInputCapture)
			table.Page.RemovePage(pageNameTableEditCell)

			if appendErr != nil {
				table.SetError(appendErr.Error(), nil)
			} else {
				App.SetFocus(table)
			}
		}

		if callback != nil {
			callback(newValue, row, col)
		}
	})

	x, y, width := table.cellPosition(cell)
	inputField.SetRect(x-1, y-1, width+3, 3)
	table.Page.AddPage(pageNameTableEditCell, inputField, false, true)
	App.SetFocus(inputField)
}

// isPlanResult tells whether the results on the screen are the plan of a query.
func (table *ResultsTable) isPlanResult() bool {
	return table.Editor != nil && leadingQueryVerb(table.state.lastEditorQuery) == "EXPLAIN"
}

// handlePreviewData shows the data as something to read. The plan of a query is
// drawn as a tree. Rows (the one of the cursor, the selected, the marked) become
// Markdown. y copies what is shown.
func (table *ResultsTable) handlePreviewData() {
	records := table.GetRecords()

	if table.isPlanResult() {
		style := previewPlanStyle()

		if colored, ok := planPreview(records, style); ok {
			plain, _ := planPreview(records, plainPlanStyle)
			table.previewViewer.Show("plan", strings.TrimRight(plain, "\n"), colored, false, table)

			return
		}
	}

	selectedRow, selectedCol := table.GetSelection()
	if selectedRow <= 0 || len(records) == 0 {
		return
	}

	rows := table.selectedRowsForJSON(selectedRow)

	// The cells that were selected sideways (v) are the ones to show.
	columns := make([]int, 0, table.GetColumnCount())

	if table.state.colRangeActive {
		columns = table.selectedColumns(selectedCol)
		rows = []int{selectedRow}
	} else {
		for i := 0; i < table.GetColumnCount(); i++ {
			columns = append(columns, i)
		}
	}

	headers := make([]string, 0, len(columns))
	for _, column := range columns {
		headers = append(headers, table.GetColumnNameByIndex(column))
	}

	values := make([][]string, 0, len(rows))

	for _, row := range rows {
		cells := make([]string, 0, len(columns))
		for _, column := range columns {
			cells = append(cells, table.getRawCellValue(row, column))
		}

		values = append(values, cells)
	}

	markdown := rowsMarkdown(table.GetTableName(), headers, values, rows)
	title := table.GetTableName()
	table.previewViewer.ShowFitted("rows", strings.TrimRight(markdown, "\n"), func(width int) string {
		return rowsView(title, headers, values, rows, width)
	}, true, table)
}

func (table *ResultsTable) handleShowJSONViewer(command commands.Command) {
	selectedRow, selectedCol := table.GetSelection()
	if selectedRow == 0 { // It's the header
		return
	}

	// is an inserted row, do not show json viewer
	isAnInsertedRow, _ := table.isAnInsertedRow(selectedRow)
	if isAnInsertedRow {
		return
	}

	rows := table.selectedRowsForJSON(selectedRow)

	// The cells that were selected sideways (v) are the ones to show.
	var columns []int

	switch {
	case table.state.colRangeActive:
		columns = table.selectedColumns(selectedCol)
		rows = []int{selectedRow}
	case command == commands.ShowCellJSONViewer:
		columns = []int{selectedCol}
	default:
		for i := 0; i < table.GetColumnCount(); i++ {
			columns = append(columns, i)
		}
	}

	data := make([]map[string]string, 0, len(rows))

	for _, row := range rows {
		rowData := make(map[string]string, len(columns))

		for _, column := range columns {
			rowData[table.GetColumnNameByIndex(column)] = cellText(table.GetCell(row, column))
		}

		data = append(data, rowData)
	}

	table.jsonViewer.ShowRows(data, table)
}

// selectedRowsForJSON is the rows that the JSON viewer shows: the rows of the
// selection (V), the marked rows, or else the row of the cursor. The inserted
// rows have no data yet and are left out.
func (table *ResultsTable) selectedRowsForJSON(cursor int) []int {
	picked := map[int]bool{}

	if table.state.rangeAnchor != 0 {
		start, end := table.state.rangeAnchor, table.state.rangeEnd
		if start > end {
			start, end = end, start
		}

		for row := start; row <= end; row++ {
			picked[row] = true
		}
	}

	for row := range table.state.markedRows {
		picked[row] = true
	}

	if len(picked) == 0 {
		picked[cursor] = true
	}

	rows := make([]int, 0, len(picked))

	for row := range picked {
		if row <= 0 || row >= table.GetRowCount() {
			continue
		}

		if inserted, _ := table.isAnInsertedRow(row); inserted {
			continue
		}

		rows = append(rows, row)
	}

	slices.Sort(rows)

	if len(rows) == 0 {
		return []int{cursor}
	}

	return rows
}

func (table *ResultsTable) CheckIfRowIsInserted(rowID string) bool {
	for _, dmlChange := range *table.state.listOfDBChanges {
		if dmlChange.Type == models.DMLInsertType && dmlChange.PrimaryKeyInfo[0].Value == rowID {
			return true
		}
	}

	return false
}

func (table *ResultsTable) MutateInsertedRowCell(rowID string, newValue models.CellValue) {
	for i, dmlChange := range *table.state.listOfDBChanges {
		if dmlChange.PrimaryKeyInfo[0].Value == rowID && dmlChange.Type == models.DMLInsertType {
			for j, v := range dmlChange.Values {
				if v.Column == newValue.Column {
					(*table.state.listOfDBChanges)[i].Values[j] = newValue
					break
				}
			}
		}
	}
}

func (table *ResultsTable) AppendNewChange(changeType models.DMLType, rowIndex int, colIndex int, value models.CellValue) error {
	// case models.Empty:
	// placeholders = append(placeholders, "")
	databaseName := table.GetDatabaseName()
	tableName := table.GetTableName()

	dmlChangeAlreadyExists := false

	// If the column has a reference, it means it's an inserted rowIndex
	// There is maybe a better way to detect it is an inserted row
	tableCell := table.GetCell(rowIndex, colIndex)
	tableCellReference := tableCell.GetReference()

	isAnInsertedRow, _ := table.isAnInsertedRow(rowIndex)

	if isAnInsertedRow {
		if changeType == models.DMLUpdateType {
			switch value.Type {
			case models.Null, models.Empty, models.Default:
				tableCell.SetText(value.Value.(string))
				tableCell.SetStyle(tcell.StyleDefault.Italic(true))
			}
		}
		table.MutateInsertedRowCell(tableCellReference.(string), value)
		return nil
	}

	rowPrimaryKeyInfo := table.GetPrimaryKeyValue(rowIndex)

	if len(rowPrimaryKeyInfo) == 0 {
		return fmt.Errorf("primary key not found for row %d", rowIndex)
	}

	if changeType == models.DMLUpdateType {
		switch value.Type {
		case models.Null, models.Empty, models.Default:
			tableCell.SetText(value.Value.(string))
			tableCell.SetStyle(tcell.StyleDefault.Italic(true))
			tableCell.SetReference(value.Value.(string) + "&")
		}
	}

	for i, dmlChange := range *table.state.listOfDBChanges {
		changeExistOnSameCell := false

		for _, value := range dmlChange.Values {
			if value.TableRowIndex == rowIndex && value.TableColumnIndex == colIndex {
				changeExistOnSameCell = true
				break
			}
		}

		if dmlChange.Table == tableName && dmlChange.Type == changeType && changeExistOnSameCell {
			dmlChangeAlreadyExists = true

			changeForColExists := false
			valueIndex := -1

			for j, v := range dmlChange.Values {
				if v.Column == value.Column {
					changeForColExists = true
					valueIndex = j
					break
				}
			}

			switch changeType {
			case models.DMLUpdateType:
				originalValue := table.GetRecords()[rowIndex][colIndex]

				if changeForColExists {
					if originalValue == value.Value {
						if len((*table.state.listOfDBChanges)[i].Values) == 1 {
							*table.state.listOfDBChanges = append((*table.state.listOfDBChanges)[:i], (*table.state.listOfDBChanges)[i+1:]...)
						} else {
							(*table.state.listOfDBChanges)[i].Values = append((*table.state.listOfDBChanges)[i].Values[:valueIndex], (*table.state.listOfDBChanges)[i].Values[valueIndex+1:]...)
						}
						table.SetCellColor(rowIndex, colIndex, app.Styles.PrimitiveBackgroundColor)
					} else {
						(*table.state.listOfDBChanges)[i].Values[valueIndex] = value
					}
				} else {
					(*table.state.listOfDBChanges)[i].Values = append((*table.state.listOfDBChanges)[i].Values, value)
					table.SetCellColor(rowIndex, colIndex, app.Styles.TableChangeColor)
				}

			case models.DMLDeleteType:
				*table.state.listOfDBChanges = append((*table.state.listOfDBChanges)[:i], (*table.state.listOfDBChanges)[i+1:]...)
				table.SetRowColor(rowIndex, app.Styles.PrimitiveBackgroundColor)
			}
		}
	}

	if !dmlChangeAlreadyExists {
		switch changeType {
		case models.DMLDeleteType:
			table.SetRowColor(rowIndex, app.Styles.TableDeleteColor)
		case models.DMLUpdateType:
			tableCell.SetStyle(tcell.StyleDefault.Background(app.Styles.TableChangeColor))
			table.SetCellColor(rowIndex, colIndex, app.Styles.TableChangeColor)
		}

		newDMLChange := models.DBDMLChange{
			Type:           changeType,
			Database:       databaseName,
			Table:          tableName,
			Values:         []models.CellValue{value},
			PrimaryKeyInfo: rowPrimaryKeyInfo,
		}

		switch changeType {
		case models.DMLUpdateType:
			usage.Feature(telemetry.RowUpdate)
		case models.DMLDeleteType:
			usage.Feature(telemetry.RowDelete)
		}
		*table.state.listOfDBChanges = append(*table.state.listOfDBChanges, newDMLChange)
	}

	return nil
}

func (table *ResultsTable) GetPrimaryKeyValue(rowIndex int) []models.PrimaryKeyInfo {
	primaryKeyColumnNames := table.GetPrimaryKeyColumnNames()

	info := []models.PrimaryKeyInfo{}

	if len(primaryKeyColumnNames) == 0 {
		allRecords := table.GetRecords()
		// Unsaved-new-row deletions shrink the record slice while the
		// caller still passes the original rowIndex; without these
		// guards lazysql panicked with 'index out of range' instead of
		// no-op'ing the second delete.
		if len(allRecords) == 0 || rowIndex < 0 || rowIndex >= len(allRecords) {
			return info
		}
		columns := allRecords[0]
		row := allRecords[rowIndex]
		for i, colName := range columns {
			if i >= len(row) {
				break
			}
			info = append(info, models.PrimaryKeyInfo{Name: colName, Value: row[i]})
		}
		return info
	}

	for _, primaryKeyColumnName := range primaryKeyColumnNames {
		columnIndex := table.GetColumnIndexByName(primaryKeyColumnName)
		records := table.GetRecords()
		if rowIndex < 0 || rowIndex >= len(records) {
			continue
		}
		row := records[rowIndex]
		if columnIndex < 0 || columnIndex >= len(row) {
			continue
		}
		primaryKeyValue := row[columnIndex]

		info = append(info, models.PrimaryKeyInfo{Name: primaryKeyColumnName, Value: primaryKeyValue})
	}

	return info
}

func (table *ResultsTable) SetRowColor(rowIndex int, color tcell.Color) {
	for i := 0; i < table.GetColumnCount(); i++ {
		table.GetCell(rowIndex, i).SetBackgroundColor(color)
	}
}

func (table *ResultsTable) SetCellColor(rowIndex int, colIndex int, color tcell.Color) {
	table.GetCell(rowIndex, colIndex).SetBackgroundColor(color)
}

// startColumnRange begins selecting cells sideways in a row.
func (table *ResultsTable) startColumnRange(row, col int) {
	table.state.colRangeActive = true
	table.state.colRangeAnchor = col
	table.state.colRangeRow = row
	table.previewColumnRange(row, col)
}

// previewColumnRange paints the cells between the anchor and the cursor. The
// selection belongs to one row: leaving the row ends it.
func (table *ResultsTable) previewColumnRange(row, col int) {
	if !table.state.colRangeActive {
		return
	}

	if row != table.state.colRangeRow {
		table.cancelColumnRange()
		return
	}

	table.restoreColumnRangeCells()
	table.state.colRangeCells = map[int]rowCellPresentation{}

	start, end := table.state.colRangeAnchor, col
	if start > end {
		start, end = end, start
	}

	for c := start; c <= end && c < table.GetColumnCount(); c++ {
		cell := table.GetCell(row, c)
		if cell == nil {
			continue
		}

		table.state.colRangeCells[c] = rowCellPresentation{cell.Style, cell.BackgroundColor, cell.Transparent}
		cell.SetBackgroundColor(app.Styles.TableMarkedColor)
	}
}

func (table *ResultsTable) restoreColumnRangeCells() {
	for col, original := range table.state.colRangeCells {
		if cell := table.GetCell(table.state.colRangeRow, col); cell != nil {
			cell.Style = original.style
			cell.BackgroundColor = original.background
			cell.Transparent = original.transparent
		}
	}
	table.state.colRangeCells = nil
}

func (table *ResultsTable) cancelColumnRange() {
	table.restoreColumnRangeCells()
	table.state.colRangeActive = false
}

// selectedColumns is the columns that commands act on in the cursor's row:
// the sideways selection when there is one, otherwise the cursor's column.
func (table *ResultsTable) selectedColumns(col int) []int {
	if !table.state.colRangeActive {
		return []int{col}
	}

	start, end := table.state.colRangeAnchor, col
	if start > end {
		start, end = end, start
	}

	columns := make([]int, 0, end-start+1)
	for c := start; c <= end && c < table.GetColumnCount(); c++ {
		columns = append(columns, c)
	}

	return columns
}

// columnRangeToText renders the sideways selection as tab separated values.
func (table *ResultsTable) columnRangeToText(row, col int) string {
	values := []string{}
	for _, c := range table.selectedColumns(col) {
		values = append(values, table.getRawCellValue(row, c))
	}

	return strings.Join(values, "\t")
}

// queryTarget is the table that the rows on the screen come from, which is
// what an UPDATE or a DELETE of them has to name.
type queryTarget struct {
	database    string
	table       string
	primaryKeys []string
}

// withQueryTarget finds the table of the rows on the screen and calls use with
// it on the UI goroutine. The records of a table know their table. The result
// of a query is only known by its SELECT: of the tables it names, the one whose
// primary key is in the result and that holds the given columns is the table
// of the rows. That is asked of the database, off the UI goroutine.
func (table *ResultsTable) withQueryTarget(columns []string, use func(target queryTarget)) {
	if table.Home == nil {
		return
	}

	if table.Editor == nil {
		if table.Menu == nil || table.Menu.GetSelectedOption() != 1 || table.GetTableName() == "" {
			table.SetError("Open the records of a table to make this query", nil)
			return
		}

		use(queryTarget{database: table.GetDatabaseName(), table: table.GetTableName(), primaryKeys: table.GetPrimaryKeyColumnNames()})
		return
	}

	refs := sqlstmt.Tables(table.state.lastEditorQuery)
	records := table.GetRecords()
	if len(refs) == 0 || len(records) == 0 {
		table.SetError("The rows are not from a SELECT on a table, so there is no table to make this query for", nil)
		return
	}

	database := table.state.lastEditorDatabase
	if database == "" {
		database = table.GetDatabaseName()
	}
	headers := records[0]

	go func() {
		ctx := app.App.Context()

		var found *queryTarget
		for _, ref := range refs[:min(len(refs), maxQueryTables)] {
			target, ok := table.queryTargetOf(ref, database)
			if !ok {
				continue
			}

			keys, err := table.DBDriver.GetPrimaryKeyColumnNames(ctx, target.database, target.table)
			if err != nil || len(keys) == 0 || !containsAll(headers, keys) {
				continue
			}

			if len(columns) > 0 {
				rows, err := table.DBDriver.GetTableColumns(ctx, target.database, target.table)
				if err != nil || !containsAll(editorColumnNames(rows), columns) {
					continue
				}
			}

			target.primaryKeys = keys
			found = &target
			break
		}

		// One table without its key in the result: the row itself is the key.
		if found == nil && len(refs) == 1 {
			if target, ok := table.queryTargetOf(refs[0], database); ok {
				found = &target
			}
		}

		App.QueueUpdateDraw(func() {
			if found == nil {
				table.SetError("None of the tables of this query has its primary key in the result: add the key column (id) to the SELECT", nil)
				return
			}

			use(*found)
		})
	}()
}

// maxQueryTables is how many tables of a query are looked at.
const maxQueryTables = 8

// queryTargetOf names a table of a query the way the driver wants it: with its
// schema for the databases that have them, or with the database for the ones
// that do not.
func (table *ResultsTable) queryTargetOf(ref sqlstmt.Ref, database string) (queryTarget, bool) {
	if !table.DBDriver.UseSchemas() {
		if ref.Schema != "" {
			database = ref.Schema
		}
		return queryTarget{database: database, table: ref.Name}, true
	}

	schema := ref.Schema
	if schema == "" {
		schema = defaultSchema(table.DBDriver.GetProvider())
	}
	if schema == "" {
		return queryTarget{}, false
	}

	return queryTarget{database: database, table: schema + "." + ref.Name}, true
}

// containsAll reports whether every one of wanted is in names.
func containsAll(names, wanted []string) bool {
	for _, name := range wanted {
		if !slices.Contains(names, name) {
			return false
		}
	}

	return true
}

// defaultSchema is the schema a table without one is in.
func defaultSchema(provider string) string {
	switch provider {
	case drivers.DriverPostgres:
		return "public"
	case drivers.DriverMSSQL:
		return "dbo"
	}

	return ""
}

// openUpdateQuery opens a new SQL editor tab with an UPDATE statement for the
// row of the cursor. It sets the selected cells (the cursor's cell without a
// selection) to their current values, so only the values are left to change.
// The statement is made by the driver, like the ones of pending changes.
func (table *ResultsTable) openUpdateQuery(row, col int) {
	records := table.GetRecords()
	if row <= 0 || row >= len(records) {
		return
	}

	headers, rowValues := records[0], records[row]

	values := []models.CellValue{}
	for _, c := range table.selectedColumns(col) {
		value := models.CellValue{
			Type:             models.String,
			Value:            table.getRawCellValue(row, c),
			Column:           table.GetColumnNameByIndex(c),
			TableColumnIndex: c,
			TableRowIndex:    row,
		}

		if reference, ok := table.GetCell(row, c).GetReference().(string); ok {
			switch reference {
			case "NULL&":
				value.Type = models.Null
			case "EMPTY&":
				value.Type = models.Empty
			case "DEFAULT&":
				value.Type = models.Default
			}
		}

		values = append(values, value)
	}

	columns := make([]string, 0, len(values))
	for _, value := range values {
		columns = append(columns, value.Column)
	}

	table.withQueryTarget(columns, func(target queryTarget) {
		query, err := table.DBDriver.DMLChangeToQueryString(models.DBDMLChange{
			Type:           models.DMLUpdateType,
			Database:       target.database,
			Table:          target.table,
			Values:         values,
			PrimaryKeyInfo: primaryKeyInfo(headers, rowValues, target.primaryKeys),
		})
		if err != nil {
			table.SetError(err.Error(), nil)
			return
		}

		table.cancelColumnRange()
		table.Home.openQueryTab("UPDATE "+target.table, formatUpdateQuery(query))
	})
}

// openDeleteQuery opens a new SQL editor tab with a DELETE statement for the
// row of the cursor, or for the rows of the selection or the marked rows. The
// statement is only written; it is the person who runs it.
func (table *ResultsTable) openDeleteQuery(row int) {
	records := table.GetRecords()
	if row <= 0 || row >= len(records) {
		return
	}

	rows := []int{row}
	switch {
	case table.state.rangeAnchor != 0:
		start, end := table.state.rangeAnchor, table.state.rangeEnd
		if start > end {
			start, end = end, start
		}
		rows = rows[:0]
		for r := start; r <= end; r++ {
			rows = append(rows, r)
		}
	case len(table.state.markedRows) > 0:
		rows = rows[:0]
		for r := range table.state.markedRows {
			rows = append(rows, r)
		}
		slices.Sort(rows)
	}

	rows = slices.DeleteFunc(rows, func(r int) bool { return r <= 0 || r >= len(records) })
	if len(rows) == 0 {
		return
	}

	headers := records[0]
	picked := make([][]string, 0, len(rows))
	for _, r := range rows {
		picked = append(picked, records[r])
	}

	table.withQueryTarget(nil, func(target queryTarget) {
		queries := make([]string, 0, len(picked))
		for _, values := range picked {
			query, err := table.DBDriver.DMLChangeToQueryString(models.DBDMLChange{
				Type:           models.DMLDeleteType,
				Database:       target.database,
				Table:          target.table,
				PrimaryKeyInfo: primaryKeyInfo(headers, values, target.primaryKeys),
			})
			if err != nil {
				table.SetError(err.Error(), nil)
				return
			}

			queries = append(queries, formatDeleteQuery(query))
		}

		table.cancelRowRange()
		table.Home.openQueryTab("DELETE "+target.table, strings.Join(queries, "\n\n"))
	})
}

// formatUpdateQuery puts SET and WHERE of an UPDATE statement on their own
// lines and ends it with a semicolon.
func formatUpdateQuery(query string) string {
	query = strings.TrimSuffix(strings.TrimSpace(query), ";")

	setAt := strings.Index(query, " SET ")
	if setAt < 0 {
		return query + ";"
	}

	head, rest := query[:setAt], query[setAt+len(" SET "):]
	if whereAt := strings.LastIndex(rest, " WHERE "); whereAt >= 0 {
		return head + "\nSET " + rest[:whereAt] + "\nWHERE " + rest[whereAt+len(" WHERE "):] + ";"
	}

	return head + "\nSET " + rest + ";"
}

// toggleRowMark adds or removes a row from the selection used by Copy.
// The header row (index 0) can never be marked.
func (table *ResultsTable) toggleRowMark(rowIndex int) {
	if rowIndex <= 0 || rowIndex >= table.GetRowCount() {
		return
	}

	if table.state.markedRows == nil {
		table.state.markedRows = map[int]bool{}
	}

	if table.state.markedRows[rowIndex] {
		delete(table.state.markedRows, rowIndex)
		table.SetRowColor(rowIndex, app.Styles.PrimitiveBackgroundColor)
		// Restore any change/delete highlighting the row had before it was marked.
		table.colorChangedCells()
	} else {
		table.state.markedRows[rowIndex] = true
		table.SetRowColor(rowIndex, app.Styles.TableMarkedColor)
	}
}

// markRowRange adds both endpoints and every row between them without removing
// marks outside the range.
func (table *ResultsTable) markRowRange(start, end int) {
	if start > end {
		start, end = end, start
	}
	for row := max(start, 1); row <= end && row < table.GetRowCount(); row++ {
		if !table.state.markedRows[row] {
			table.toggleRowMark(row)
		}
	}
}

// previewRowRange highlights the inclusive visual range without changing the
// individually marked rows. Remember original styles and transparency so Esc
// restores normal, updated, deleted and inserted cells exactly.
func (table *ResultsTable) previewRowRange(end int) {
	if table.state.rangeAnchor == 0 || end <= 0 || end >= table.GetRowCount() {
		return
	}
	table.restoreRowRangeCells()
	table.state.rangeEnd = end
	table.state.rangeCells = map[int][]rowCellPresentation{}
	start := table.state.rangeAnchor
	if start > end {
		start, end = end, start
	}
	for row := start; row <= end; row++ {
		original := make([]rowCellPresentation, table.GetColumnCount())
		for col := range original {
			cell := table.GetCell(row, col)
			original[col] = rowCellPresentation{cell.Style, cell.BackgroundColor, cell.Transparent}
		}
		table.state.rangeCells[row] = original
		table.SetRowColor(row, app.Styles.TableMarkedColor)
	}
}

func (table *ResultsTable) restoreRowRangeCells() {
	for row, originals := range table.state.rangeCells {
		for col, original := range originals {
			if cell := table.GetCell(row, col); cell != nil {
				cell.Style = original.style
				cell.BackgroundColor = original.background
				cell.Transparent = original.transparent
			}
		}
	}
	table.state.rangeCells = nil
}

func (table *ResultsTable) cancelRowRange() {
	table.restoreRowRangeCells()
	table.state.rangeAnchor = 0
	table.state.rangeEnd = 0
}

// clearRowMarks drops every marked row and visual range on rebuild.
func (table *ResultsTable) clearRowMarks() {
	table.cancelRowRange()
	table.cancelColumnRange()
	table.state.markedRows = map[int]bool{}
}

// GetMarkedRowIndexes returns the marked row indexes ordered from top to bottom.
func (table *ResultsTable) GetMarkedRowIndexes() []int {
	indexes := make([]int, 0, len(table.state.markedRows))
	for rowIndex := range table.state.markedRows {
		indexes = append(indexes, rowIndex)
	}
	slices.Sort(indexes)
	return indexes
}

// markedRowsToText renders the marked rows as tab separated values, one row
// per line, ordered from top to bottom. Out of range indexes are skipped so a
// stale mark can never cause a panic.
func (table *ResultsTable) markedRowsToText() string {
	columnCount := table.GetColumnCount()
	rowCount := table.GetRowCount()

	var builder strings.Builder
	wroteRow := false

	for _, rowIndex := range table.GetMarkedRowIndexes() {
		if rowIndex <= 0 || rowIndex >= rowCount {
			continue
		}

		if wroteRow {
			_ = builder.WriteByte('\n')
		}

		for columnIndex := 0; columnIndex < columnCount; columnIndex++ {
			if columnIndex > 0 {
				_ = builder.WriteByte('\t')
			}
			_, _ = builder.WriteString(table.getRawCellValue(rowIndex, columnIndex))
		}

		wroteRow = true
	}

	return builder.String()
}

func (table *ResultsTable) appendNewRow() {
	dbColumns := table.GetColumns()
	newRowTableIndex := table.GetRowCount()
	newRowUUID := uuid.New().String()
	newRow := make([]models.CellValue, len(dbColumns)-1)

	for i, column := range dbColumns {
		if i != 0 { // Skip the first row because they are the column names (e.x "Field", "Type", "Null", "Key", "Default", "Extra")
			newRow[i-1] = models.CellValue{Type: models.Default, Column: column[0], Value: "DEFAULT", TableRowIndex: newRowTableIndex, TableColumnIndex: i}
		}
	}

	newInsert := models.DBDMLChange{
		Type:           models.DMLInsertType,
		Database:       table.GetDatabaseName(),
		Table:          table.GetTableName(),
		Values:         newRow,
		PrimaryKeyInfo: []models.PrimaryKeyInfo{{Name: "", Value: newRowUUID}},
	}

	usage.Feature(telemetry.RowInsert)
	*table.state.listOfDBChanges = append(*table.state.listOfDBChanges, newInsert)

	table.AppendNewRow(newRow, newRowTableIndex, newRowUUID)

	_, firstVisibleColumn := table.GetSelection()
	table.StartEditingCell(newRowTableIndex, firstVisibleColumn, nil)
}

func (table *ResultsTable) duplicateRow() {
	row, _ := table.GetSelection()
	if row <= 0 { // ignorer l'en-tête
		return
	}

	dbColumns := table.GetColumns()
	newRowTableIndex := row + 1 // table.GetRowCount()
	newRowUUID := uuid.New().String()
	newRow := make([]models.CellValue, len(dbColumns)-1)

	for i, column := range dbColumns {
		if i != 0 { // Skip the first row because they are the column names (e.x "Field", "Type", "Null", "Key", "Default", "Extra")
			origCell := table.GetCell(row, i-1)
			newRow[i-1] = models.CellValue{Type: models.String, Column: column[0], Value: cellText(origCell), TableRowIndex: newRowTableIndex, TableColumnIndex: i}
		}
	}

	newInsert := models.DBDMLChange{
		Type:           models.DMLInsertType,
		Database:       table.GetDatabaseName(),
		Table:          table.GetTableName(),
		Values:         newRow,
		PrimaryKeyInfo: []models.PrimaryKeyInfo{{Name: "", Value: newRowUUID}},
	}

	usage.Feature(telemetry.RowInsert)
	*table.state.listOfDBChanges = append(*table.state.listOfDBChanges, newInsert)

	table.InsertRow(newRowTableIndex)

	table.AppendNewRow(newRow, newRowTableIndex, newRowUUID)

	_, firstVisibleColumn := table.GetSelection()
	table.StartEditingCell(newRowTableIndex, firstVisibleColumn, nil)
}

func (table *ResultsTable) search() {
	if table.Editor != nil {
		table.openResultSearch()
		return
	}

	App.SetFocus(table.Filter.Input)
	table.RemoveHighlightTable()
	table.Filter.HighlightLocal()
	table.SetIsFiltering(true)

	if table.Filter.Input.GetText() == "/" {
		go table.Filter.Input.SetText("")
	}

	table.Filter.Input.SetAutocompleteFunc(func(currentText string) []string {
		split := strings.Split(currentText, " ")
		comparators := []string{
			"=", "!=",
			">", "<",
			">=", "<=",
			"between", "not between",
			"ilike", "not ilike",
			"in", "not in",
			"is", "is not",
			"like", "not like",
			"regexp", "not regexp",
		}

		matches := []string{}

		switch len(split) {
		case 1:
			cols := table.GetColumns()
			if len(cols) > 1 {
				for _, col := range cols[1:] {
					matches = append(matches, col[0])
				}
			}

		case 2:
			for _, comparator := range comparators {
				if strings.HasPrefix(comparator, split[1]) {
					matches = append(matches, fmt.Sprintf("%s %s", split[0], comparator))
				}
			}

		case 3:
			switch split[1] {
			case "not":
				comparators = []string{"between", "ilike", "in", "like", "regexp"}
			case "is":
				comparators = []string{"not", "null"}
			default:
				return matches
			}
			for _, comparator := range comparators {
				if strings.HasPrefix(comparator, split[2]) {
					matches = append(matches, fmt.Sprintf("%s %s %s", split[0], split[1], comparator))
				}
			}

		case 4:
			switch split[2] {
			case "not":
				comparators = []string{"null"}
			case "is":
				comparators = []string{"not", "null"}
			default:
				return matches
			}
			for _, comparator := range comparators {
				if strings.HasPrefix(comparator, split[3]) {
					matches = append(matches,
						fmt.Sprintf("%s %s %s %s", split[0], split[1], split[2], comparator),
					)
				}
			}
		}

		return matches
	})

	table.Filter.Input.SetAutocompletedFunc(func(text string, _ int, source int) bool {
		if source != tview.AutocompletedNavigate {
			inputText := strings.Split(table.Filter.Input.GetText(), " ")

			if len(inputText) == 1 {
				table.Filter.Input.SetText(fmt.Sprintf("%s =", text))
			} else if len(inputText) == 2 {
				table.Filter.Input.SetText(fmt.Sprintf("%s %s", inputText[0], text))
			}

			table.Filter.Input.SetText(text)
		}
		return source == tview.AutocompletedEnter || source == tview.AutocompletedClick
	})

	table.SetInputCapture(nil)
}

func (table *ResultsTable) FinishSettingValue() {
	table.SetIsEditing(false)
	table.SetInputCapture(table.tableInputCapture)
	App.SetFocus(table)
}

func (table *ResultsTable) GetItalicStyle() tcell.Style {
	return tcell.StyleDefault.Foreground(tview.Styles.InverseTextColor).Italic(true)
}

func (table *ResultsTable) ShowSidebar(show bool) {
	table.state.showSidebar = show

	if show {
		table.UpdateSidebar()

		if App.Config().SidebarOverlay {
			table.Page.SendToFront(pageNameSidebar)
			table.Page.ShowPage(pageNameSidebar)
		} else {
			table.SidebarContainer.AddItem(table.Sidebar, 0, 1, true)
		}
	} else {
		if App.Config().SidebarOverlay {
			table.Page.HidePage(pageNameSidebar)
		} else {
			table.SidebarContainer.RemoveItem(table.Sidebar)
		}
		App.SetFocus(table)
	}
}

func (table *ResultsTable) handleForeignKeyEnter(selectedRowIndex, selectedColumnIndex int) bool {
	if selectedRowIndex <= 0 {
		return false
	}

	if table.Menu != nil && table.Menu.GetSelectedOption() != 1 {
		return false
	}

	if !table.IsForeignKeyJumpSupportedProvider() {
		return false
	}

	columnName := table.GetColumnNameByIndex(selectedColumnIndex)
	if columnName == "" {
		return false
	}

	if !table.isForeignKeyColumn(columnName) {
		return false
	}

	target, ok := table.getForeignKeyJumpTarget(columnName)
	if !ok {
		return true
	}

	rawValue := table.getRawCellValue(selectedRowIndex, selectedColumnIndex)
	if !isNavigableForeignKeyValue(rawValue) {
		return true
	}

	if table.Home == nil || table.Filter == nil {
		return true
	}

	where := table.foreignKeyWhereClause(target.ReferencedColumn, rawValue)
	usage.Feature(telemetry.ForeignKeyJump)
	table.Home.ShowTableWithFilter(table.GetDatabaseName(), target.ReferencedTable, where)

	return true
}

// foreignKeyWhereClause builds the filter that selects the rows whose column
// equals the given raw cell value. Both foreign key jump directions use it.
func (table *ResultsTable) foreignKeyWhereClause(column, rawValue string) string {
	return fmt.Sprintf("WHERE %s = '%s'", table.DBDriver.FormatReference(column), escapeSingleQuotes(rawValue))
}

// handleReverseForeignKeyJump opens a picker with the tables that reference the
// selected row and, once one is chosen, opens it filtered to that row.
func (table *ResultsTable) handleReverseForeignKeyJump(selectedRowIndex int) {
	if selectedRowIndex <= 0 {
		return
	}

	// Query results from the editor have no table name and no menu.
	if table.Menu == nil || table.Menu.GetSelectedOption() != 1 || table.GetTableName() == "" {
		return
	}

	if !table.IsForeignKeyJumpSupportedProvider() {
		return
	}

	if table.Home == nil {
		return
	}

	// Reverse foreign-key discovery can be expensive on large MySQL catalogs.
	// Keep it off the Records path, and reuse its connection-scoped cache.
	if table.GetMetadataState(MetadataReferencingTables) != MetadataReady && table.state.referencingTables == nil {
		identity := table.metadataIdentityGenerationValue()
		database, name := table.GetDatabaseName(), table.GetTableName()
		table.metadataApplyMu.Lock()
		ctx := table.metadataContextForIdentityLocked(identity)
		key, done := table.requestMetadataWithContext(ctx, database, name, MetadataReferencingTables)
		table.metadataApplyMu.Unlock()
		go func() {
			if done != nil {
				<-done
			}
			table.queueMetadataUpdate(func() {
				if !table.isCurrentMetadataIdentity(identity, database, name) {
					return
				}
				status, value, err := table.metadataCacheForTable().result(key)
				if status != MetadataReady && status != MetadataFailed {
					return
				}
				table.applyMetadataResultForIdentity(identity, database, name, MetadataReferencingTables, status, value, err)
				if err != nil {
					table.SetError("Failed to load referencing tables: "+err.Error(), nil)
					return
				}
				// Use the current row, not an index captured before a refresh.
				row, _ := table.GetSelection()
				table.handleReverseForeignKeyJump(row)
			})
		}()
		return
	}
	entries, err := table.getReferencingEntries()
	if err != nil {
		table.SetError(err.Error(), nil)
		return
	}
	if len(entries) == 0 {
		table.SetError("No table references this table", nil)
		return
	}

	navigableEntries := make([]referencingTableEntry, 0, len(entries))
	navigableValues := make([]string, 0, len(entries))

	for _, entry := range entries {
		columnIndex := table.GetColumnIndexByName(entry.ReferencedColumn)
		if columnIndex < 0 {
			continue
		}

		rawValue := table.getRawCellValue(selectedRowIndex, columnIndex)
		if !isNavigableForeignKeyValue(rawValue) {
			continue
		}

		navigableEntries = append(navigableEntries, entry)
		navigableValues = append(navigableValues, rawValue)
	}

	if len(navigableEntries) == 0 {
		table.SetError("The selected row has no key value that referencing tables can be filtered by", nil)
		return
	}

	// MSSQL does not expose schemas in the tree yet, but reverse lookups can
	// return referencing tables from any schema. Preserve that schema so a
	// same-named table in the default schema cannot be opened by mistake.
	useSchemas := useQualifiedReferencingTables(table.DBDriver.UseSchemas(), table.DBDriver.GetProvider())

	closePicker := func() {
		mainPages.RemovePage(pageNameReferencingTables)
		App.SetFocus(table)
	}

	picker := NewReferencingTablesList(navigableEntries, useSchemas, func(index int) {
		closePicker()

		entry := navigableEntries[index]
		where := table.foreignKeyWhereClause(entry.Column, navigableValues[index])

		usage.Feature(telemetry.ReverseForeignKeyJump)
		table.Home.ShowTableWithFilter(table.GetDatabaseName(), entry.QualifiedTable(useSchemas), where)
	}, closePicker)

	mainPages.AddPage(pageNameReferencingTables, picker, true, true)
	App.SetFocus(picker.GetTable())
}

func (table *ResultsTable) getReferencingEntries() ([]referencingTableEntry, error) {
	if table.state.referencingTablesError != nil {
		return nil, fmt.Errorf("failed to load referencing tables: %w", table.state.referencingTablesError)
	}

	return buildReferencingEntries(table.state.referencingTables), nil
}

func (table *ResultsTable) foreignKeyCellMapKey(rowIndex, columnIndex int) string {
	return strconv.Itoa(rowIndex) + ":" + strconv.Itoa(columnIndex)
}

func (table *ResultsTable) shouldShowForeignKeyMarker(rowIndex, columnIndex int, rawValue string) bool {
	return table.foreignKeyColumnMarked(columnIndex) && table.foreignKeyCellMarked(rowIndex, columnIndex, rawValue)
}

// foreignKeyColumnMarked tells whether the values of a column are marked as
// links to another table. It does not depend on the row, so a loop over the
// cells asks it once for each column (see foreignKeyMarkedColumns).
func (table *ResultsTable) foreignKeyColumnMarked(columnIndex int) bool {
	if table.Menu != nil && table.Menu.GetSelectedOption() != 1 {
		return false
	}

	if !table.IsForeignKeyJumpSupportedProvider() {
		return false
	}

	columnName := table.GetColumnNameByIndex(columnIndex)
	if columnName == "" || !table.isForeignKeyColumn(columnName) {
		return false
	}

	_, ok := table.getForeignKeyJumpTarget(columnName)

	return ok
}

// foreignKeyMarkedColumns is foreignKeyColumnMarked for every column of the
// table. Finding the name of a column looks through the columns, so asking
// for every cell of a page of rows made loading it quadratic in the columns.
func (table *ResultsTable) foreignKeyMarkedColumns(count int) []bool {
	marked := make([]bool, count)

	if table.Menu != nil && table.Menu.GetSelectedOption() != 1 {
		return marked
	}

	if !table.IsForeignKeyJumpSupportedProvider() || len(table.state.foreignKeyColumns) == 0 {
		return marked
	}

	for column := range marked {
		marked[column] = table.foreignKeyColumnMarked(column)
	}

	return marked
}

// foreignKeyCellMarked is the part of the check that is about the cell: it has
// to hold a value to go to, and not be a row or a value that was changed.
func (table *ResultsTable) foreignKeyCellMarked(rowIndex, columnIndex int, rawValue string) bool {
	if !isNavigableForeignKeyValue(rawValue) {
		return false
	}

	if isInsertedRow, _ := table.isAnInsertedRow(rowIndex); isInsertedRow {
		return false
	}

	cell := table.GetCell(rowIndex, columnIndex)
	if cell != nil {
		switch cell.BackgroundColor {
		case app.Styles.TableDeleteColor, app.Styles.TableChangeColor, app.Styles.TableInsertColor:
			return false
		}
	}

	return true
}

func (table *ResultsTable) getRawCellValue(rowIndex, columnIndex int) string {
	// Only a few cells have a value kept apart from their text; most tables
	// have none, and then there is no key to make.
	if len(table.state.fkRawCellValues) > 0 {
		key := table.foreignKeyCellMapKey(rowIndex, columnIndex)
		if value, ok := table.state.fkRawCellValues[key]; ok {
			return value
		}
	}

	cell := table.GetCell(rowIndex, columnIndex)
	if cell == nil {
		return ""
	}

	return cellText(cell)
}

// cellText returns the value shown in a results cell. Cell text is stored
// tview-escaped so values like "[red]" or `["x"]` are not parsed as style or
// region tags; this undoes that escaping.
func cellText(cell *tview.TableCell) string {
	return unescapeText(cell.Text)
}

func (table *ResultsTable) isForeignKeyColumn(columnName string) bool {
	return table.state.foreignKeyColumns[columnName]
}

func (table *ResultsTable) getForeignKeyJumpTarget(columnName string) (foreignKeyJumpTarget, bool) {
	target, ok := table.state.foreignKeyJumpTargets[columnName]
	return target, ok
}

func (table *ResultsTable) rebuildForeignKeyJumpMetadata() {
	table.state.foreignKeyColumns = map[string]bool{}
	table.state.foreignKeyJumpTargets = map[string]foreignKeyJumpTarget{}

	if !table.IsForeignKeyJumpSupportedProvider() {
		return
	}

	if len(table.GetForeignKeys()) <= 1 {
		return
	}

	provider := table.DBDriver.GetProvider()
	headers := table.GetForeignKeys()[0]
	columnNameIndex, okColumn := foreignKeyHeaderIndex(headers, provider, "column_name", "from")
	foreignTableSchemaIndex, _ := foreignKeyHeaderIndex(headers, provider, "foreign_table_schema")
	referencedTableIndex, okTable := foreignKeyHeaderIndex(headers, provider, "foreign_table_name", "table", "referenced_table")
	referencedColumnIndex, okReferencedColumn := foreignKeyHeaderIndex(headers, provider, "foreign_column_name", "to", "referenced_column")
	constraintIndex, okConstraint := foreignKeyHeaderIndex(headers, provider, "constraint_name", "id")
	if !okColumn || !okTable || !okReferencedColumn || !okConstraint {
		return
	}

	constraintCounts := map[string]int{}
	for _, row := range table.GetForeignKeys()[1:] {
		if constraintIndex >= len(row) {
			continue
		}
		constraintName := strings.TrimSpace(row[constraintIndex])
		if constraintName == "" {
			continue
		}
		constraintCounts[constraintName]++
	}

	for _, row := range table.GetForeignKeys()[1:] {
		if columnNameIndex >= len(row) || referencedTableIndex >= len(row) || referencedColumnIndex >= len(row) || constraintIndex >= len(row) {
			continue
		}

		constraintName := strings.TrimSpace(row[constraintIndex])
		if constraintName == "" || constraintCounts[constraintName] != 1 {
			continue
		}

		columnName := strings.TrimSpace(row[columnNameIndex])
		foreignTableSchema := ""
		if foreignTableSchemaIndex >= 0 && foreignTableSchemaIndex < len(row) {
			foreignTableSchema = strings.TrimSpace(row[foreignTableSchemaIndex])
		}
		referencedTable := strings.TrimSpace(row[referencedTableIndex])
		referencedColumn := strings.TrimSpace(row[referencedColumnIndex])

		if columnName == "" || referencedTable == "" || referencedColumn == "" {
			continue
		}

		table.state.foreignKeyColumns[columnName] = true
		table.state.foreignKeyJumpTargets[columnName] = foreignKeyJumpTarget{
			ReferencedTable:  table.normalizeForeignKeyReferencedTable(referencedTable, foreignTableSchema),
			ReferencedColumn: referencedColumn,
		}
	}
}

func (table *ResultsTable) normalizeForeignKeyReferencedTable(referencedTable string, foreignTableSchema string) string {
	provider := table.DBDriver.GetProvider()
	if provider == drivers.DriverPostgres {
		if strings.Contains(referencedTable, ".") {
			return referencedTable
		}

		if foreignTableSchema != "" {
			return foreignTableSchema + "." + referencedTable
		}

		currentTable := table.GetTableName()
		if strings.Contains(currentTable, ".") {
			schema := strings.SplitN(currentTable, ".", 2)[0]
			if schema != "" {
				return schema + "." + referencedTable
			}
		}
	}

	return referencedTable
}

func (table *ResultsTable) IsForeignKeyJumpSupportedProvider() bool {
	provider := table.DBDriver.GetProvider()
	return provider == drivers.DriverPostgres || provider == drivers.DriverSqlite || provider == drivers.DriverMSSQL
}

func foreignKeyHeaderIndex(headers []string, provider string, keys ...string) (int, bool) {
	for i, header := range headers {
		normalized := strings.ToLower(strings.TrimSpace(header))
		for _, key := range keys {
			if normalized == key {
				return i, true
			}
		}
	}

	if provider == drivers.DriverPostgres {
		for i, header := range headers {
			normalized := strings.ToLower(strings.TrimSpace(header))
			for _, key := range keys {
				if strings.Contains(normalized, key) {
					return i, true
				}
			}
		}
	}

	return -1, false
}

func isNavigableForeignKeyValue(value string) bool {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return false
	}

	switch strings.ToUpper(trimmed) {
	case "NULL", "EMPTY", "DEFAULT", "NULL&", "EMPTY&", "DEFAULT&":
		return false
	default:
		return true
	}
}

func escapeSingleQuotes(value string) string {
	return strings.ReplaceAll(value, "'", "''")
}

func (table *ResultsTable) UpdateSidebar() {
	table.state.sidebarStale = false

	columns := table.GetColumns()
	selectedRow, _ := table.GetSelection()

	if selectedRow <= 0 {
		return
	}

	overlay := App.Config().SidebarOverlay
	if overlay {
		table.recomputeSidebarPosition()
	}

	table.Sidebar.Clear()

	isRecordsTab := table.Menu == nil || table.Menu.GetSelectedOption() == 1

	// The width is the same for every column, and the edits that wait are
	// the same for every column: the changes were searched for each of them.
	sidebarWidth := table.getSidebarWidth()
	pending := table.pendingEditsOfRow(selectedRow)
	borderTag := fmt.Sprintf("[%s]", app.Styles.SidebarTitleBorderColor)

	for i := 1; i <= table.GetColumnCount(); i++ {
		name := table.GetCell(0, i-1).Text

		colType := ""
		if isRecordsTab && i < len(columns) {
			colType = columns[i][1]
		}

		text := cellText(table.GetCell(selectedRow, i-1))

		repeatCount := sidebarWidth - len(name) - len(colType) - 4 // idk why 4 is needed, but it works.
		if repeatCount <= 0 {
			repeatCount = 1
		}

		title := name + borderTag + strings.Repeat("-", repeatCount) + colType

		pendingEditExist := false

		for _, v := range pending {
			if v.Column == name && v.TableColumnIndex == i-1 {
				pendingEditExist = true
				break
			}
		}

		table.Sidebar.AddField(title, text, sidebarWidth, pendingEditExist)
	}
}

// pendingEditsOfRow is the values of the updates that wait for the row.
func (table *ResultsTable) pendingEditsOfRow(row int) []models.CellValue {
	var values []models.CellValue

	for _, dmlChange := range *table.state.listOfDBChanges {
		if dmlChange.Type != models.DMLUpdateType {
			continue
		}

		for _, v := range dmlChange.Values {
			if v.TableRowIndex == row {
				values = append(values, v)
			}
		}
	}

	return values
}

func (table *ResultsTable) getSidebarWidth() int {
	if App.Config().SidebarOverlay {
		_, _, tableInnerWidth, _ := table.GetInnerRect()
		return (tableInnerWidth / 4)
	}

	_, _, width, _ := table.SidebarContainer.GetInnerRect()

	return width
}

// Only used when AppConfig.SidebarOverlay is true.
func (table *ResultsTable) recomputeSidebarPosition() {
	tableX, _, _, tableHeight := table.GetRect()
	_, _, tableInnerWidth, _ := table.GetInnerRect()
	_, tableMenuY, _, tableMenuHeight := table.Menu.GetRect()
	_, _, _, tableFilterHeight := table.Filter.GetRect()
	_, _, _, tablePaginationHeight := table.Pagination.GetRect()

	sidebarWidth := (tableInnerWidth / 4)
	sidebarHeight := tableHeight + tableMenuHeight + tableFilterHeight + tablePaginationHeight + 1

	table.Sidebar.SetRect(tableX+tableInnerWidth-sidebarWidth, tableMenuY, sidebarWidth, sidebarHeight)
}

func (table *ResultsTable) isAnInsertedRow(rowIndex int) (isAnInsertedRow bool, DBChangeIndex int) {
	for i, dmlChange := range *table.state.listOfDBChanges {
		for _, value := range dmlChange.Values {
			if value.TableRowIndex != rowIndex {
				continue
			}
			cellReference := table.GetCell(rowIndex, 0).GetReference()
			if cellReference == nil {
				break
			}
			switch cellReference.(string) {
			case "NULL&", "EMPTY&", "DEFAULT&":
			default:
				return true, i
			}
			break
		}
	}
	return false, -1
}

func (table *ResultsTable) colorChangedCells() {
	tableName := table.GetTableName()
	databaseName := table.GetDatabaseName()

	for _, dmlChange := range *table.state.listOfDBChanges {
		if dmlChange.Table != tableName || dmlChange.Database != databaseName {
			continue
		}

		switch dmlChange.Type {
		case models.DMLDeleteType:
			table.SetRowColor(dmlChange.Values[0].TableRowIndex, app.Styles.TableDeleteColor)
		case models.DMLUpdateType:
			for _, value := range dmlChange.Values {
				table.SetCellColor(value.TableRowIndex, value.TableColumnIndex, app.Styles.TableChangeColor)
			}
		}
	}
}

func (table *ResultsTable) GetPrimitive() tview.Primitive {
	return table.Page
}

func (table *ResultsTable) showCSVExportModal() {
	databaseName := table.GetDatabaseName()
	tableName := table.GetTableName()
	isQueryResult := table.Editor != nil
	// Editor tabs are the only non-paginated ResultsTable instances. A table
	// view keeps both scopes even while its identity is still being populated.
	hasPagination := !isQueryResult

	rowCount := max(len(table.GetRecords())-1, 0)
	canExportAll := isQueryResult && table.canExportAllQueryResults()
	unavailableReason := ""
	if isQueryResult && !canExportAll {
		unavailableReason = table.queryExportAllUnavailableReason()
	}
	opts := CSVExportOptions{
		DatabaseName:               cmp.Or(databaseName, "database"),
		TableName:                  cmp.Or(tableName, "query_result"),
		HasPagination:              hasPagination,
		RowCount:                   rowCount,
		IsQueryResult:              isQueryResult,
		CanExportAll:               canExportAll,
		ExportAllUnavailableReason: unavailableReason,
	}

	modal := NewCSVExportModal(opts, func(filePath string, scope CSVExportScope, batchSize int) {
		query := table.lastEditorQuery()
		queryDatabase := table.state.lastEditorDatabase
		where := ""
		sort := ""
		if !isQueryResult {
			if table.Filter != nil {
				where = table.Filter.GetCurrentFilter()
			}
			sort = cmp.Or(table.GetCurrentSort(), table.GetPrimaryKeySort())
			if sort == "" {
				if records := table.GetRecords(); len(records) > 0 && len(records[0]) > 0 {
					sort = records[0][0] + " ASC"
				}
			}
		}

		run := table.beginCSVExport()
		run.finalPath = filePath
		App.SetFocus(table)
		App.ForceDraw()

		// Snapshot visible data on the UI loop. Edits/new queries can replace
		// or mutate the live Records slice while a file write is in progress.
		var visibleRecords [][]string
		if scope == ExportCurrentPage || scope == ExportVisibleResults || (isQueryResult && scope == ExportAllRecords) {
			for _, row := range table.GetRecords() {
				visibleRecords = append(visibleRecords, append([]string(nil), row...))
			}
		}
		go func() {
			if run.ctx.Err() != nil {
				return
			}

			progress := func(rows int) {
				table.updateCSVExportProgress(run, rows)
			}
			var exportErr error

			switch {
			case scope == ExportCurrentPage || scope == ExportVisibleResults || (isQueryResult && scope == ExportAllRecords):
				_, exportErr = table.exportRecordsWithContext(run.ctx, filePath, visibleRecords, isQueryResult, progress)
			case isQueryResult && scope == ExportAllResults:
				_, exportErr = table.exportAllQueryResults(run.ctx, filePath, queryDatabase, query, progress)
			case !isQueryResult && scope == ExportAllRecords:
				_, exportErr = table.exportAllRecordsInBatchesWithProgress(
					run.ctx, filePath, databaseName, tableName, where, sort, batchSize, progress,
				)
			default:
				exportErr = errors.New("unsupported CSV export scope")
			}

			if run.ctx.Err() != nil && exportErr == nil {
				exportErr = run.ctx.Err()
			}

			App.QueueUpdateDraw(func() {
				table.finishCSVExport(run, exportErr)
				App.ForceDraw()
			})
		}()
	})

	mainPages.AddPage(pageNameCSVExport, modal, true, true)
}

func (table *ResultsTable) canExportAllQueryResults() bool {
	query := table.lastEditorQuery()
	resultAvailable := table.state.editorResultAvailable || len(table.state.records) > 0
	if query == "" || !table.state.lastEditorQueryReplaySafe || !isReplaySafeQuery(query) || !resultAvailable {
		return false
	}
	_, streamingSupported := table.DBDriver.(drivers.QueryStreamer)
	return streamingSupported
}

func (table *ResultsTable) queryExportAllUnavailableReason() string {
	query := table.lastEditorQuery()
	if query == "" || !table.state.lastEditorQueryReplaySafe || !isReplaySafeQuery(query) {
		return "query is not classified as replay-safe"
	}
	if !table.state.editorResultAvailable && len(table.state.records) == 0 {
		return "no query result has been shown"
	}
	if table.DBDriver == nil {
		return "no streaming database driver is available"
	}
	if _, ok := table.DBDriver.(drivers.QueryStreamer); !ok {
		return "the database driver does not support streaming"
	}
	return "Export All is unavailable"
}

func (table *ResultsTable) lastEditorQuery() string {
	return table.state.lastEditorQuery
}

// exportCurrentPage exports the current page records (already in memory) to CSV.
// Returns the number of rows written (excluding header) and any error.
func (table *ResultsTable) exportCurrentPage(filePath string) (int, error) {
	return table.exportCurrentPageWithContext(context.Background(), filePath, nil)
}

func (table *ResultsTable) exportCurrentPageWithContext(ctx context.Context, filePath string, onProgress func(int)) (int, error) {
	return table.exportRecordsWithContext(ctx, filePath, table.GetRecords(), table.Editor != nil, onProgress)
}

func (table *ResultsTable) exportRecordsWithContext(ctx context.Context, filePath string, records [][]string, raw bool, onProgress func(int)) (rows int, err error) {
	started := time.Now()
	defer func() {
		logDatabaseOperation(ctx, "export_visible_results", started, map[string]any{
			"connection": table.connectionIdentifier,
			"rows":       rows,
		}, err)
	}()

	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}

	writer, err := helpers.NewCSVWriter(filePath)
	if err != nil {
		return 0, err
	}
	defer writer.Abort()

	if raw && len(records) > 0 {
		err = writer.WriteBatch(records[0], records[1:], true)
	} else {
		err = writer.WriteRecords(records, true)
	}
	if err != nil {
		return 0, err
	}
	if onProgress != nil {
		onProgress(writer.RowCount())
	}
	if err := ctx.Err(); err != nil {
		return writer.RowCount(), err
	}
	if err := writer.Commit(); err != nil {
		return writer.RowCount(), err
	}
	return writer.RowCount(), nil
}

// exportAllRecordsInBatches exports all records using bounded page fetching.
// It stops only when a returned page proves the end, never asking for an exact
// count and never consulting the interactive max_query_rows cap.
func (table *ResultsTable) exportAllRecordsInBatchesWithProgress(
	ctx context.Context,
	filePath, databaseName, tableName, where, sort string,
	batchSize int,
	onProgress func(int),
) (rows int, err error) {
	started := time.Now()
	defer func() {
		logDatabaseOperation(ctx, "export_all_records", started, map[string]any{
			"database": databaseName,
			"table":    tableName,
			"rows":     rows,
		}, err)
	}()

	if ctx == nil {
		ctx = context.Background()
	}
	if batchSize <= 0 {
		batchSize = defaultBatchSize
	}

	writer, err := helpers.NewCSVWriter(filePath)
	if err != nil {
		return 0, err
	}
	defer writer.Abort()

	for offset := 0; ; offset += batchSize {
		if err := ctx.Err(); err != nil {
			return writer.RowCount(), err
		}
		page, err := table.DBDriver.GetRecords(
			ctx, databaseName, tableName, where, sort, offset, batchSize,
		)
		if err != nil {
			return writer.RowCount(), err
		}
		if err := ctx.Err(); err != nil {
			return writer.RowCount(), err
		}

		if len(page.Rows) == 0 {
			break
		}
		if err := writer.WriteRecords(page.Rows, offset == 0); err != nil {
			return writer.RowCount(), err
		}
		if onProgress != nil {
			onProgress(writer.RowCount())
		}

		// A header-only batch is definitive even if a faulty driver reports a
		// stale HasNextPage flag.
		if len(page.Rows) <= 1 || !page.HasNextPage {
			break
		}
	}

	if err := ctx.Err(); err != nil {
		return writer.RowCount(), err
	}
	if err := writer.Commit(); err != nil {
		return writer.RowCount(), err
	}
	return writer.RowCount(), nil
}

// ExportAllQueryResults reexecutes one replay-safe editor statement and writes
// every streamed row. maxRows is deliberately zero: interactive result caps
// must never limit a full export. It is also the production-neutral seam used
// by the credential-free performance harness.
func ExportAllQueryResults(
	ctx context.Context,
	driver drivers.Driver,
	filePath, database, query string,
	onProgress func(int),
) (rows int, err error) {
	if !isReplaySafeQuery(query) {
		return 0, errors.New("query is not classified as replay-safe for Export All Results")
	}
	streamer, ok := driver.(drivers.QueryStreamer)
	if !ok {
		return 0, errors.New("driver does not support streaming Export All Results")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}

	writer, err := helpers.NewCSVWriter(filePath)
	if err != nil {
		return 0, err
	}
	defer writer.Abort()

	headerWritten := false
	var columns []string
	onBatch := func(batch drivers.QueryBatch) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		batchColumns := batch.Columns
		if len(batchColumns) == 0 {
			batchColumns = columns
		} else {
			columns = append(columns[:0], batchColumns...)
		}
		if len(batch.Rows) > 0 && len(batchColumns) == 0 {
			return errors.New("query stream returned rows without columns")
		}
		if err := writer.WriteBatch(batchColumns, batch.Rows, !headerWritten); err != nil {
			return err
		}
		if len(batchColumns) > 0 {
			headerWritten = true
		}
		if onProgress != nil {
			onProgress(writer.RowCount())
		}
		return ctx.Err()
	}

	result, err := streamer.StreamQuery(ctx, database, query, 0, onBatch)
	if err != nil {
		return writer.RowCount(), err
	}
	if err := ctx.Err(); err != nil {
		return writer.RowCount(), err
	}
	if !headerWritten && len(result.Columns) > 0 {
		if err := writer.WriteBatch(result.Columns, nil, true); err != nil {
			return writer.RowCount(), err
		}
		headerWritten = true
		if onProgress != nil {
			onProgress(writer.RowCount())
		}
	}
	if err := writer.Commit(); err != nil {
		return writer.RowCount(), err
	}
	return writer.RowCount(), nil
}

// exportAllQueryResults is the UI/logging wrapper around the production export
// seam above.
func (table *ResultsTable) exportAllQueryResults(
	ctx context.Context,
	filePath, database, query string,
	onProgress func(int),
) (rows int, err error) {
	started := time.Now()
	defer func() {
		logDatabaseOperation(ctx, "export_all_query_results", started, map[string]any{
			"connection": table.connectionIdentifier,
			"rows":       rows,
		}, err)
	}()

	return ExportAllQueryResults(ctx, table.DBDriver, filePath, database, query, onProgress)
}

func (table *ResultsTable) showExportSuccessModal(filePath string, rowCount int) {
	modal := tview.NewModal()
	modal.SetText(fmt.Sprintf("Successfully exported %d rows to:\n%s", rowCount, filePath))
	modal.AddButtons([]string{"OK"})
	modal.SetBackgroundColor(app.Styles.PrimitiveBackgroundColor)
	modal.SetBorderStyle(tcell.StyleDefault.Background(app.Styles.PrimitiveBackgroundColor))
	modal.SetTextColor(app.Styles.PrimaryTextColor)
	modal.SetButtonActivatedStyle(
		tcell.StyleDefault.
			Background(app.Styles.InverseTextColor).
			Foreground(app.Styles.ContrastSecondaryTextColor),
	)
	modal.SetDoneFunc(func(_ int, _ string) {
		mainPages.RemovePage(pageNameCSVExportSuccess)
	})

	mainPages.AddPage(pageNameCSVExportSuccess, modal, true, true)
	App.SetFocus(modal)
}

// openCellInExternalEditor opens the user's preferred editor to edit a cell value.
// It should be called within app.Suspend() to ensure the TUI is properly restored.
func openCellInExternalEditor(currentText string) string {
	usage.Feature(telemetry.ExternalEditor)
	tmpFile, err := os.CreateTemp("", "lazysql-cell-*.txt")
	if err != nil {
		logger.Error("Failed to create temporary file", map[string]any{"error": err.Error()})
		return currentText
	}
	defer os.Remove(tmpFile.Name())

	if _, err := tmpFile.WriteString(currentText); err != nil {
		logger.Error("Failed to write to temporary file", map[string]any{"error": err.Error()})
		if closeErr := tmpFile.Close(); closeErr != nil {
			logger.Error("Failed to close temporary file", map[string]any{"error": closeErr.Error()})
		}
		return currentText
	}

	if err := tmpFile.Close(); err != nil {
		logger.Error("Failed to close temporary file", map[string]any{"error": err.Error()})
		return currentText
	}

	editorParts := getCellEditorParts()
	editorArgs := append(editorParts[1:], tmpFile.Name())

	cmd := exec.Command(editorParts[0], editorArgs...) //nolint:gosec // editor comes from trusted $EDITOR env var
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		logger.Error("Error executing editor", map[string]any{"error": err.Error(), "command": cmd.String()})
		return currentText
	}

	updatedContent, err := os.ReadFile(tmpFile.Name())
	if err != nil {
		logger.Error("Failed to read from temporary file", map[string]any{"error": err.Error()})
		return currentText
	}

	return string(updatedContent)
}

// getCellEditorParts returns the editor command and its arguments for cell editing.
// Supports editor strings with flags like "code --wait" or "vim -u NONE".
func getCellEditorParts() []string {
	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = os.Getenv("VISUAL")
	}
	if editor == "" {
		editor = "vi"
	}
	return strings.Fields(editor)
}
