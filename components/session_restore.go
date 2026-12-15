package components

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/internal/history"
	"github.com/jorgerojas26/lazysql/internal/session"
	"github.com/jorgerojas26/lazysql/internal/sqlstmt"
)

const sessionSaveEvery = 3 * time.Second

// sessionKeeper is what the home page keeps of the session of the connection.
type sessionKeeper struct {
	mu   sync.Mutex
	path string
	last []byte
	// ready is set once the session that was there has been restored (or has
	// been found to be none): before that, what is on the screen is not a session
	// to keep, and would take the place of the one that is waiting.
	ready bool
}

// sessionFilePath is the file of the session of a connection.
func sessionFilePath(connectionIdentifier string) (string, error) {
	dir, err := history.GetAppConfigDir()
	if err != nil {
		return "", err
	}

	name := history.SanitizeFilename(connectionIdentifier)
	if name == "" {
		name = "default_connection"
	}

	return filepath.Join(dir, "sessions", name+".json"), nil
}

// restorableFilter says whether a filter that was read from the file may be put
// back: it must be one expression, without a second statement or a comment,
// as a filter that was typed is.
func restorableFilter(dialect sqlstmt.Dialect, where string) bool {
	for _, token := range sqlstmt.Scan(dialect, where) {
		switch {
		case token.Kind == sqlstmt.Semicolon, token.Kind == sqlstmt.LineComment, token.Kind == sqlstmt.BlockComment:
			return false
		case token.Flags&sqlstmt.Unterminated != 0:
			return false
		}
	}

	return true
}

// collectSession reads what is open. It runs on the event loop.
func (home *Home) collectSession() session.Session {
	var s session.Session

	if home.TabbedPane == nil {
		return s
	}

	current := home.TabbedPane.GetCurrentTab()

	for tab := home.TabbedPane.state.FirstTab; tab != nil; tab = tab.NextTab {
		table, ok := tab.Content.(*ResultsTable)
		if !ok {
			continue
		}

		var entry session.Tab

		switch {
		case table.Editor != nil:
			row, col := table.Editor.Cursor()
			entry = session.Tab{
				Kind: session.KindEditor, Name: tab.Name, Database: table.GetDatabaseName(),
				Text: table.Editor.GetText(), Row: row, Col: col,
			}
		case table.GetTableName() != "":
			entry = session.Tab{
				Kind: session.KindTable, Name: tab.Name, Database: table.GetDatabaseName(), Table: table.GetTableName(),
				SortColumn: table.state.sortedColumn, SortDirection: table.state.sortedDirection,
			}

			if table.Filter != nil {
				entry.Where = table.Filter.GetCurrentFilter()
			}
		default:
			continue
		}

		if tab == current {
			s.Current = len(s.Tabs)
		}

		s.Tabs = append(s.Tabs, entry)
	}

	return s
}

// restoreSession opens the tabs of a session. It runs on the event loop and
// runs nothing but the reading of the tables: an editor gets its text and
// stays as it is. It returns how many tabs it opened.
func (home *Home) restoreSession(s session.Session) int {
	if home.TabbedPane == nil || home.TabbedPane.GetLength() > 0 {
		return 0
	}

	dialect := sqlstmt.DialectOf(home.DBDriver.GetProvider())
	opened := make([]*Tab, 0, len(s.Tabs))

	for _, entry := range s.Tabs {
		var tab *Tab

		switch entry.Kind {
		case session.KindEditor:
			tab = home.restoreEditorTab(entry)
		case session.KindTable:
			tab = home.restoreTableTab(entry, dialect)
		}

		if tab != nil {
			opened = append(opened, tab)
		}
	}

	if len(opened) == 0 {
		return 0
	}

	// The tab that was in front, when it was opened; else the last one.
	front := opened[len(opened)-1]
	if s.Current >= 0 && s.Current < len(s.Tabs) && len(opened) == len(s.Tabs) {
		front = opened[s.Current]
	}

	home.TabbedPane.SetCurrentTab(front)

	return len(opened)
}

func (home *Home) restoreEditorTab(entry session.Tab) *Tab {
	table := home.newEditorTable()

	name := entry.Name
	if name == "" {
		name = tabNameEditor
	}

	home.TabbedPane.AppendTab(name, table, home.TabbedPane.NextAvailableReference(name))
	table.SetIsFiltering(true)

	// The database the editor was in, which may not be the one that is selected
	// in the tree.
	if entry.Database != "" && table.GetDatabaseName() != entry.Database {
		table.SetDatabaseName(entry.Database)

		if table.DBDriver != nil {
			go table.loadEditorSchema()
		}
	}

	table.Editor.SetText(entry.Text, false)
	table.Editor.EnterNormalMode()
	table.Editor.SetCursor(entry.Row, entry.Col)

	if entry.TextDropped {
		table.Editor.SetText("-- The text of this editor was too long to keep.\n", true)
	}

	return home.TabbedPane.GetCurrentTab()
}

