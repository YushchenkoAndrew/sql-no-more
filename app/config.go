package app

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/internal/atomicfile"
	"github.com/jorgerojas26/lazysql/internal/projectcfg"
	"github.com/jorgerojas26/lazysql/models"
)

type Config struct {
	// ConfigFile and LocalConfigFile are runtime state, never read from or
	// written to a config file.
	ConfigFile      string                                    `toml:"-"`
	LocalConfigFile string                                    `toml:"-"`
	AppConfig       *models.AppConfig                         `toml:"application"`
	Connections     []models.Connection                       `toml:"database"`
	Keymaps         models.KeymapConfig                       `toml:"keymap"`
	Theme           *ThemeConfig                              `toml:"theme,omitempty"`
	HiddenColumns   map[string]map[string]map[string][]string `toml:"hidden_columns,omitempty"`

	// ProjectConnection and ProjectUI are the [connection] and [ui] tables of
	// a project file, as they are written (see internal/projectcfg, which
	// checks them). They are read here, with the rest, so a project file is
	// the same kind of file as the others.
	ProjectConnection map[string]any `toml:"connection,omitempty"`
	ProjectUI         map[string]any `toml:"ui,omitempty"`

	// Project is what those tables say, checked. ProjectFile is the file that
	// has the [connection]. Both are runtime state.
	Project     *projectcfg.Project `toml:"-"`
	ProjectFile string              `toml:"-"`
}

func defaultConfig() *Config {
	return &Config{
		AppConfig: &models.AppConfig{
			DefaultPageSize:               300,
			SidebarOverlay:                false,
			MaxQueryHistoryPerConnection:  100,
			TreeWidth:                     30,
			MaxCellWidth:                  models.DefaultMaxCellWidth,
			JSONViewerWordWrap:            true,
			TreeFilter:                    true,
			EnterOpensJSONViewer:          false,
			EnterRunsQuery:                true,
			ConfirmOnQuit:                 false, // the option is no longer read: q quits at once
			MaxOpenConnections:            models.DefaultMaxOpenConnections,
			MaxIdleConnections:            models.DefaultMaxIdleConnections,
			ExactCountThreshold:           models.DefaultExactCountThreshold,
			ExactCountTimeoutMS:           models.DefaultExactCountTimeoutMS,
			MaxQueryRows:                  models.DefaultMaxQueryRows,
			MaxResultMemoryMB:             models.DefaultMaxResultMemoryMB,
			QueryParameters:               true,
			SnapshotMemoryMB:              models.DefaultSnapshotMemoryMB,
			SnapshotsPerTab:               models.DefaultSnapshotsPerTab,
			SchemaBulkLoadThreshold:       models.DefaultSchemaBulkLoadThreshold,
			TransactionIdleWarningSeconds: models.DefaultTransactionIdleWarningSeconds,
			WriteProtection:               "standard",
		},
	}
}

func GetConfigPath() (string, error) {
	configDir := os.Getenv("XDG_CONFIG_HOME")
	if configDir == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		configDir = dir
	}
	return configDir, nil
}

func DefaultConfigFile() (string, error) {
	configDir := os.Getenv("XDG_CONFIG_HOME")
	if configDir == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		configDir = dir
	}
	return filepath.Join(configDir, "lazysql", "config.toml"), nil
}

// LocalConfigNames are the names of a project config file, in the order they
// are looked for in a directory.
var LocalConfigNames = []string{".sql-no-more.toml", ".lazysql.toml"}

// FindLocalConfig walks up from CWD to find a project config file
// (`.sql-no-more.toml`, or `.lazysql.toml`). The nearest directory wins, and
// in a directory the first of LocalConfigNames. It stops at the git repository
// root (`.git` directory/file).
func FindLocalConfig() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}

	for {
		// Check for a project config file in the current directory
		for _, name := range LocalConfigNames {
			configPath := filepath.Join(dir, name)
			if info, err := os.Stat(configPath); err == nil && !info.IsDir() {
				return configPath, nil
			}
		}

		// Check if we've reached the git repo root (.git file or directory).
		// This stops the search from going above the git boundary.
		gitDir := filepath.Join(dir, ".git")
		if _, err := os.Stat(gitDir); err == nil {
			return "", nil // reached git root without finding config
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			break // reached filesystem root
		}
		dir = parent
	}

	return "", nil
}

