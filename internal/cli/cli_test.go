package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/projectcfg"
	"github.com/jorgerojas26/lazysql/internal/secret"
	"github.com/jorgerojas26/lazysql/models"
)

func parse(t *testing.T, args ...string) *Options {
	t.Helper()

	options, err := Parse(args, "sql-no-more", io.Discard)
	if err != nil {
		t.Fatalf("Parse(%v): %v", args, err)
	}

	return options
}

func parseErr(t *testing.T, args ...string) error {
	t.Helper()

	_, err := Parse(args, "sql-no-more", io.Discard)
	if err == nil {
		t.Fatalf("Parse(%v) worked", args)
	}

	return err
}

// ---- arguments ----

func TestNoArgumentsIsThePicker(t *testing.T) {
	options := parse(t)
	if options.Command != "" || options.URL != "" || options.ConfigPath != "" || options.LogLevel != "info" {
		t.Errorf("%+v", options)
	}
}

func TestAURLStillWorksAsBefore(t *testing.T) {
	for _, args := range [][]string{
		{"postgres://u:p@h/db"},
		{"--read-only", "postgres://u:p@h/db"},
		{"postgres://u:p@h/db", "--read-only"},
		{"./database.db"},
	} {
		options := parse(t, args...)

		if options.Command != "" || options.URL == "" || options.URL != args[len(args)-1] && options.URL != args[0] && options.URL != args[1] {
			t.Errorf("%v: %+v", args, options)
		}
	}

	if err := parseErr(t, "a://b", "c://d"); !strings.Contains(err.Error(), "single connection") {
		t.Errorf("two URLs: %v", err)
	}
}

func TestTheOldFlagsKeepTheirNames(t *testing.T) {
	options := parse(t, "-config", "/tmp/x.toml", "-loglevel", "debug", "-logfile", "/tmp/l", "-read-only", "-no-telemetry", "-version")

	if options.ConfigPath != "/tmp/x.toml" || options.LogLevel != "debug" || options.LogFile != "/tmp/l" || !options.ReadOnly || !options.NoTelemetry || !options.Version {
		t.Errorf("%+v", options)
	}
}

func TestConnectWithEveryShortAndLongFlag(t *testing.T) {
	short := parse(t, "connect", "postgres", "-H", "db.local", "-p", "5433", "-U", "app", "-d", "focal", "-o", "sslmode=require", "-o", "connect_timeout=5")
	long := parse(t, "connect", "postgres", "--host", "db.local", "--port", "5433", "--user", "app", "--database", "focal", "--option", "sslmode=require", "--option=connect_timeout=5")

	want := Connect{
		Target: "postgres", Host: "db.local", Port: "5433", User: "app", Database: "focal",
		Options: []string{"sslmode=require", "connect_timeout=5"},
	}

	if short.Command != "connect" || !reflect.DeepEqual(short.Connect, want) {
		t.Errorf("short: %+v", short.Connect)
	}

	if !reflect.DeepEqual(long.Connect, want) {
		t.Errorf("long: %+v", long.Connect)
	}
}

func TestFlagsCanComeBeforeOrAfterTheCommand(t *testing.T) {
	a := parse(t, "--theme", "nord", "-H", "h", "connect", "mysql")
	b := parse(t, "connect", "mysql", "-H", "h", "--theme", "nord")
	c := parse(t, "connect", "-H", "h", "mysql", "--theme=nord")

	for i, options := range []*Options{a, b, c} {
		if options.Command != "connect" || options.Connect.Target != "mysql" || options.Connect.Host != "h" || options.Theme != "nord" {
			t.Errorf("%d: %+v", i, options)
		}
	}
}

func TestConnectWithNothingAfterItUsesTheConfig(t *testing.T) {
	options := parse(t, "connect")
	if options.Command != "connect" || options.Connect.Target != "" {
		t.Errorf("%+v", options)
	}
}

func TestSQLiteNeedsNoNetworkArguments(t *testing.T) {
	options := parse(t, "connect", "sqlite", "--database", "./database.db")
	if options.Connect.Host != "" || options.Connect.Port != "" || options.Connect.User != "" || options.Connect.Database != "./database.db" {
		t.Errorf("%+v", options.Connect)
	}
}