func (home *Home) restoreTableTab(entry session.Tab, dialect sqlstmt.Dialect) *Tab {
	table := NewResultsTable(&home.ListOfDBChanges, home.Tree, home.DBDriver, home, home.ConnectionIdentifier, home.ConnectionURL, home.ReadOnly).WithFilter()
	table.SetDatabaseName(entry.Database)
	table.SetTableName(entry.Table)

	reference := fmt.Sprintf("%s.%s", entry.Database, entry.Table)
	if home.TabbedPane.GetTabByReference(reference) != nil {
		reference = home.TabbedPane.NextAvailableReference(reference)
	}

	name := entry.Name
	if name == "" {
		name = entry.Table
	}

	home.TabbedPane.AppendTab(name, table, reference)
	tab := home.TabbedPane.GetCurrentTab()

	if entry.Where != "" && table.Filter != nil {
		if restorableFilter(dialect, entry.Where) {
			table.Filter.SetCurrentFilterUnsafe(entry.Where)
		} else {
			logger.Info("A filter in the saved session was not restored", map[string]any{"table": entry.Table})
		}
	}

	table.FetchRecords(func() {}, func() {
		// The sort is asked for once the columns are known: a column that is no
		// longer in the table is left alone.
		if entry.SortColumn != "" && table.state.error == "" && hasColumn(table.GetRecords(), entry.SortColumn) {
			table.SetSortedBy(entry.SortColumn, entry.SortDirection)
		}

		App.ForceDraw()
	})

	return tab
}

func hasColumn(records [][]string, name string) bool {
	if len(records) == 0 {
		return false
	}

	for _, column := range records[0] {
		if column == name {
			return true
		}
	}

	return false
}

// startSessionKeeper restores the session of the connection, once, and then keeps
// it up to date. It does nothing unless the option restore_session is on. It
// returns at once; the work is on another goroutine and on the event loop.
func (home *Home) startSessionKeeper() {
	config := app.App.Config()
	if config == nil || !config.RestoreSession {
		return
	}

	path, err := sessionFilePath(home.ConnectionIdentifier)
	if err != nil {
		logger.Error("The session cannot be kept", map[string]any{"error": err.Error()})

		return
	}

	keeper := &home.keeper
	keeper.path = path

	beforeQuit = home.saveSessionOnQuit

	go func() {
		saved, loadErr := session.Load(path)
		if loadErr != nil {
			// A session that cannot be read is not restored, and the next save
			// replaces it.
			logger.Error("The saved session was not restored", map[string]any{"error": loadErr.Error()})
		}

		App.QueueUpdateDraw(func() {
			if n := home.restoreSession(saved); n > 0 {
				logger.Info(fmt.Sprintf("Restored %d tabs from the last session", n), nil)
			}

			keeper.mu.Lock()
			keeper.ready = true
			keeper.mu.Unlock()
		})

		ticker := time.NewTicker(sessionSaveEvery)
		defer ticker.Stop()

		for {
			select {
			case <-app.App.Context().Done():
				return
			case <-ticker.C:
				var current session.Session

				App.QueueUpdate(func() { current = home.collectSession() })

				if err := home.saveSession(current); err != nil {
					logger.Error("The session was not saved", map[string]any{"error": err.Error()})
				}
			}
		}
	}()
}

// saveSession writes the session unless nothing changed since it was last
// written, or the session that was there has not been restored yet.
func (home *Home) saveSession(current session.Session) error {
	keeper := &home.keeper

	keeper.mu.Lock()
	defer keeper.mu.Unlock()

	if !keeper.ready || keeper.path == "" {
		return nil
	}

	data, err := session.Encode(current)
	if errors.Is(err, session.ErrTooLarge) {
		return err
	}

	if err != nil {
		return err
	}

	if bytes.Equal(data, keeper.last) {
		return nil
	}

	if err := session.Save(keeper.path, current); err != nil {
		return err
	}

	keeper.last = data

	return nil
}

// saveSessionOnQuit keeps what is open as the program is left. It runs on the
// event loop, from the key that asked to quit.
func (home *Home) saveSessionOnQuit() {
	if err := home.saveSession(home.collectSession()); err != nil {
		logger.Error("The session was not saved", map[string]any{"error": err.Error()})
	}
}