// mergeMaps recursively merges local map into global map.
// Nested maps are merged recursively; arrays and scalar values are replaced by local.
func mergeMaps(global, local map[string]any) map[string]any {
	result := make(map[string]any, len(global))
	for k, v := range global {
		result[k] = v
	}
	for k, localVal := range local {
		globalVal, exists := result[k]
		if !exists {
			result[k] = localVal
			continue
		}
		result[k] = mergeValues(globalVal, localVal)
	}
	return result
}

// mergeValues handles the recursive merge of two values.
// Maps are merged recursively, arrays and scalars are replaced by local.
func mergeValues(globalVal, localVal any) any {
	globalMap, globalIsMap := globalVal.(map[string]any)
	localMap, localIsMap := localVal.(map[string]any)
	if globalIsMap && localIsMap {
		return mergeMaps(globalMap, localMap)
	}
	// Arrays and scalars: local replaces global entirely.
	// This means [[database]] in local config replaces global connections,
	// not appends to them.
	return localVal
}

// LoadOptions says which files are read.
type LoadOptions struct {
	// File is the config file of the user.
	File string
	// Explicit says that File was named on the command line. It is then the
	// only file that is read: no project file is looked for, and it is an
	// error when it is missing or wrong.
	Explicit bool
	// NoLocal turns off the search for a project file.
	NoLocal bool
}

// LoadConfig reads the config file of the user, and the project file that is
// found from the current directory.
func LoadConfig(configFile string) error {
	return LoadConfigWith(LoadOptions{File: configFile})
}

// LoadConfigWith reads the files that options say, and applies them.
func LoadConfigWith(options LoadOptions) error {
	configFile := options.File

	if App.config == nil {
		App.config = defaultConfig()
	}
	if App.config.AppConfig == nil {
		App.config.AppConfig = defaultConfig().AppConfig
	}

	// Load global config
	file, err := os.ReadFile(configFile)
	if err != nil && (!os.IsNotExist(err) || options.Explicit) {
		if os.IsNotExist(err) {
			return fmt.Errorf("config file %q does not exist", configFile)
		}

		return err
	}

	expanded := expandEnvVars(string(file))

	var globalMap map[string]any
	if err := toml.Unmarshal([]byte(expanded), &globalMap); err != nil {
		return err
	}

	// Load local config if it exists
	localConfigPath := ""
	if !options.Explicit && !options.NoLocal {
		var findErr error

		localConfigPath, findErr = FindLocalConfig()
		if findErr != nil {
			return findErr
		}
	}

	mergedMap := globalMap
	if localConfigPath != "" {
		App.config.LocalConfigFile = localConfigPath

		localFile, err := os.ReadFile(localConfigPath)
		if err != nil {
			return err
		}

		localExpanded := expandEnvVars(string(localFile))

		var localMap map[string]any
		if err := toml.Unmarshal([]byte(localExpanded), &localMap); err != nil {
			return err
		}

		mergedMap = mergeMaps(globalMap, localMap)
	}

	// Marshal merged map back to TOML and unmarshal into App.config.
	// Unmarshaling directly into App.config preserves default values from
	// defaultConfig() for fields not present in the config files.
	mergedBytes, err := toml.Marshal(mergedMap)
	if err != nil {
		return err
	}

	if err := toml.Unmarshal(mergedBytes, App.config); err != nil {
		return err
	}

	project, err := projectcfg.FromTables(App.config.ProjectConnection, App.config.ProjectUI)
	if err != nil {
		return fmt.Errorf("invalid project config: %w", err)
	}

	App.config.Project = project
	App.config.ProjectFile = ""

	if project.Connection != nil {
		App.config.ProjectFile = projectFileOf(options, localConfigPath)
	}

	if project.UI.MaxQueryRows != nil {
		App.config.AppConfig.MaxQueryRows = *project.UI.MaxQueryRows
	}

	if App.config.AppConfig.MaxQueryRows < 0 {
		return fmt.Errorf("invalid application max_query_rows: must be non-negative")
	}
	if App.config.AppConfig.SnapshotMemoryMB < 0 || App.config.AppConfig.SnapshotsPerTab < 0 {
		return fmt.Errorf("invalid application snapshot_memory_mb or snapshots_per_tab: must be positive (0 is the default of %d MB and %d)", models.DefaultSnapshotMemoryMB, models.DefaultSnapshotsPerTab)
	}
	if App.config.AppConfig.MaxResultMemoryMB < 0 {
		return fmt.Errorf("invalid application max_result_memory_mb: must be positive (0 is the default of %d)", models.DefaultMaxResultMemoryMB)
	}
	if App.config.AppConfig.SchemaBulkLoadThreshold < 0 {
		return fmt.Errorf("invalid application schema_bulk_load_threshold: must be non-negative")
	}

	poolConfig, err := App.config.AppConfig.EffectiveConnectionPool(models.Connection{})
	if err != nil {
		return fmt.Errorf("invalid application connection pool configuration: %w", err)
	}
	App.config.AppConfig.MaxOpenConnections = poolConfig.MaxOpenConnections
	App.config.AppConfig.MaxIdleConnections = poolConfig.MaxIdleConnections

	for i, conn := range App.config.Connections {
		if _, err := App.config.AppConfig.EffectiveConnectionPool(conn); err != nil {
			return fmt.Errorf("invalid connection pool configuration for %q: %w", conn.Name, err)
		}
		App.config.Connections[i].URL = parseConfigURL(&conn)
	}

	if err := ApplyKeymapConfig(App.config.Keymaps); err != nil {
		return err
	}

	themeConfig := ThemeConfig{}
	if App.config.Theme != nil {
		themeConfig = *App.config.Theme
	}

	// [ui] theme is the choice of the project: it is stronger than [theme].
	if project.UI.Theme != "" {
		themeConfig.Preset = project.UI.Theme
	}

	if err := ApplyTheme(themeConfig); err != nil {
		if project.UI.Theme != "" {
			return fmt.Errorf("[ui] theme: %w", err)
		}

		return err
	}

	return nil
}