func TestTheConfigFlagsAndTheirConflict(t *testing.T) {
	if got := parse(t, "-c", "p.toml"); got.ConfigPath != "p.toml" {
		t.Errorf("-c: %+v", got)
	}

	if got := parse(t, "--config", "p.toml"); got.ConfigPath != "p.toml" {
		t.Errorf("--config: %+v", got)
	}

	if got := parse(t, "--no-config"); !got.NoConfig {
		t.Errorf("--no-config: %+v", got)
	}

	if err := parseErr(t, "-c", "p.toml", "--no-config"); !strings.Contains(err.Error(), "cannot be used together") {
		t.Errorf("%v", err)
	}
}

func TestConnectFlagsWithoutConnectAreAnError(t *testing.T) {
	for _, args := range [][]string{{"--host", "h"}, {"-H", "h", "postgres://x/y"}, {"-p", "1"}, {"--user", "u"}, {"-d", "x"}, {"--option", "a=b"}, {"--password-stdin"}, {"--no-password"}} {
		if err := parseErr(t, args...); !strings.Contains(err.Error(), "connect command") {
			t.Errorf("%v: %v", args, err)
		}
	}
}

func TestPasswordFlagAndItsShortForm(t *testing.T) {
	cases := [][]string{
		{"connect", "postgres", "--password", "s3cret"},
		{"connect", "postgres", "--password=s3cret"},
		{"connect", "postgres", "-password", "s3cret"},
		{"connect", "postgres", "-W", "s3cret"},
		{"connect", "postgres", "-W=s3cret"},
		{"-W", "s3cret", "connect", "postgres"},
		{"connect", "-W", "s3cret", "postgres", "--host", "h"},
	}

	for _, args := range cases {
		options := parse(t, args...)
		if options.Connect.Password != "s3cret" || !options.Connect.PasswordGiven {
			t.Errorf("%v: %+v", args, options.Connect.PasswordGiven)
		}
	}

	if got := parse(t, "connect", "postgres"); got.Connect.PasswordGiven || got.Connect.Password != "" {
		t.Error("a password that was not given is there")
	}
}

func TestPasswordsWithSpecialCharactersAndSpacesAreKeptAsTyped(t *testing.T) {
	passwords := []string{
		"my secret password",
		"  leading and trailing  ",
		`p@ss/w:rd#1 ?&=%é`,
		"quote'and\"double",
		"$HOME `ls` \\ ; | & > <",
		"-starts-with-dash",
		"--looks-like-a-flag",
		"a=b",
		"日本語パスワード",
		"tab\there",
		"",
	}

	for _, password := range passwords {
		for _, form := range [][]string{{"--password", password}, {"-W", password}, {"--password=" + password}, {"-W=" + password}} {
			args := append([]string{"connect", "postgres", "--host", "h", "--user", "u", "--database", "d"}, form...)

			options := parse(t, args...)
			if options.Connect.Password != password || !options.Connect.PasswordGiven {
				t.Errorf("%q: read as %q (given %v)", form, options.Connect.Password, options.Connect.PasswordGiven)

				continue
			}

			spec := mustResolve(t, options.Connect, nil)
			if err := GatherPassword(spec, options.Connect, PasswordSource{}); err != nil {
				t.Fatal(err)
			}

			// The driver gets the password whole: the URL, read back, has it.
			parsed, err := url.Parse(urlOf(t, spec))
			if err != nil {
				t.Fatalf("%q: %v", password, err)
			}

			got, _ := parsed.User.Password()
			if spec.Password != password || (password != "" && got != password) {
				t.Errorf("%q: spec has %q, the URL has %q", password, spec.Password, got)
			}
		}
	}
}

func TestAnEmptyPasswordIsAPasswordAndIsNotAsked(t *testing.T) {
	var asked []string

	options := parse(t, "connect", "postgres", "-U", "u", "--password", "")
	spec := mustResolve(t, options.Connect, nil)

	if err := GatherPassword(spec, options.Connect, source(nil, nil, "", true, &asked, "typed")); err != nil {
		t.Fatal(err)
	}

	if !spec.PasswordSet || spec.Password != "" || len(asked) != 0 {
		t.Errorf("set %v, password %q, asked %v", spec.PasswordSet, spec.Password, asked)
	}
}

