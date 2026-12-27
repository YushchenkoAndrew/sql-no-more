package models

import (
	"fmt"
	"math"
	"time"

	"github.com/rivo/tview"
)

const (
	DefaultMaxOpenConnections  = 8
	DefaultMaxIdleConnections  = 8
	DefaultExactCountThreshold = 50000
	DefaultExactCountTimeoutMS = 200
	DefaultMaxQueryRows        = 1000
	// DefaultMaxResultMemoryMB is how much memory an interactive result may
	// take: an estimate of what its rows and its table keep, not only of their
	// text (see internal/resultbudget).
	DefaultMaxResultMemoryMB       = 128
	DefaultSchemaBulkLoadThreshold = 200
	// DefaultMaxCellWidth is the most columns of the screen that a cell of the
	// results takes; what is longer ends in an ellipsis (Ctrl-V shows it whole).
	DefaultMaxCellWidth = 32
)

type AppConfig struct {
	DisableUpdateCheck           bool
	DefaultPageSize              int
	DisableSidebar               bool
	SidebarOverlay               bool
	MaxQueryHistoryPerConnection int
	TreeWidth                    int
	MaxCellWidth                 int
	DisableAutoColumnWidth       bool
	JSONViewerWordWrap           bool
	TreeFilter                   bool
	EscLeavesEditor              bool
	EnterOpensJSONViewer         bool
	EnterRunsQuery               bool
	ConfirmOnQuit                bool
	MaxOpenConnections           int `toml:"max_open_connections"`
	MaxIdleConnections           int `toml:"max_idle_connections"`
	ExactCountThreshold          int `toml:"exact_count_threshold"`
	ExactCountTimeoutMS          int `toml:"exact_count_timeout_ms"`
	MaxQueryRows                 int `toml:"max_query_rows"`
	MaxResultMemoryMB            int `toml:"max_result_memory_mb"`
	// QueryParameters asks for the values of the $1, ?, :name and @name of a
	// query before it runs (see internal/params). Off, a query is sent as it is.
	QueryParameters bool `toml:"query_parameters"`
	// SnapshotMemoryMB is how much memory the snapshots of the results of one
	// editor tab may take together, and SnapshotsPerTab how many it keeps (see
	// internal/resultdiff). Zero is the default of each.
	SnapshotMemoryMB int `toml:"snapshot_memory_mb"`
	SnapshotsPerTab  int `toml:"snapshots_per_tab"`
	// SnapshotPreviousResults keeps the result that is on the screen of an
	// editor tab as a snapshot when a new query is about to replace it (within the
	// same limits). Off by default: keeping rows costs memory.
	SnapshotPreviousResults bool `toml:"snapshot_previous_results"`
	// RestoreSession keeps the tabs that are open (the tables with their filter
	// and sort, the editors with their text) when the program is left, and opens
	// them again at the next start of the same connection. Nothing is run: a
	// restored editor only holds its text. Off by default.
	RestoreSession          bool `toml:"restore_session"`
	SchemaBulkLoadThreshold int  `toml:"schema_bulk_load_threshold"`
	// TransactionIdleWarningSeconds is how long an open transaction may sit unused
	// before the bar warns of it (see internal/txn). Zero is the default; a
	// negative value turns the warning off. Nothing is ever rolled back for it.
	TransactionIdleWarningSeconds int `toml:"transaction_idle_warning_seconds"`
	// WriteProtection is how much the editor asks before it runs a statement that
	// changes something: "standard" (the default), "strict" or "off" (see
	// internal/writeguard). A connection can say its own. An unknown value is
	// "standard": a typo never turns the protection off.
	WriteProtection string `toml:"write_protection"`
}

// DefaultTransactionIdleWarningSeconds is how long a transaction idles before it
// is warned of.
const DefaultTransactionIdleWarningSeconds = 300