// projectFileOf says which file has the [connection]: the project file, or the
// file that was named, or the config of the user.
func projectFileOf(options LoadOptions, localConfigPath string) string {
	if localConfigPath != "" {
		if table, err := readConfigTable(localConfigPath); err == nil {
			if _, has := table["connection"]; has {
				return localConfigPath
			}
		}
	}

	return options.File
}

// UseThemePreset makes the preset the theme of this run. It is what --theme
// does: the colors and the transparency of the config stay, the preset is the
// one asked for, and nothing is written to a file. It must run before any
// component is made.
func UseThemePreset(preset string) error {
	themeConfig := App.ThemeConfig()
	themeConfig.Preset = preset

	if err := ApplyTheme(themeConfig); err != nil {
		return fmt.Errorf("--theme: %w", err)
	}

	return nil
}

// ProjectPasswordWarning says, when the [connection] of a config file has a
// password written in it, why that is not a good place for it. It is "" when
// there is none, or when the password is an ${env:NAME} of the environment.
func (c *Config) ProjectPasswordWarning() string {
	if !c.Project.HasPassword() || c.ProjectFile == "" {
		return ""
	}

	if data, err := os.ReadFile(c.ProjectFile); err == nil {
		if raw, found := rawConnectionPassword(data); found && strings.Contains(raw, "${env:") {
			return ""
		}
	}

	warning := fmt.Sprintf("warning: %s has a password in clear text. Do not commit this file: add it to .gitignore, "+
		"or write password = \"${env:YOUR_VARIABLE}\" and keep the password in the environment", c.ProjectFile)

	if info, err := os.Stat(c.ProjectFile); err == nil && info.Mode().Perm()&0o077 != 0 {
		warning += fmt.Sprintf(" (the file is readable by other users: chmod 600 %s)", c.ProjectFile)
	}

	return warning
}

// expandEnvVars expands environment variables in the format ${env:VAR_NAME}.
// Variables without the "env:" prefix (e.g., ${port}) are left unchanged
// to maintain compatibility with dynamic variables used at connection time.
func expandEnvVars(s string) string {
	return os.Expand(s, func(key string) string {
		if envKey, found := strings.CutPrefix(key, "env:"); found {
			return os.Getenv(envKey)
		}
		// Keep non-env variables unchanged (e.g., ${port})
		return "${" + key + "}"
	})
}

// SaveConnections writes the connection list back to the file it came from:
// the local config when that file defines [[database]] (it replaces the global
// list), otherwise the global config.
func (c *Config) SaveConnections(connections []models.Connection) error {
	configFile := c.ConfigFile
	toLocal := false
	var configTable map[string]any
	if c.LocalConfigFile != "" {
		local, err := readConfigTable(c.LocalConfigFile)
		if err != nil {
			return err
		}
		if _, toLocal = local["database"]; toLocal {
			configFile = c.LocalConfigFile
			configTable = local
		}
	}
	if configTable == nil {
		var err error
		configTable, err = readConfigTable(configFile)
		if err != nil {
			return err
		}
	}

	var value any
	if len(connections) == 0 {
		value = nil
		if toLocal {
			// Keep an empty list so the local file still replaces the global one.
			value = []any{}
		}
	} else {
		var err error
		value, err = preserveConnectionTemplates(configTable["database"], connections)
		if err != nil {
			return err
		}
	}
	if err := saveConfigTable(configFile, configTable, "database", value); err != nil {
		return err
	}
	c.Connections = connections
	return nil
}