func TestThePasswordFlagBeatsTheConfigFileAndEveryOtherPassword(t *testing.T) {
	var asked []string

	project := &projectcfg.Connection{Driver: "postgres", Host: "h", Username: "app", Password: "from-toml", Database: "d"}

	options := parse(t, "connect", "postgres", "--password", "from-cli")
	spec := mustResolve(t, options.Connect, project)

	if spec.Password != "from-toml" {
		t.Fatalf("the file should have been read first: %q", spec.Password)
	}

	if err := GatherPassword(spec, options.Connect, source(nil, nil, "", true, &asked, "typed")); err != nil {
		t.Fatal(err)
	}

	if spec.Password != "from-cli" || len(asked) != 0 {
		t.Errorf("password %q, asked %v", spec.Password, asked)
	}

	if got := urlOf(t, spec); got != "postgres://app:from-cli@h/d" || strings.Contains(got, "from-toml") {
		t.Errorf("%q", got)
	}

	// Without the flag the file's password is still the one.
	options = parse(t, "connect", "postgres")
	spec = mustResolve(t, options.Connect, project)

	if err := GatherPassword(spec, options.Connect, source(nil, nil, "", true, &asked, "typed")); err != nil || spec.Password != "from-toml" {
		t.Errorf("%v %q", err, spec.Password)
	}
}

func TestThePasswordFlagAgainstTheOtherSourcesAndNoPassword(t *testing.T) {
	var asked []string

	for _, args := range [][]string{
		{"connect", "postgres", "-W", "x", "--password-env", "E"},
		{"connect", "postgres", "-W", "x", "--password-file", "/f"},
		{"connect", "postgres", "-W", "x", "--password-stdin"},
		{"connect", "postgres", "-W", "x", "--no-password"},
	} {
		options := parse(t, args...)
		spec := mustResolve(t, options.Connect, nil)

		err := GatherPassword(spec, options.Connect, source(nil, nil, "", true, &asked, "typed"))
		if err == nil {
			t.Errorf("%v worked", args)
		} else if strings.Contains(err.Error(), "x") && strings.Contains(err.Error(), "=x") {
			t.Errorf("%v: %v", args, err)
		}
	}
}

func TestWithoutThePasswordFlagTheHiddenPromptIsStillUsed(t *testing.T) {
	var asked []string

	options := parse(t, "connect", "postgres", "-H", "h", "-U", "app")
	spec := mustResolve(t, options.Connect, nil)

	if err := GatherPassword(spec, options.Connect, source(nil, nil, "", true, &asked, "typed-at-prompt")); err != nil {
		t.Fatal(err)
	}

	if len(asked) != 1 || spec.Password != "typed-at-prompt" || !strings.Contains(urlOf(t, spec), "typed-at-prompt") {
		t.Errorf("asked %v, password %q", asked, spec.Password)
	}
}

func TestPasswordFlagIsForTheConnectCommand(t *testing.T) {
	for _, args := range [][]string{{"--password", "x"}, {"-W", "x"}} {
		if err := parseErr(t, args...); !strings.Contains(err.Error(), "connect command") || strings.Contains(err.Error(), "=x") {
			t.Errorf("%v: %v", args, err)
		}
	}
}

func TestThePasswordIsNeverInWhatIsPrinted(t *testing.T) {
	const password = "hunter2-very-secret"

	options := parse(t, "connect", "postgres", "-H", "h", "-U", "u", "-d", "d", "--password", password)

	// A Connect, an Options and the Spec are printed by the %v family.
	var printed []string

	for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
		printed = append(printed, fmt.Sprintf(verb, options.Connect), fmt.Sprintf(verb, options), fmt.Sprintf(verb, &options.Connect))
	}

	spec := mustResolve(t, options.Connect, nil)
	if err := GatherPassword(spec, options.Connect, PasswordSource{}); err != nil {
		t.Fatal(err)
	}

	printed = append(printed, spec.Redacted())

	connection, err := spec.Connection(false)
	if err != nil {
		t.Fatal(err)
	}

	address := connection.URL

	if !strings.Contains(address, password) {
		t.Fatal("the driver does not get the password")
	}

	// What can reach a screen or a log goes through Scrub or RedactURL.
	printed = append(printed,
		secret.RedactURL(address),
		secret.Scrub("could not connect to database "+address+": password authentication failed", password),
		secret.Scrub("dsn: user=u password="+password, password),
	)

	for _, text := range printed {
		if strings.Contains(text, password) {
			t.Errorf("the password is in %q", text)
		}
	}

	if got := fmt.Sprintf("%v", options.Connect); !strings.Contains(got, secret.Mask) {
		t.Errorf("a Connect with a password does not say so: %q", got)
	}
}

