package history

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/internal/atomicfile"
	"github.com/jorgerojas26/lazysql/models"
)

const (
	historyDirName       = "history"
	lazysqlConfigDirName = "lazysql" // This should match your application's config directory name
	historyFileExtension = ".json"
)

// GetAppConfigDir returns the application's configuration directory.
func GetAppConfigDir() (string, error) {
	configDir, err := app.GetConfigPath()
	if err != nil {
		return "", fmt.Errorf("failed to get user config directory: %w", err)
	}
	return filepath.Join(configDir, lazysqlConfigDirName), nil
}

var (
	filenameUnsafePattern = regexp.MustCompile(`[<>:"/\\|?*\s]+`)
	filenameOtherPattern  = regexp.MustCompile("[^a-zA-Z0-9_.-]+")
)

// SanitizeFilename prepares a string to be used as a part of a filename.
// It replaces non-alphanumeric characters (except _, -, .) with underscores.
func SanitizeFilename(name string) string {
	if name == "" {
		return "default_connection" // Fallback for empty names
	}
	// Replace common problematic characters for filenames
	sanitized := filenameUnsafePattern.ReplaceAllString(name, "_")

	// Further replace any remaining non-alphanumeric (excluding ., _, -)
	sanitized = filenameOtherPattern.ReplaceAllString(sanitized, "_")

	// Limit length to avoid issues with max filename length on some OS
	const maxLength = 100
	if len(sanitized) > maxLength {
		sanitized = sanitized[:maxLength]
	}
	return strings.ToLower(sanitized)
}

// GetHistoryFilePath constructs the full path for a connection's history file.
// connectionIdentifier should be a unique name or ID for the connection.
func GetHistoryFilePath(connectionIdentifier string) (string, error) {
	appConfigDir, err := GetAppConfigDir()
	if err != nil {
		return "", fmt.Errorf("failed to get app config dir: %w", err)
	}

	historyDirPath := filepath.Join(appConfigDir, historyDirName)

	// Ensure the history directory exists
	if err := os.MkdirAll(historyDirPath, 0700); err != nil { // 0700: rwx for user only
		return "", fmt.Errorf("failed to create history directory %s: %w", historyDirPath, err)
	}

	sanitizedIdentifier := SanitizeFilename(connectionIdentifier)
	if sanitizedIdentifier == "" { // Should be handled by SanitizeFilename, but as a safeguard
		sanitizedIdentifier = "default_connection"
	}

	return filepath.Join(historyDirPath, sanitizedIdentifier+historyFileExtension), nil
}

// ReadHistory reads query history items from the specified file.
// The 'limit' parameter is not strictly enforced in this read function yet,
// but is available for future use (e.g., if the modal itself doesn't limit or sort).
// The QueryHistoryModal currently sorts all items passed to it.
func ReadHistory(filePath string, _ int) ([]models.QueryHistoryItem, error) {
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		logger.Info("History file does not exist, returning empty history.", map[string]any{"path": filePath})
		return []models.QueryHistoryItem{}, nil // No history file yet, return empty.
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read history file %s: %w", filePath, err)
	}

	if len(data) == 0 { // Empty file
		logger.Info("History file is empty.", map[string]any{"path": filePath})
		return []models.QueryHistoryItem{}, nil
	}

	var items []models.QueryHistoryItem
	if err := json.Unmarshal(data, &items); err != nil {
		// It's possible the file is corrupted. Log and consider returning empty or error.
		logger.Error("Failed to unmarshal history data, file might be corrupted.", map[string]any{"path": filePath, "error": err})
		// Depending on desired UX, could return empty to allow app to continue, or error to signal issue.
		// For now, return empty so the app doesn't crash, but log the error.
		return []models.QueryHistoryItem{}, fmt.Errorf("failed to unmarshal history data from %s: %w", filePath, err)
	}

	// The QueryHistoryModal will sort these items by timestamp.
	// If a limit were to be applied here, it should be after sorting.
	// Example:
	// sort.SliceStable(items, func(i, j int) bool {
	// 	return items[i].Timestamp.After(items[j].Timestamp)
	// })
	// if limit > 0 && len(items) > limit {
	// 	items = items[:limit]
	// }

	return items, nil
}

// fileLock keeps the read-modify-write of a history file whole. A query is
// added by the goroutine that runs it and its outcome is recorded by the same
// one a moment later, while another tab may be doing the same.
var fileLock sync.Mutex

// maxErrorLength is how much of an error message is kept in the history.
const maxErrorLength = 200