// preserveConnectionTemplates keeps raw config values for fields that have not
// changed in the in-memory connection list. In particular, this prevents an
// expanded ${env:...} URL from being written back as a literal credential.
func preserveConnectionTemplates(rawDatabase any, connections []models.Connection) ([]any, error) {
	rawRows, ok := rawDatabase.([]any)
	if !ok || len(rawRows) == 0 {
		return marshalConnectionRows(connections)
	}

	encoded, err := toml.Marshal(map[string]any{"database": rawDatabase})
	if err != nil {
		return nil, err
	}
	var originalConfig struct {
		Connections []models.Connection `toml:"database"`
	}
	if err := toml.Unmarshal([]byte(expandEnvVars(string(encoded))), &originalConfig); err != nil {
		return nil, fmt.Errorf("reading original database connections: %w", err)
	}
	if len(originalConfig.Connections) != len(rawRows) {
		return nil, fmt.Errorf("database config has %d raw rows but decoded %d connections", len(rawRows), len(originalConfig.Connections))
	}
	for i := range originalConfig.Connections {
		originalConfig.Connections[i].URL = parseConfigURL(&originalConfig.Connections[i])
	}

	originalRows := make([]map[string]any, len(rawRows))
	for i, row := range rawRows {
		rowMap, ok := row.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("database connection %d is not a table", i)
		}
		originalRows[i] = rowMap
	}

	// Names identify normal edits/additions/deletions. If the single remaining
	// connection was renamed, pair it with the sole unmatched original.
	matches := make([]int, len(connections))
	for i := range matches {
		matches[i] = -1
	}
	usedOriginals := make([]bool, len(originalConfig.Connections))
	for i, connection := range connections {
		for j, original := range originalConfig.Connections {
			if !usedOriginals[j] && connection.Name == original.Name {
				matches[i] = j
				usedOriginals[j] = true
				break
			}
		}
	}

	var unmatchedConnections, unmatchedOriginals []int
	for i, match := range matches {
		if match < 0 {
			unmatchedConnections = append(unmatchedConnections, i)
		}
	}
	for i, used := range usedOriginals {
		if !used {
			unmatchedOriginals = append(unmatchedOriginals, i)
		}
	}
	if len(unmatchedConnections) == 1 && len(unmatchedOriginals) == 1 {
		matches[unmatchedConnections[0]] = unmatchedOriginals[0]
	}

	rows := make([]any, len(connections))
	for i, connection := range connections {
		match := matches[i]
		if match < 0 {
			values, err := marshalConnectionConfig(connection)
			if err != nil {
				return nil, err
			}
			rows[i] = values
			continue
		}

		originalValues, err := marshalConnectionConfig(originalConfig.Connections[match])
		if err != nil {
			return nil, err
		}
		updatedValues, err := marshalConnectionConfig(connection)
		if err != nil {
			return nil, err
		}
		row := make(map[string]any, len(originalRows[match])+len(updatedValues))
		for key, value := range originalRows[match] {
			row[key] = value
		}
		for key, oldValue := range originalValues {
			newValue, exists := updatedValues[key]
			if !exists {
				delete(row, key)
			} else if !reflect.DeepEqual(oldValue, newValue) {
				row[key] = newValue
			}
		}
		for key, newValue := range updatedValues {
			if oldValue, exists := originalValues[key]; !exists || !reflect.DeepEqual(oldValue, newValue) {
				row[key] = newValue
			}
		}
		rows[i] = row
	}
	return rows, nil
}

func marshalConnectionRows(connections []models.Connection) ([]any, error) {
	rows := make([]any, len(connections))
	for i, connection := range connections {
		values, err := marshalConnectionConfig(connection)
		if err != nil {
			return nil, err
		}
		rows[i] = values
	}
	return rows, nil
}

