package cli

import (
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/jorgerojas26/lazysql/internal/projectcfg"
	"github.com/jorgerojas26/lazysql/models"
)

// The names of the drivers, as models.Connection.Provider and the drivers
// package write them (drivers cannot be imported here: it pulls every driver).
const (
	driverPostgres   = "postgres"
	driverMySQL      = "mysql"
	driverSQLite     = "sqlite3"
	driverSQLServer  = "sqlserver"
	driverClickHouse = "clickhouse"
)

// driverNames are the names a driver goes by on the command line.
var driverNames = map[string]string{
	"postgres": driverPostgres, "postgresql": driverPostgres, "pg": driverPostgres,
	"mysql": driverMySQL, "mariadb": driverMySQL,
	"sqlite": driverSQLite, "sqlite3": driverSQLite,
	"sqlserver": driverSQLServer, "mssql": driverSQLServer,
	"clickhouse": driverClickHouse, "ch": driverClickHouse,
}

// DriverList is what the errors say can be used.
const DriverList = "postgres, mysql, sqlite, sqlserver, clickhouse"

// NormalizeDriver gives the name of the driver for any of its names.
func NormalizeDriver(name string) (string, bool) {
	driver, ok := driverNames[strings.ToLower(strings.TrimSpace(name))]

	return driver, ok
}

// Spec is a connection that is being put together. Its password is kept apart
// from the rest, so that nothing that prints a Spec prints it.
type Spec struct {
	// Name is the name of a connection of the config, "" for one made here.
	Name     string
	Driver   string
	Host     string
	Port     string
	User     string
	Database string
	Options  map[string]string

	// Password is not written by String or %v of the Spec; see Redacted.
	Password    string
	PasswordSet bool

	// Named is a connection of the config that is used as it is.
	Named *models.Connection
}

// Redacted describes the connection without the password, for messages.
func (spec *Spec) Redacted() string {
	switch {
	case spec.Named != nil && spec.Named.Name != "":
		return spec.Named.Name
	case spec.Driver == driverSQLite:
		return "sqlite " + spec.Database
	}

	target := spec.Host
	if spec.Port != "" {
		target += ":" + spec.Port
	}

	if spec.User != "" {
		target = spec.User + "@" + target
	}

	if spec.Database != "" {
		target += "/" + spec.Database
	}

	return spec.Driver + " " + target
}

// Resolve puts a connection together from the command line, the connection of
// the config file and the connections of the config, in this order of strength:
//
//  1. what the command line says,
//  2. the [connection] of the config file, when it is for the same driver,
//  3. the defaults (host localhost; the port of the driver is left to it).
//
// The target of the command is a driver, or the name of a connection of the
// config, or nothing (then the [connection] of the config file is the one). A
// driver wins over a name that is the same.
func Resolve(connect Connect, project *projectcfg.Connection, named []models.Connection) (*Spec, error) {
	target := strings.TrimSpace(connect.Target)

	if driver, ok := NormalizeDriver(target); ok {
		return fromDriver(connect, driver, project)
	}

	if target == "" {
		if project == nil {
			return nil, errors.New("connect needs a driver (" + DriverList + "), the name of a connection, " +
				"or a [connection] in a config file: sql-no-more connect postgres --host localhost --user app --database app")
		}

		driver, ok := NormalizeDriver(project.Driver)
		if !ok {
			return nil, fmt.Errorf("the [connection] of the config file needs a driver (%s)", DriverList)
		}

		return fromDriver(connect, driver, project)
	}

	return fromName(connect, target, project, named)
}

// fromDriver makes the connection of a driver: what the command line says,
// then what the config file has for the same driver.
func fromDriver(connect Connect, driver string, project *projectcfg.Connection) (*Spec, error) {
	spec := &Spec{Driver: driver, Options: map[string]string{}}

	if project != nil {
		projectDriver, known := NormalizeDriver(project.Driver)
		if project.Driver == "" || (known && projectDriver == driver) {
			spec.Name, spec.Host, spec.Port = project.Name, project.Host, project.Port
			spec.User, spec.Database = project.Username, project.Database

			for key, value := range project.Options {
				spec.Options[key] = value
			}

			if project.Password != "" {
				spec.Password, spec.PasswordSet = project.Password, true
			}
		}
	}

	return finish(spec, connect)
}