// TransactionIdleWarning is how long an open transaction may idle before the
// warning; zero or less is "never" (the config says so with a negative value).
func (config AppConfig) TransactionIdleWarning() time.Duration {
	seconds := config.TransactionIdleWarningSeconds

	switch {
	case seconds < 0:
		return 0
	case seconds == 0:
		seconds = DefaultTransactionIdleWarningSeconds
	}

	return time.Duration(seconds) * time.Second
}

// Defaults of the snapshots of results.
const (
	DefaultSnapshotMemoryMB = 32
	DefaultSnapshotsPerTab  = 5
)

// SnapshotLimits are how many snapshots a tab keeps and how many bytes they
// may take together. A setting that is not positive is the default.
func (config AppConfig) SnapshotLimits() (perTab int, bytes int64) {
	perTab, megabytes := config.SnapshotsPerTab, config.SnapshotMemoryMB
	if perTab <= 0 {
		perTab = DefaultSnapshotsPerTab
	}
	if megabytes <= 0 {
		megabytes = DefaultSnapshotMemoryMB
	}

	return perTab, int64(megabytes) << 20
}

// ResultMemoryBudget is the memory that the rows of an interactive result may
// take, in bytes. It is never unlimited: 0 (or a value that is not valid) is
// the default, because the point of the budget is that no setting of
// max_query_rows can use all of the memory of the machine.
func (config AppConfig) ResultMemoryBudget() int64 {
	megabytes := config.MaxResultMemoryMB
	if megabytes <= 0 {
		megabytes = DefaultMaxResultMemoryMB
	}

	// A value so large that its bytes do not fit is the largest there is, not a
	// negative number (which would refuse every row but the first).
	const largest = math.MaxInt64 >> 20
	if int64(megabytes) > largest {
		return math.MaxInt64
	}

	return int64(megabytes) << 20
}

type ConnectionPoolConfig struct {
	MaxOpenConnections int
	MaxIdleConnections int
}

// Normalize applies LazySQL's safe defaults and validates the effective pool
// limits before they are passed to database/sql.
func (config ConnectionPoolConfig) Normalize() (ConnectionPoolConfig, error) {
	if config.MaxOpenConnections < 0 {
		return ConnectionPoolConfig{}, fmt.Errorf("max_open_connections cannot be negative")
	}
	if config.MaxIdleConnections < 0 {
		return ConnectionPoolConfig{}, fmt.Errorf("max_idle_connections cannot be negative")
	}

	if config.MaxOpenConnections == 0 {
		config.MaxOpenConnections = DefaultMaxOpenConnections
	}
	if config.MaxIdleConnections == 0 {
		config.MaxIdleConnections = DefaultMaxIdleConnections
	}

	if config.MaxIdleConnections > config.MaxOpenConnections {
		return ConnectionPoolConfig{}, fmt.Errorf("max_idle_connections (%d) cannot exceed max_open_connections (%d)", config.MaxIdleConnections, config.MaxOpenConnections)
	}

	return config, nil
}

type Connection struct {
	Name string

	// either use this directly
	URL string `toml:",omitempty"`

	// or parse manually
	Provider  string `toml:",omitempty"`
	Username  string `toml:",omitempty"`
	Password  string `toml:",omitempty"`
	Hostname  string `toml:",omitempty"`
	Port      string `toml:",omitempty"`
	DBName    string `toml:",omitempty"`
	URLParams string `toml:",omitempty"`

	ReadOnly bool `toml:",omitempty"`

	// Environment tags the connection: development, testing, staging or
	// production (dev, test, stage and prod too), or any label of your own. A
	// production connection is marked on the screen and asks for more before a
	// statement that changes something is run (see internal/writeguard).
	Environment string `toml:"environment,omitempty"`
	// WriteProtection is the level of this connection: "standard", "strict" or
	// "off". Empty is the one of the application.
	WriteProtection string `toml:"write_protection,omitempty"`

	// Pool limits are optional per-connection overrides. A nil value inherits
	// the application setting; an explicit zero uses LazySQL's safe default.
	MaxOpenConnections *int `toml:"max_open_connections,omitempty"`
	MaxIdleConnections *int `toml:"max_idle_connections,omitempty"`

	// Schemas filters the schemas shown in the tree (PostgreSQL/MSSQL only).
	// If empty, all schemas are shown.
	Schemas []string `toml:",omitempty"`

	Commands []*Command `toml:",omitempty"`
}