func TestAWrongFlagAfterThePasswordDoesNotEchoIt(t *testing.T) {
	var output bytes.Buffer

	_, err := Parse([]string{"connect", "postgres", "--password", "hunter2", "--nope"}, "sql-no-more", &output)
	if err == nil {
		t.Fatal("worked")
	}

	if strings.Contains(err.Error(), "hunter2") || strings.Contains(output.String(), "hunter2") {
		t.Errorf("echoed: %v / %s", err, output.String())
	}
}

func TestTooManyWordsAfterConnect(t *testing.T) {
	if err := parseErr(t, "connect", "postgres", "mysql"); !strings.Contains(err.Error(), "one driver or connection name") {
		t.Errorf("%v", err)
	}
}

func TestUnknownFlagAndHelp(t *testing.T) {
	parseErr(t, "--nope")

	var output bytes.Buffer

	if _, err := Parse([]string{"-h"}, "sql-no-more", &output); !errors.Is(err, ErrHelp) {
		t.Errorf("help: %v", err)
	}

	for _, want := range []string{"connect", "-host", "-password-env", "-no-config", "-theme", "connection_url"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("the help does not have %q", want)
		}
	}
}

// ---- resolving ----

func mustResolve(t *testing.T, connect Connect, project *projectcfg.Connection, named ...models.Connection) *Spec {
	t.Helper()

	spec, err := Resolve(connect, project, named)
	if err != nil {
		t.Fatalf("Resolve(%+v): %v", connect, err)
	}

	return spec
}

func urlOf(t *testing.T, spec *Spec) string {
	t.Helper()

	address, err := spec.URL()
	if err != nil {
		t.Fatal(err)
	}

	return address
}

