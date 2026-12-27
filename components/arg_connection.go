package components

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/drivers"
	"github.com/jorgerojas26/lazysql/helpers"
	"github.com/jorgerojas26/lazysql/internal/secret"
	"github.com/jorgerojas26/lazysql/models"
)

// InitFromArg opens the connection of a URL given on the command line. The
// messages of its errors never have the password of the URL.
func InitFromArg(connectionString string, readOnly bool) error {
	parsed, err := helpers.ParseConnectionString(connectionString)
	if err != nil {
		return errors.New(secret.Scrub("could not parse connection string: "+err.Error(), passwordOfURL(connectionString)))
	}
	DBName := strings.Split(parsed.Normalize(",", "NULL", 0), ",")[3]

	if DBName == "NULL" {
		DBName = ""
	}

	connection := models.Connection{
		Name:     "",
		Provider: parsed.Driver,
		DBName:   DBName,
		URL:      connectionString,
		ReadOnly: readOnly,
	}

	return InitFromConnection(connection)
}

// InitFromConnection opens a connection and shows it, as InitFromArg does for a
// URL: the one way a connection is opened from the command line, whether it came
// as a URL, from its parts (connect) or by its name. Its errors never have the
// password.
func InitFromConnection(connection models.Connection) error {
	secrets := []string{passwordOfURL(connection.URL), connection.Password}
	hide := func(text string) error { return errors.New(secret.Scrub(text, secrets...)) }

	poolConfig, err := app.App.Config().EffectiveConnectionPool(connection)
	if err != nil {
		return fmt.Errorf("invalid connection pool configuration: %w", err)
	}

	var newDBDriver drivers.Driver
	switch connection.Provider {
	case drivers.DriverMySQL:
		newDBDriver = &drivers.MySQL{PoolConfig: poolConfig, ReadOnly: connection.ReadOnly}
	case drivers.DriverPostgres:
		newDBDriver = &drivers.Postgres{PoolConfig: poolConfig, ReadOnly: connection.ReadOnly}
	case drivers.DriverSqlite:
		newDBDriver = &drivers.SQLite{ReadOnly: connection.ReadOnly}
	case drivers.DriverMSSQL:
		newDBDriver = &drivers.MSSQL{PoolConfig: poolConfig, ReadOnly: connection.ReadOnly}
	case drivers.DriverClickHouse:
		newDBDriver = &drivers.ClickHouse{PoolConfig: poolConfig, ReadOnly: connection.ReadOnly}
	default:
		return fmt.Errorf("could not handle database driver %s", connection.Provider)
	}

	err = newDBDriver.Connect(app.App.Context(), connection.URL)
	if err != nil {
		return hide(fmt.Sprintf("could not connect to database %s: %s", describeConnection(connection), err))
	}
	initialTelemetryEngine = newDBDriver.GetProvider()
	initialTelemetryReadOnly = connection.ReadOnly
	mainPages.AddAndSwitchToPage(connection.URL, NewHomePage(connection, newDBDriver).Flex, true)

	return nil
}

// passwordOfURL is the password in the user information of a URL, "" when there
// is none or the URL does not parse.
func passwordOfURL(address string) string {
	parsed, err := url.Parse(address)
	if err != nil || parsed.User == nil {
		return ""
	}

	password, _ := parsed.User.Password()

	return password
}

// describeConnection says which connection could not be opened, without the
// password: its name, or its URL with the password masked.
func describeConnection(connection models.Connection) string {
	if connection.Name != "" {
		return connection.Name
	}

	return secret.RedactURL(connection.URL)
}