// loadForUpdate reads the history of a connection, newest first. A file that
// cannot be read is treated as empty, which makes the next write replace it.
func loadForUpdate(connectionIdentifier string) (string, []models.QueryHistoryItem, error) {
	historyFilePath, err := GetHistoryFilePath(connectionIdentifier)
	if err != nil {
		return "", nil, fmt.Errorf("failed to get history file path: %w", err)
	}

	items, err := ReadHistory(historyFilePath, 0) // Limit is managed on write
	if err != nil {
		logger.Warn("Error reading existing history, will proceed as if history is empty or create new.", map[string]any{"path": historyFilePath, "error": err, "connection": connectionIdentifier})
		items = []models.QueryHistoryItem{}
	}

	sortNewestFirst(items)

	return historyFilePath, items, nil
}

func sortNewestFirst(items []models.QueryHistoryItem) {
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].Timestamp.After(items[j].Timestamp)
	})
}

// writeItems keeps the newest entries that the limit allows and writes them.
func writeItems(historyFilePath, connectionIdentifier string, items []models.QueryHistoryItem) error {
	sortNewestFirst(items)

	limit := app.App.Config().MaxQueryHistoryPerConnection
	if limit <= 0 { // Ensure a positive limit, fallback to a default
		limit = 100
	}

	if len(items) > limit {
		items = items[:limit] // Keep only the newest 'limit' items
	}

	data, err := json.MarshalIndent(items, "", "  ") // Use MarshalIndent for readability
	if err != nil {
		return fmt.Errorf("failed to marshal history items for %s: %w", connectionIdentifier, err)
	}

	if err := os.MkdirAll(filepath.Dir(historyFilePath), 0700); err != nil { // 0700: rwx for user only
		return fmt.Errorf("failed to ensure history directory exists for %s: %w", connectionIdentifier, err)
	}

	if err := atomicfile.Write(historyFilePath, data); err != nil {
		return fmt.Errorf("failed to write history file %s for %s: %w", historyFilePath, connectionIdentifier, err)
	}

	return nil
}

// AddQueryToHistory adds a query to the history for the given connection.
// It ensures the history does not exceed the configured limit and avoids immediate duplicates.
// The outcome of the run is added later with RecordQueryOutcome.
func AddQueryToHistory(connectionIdentifier string, queryText string) error {
	if strings.TrimSpace(queryText) == "" {
		logger.Info("Attempted to add empty query to history, skipping.", map[string]any{"connection": connectionIdentifier})
		return nil // Don't add empty or whitespace-only queries
	}

	fileLock.Lock()
	defer fileLock.Unlock()

	historyFilePath, items, err := loadForUpdate(connectionIdentifier)
	if err != nil {
		return fmt.Errorf("AddQueryToHistory: %w", err)
	}

	if len(items) > 0 && items[0].QueryText == queryText {
		// The same query again: the entry moves to the top and forgets how it
		// ended, because this run has not ended yet.
		items[0] = models.QueryHistoryItem{QueryText: queryText, Timestamp: time.Now().UTC()}
	} else {
		items = append(items, models.QueryHistoryItem{QueryText: queryText, Timestamp: time.Now().UTC()})
	}

	return writeItems(historyFilePath, connectionIdentifier, items)
}

// RecordQueryOutcome tells the history how the newest run of a query ended. It
// does nothing when the query is not in the history, or when its newest entry
// already has an outcome (a run that was replaced by a newer one).
func RecordQueryOutcome(connectionIdentifier, queryText string, outcome models.QueryOutcome) error {
	if strings.TrimSpace(queryText) == "" || outcome.Status == "" {
		return nil
	}

	fileLock.Lock()
	defer fileLock.Unlock()

	historyFilePath, items, err := loadForUpdate(connectionIdentifier)
	if err != nil {
		return fmt.Errorf("RecordQueryOutcome: %w", err)
	}

	for i := range items {
		if items[i].QueryText != queryText {
			continue
		}

		if items[i].Status != "" {
			return nil
		}

		items[i].Status = outcome.Status
		items[i].DurationMs = outcome.Duration.Milliseconds()
		items[i].Rows = outcome.Rows
		items[i].Error = shortError(outcome.Error)

		return writeItems(historyFilePath, connectionIdentifier, items)
	}

	return nil
}

// shortError keeps the first line of an error, cut to maxErrorLength.
func shortError(message string) string {
	message = strings.TrimSpace(message)
	if i := strings.IndexByte(message, '\n'); i >= 0 {
		message = message[:i]
	}

	if runes := []rune(message); len(runes) > maxErrorLength {
		message = string(runes[:maxErrorLength-1]) + "…"
	}

	return message
}