// fromName finds a connection by its name.
func fromName(connect Connect, name string, project *projectcfg.Connection, named []models.Connection) (*Spec, error) {
	if project != nil && project.Name != "" && project.Name == name {
		driver, ok := NormalizeDriver(project.Driver)
		if !ok {
			return nil, fmt.Errorf("the connection %q of the config file needs a driver (%s)", name, DriverList)
		}

		return fromDriver(connect, driver, project)
	}

	var found *models.Connection

	for i := range named {
		if named[i].Name == name {
			found = &named[i]

			break
		}
	}

	if found == nil {
		for i := range named {
			if strings.EqualFold(named[i].Name, name) {
				found = &named[i]

				break
			}
		}
	}

	if found == nil {
		return nil, fmt.Errorf("%q is not a driver (%s) nor the name of a connection%s", name, DriverList, knownNames(project, named))
	}

	if len(found.Commands) > 0 {
		return nil, fmt.Errorf("the connection %q runs commands before it connects: open it from the list of connections", name)
	}

	overrides := connect.Host != "" || connect.Port != "" || connect.User != "" || connect.Database != "" || len(connect.Options) > 0
	if !overrides {
		return &Spec{Name: found.Name, Driver: found.Provider, Named: found}, nil
	}

	if found.URL != "" {
		return nil, fmt.Errorf("the connection %q is a URL, which --host, --port, --user, --database and --option cannot change; "+
			"change the URL in the config, or name a driver instead", name)
	}

	driver, ok := NormalizeDriver(found.Provider)
	if !ok {
		return nil, fmt.Errorf("the connection %q has no known provider (%s)", name, DriverList)
	}

	spec := &Spec{
		Name: found.Name, Driver: driver, Host: found.Hostname, Port: found.Port, User: found.Username, Database: found.DBName,
		Options: map[string]string{},
	}

	if found.Password != "" {
		spec.Password, spec.PasswordSet = found.Password, true
	}

	return finish(spec, connect)
}

// knownNames lists the names that could have been meant (names only).
func knownNames(project *projectcfg.Connection, named []models.Connection) string {
	var names []string

	if project != nil && project.Name != "" {
		names = append(names, project.Name)
	}

	for _, connection := range named {
		if connection.Name != "" {
			names = append(names, connection.Name)
		}
	}

	if len(names) == 0 {
		return ""
	}

	sort.Strings(names)

	return " (the connections are: " + strings.Join(names, ", ") + ")"
}

// finish lays the command line over the spec and checks the result.
func finish(spec *Spec, connect Connect) (*Spec, error) {
	sqlite := spec.Driver == driverSQLite

	if sqlite {
		for flagName, value := range map[string]string{"--host": connect.Host, "--port": connect.Port, "--user": connect.User} {
			if value != "" {
				return nil, fmt.Errorf("%s does not apply to SQLite: it is a file, give it with --database ./database.db", flagName)
			}
		}

		// What a config file has for the network does not mean anything here.
		spec.Host, spec.Port, spec.User = "", "", ""
	}

	if connect.Host != "" {
		spec.Host = connect.Host
	}

	if connect.Port != "" {
		spec.Port = connect.Port
	}

	if connect.User != "" {
		spec.User = connect.User
	}

	if connect.Database != "" {
		spec.Database = connect.Database
	}

	for _, option := range connect.Options {
		key, value, ok := strings.Cut(option, "=")
		if !ok || !validOptionKey(key) {
			return nil, fmt.Errorf("--option %q: write it as key=value, with letters, digits, _ . or - in the key", redactOption(option))
		}

		spec.Options[key] = value
	}

	if spec.Port != "" {
		port, err := strconv.Atoi(strings.TrimSpace(spec.Port))
		if err != nil || port < 1 || port > 65535 {
			return nil, errors.New("the port must be a number from 1 to 65535")
		}

		spec.Port = strconv.Itoa(port)
	}

	if sqlite {
		if spec.Database == "" {
			return nil, errors.New("sqlite needs the file of the database: sql-no-more connect sqlite --database ./database.db")
		}
	} else if spec.Host == "" {
		spec.Host = "localhost"
	}

	return spec, nil
}