func TestTheURLOfEachDriver(t *testing.T) {
	cases := []struct {
		name    string
		connect Connect
		want    string
	}{
		{"postgres", Connect{Target: "postgres", Host: "db", Port: "5433", User: "app", Database: "focal", Options: []string{"sslmode=require", "connect_timeout=5"}}, "postgres://app@db:5433/focal?connect_timeout=5&sslmode=require"},
		{"postgres defaults", Connect{Target: "pg", Database: "x"}, "postgres://localhost/x"},
		{"postgres no database", Connect{Target: "postgresql", Host: "h", User: "u"}, "postgres://u@h"},
		{"mysql", Connect{Target: "mysql", Host: "h", Port: "3306", User: "root", Database: "d"}, "mysql://root@h:3306/d"},
		{"mariadb", Connect{Target: "mariadb", Host: "h"}, "mysql://h"},
		{"clickhouse", Connect{Target: "clickhouse", Host: "h", Port: "9000", User: "default", Database: "d"}, "clickhouse://default@h:9000/d"},
		{"sqlserver", Connect{Target: "mssql", Host: "h", Port: "1433", User: "sa", Database: "d", Options: []string{"encrypt=true"}}, "sqlserver://sa@h:1433?database=d&encrypt=true"},
		{"sqlite", Connect{Target: "sqlite", Database: "./database.db"}, "./database.db"},
		{"sqlite3", Connect{Target: "sqlite3", Database: "/abs/data.db"}, "/abs/data.db"},
		{"sqlite with options", Connect{Target: "sqlite", Database: "./d.db", Options: []string{"mode=ro"}}, "file:./d.db?mode=ro"},
		{"ipv6", Connect{Target: "postgres", Host: "::1", Port: "5432"}, "postgres://[::1]:5432"},
	}

	for _, tc := range cases {
		if got := urlOf(t, mustResolve(t, tc.connect, nil)); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestThePasswordIsEscapedAndReadBackWhole(t *testing.T) {
	const password = `p@ss/w:rd#1 ?&=%é`

	for _, driver := range []string{"postgres", "mysql", "clickhouse", "sqlserver"} {
		spec := mustResolve(t, Connect{Target: driver, Host: "h", User: "us er@x", Database: "d"}, nil)
		spec.Password, spec.PasswordSet = password, true

		address := urlOf(t, spec)

		parsed, err := url.Parse(address)
		if err != nil {
			t.Fatalf("%s: %q does not parse: %v", driver, address, err)
		}

		got, _ := parsed.User.Password()
		if parsed.User.Username() != "us er@x" || got != password || parsed.Hostname() != "h" {
			t.Errorf("%s: user %q password %q host %q", driver, parsed.User.Username(), got, parsed.Hostname())
		}

		if secret.Scrub(address, password) == address {
			t.Errorf("%s: the password is not masked in %q", driver, address)
		}

		if strings.Contains(secret.Scrub(address, password), password) {
			t.Errorf("%s: masked URL still has the password", driver)
		}
	}
}

func TestSQLiteRefusesNetworkFlagsAndNeedsAFile(t *testing.T) {
	for _, connect := range []Connect{
		{Target: "sqlite", Host: "h", Database: "x"}, {Target: "sqlite", Port: "1", Database: "x"}, {Target: "sqlite", User: "u", Database: "x"},
	} {
		if _, err := Resolve(connect, nil, nil); err == nil || !strings.Contains(err.Error(), "does not apply to SQLite") {
			t.Errorf("%+v: %v", connect, err)
		}
	}

	if _, err := Resolve(Connect{Target: "sqlite"}, nil, nil); err == nil || !strings.Contains(err.Error(), "--database ./database.db") {
		t.Errorf("no file: %v", err)
	}
}

func TestBadPortsAndOptions(t *testing.T) {
	for _, port := range []string{"0", "65536", "abc", "-1"} {
		if _, err := Resolve(Connect{Target: "postgres", Port: port}, nil, nil); err == nil || !strings.Contains(err.Error(), "port") {
			t.Errorf("port %q: %v", port, err)
		}
	}

	for _, option := range []string{"novalue", "=x", "a b=c", "k&y=1"} {
		_, err := Resolve(Connect{Target: "postgres", Options: []string{option}}, nil, nil)
		if err == nil || !strings.Contains(err.Error(), "key=value") {
			t.Errorf("option %q: %v", option, err)
		}
	}

	// The value of a wrong option is not in the message: it can be a secret.
	_, err := Resolve(Connect{Target: "postgres", Options: []string{"a b=hunter2"}}, nil, nil)
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("the value is in the error: %v", err)
	}
}

func TestTheCommandLineWinsOverTheConfigFile(t *testing.T) {
	project := &projectcfg.Connection{
		Name: "focal", Driver: "postgres", Host: "from-file", Port: "5432", Username: "file-user", Password: "file-pw", Database: "filedb",
		Options: map[string]string{"sslmode": "disable", "connect_timeout": "10"},
	}

	// Nothing on the command line: the file is used as it is.
	spec := mustResolve(t, Connect{Target: "postgres"}, project)
	if got := urlOf(t, spec); got != "postgres://file-user:file-pw@from-file:5432/filedb?connect_timeout=10&sslmode=disable" {
		t.Errorf("file only: %q", got)
	}

	// Every field of the command line replaces the one of the file; the rest stays.
	spec = mustResolve(t, Connect{Target: "postgres", Host: "cli-host", Port: "6543", User: "cli-user", Database: "clidb", Options: []string{"sslmode=require"}}, project)

	want := "postgres://cli-user:file-pw@cli-host:6543/clidb?connect_timeout=10&sslmode=require"
	if got := urlOf(t, spec); got != want {
		t.Errorf("cli over file: %q, want %q", got, want)
	}

	// Only the host: the user, the database and the password are the file's.
	spec = mustResolve(t, Connect{Target: "postgres", Host: "other"}, project)
	if spec.Host != "other" || spec.User != "file-user" || spec.Database != "filedb" || spec.Password != "file-pw" {
		t.Errorf("partial: %+v", spec)
	}
}

func TestAFileForAnotherDriverIsNotInherited(t *testing.T) {
	project := &projectcfg.Connection{Driver: "mysql", Host: "mysqlhost", Username: "root", Password: "pw", Database: "d"}

	spec := mustResolve(t, Connect{Target: "postgres", Database: "x"}, project)
	if spec.Host != "localhost" || spec.User != "" || spec.Password != "" || spec.PasswordSet {
		t.Errorf("the mysql file leaked into postgres: %+v", spec)
	}
}

func TestConnectWithoutTargetUsesTheFileAndNeedsOne(t *testing.T) {
	project := &projectcfg.Connection{Driver: "mysql", Host: "h", Database: "d"}

	if got := urlOf(t, mustResolve(t, Connect{}, project)); got != "mysql://h/d" {
		t.Errorf("%q", got)
	}

	if _, err := Resolve(Connect{}, nil, nil); err == nil || !strings.Contains(err.Error(), "[connection]") {
		t.Errorf("nothing to connect to: %v", err)
	}

	if _, err := Resolve(Connect{}, &projectcfg.Connection{Host: "h"}, nil); err == nil || !strings.Contains(err.Error(), "driver") {
		t.Errorf("a file without a driver: %v", err)
	}
}

func TestANamedConnection(t *testing.T) {
	named := []models.Connection{
		{Name: "focal", Provider: "postgres", URL: "postgres://u:pw@h/focal"},
		{Name: "Shop", Provider: "mysql", Hostname: "mh", Port: "3306", Username: "root", Password: "pw", DBName: "shop"},
		{Name: "withcmd", Provider: "postgres", URL: "postgres://x", Commands: []*models.Command{{Command: "ssh"}}},
	}

	spec := mustResolve(t, Connect{Target: "focal"}, nil, named...)
	connection, err := spec.Connection(true)

	if err != nil || connection.URL != "postgres://u:pw@h/focal" || !connection.ReadOnly || connection.Name != "focal" {
		t.Errorf("%+v, %v", connection, err)
	}

	// The name is found whatever its case.
	if spec := mustResolve(t, Connect{Target: "shop"}, nil, named...); spec.Named == nil || spec.Named.Name != "Shop" {
		t.Errorf("case: %+v", spec)
	}

	// A connection of fields can be changed from the command line.
	spec = mustResolve(t, Connect{Target: "Shop", Host: "other"}, nil, named...)
	if got := urlOf(t, spec); got != "mysql://root:pw@other:3306/shop" {
		t.Errorf("fields: %q", got)
	}

	// A URL cannot.
	if _, err := Resolve(Connect{Target: "focal", Host: "x"}, nil, named); err == nil || !strings.Contains(err.Error(), "is a URL") {
		t.Errorf("url + host: %v", err)
	} else if strings.Contains(err.Error(), "pw") {
		t.Errorf("the password is in the error: %v", err)
	}

	if _, err := Resolve(Connect{Target: "withcmd"}, nil, named); err == nil || !strings.Contains(err.Error(), "commands") {
		t.Errorf("commands: %v", err)
	}

	// The name of the [connection] of the config file works too.
	project := &projectcfg.Connection{Name: "focalfile", Driver: "postgres", Host: "fh", Database: "fd"}
	if got := urlOf(t, mustResolve(t, Connect{Target: "focalfile"}, project)); got != "postgres://fh/fd" {
		t.Errorf("project name: %q", got)
	}
}

func TestAnUnknownTargetListsNamesAndNeverPasswords(t *testing.T) {
	_, err := Resolve(Connect{Target: "nope"}, nil, []models.Connection{{Name: "focal", URL: "postgres://u:pw@h/x"}, {Name: "shop"}})
	if err == nil {
		t.Fatal("worked")
	}

	for _, want := range []string{"nope", "focal", "shop", "postgres"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q is not in %q", want, err)
		}
	}

	if strings.Contains(err.Error(), "pw") {
		t.Errorf("the password is in the error: %v", err)
	}
}