// EffectiveConnectionPool resolves optional connection overrides against the
// application settings and applies LazySQL's safe defaults.
func (config *AppConfig) EffectiveConnectionPool(connection Connection) (ConnectionPoolConfig, error) {
	pool := ConnectionPoolConfig{
		MaxOpenConnections: config.MaxOpenConnections,
		MaxIdleConnections: config.MaxIdleConnections,
	}
	if connection.MaxOpenConnections != nil {
		pool.MaxOpenConnections = *connection.MaxOpenConnections
	}
	if connection.MaxIdleConnections != nil {
		pool.MaxIdleConnections = *connection.MaxIdleConnections
	}

	return pool.Normalize()
}

type KeymapConfig map[string]map[string]string

type Command struct {
	Command      string
	WaitForPort  string
	SaveOutputTo string
	Timeout      int // Timeout in seconds for command to start (default: 5)
}

type StateChange struct {
	Value interface{}
	Key   string
}

type ConnectionPages struct {
	*tview.Grid
	*tview.Pages
}

type (
	CellValueType int8
	DMLType       int8
)

// This is not a direct map of the database types, but rather a way to represent them in the UI.
// So the String type is a representation of the cell value in the UI table and the others are
// just a representation of the values that you can put in the database but not in the UI as a string of characters.
const (
	Empty CellValueType = iota
	Null
	Default
	String
)

type CellValue struct {
	Value            any
	Column           string
	TableColumnIndex int
	TableRowIndex    int
	Type             CellValueType
}

const (
	DMLUpdateType DMLType = iota
	DMLDeleteType
	DMLInsertType
)

type PrimaryKeyInfo struct {
	Name  string
	Value any
}

func (pki PrimaryKeyInfo) Equal(other PrimaryKeyInfo) bool {
	return pki.Name == other.Name && pki.Value == other.Value
}

type DBDMLChange struct {
	Database       string
	Table          string
	PrimaryKeyInfo []PrimaryKeyInfo
	Values         []CellValue
	Type           DMLType
}

type DatabaseTableColumn struct {
	Field   string
	Type    string
	Null    string
	Key     string
	Default string
	Extra   string
}

type Query struct {
	Query string
	Args  []interface{}
	// Row is set for a statement that must be about exactly one row.
	Row *RowCheck
}

// RowCheck is how a transaction proves that a statement is about one row. When
// it cannot, the transaction is rolled back.
type RowCheck struct {
	// CountQuery, when set, runs before the statement and must answer 1. It is
	// for servers whose count of affected rows is not the count of matched rows.
	CountQuery string
	CountArgs  []interface{}
	// MinAffected and MaxAffected bound the affected rows of the statement. A
	// MaxAffected of 0 is no bound.
	MinAffected, MaxAffected int64
}

type SidebarEditingCommitParams struct {
	ColumnName string
	NewValue   string
	Type       CellValueType
}

// QueryHistoryItem represents a single entry in the query history.
type QueryHistoryItem struct {
	QueryText string
	Timestamp time.Time

	// How the last run of the query ended. They are empty for an entry that is
	// still running, for one written before they existed, and for a statement
	// that was not run from the editor (a saved edit of a row, say).
	Status     string `json:",omitempty"`
	DurationMs int64  `json:",omitempty"`
	// Rows is a pointer so that "0 rows" can be told from "not known".
	Rows  *int   `json:",omitempty"`
	Error string `json:",omitempty"`
}

// The ways a run of a query can end, as they are kept in the history.
const (
	QueryStatusOK       = "ok"
	QueryStatusError    = "error"
	QueryStatusCanceled = "canceled"
)

// QueryOutcome is what the history is told when a query ends.
type QueryOutcome struct {
	Status   string
	Duration time.Duration
	// Rows is nil when the number of rows is not known.
	Rows  *int
	Error string
}
