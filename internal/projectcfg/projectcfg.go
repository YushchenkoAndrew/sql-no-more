// Package projectcfg reads the parts of a config file that are about one
// project: the connection to open (the [connection] table, its [connection.options])
// and the settings of the screen ([ui]).
//
//	[connection]
//	name     = "focal"           # what `connect focal` finds it by
//	driver   = "postgres"        # postgres, mysql, sqlite, sqlserver or clickhouse
//	host     = "localhost"
//	port     = 5432
//	username = "app"
//	password = "${env:FOCAL_DB_PASSWORD}"   # do not commit a real one
//	database = "focal"
//
//	[connection.options]
//	sslmode         = "require"
//	connect_timeout = 10
//
//	[ui]
//	theme          = "nord"
//	max_query_rows = 5000
//
// The tables are read from the files of the configuration by the loader of the
// application (app.LoadConfig), which is the one place that decodes TOML, so a
// project file is not a second kind of configuration: it is the same files,
// found the same way, with two more tables. This package only checks them and
// gives them a shape. A message of an error names the key, never its value: a
// password must not get to the screen through a typo.
package projectcfg

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Connection is the [connection] table.
type Connection struct {
	Name     string
	Driver   string
	Host     string
	Port     string
	Username string
	Password string
	Database string
	// Options go to the connection as they are written: sslmode, connect_timeout...
	Options map[string]string
}

// UI is the [ui] table. A nil value is not set.
type UI struct {
	Theme        string
	MaxQueryRows *int
}

// Project is what a config file says about a project.
type Project struct {
	Connection *Connection
	UI         UI
}

var (
	connectionKeys = map[string]bool{"name": true, "driver": true, "host": true, "port": true, "username": true, "password": true, "database": true, "options": true}
	uiKeys         = map[string]bool{"theme": true, "max_query_rows": true}
)

// FromTables checks the [connection] and [ui] tables, as the decoder of TOML
// gives them (maps), and makes a Project of them. A table that is nil or empty is
// not there: Connection is nil and UI is empty.
func FromTables(connection, ui map[string]any) (*Project, error) {
	project := &Project{}

	if len(connection) > 0 {
		parsed, err := connectionFrom(connection)
		if err != nil {
			return nil, err
		}

		project.Connection = parsed
	}

	if len(ui) > 0 {
		parsed, err := uiFrom(ui)
		if err != nil {
			return nil, err
		}

		project.UI = parsed
	}

	return project, nil
}

func connectionFrom(table map[string]any) (*Connection, error) {
	if err := checkKeys("connection", table, connectionKeys); err != nil {
		return nil, err
	}

	connection := &Connection{}

	fields := map[string]*string{
		"name": &connection.Name, "driver": &connection.Driver, "host": &connection.Host,
		"username": &connection.Username, "password": &connection.Password, "database": &connection.Database,
	}

	for key, field := range fields {
		value, ok := table[key]
		if !ok {
			continue
		}

		text, isText := value.(string)
		if !isText {
			return nil, fmt.Errorf("connection.%s must be text", key)
		}

		*field = text
	}

	if value, ok := table["port"]; ok {
		port, err := portFrom(value)
		if err != nil {
			return nil, err
		}

		connection.Port = port
	}

	if value, ok := table["options"]; ok {
		options, err := optionsFrom(value)
		if err != nil {
			return nil, err
		}

		connection.Options = options
	}

	return connection, nil
}

// portFrom takes a number or a text of digits, as people write both.
func portFrom(value any) (string, error) {
	var port int

	switch typed := value.(type) {
	case int64:
		port = int(typed)
	case int:
		port = typed
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		if err != nil {
			return "", fmt.Errorf("connection.port must be a number from 1 to 65535")
		}

		port = parsed
	default:
		return "", fmt.Errorf("connection.port must be a number from 1 to 65535")
	}

	if port < 1 || port > 65535 {
		return "", fmt.Errorf("connection.port must be a number from 1 to 65535")
	}

	return strconv.Itoa(port), nil
}

// optionsFrom makes the options text: a number or a boolean is written as it
// reads in the file.
func optionsFrom(value any) (map[string]string, error) {
	table, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("connection.options must be a table")
	}

	options := make(map[string]string, len(table))

	for key, raw := range table {
		switch typed := raw.(type) {
		case string:
			options[key] = typed
		case int64:
			options[key] = strconv.FormatInt(typed, 10)
		case int:
			options[key] = strconv.Itoa(typed)
		case float64:
			options[key] = strconv.FormatFloat(typed, 'f', -1, 64)
		case bool:
			options[key] = strconv.FormatBool(typed)
		default:
			return nil, fmt.Errorf("connection.options.%s must be text, a number or true/false", key)
		}
	}

	return options, nil
}

func uiFrom(table map[string]any) (UI, error) {
	if err := checkKeys("ui", table, uiKeys); err != nil {
		return UI{}, err
	}

	var ui UI

	if value, ok := table["theme"]; ok {
		text, isText := value.(string)
		if !isText || strings.TrimSpace(text) == "" {
			return UI{}, fmt.Errorf("ui.theme must be the name of a theme")
		}

		ui.Theme = strings.TrimSpace(text)
	}

	if value, ok := table["max_query_rows"]; ok {
		var rows int

		switch typed := value.(type) {
		case int64:
			rows = int(typed)
		case int:
			rows = typed
		default:
			return UI{}, fmt.Errorf("ui.max_query_rows must be a whole number (0 is no limit)")
		}

		if rows < 0 {
			return UI{}, fmt.Errorf("ui.max_query_rows must not be negative (0 is no limit)")
		}

		ui.MaxQueryRows = &rows
	}

	return ui, nil
}

// checkKeys refuses a key that is not known, so a typo is told and not ignored.
// The message has the key, not its value.
func checkKeys(table string, values map[string]any, known map[string]bool) error {
	var unknown []string

	for key := range values {
		if !known[key] {
			unknown = append(unknown, key)
		}
	}

	if len(unknown) == 0 {
		return nil
	}

	sort.Strings(unknown)

	names := make([]string, 0, len(known))
	for key := range known {
		names = append(names, key)
	}

	sort.Strings(names)

	return fmt.Errorf("unknown key %s.%s (the keys are: %s)", table, unknown[0], strings.Join(names, ", "))
}

// HasPassword says that the connection of the project has a password written in
// the file.
func (project *Project) HasPassword() bool {
	return project != nil && project.Connection != nil && project.Connection.Password != ""
}