func TestADriverIsNotShadowedByAName(t *testing.T) {
	spec := mustResolve(t, Connect{Target: "postgres", Host: "h"}, nil, models.Connection{Name: "postgres", Provider: "mysql", URL: "mysql://x"})
	if spec.Named != nil || spec.Driver != "postgres" {
		t.Errorf("%+v", spec)
	}
}

func TestTheDescriptionHasNoPassword(t *testing.T) {
	spec := mustResolve(t, Connect{Target: "postgres", Host: "h", Port: "1", User: "u", Database: "d"}, nil)
	spec.Password, spec.PasswordSet = "hunter2", true

	if got := spec.Redacted(); got != "postgres u@h:1/d" || strings.Contains(got, "hunter2") {
		t.Errorf("%q", got)
	}

	if got := mustResolve(t, Connect{Target: "sqlite", Database: "./a.db"}, nil).Redacted(); got != "sqlite ./a.db" {
		t.Errorf("%q", got)
	}
}

func TestTheConnectionForTheApplication(t *testing.T) {
	spec := mustResolve(t, Connect{Target: "postgres", Host: "h", User: "u", Database: "focal"}, nil)
	spec.Password, spec.PasswordSet = "pw", true

	connection, err := spec.Connection(false)
	if err != nil || connection.Provider != "postgres" || connection.DBName != "focal" || connection.URL != "postgres://u:pw@h/focal" || connection.ReadOnly {
		t.Errorf("%+v, %v", connection, err)
	}

	lite, err := mustResolve(t, Connect{Target: "sqlite", Database: "./d.db"}, nil).Connection(true)
	if err != nil || lite.Provider != "sqlite3" || lite.URL != "./d.db" || lite.DBName != "" || !lite.ReadOnly {
		t.Errorf("%+v, %v", lite, err)
	}
}