func marshalConnectionConfig(connection models.Connection) (map[string]any, error) {
	values := map[string]any{"Name": connection.Name}
	if connection.URL != "" {
		values["URL"] = connection.URL
	}
	if connection.Provider != "" {
		values["Provider"] = connection.Provider
	}
	if connection.Username != "" {
		values["Username"] = connection.Username
	}
	if connection.Password != "" {
		values["Password"] = connection.Password
	}
	if connection.Hostname != "" {
		values["Hostname"] = connection.Hostname
	}
	if connection.Port != "" {
		values["Port"] = connection.Port
	}
	if connection.DBName != "" {
		values["DBName"] = connection.DBName
	}
	if connection.URLParams != "" {
		values["URLParams"] = connection.URLParams
	}
	if connection.ReadOnly {
		values["ReadOnly"] = connection.ReadOnly
	}
	if connection.MaxOpenConnections != nil {
		values["max_open_connections"] = connection.MaxOpenConnections
	}
	if connection.MaxIdleConnections != nil {
		values["max_idle_connections"] = connection.MaxIdleConnections
	}
	if len(connection.Schemas) > 0 {
		values["Schemas"] = connection.Schemas
	}
	if len(connection.Commands) > 0 {
		values["Commands"] = connection.Commands
	}

	encoded, err := toml.Marshal(values)
	if err != nil {
		return nil, err
	}
	if err := toml.Unmarshal(encoded, &values); err != nil {
		return nil, err
	}
	return values, nil
}

// SaveThemePreset writes the preset to the local config when one is in use,
// otherwise to the global config.
func (c *Config) SaveThemePreset(preset string) error {
	theme := &ThemeConfig{Preset: preset}
	if c.Theme != nil {
		// Picking a preset does not turn the transparency off.
		theme.Transparent = c.Theme.Transparent
	}
	if err := saveConfigKey(c.activeConfigFile(), "theme", theme); err != nil {
		return err
	}
	c.Theme = theme
	return nil
}

func (c *Config) activeConfigFile() string {
	if c.LocalConfigFile != "" {
		return c.LocalConfigFile
	}
	return c.ConfigFile
}

// saveConfigKey replaces one top-level key in configFile and keeps the rest
// of that file's own content. It never writes the merged global and local
// configuration, so a save to .lazysql.toml cannot copy global connections
// or settings into it. A nil value removes the key.
func saveConfigKey(configFile, key string, value any) error {
	table, err := readConfigTable(configFile)
	if err != nil {
		return err
	}
	return saveConfigTable(configFile, table, key, value)
}

func saveConfigTable(configFile string, table map[string]any, key string, value any) error {
	if value == nil {
		delete(table, key)
	} else {
		table[key] = value
	}
	// Older versions wrote these runtime paths into config files.
	delete(table, "ConfigFile")
	delete(table, "LocalConfigFile")

	data, err := toml.Marshal(table)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(configFile), 0o700); err != nil {
		return err
	}

	// A write that fails leaves the file that was there.
	return atomicfile.Write(configFile, data)
}

// readConfigTable reads a config file as written on disk, without expanding
// environment variables, so untouched values are saved back unchanged.
func readConfigTable(configFile string) (map[string]any, error) {
	data, err := os.ReadFile(configFile)
	if os.IsNotExist(err) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}

	table := map[string]any{}
	if err := toml.Unmarshal(data, &table); err != nil {
		return nil, fmt.Errorf("reading %s: %w", configFile, err)
	}
	return table, nil
}

// parseConfigURL automatically generates the URL from the connection struct
// if the URL is empty. It is useful for handling usernames and passwords with
// special characters. NOTE: Only MSSQL is supported for now!
func parseConfigURL(conn *models.Connection) string {
	if conn.URL != "" {
		return conn.URL
	}

	// Only MSSQL is supported for now.
	if conn.Provider != drivers.DriverMSSQL {
		return conn.URL
	}

	user := url.QueryEscape(conn.Username)
	pass := url.QueryEscape(conn.Password)

	return fmt.Sprintf(
		"%s://%s:%s@%s:%s?database=%s%s",
		conn.Provider,
		user,
		pass,
		conn.Hostname,
		conn.Port,
		conn.DBName,
		conn.URLParams,
	)
}

// rawConnectionPassword is the text that the password of the [connection]
// table has in the file, before any ${env:NAME} is replaced. It reads lines, not
// TOML: it is for deciding what to warn about, not for reading the value.
func rawConnectionPassword(data []byte) (string, bool) {
	inConnection := false

	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)

		switch {
		case strings.HasPrefix(line, "["):
			header, _, _ := strings.Cut(line, "#")
			inConnection = strings.TrimSpace(header) == "[connection]"
		case inConnection && strings.HasPrefix(line, "password"):
			rest := strings.TrimSpace(strings.TrimPrefix(line, "password"))
			if value, ok := strings.CutPrefix(rest, "="); ok {
				return strings.TrimSpace(value), true
			}
		}
	}

	return "", false
}
