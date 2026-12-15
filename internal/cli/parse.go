// Package cli reads the command line of the application and turns what it says
// about a connection into a connection: the parsing of the arguments, the
// precedence of the sources (the command line over the config file over the
// defaults), the URL of each driver and where a password comes from. It does not
// open anything and does not draw anything, so all of it is tested without a
// database or a terminal.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
)

// ErrHelp is returned by Parse when the help was asked for and was written.
var ErrHelp = flag.ErrHelp

// Options are the arguments of the command line.
type Options struct {
	// ConfigPath is the file of -c/--config, "" when it was not given. A path
	// that was given is loaded as it is: when it is missing or wrong that is an
	// error, there is no fallback to another file.
	ConfigPath string
	// NoConfig turns off the discovery of the project config files.
	NoConfig bool

	Version     bool
	ReadOnly    bool
	NoTelemetry bool
	LogLevel    string
	LogFile     string
	// Theme is the preset of --theme, "" when it was not given.
	Theme string

	// Command is "connect" or "" (no command: the picker, or a URL).
	Command string
	// URL is the connection of the form that has always worked:
	// sql-no-more postgres://user@host/db
	URL string
	// Connect holds what the connect command was told.
	Connect Connect
}

// Connect is what the connect command was told. A field that is empty was not
// given.
type Connect struct {
	// Target is a driver (postgres, mysql, sqlite...) or the name of a
	// connection of the config. Empty: the [connection] of the config file.
	Target   string
	Host     string
	Port     string
	User     string
	Database string
	// Options are the key=value of --option, in the order they were given.
	Options []string

	PasswordEnv   string
	PasswordFile  string
	PasswordStdin bool
	NoPassword    bool
}

// errPasswordFlag is said for --password. The flag is not defined, and the
// arguments are looked at before the flag package sees them: that package
// writes the value of a flag it refuses into its message, and this one is a
// password.
var errPasswordFlag = errors.New("a password on the command line stays in the history of the shell and shows in the list of processes; " +
	"use --password-env NAME, --password-file PATH or --password-stdin, or leave it out to be asked")

// isPasswordFlag says that the argument is -password or --password, with or
// without a value.
func isPasswordFlag(arg string) bool {
	name := strings.TrimLeft(arg, "-")
	if len(arg)-len(name) < 1 || len(arg)-len(name) > 2 {
		return false
	}

	name, _, _ = strings.Cut(name, "=")

	return name == "password"
}

// stringList is a flag that can be given more than once.
type stringList []string

func (list *stringList) String() string { return strings.Join(*list, ",") }

func (list *stringList) Set(value string) error {
	*list = append(*list, value)

	return nil
}

// connectOnlyFlags are the flags that only the connect command takes.
var connectOnlyFlags = []string{"host", "port", "user", "database", "option", "password-env", "password-file", "password-stdin", "no-password"}