func validOptionKey(key string) bool {
	if key == "" {
		return false
	}

	for _, char := range key {
		switch {
		case char >= 'a' && char <= 'z', char >= 'A' && char <= 'Z', char >= '0' && char <= '9', char == '_', char == '.', char == '-':
		default:
			return false
		}
	}

	return true
}

// redactOption shows the key of an option that was written wrong, not the value:
// an option can be a password (a driver may take one).
func redactOption(option string) string {
	if key, _, ok := strings.Cut(option, "="); ok {
		return key + "=..."
	}

	return option
}

// NeedsPassword says that the password is to be asked for: a driver that
// has users, a user, and no password from anywhere.
func (spec *Spec) NeedsPassword(connect Connect) bool {
	return spec.Named == nil && spec.Driver != driverSQLite && spec.User != "" && !spec.PasswordSet && !connect.NoPassword
}

// Connection makes the connection of the config that goes to the rest of the
// application, which opens it as it opens one of a URL.
func (spec *Spec) Connection(readOnly bool) (models.Connection, error) {
	if spec.Named != nil {
		connection := *spec.Named
		connection.ReadOnly = connection.ReadOnly || readOnly

		return connection, nil
	}

	address, err := spec.URL()
	if err != nil {
		return models.Connection{}, err
	}

	return models.Connection{
		Name:     spec.Name,
		Provider: spec.Driver,
		URL:      address,
		DBName:   databaseOf(spec),
		ReadOnly: readOnly,
	}, nil
}

func databaseOf(spec *Spec) string {
	if spec.Driver == driverSQLite {
		return ""
	}

	return spec.Database
}

// URL is the URL of the connection, with the password in it. It is for the
// driver: it is never printed, logged or put in an error (see internal/secret).
// The user and the password are escaped, so any character can be in them.
func (spec *Spec) URL() (string, error) {
	query := optionsQuery(spec.Options)

	switch spec.Driver {
	case driverSQLite:
		if len(spec.Options) == 0 {
			return spec.Database, nil
		}

		return "file:" + spec.Database + "?" + query, nil
	case driverPostgres, driverMySQL, driverClickHouse:
		address := url.URL{Scheme: spec.Driver, User: userInfo(spec), Host: hostPort(spec), Path: "/" + spec.Database}
		if spec.Database == "" {
			address.Path = ""
		}

		address.RawQuery = query

		return address.String(), nil
	case driverSQLServer:
		options := map[string]string{}
		for key, value := range spec.Options {
			options[key] = value
		}

		if spec.Database != "" {
			options["database"] = spec.Database
		}

		address := url.URL{Scheme: spec.Driver, User: userInfo(spec), Host: hostPort(spec), RawQuery: optionsQuery(options)}

		return address.String(), nil
	}

	return "", fmt.Errorf("unknown driver %q (%s)", spec.Driver, DriverList)
}

func userInfo(spec *Spec) *url.Userinfo {
	switch {
	case spec.User == "":
		return nil
	case spec.Password != "":
		return url.UserPassword(spec.User, spec.Password)
	}

	return url.User(spec.User)
}

func hostPort(spec *Spec) string {
	host := spec.Host
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}

	if spec.Port != "" {
		return host + ":" + spec.Port
	}

	return host
}

// optionsQuery writes the options in the order of their keys, so the same
// options always make the same URL.
func optionsQuery(options map[string]string) string {
	values := url.Values{}
	for key, value := range options {
		values.Set(key, value)
	}

	return values.Encode()
}