// ---- passwords ----

func source(env map[string]string, files map[string]string, stdin string, terminal bool, asked *[]string, answer string) PasswordSource {
	return PasswordSource{
		Getenv: func(name string) string { return env[name] },
		ReadFile: func(path string) ([]byte, error) {
			if content, ok := files[path]; ok {
				return []byte(content), nil
			}

			return nil, os.ErrNotExist
		},
		Stdin:    strings.NewReader(stdin),
		Terminal: terminal,
		Prompt: func(label string) (string, error) {
			*asked = append(*asked, label)

			return answer, nil
		},
	}
}

func postgresSpec(t *testing.T) *Spec {
	t.Helper()

	return mustResolve(t, Connect{Target: "postgres", Host: "h", User: "app", Database: "d"}, nil)
}

func TestThePasswordComesFromTheFirstSourceThatHasOne(t *testing.T) {
	var asked []string

	cases := []struct {
		name    string
		connect Connect
		file    *projectcfg.Connection
		src     PasswordSource
		want    string
		prompts int
	}{
		{"env", Connect{PasswordEnv: "DBPW"}, nil, source(map[string]string{"DBPW": "from-env"}, nil, "", true, &asked, "x"), "from-env", 0},
		{"file", Connect{PasswordFile: "/pw"}, nil, source(nil, map[string]string{"/pw": "from-file\nsecond\n"}, "", true, &asked, "x"), "from-file", 0},
		{"file crlf", Connect{PasswordFile: "/pw"}, nil, source(nil, map[string]string{"/pw": "from-file\r\n"}, "", true, &asked, "x"), "from-file", 0},
		{"stdin", Connect{PasswordStdin: true}, nil, source(nil, nil, "from-stdin\nmore", false, &asked, "x"), "from-stdin", 0},
		{"stdin without newline", Connect{PasswordStdin: true}, nil, source(nil, nil, "last", false, &asked, "x"), "last", 0},
		{"config file", Connect{}, &projectcfg.Connection{Driver: "postgres", Username: "app", Password: "from-config"}, source(nil, nil, "", true, &asked, "x"), "from-config", 0},
		{"prompt", Connect{}, nil, source(nil, nil, "", true, &asked, "typed"), "typed", 1},
		{"prompt may be empty", Connect{}, nil, source(nil, nil, "", true, &asked, ""), "", 1},
		{"env wins over the config file", Connect{PasswordEnv: "DBPW"}, &projectcfg.Connection{Driver: "postgres", Username: "app", Password: "from-config"}, source(map[string]string{"DBPW": "from-env"}, nil, "", true, &asked, "x"), "from-env", 0},
	}

	for _, tc := range cases {
		asked = nil

		connect := tc.connect
		connect.Target, connect.Host, connect.User, connect.Database = "postgres", "h", "app", "d"

		spec := mustResolve(t, connect, tc.file)
		if err := GatherPassword(spec, connect, tc.src); err != nil {
			t.Errorf("%s: %v", tc.name, err)

			continue
		}

		if spec.Password != tc.want || len(asked) != tc.prompts {
			t.Errorf("%s: password %q (want %q), prompts %d (want %d)", tc.name, spec.Password, tc.want, len(asked), tc.prompts)
		}
	}
}

func TestThePromptNamesTheUserAndHostNotThePassword(t *testing.T) {
	var asked []string

	spec := postgresSpec(t)
	if err := GatherPassword(spec, Connect{}, source(nil, nil, "", true, &asked, "typed")); err != nil {
		t.Fatal(err)
	}

	if len(asked) != 1 || asked[0] != "Password for app@h: " {
		t.Errorf("%q", asked)
	}
}