// Parse reads the arguments (without the name of the program). Flags and words
// can be mixed in any order: `connect postgres --host db -U app` and
// `--host db connect postgres` are the same. output is where the usage goes.
func Parse(args []string, program string, output io.Writer) (*Options, error) {
	options := &Options{}

	set := flag.NewFlagSet(program, flag.ContinueOnError)
	set.SetOutput(output)
	set.Usage = func() { Usage(output, program, set) }

	alias := func(target any, short, long, usage string) {
		switch pointer := target.(type) {
		case *string:
			set.StringVar(pointer, short, "", usage)
			set.StringVar(pointer, long, "", usage)
		case *bool:
			set.BoolVar(pointer, short, false, usage)
			set.BoolVar(pointer, long, false, usage)
		}
	}

	alias(&options.ConfigPath, "c", "config", "config file to use, exactly this one (an error when it is missing or wrong)")
	set.BoolVar(&options.NoConfig, "no-config", false, "do not look for a project config file (.sql-no-more.toml, .lazysql.toml)")
	set.BoolVar(&options.Version, "version", false, "show the version")
	set.StringVar(&options.LogLevel, "loglevel", "info", "log level")
	set.StringVar(&options.LogFile, "logfile", "", "log file")
	set.BoolVar(&options.ReadOnly, "read-only", false, "connect in read-only mode")
	set.BoolVar(&options.NoTelemetry, "no-telemetry", false, "disable telemetry and its disclosure")
	set.StringVar(&options.Theme, "theme", "", "theme preset to use for this run (see the list in the docs)")

	alias(&options.Connect.Host, "H", "host", "connect: host of the server")
	alias(&options.Connect.Port, "p", "port", "connect: port of the server")
	alias(&options.Connect.User, "U", "user", "connect: user name")
	alias(&options.Connect.Database, "d", "database", "connect: database, or the file of a SQLite database")

	var driverOptions stringList

	set.Var(&driverOptions, "option", "connect: driver option as key=value, e.g. sslmode=require (repeat it for more)")
	set.Var(&driverOptions, "o", "connect: same as --option")
	set.StringVar(&options.Connect.PasswordEnv, "password-env", "", "connect: read the password from this environment variable")
	set.StringVar(&options.Connect.PasswordFile, "password-file", "", "connect: read the password from the first line of this file")
	set.BoolVar(&options.Connect.PasswordStdin, "password-stdin", false, "connect: read the password from the first line of the standard input")
	set.BoolVar(&options.Connect.NoPassword, "no-password", false, "connect: do not ask for a password")

	for _, arg := range args {
		if arg == "--" {
			break
		}

		if isPasswordFlag(arg) {
			return nil, errPasswordFlag
		}
	}

	var words []string

	rest := args

	for {
		if err := set.Parse(rest); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, ErrHelp
			}

			return nil, err
		}

		rest = set.Args()
		if len(rest) == 0 {
			break
		}

		words = append(words, rest[0])
		rest = rest[1:]
	}

	options.Connect.Options = []string(driverOptions)

	if err := options.placeWords(words); err != nil {
		return nil, err
	}

	if options.ConfigPath != "" && options.NoConfig {
		return nil, errors.New("--config and --no-config cannot be used together: one names the file to use, the other says to use none")
	}

	if options.Command != "connect" {
		given := map[string]bool{}

		set.Visit(func(f *flag.Flag) { given[f.Name] = true })

		for _, name := range connectOnlyFlags {
			if given[name] || (name == "option" && given["o"]) {
				return nil, fmt.Errorf("--%s is for the connect command: sql-no-more connect <driver> --%s ...", name, name)
			}
		}

		for _, short := range []string{"H", "p", "U", "d"} {
			if given[short] {
				return nil, fmt.Errorf("-%s is for the connect command: sql-no-more connect <driver> -%s ...", short, short)
			}
		}
	}

	return options, nil
}

// placeWords says what the words that are not flags are.
func (options *Options) placeWords(words []string) error {
	if len(words) > 0 && words[0] == "connect" {
		options.Command = "connect"

		switch len(words) {
		case 1:
		case 2:
			options.Connect.Target = words[1]
		default:
			return fmt.Errorf("connect takes one driver or connection name, not %d: %s", len(words)-1, strings.Join(words[1:], " "))
		}

		return nil
	}

	switch len(words) {
	case 0:
	case 1:
		options.URL = words[0]
	default:
		return errors.New("Only a single connection is allowed")
	}

	return nil
}

// Usage writes the help.
func Usage(output io.Writer, program string, set *flag.FlagSet) {
	fmt.Fprintln(output, "sql-no-more")
	fmt.Fprintln(output, "")
	fmt.Fprintf(output, "Usage:\n  %s [options] [connection_url]\n  %s [options] connect [driver | name] [connect options]\n\n", program, program)
	fmt.Fprintln(output, "  connection_url   database URL to connect to. Omit to start in picker mode")
	fmt.Fprintln(output, "  connect          open a connection from its parts; the password is asked for, or read")
	fmt.Fprintln(output, "                   from --password-env, --password-file or --password-stdin")
	fmt.Fprintln(output, "                   (a password is never taken from an option: it would stay in the shell history)")
	fmt.Fprintln(output, "  driver           postgres, mysql, sqlite, sqlserver or clickhouse")
	fmt.Fprintln(output, "  name             a connection of the config files (its `name`)")
	fmt.Fprintln(output, "")
	fmt.Fprintln(output, "Examples:")
	fmt.Fprintf(output, "  %s connect postgres -H localhost -p 5432 -U app -d focal\n", program)
	fmt.Fprintf(output, "  %s connect sqlite --database ./database.db\n", program)
	fmt.Fprintf(output, "  %s connect focal\n", program)
	fmt.Fprintf(output, "  %s --theme nord\n\n", program)
	fmt.Fprintln(output, "Options:")
	set.PrintDefaults()
}