func TestNoPromptWhenThereIsNoOneToAskOrNothingToAskFor(t *testing.T) {
	var asked []string

	// Not a terminal: no prompt, no password; the database says if it is enough.
	spec := postgresSpec(t)
	if err := GatherPassword(spec, Connect{}, source(nil, nil, "", false, &asked, "x")); err != nil || spec.PasswordSet || len(asked) != 0 {
		t.Errorf("no terminal: %v %+v %v", err, spec, asked)
	}

	// --no-password.
	spec = postgresSpec(t)
	if err := GatherPassword(spec, Connect{NoPassword: true}, source(nil, nil, "", true, &asked, "x")); err != nil || spec.PasswordSet || len(asked) != 0 {
		t.Errorf("--no-password: %v %+v %v", err, spec, asked)
	}

	// SQLite has no password.
	lite := mustResolve(t, Connect{Target: "sqlite", Database: "d.db"}, nil)
	if err := GatherPassword(lite, Connect{}, source(nil, nil, "", true, &asked, "x")); err != nil || len(asked) != 0 {
		t.Errorf("sqlite: %v %v", err, asked)
	}

	// No user: nothing to ask for.
	anon := mustResolve(t, Connect{Target: "postgres", Host: "h"}, nil)
	if err := GatherPassword(anon, Connect{}, source(nil, nil, "", true, &asked, "x")); err != nil || len(asked) != 0 {
		t.Errorf("no user: %v %v", err, asked)
	}
}

func TestPasswordSourceErrorsNameTheSourceNotThePassword(t *testing.T) {
	var asked []string

	err := GatherPassword(postgresSpec(t), Connect{PasswordEnv: "NOPE"}, source(nil, nil, "", true, &asked, "x"))
	if err == nil || !strings.Contains(err.Error(), "NOPE") {
		t.Errorf("env: %v", err)
	}

	err = GatherPassword(postgresSpec(t), Connect{PasswordFile: "/missing"}, source(nil, nil, "", true, &asked, "x"))
	if err == nil || !strings.Contains(err.Error(), "/missing") {
		t.Errorf("file: %v", err)
	}

	err = GatherPassword(postgresSpec(t), Connect{PasswordStdin: true, PasswordEnv: "X"}, source(nil, nil, "", true, &asked, "x"))
	if err == nil || !strings.Contains(err.Error(), "choose one") {
		t.Errorf("two sources: %v", err)
	}

	src := source(nil, nil, "", true, &asked, "x")
	src.Prompt = func(string) (string, error) { return "", errors.New("no tty") }

	if err := GatherPassword(postgresSpec(t), Connect{}, src); err == nil || !strings.Contains(err.Error(), "no tty") {
		t.Errorf("prompt: %v", err)
	}

	src = source(nil, nil, "", true, &asked, "x")
	src.Stdin = nil

	if err := GatherPassword(postgresSpec(t), Connect{PasswordStdin: true}, src); err == nil {
		t.Error("stdin that is not there worked")
	}
}

func TestANamedConnectionTakesNoPasswordSource(t *testing.T) {
	var asked []string

	spec := mustResolve(t, Connect{Target: "focal"}, nil, models.Connection{Name: "focal", Provider: "postgres", URL: "postgres://u@h/d"})
	if err := GatherPassword(spec, Connect{PasswordEnv: "X"}, source(map[string]string{"X": "y"}, nil, "", true, &asked, "x")); err == nil {
		t.Error("a password for a named connection was taken")
	}

	// And it is not asked for, because its URL says what it needs.
	if err := GatherPassword(spec, Connect{}, source(nil, nil, "", true, &asked, "x")); err != nil || len(asked) != 0 {
		t.Errorf("%v %v", err, asked)
	}
}

func TestNothingOfThePasswordIsInAMessage(t *testing.T) {
	const password = "hunter2-very-secret"

	var asked []string

	spec := postgresSpec(t)
	if err := GatherPassword(spec, Connect{PasswordEnv: "P"}, source(map[string]string{"P": password}, nil, "", true, &asked, "x")); err != nil {
		t.Fatal(err)
	}

	address := urlOf(t, spec)
	if !strings.Contains(address, password) {
		t.Fatal("the URL does not have the password the driver needs")
	}

	// What can reach a screen or a log goes through Scrub.
	for _, text := range []string{
		spec.Redacted(),
		"could not connect to database " + address + ": connection refused",
		"dial tcp: lookup h: password=" + password,
	} {
		if got := secret.Scrub(text, password); strings.Contains(got, password) {
			t.Errorf("%q still has the password", got)
		}
	}
}
