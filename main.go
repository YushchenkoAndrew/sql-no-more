package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/term"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/components"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/internal/cli"
	"github.com/jorgerojas26/lazysql/internal/secret"
	"github.com/jorgerojas26/lazysql/internal/telemetry"
)

var version = "dev"

// Injected by release builds only after deploying the collector. Empty means
// no telemetry and no prompt (including ordinary go install/source builds).
var telemetryEndpoint = ""

// GoReleaser marks official artifacts without guessing from version strings.
var distribution = "source"

func main() {
	defaultConfigPath, err := app.DefaultConfigFile()
	if err != nil {
		log.Fatalf("Error getting default config file: %v", err)
	}

	options, err := cli.Parse(os.Args[1:], filepath.Base(os.Args[0]), os.Stderr)
	if errors.Is(err, cli.ErrHelp) {
		os.Exit(0)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "sql-no-more: %v\n", err)
		os.Exit(2)
	}

	if options.Version {
		println("LazySQL version: ", version)
		os.Exit(0)
	}

	slogLevel, err := logger.ParseLogLevel(options.LogLevel)
	if err != nil {
		log.Fatalf("Error parsing log level: %v", err)
	}
	logger.SetLevel(slogLevel)

	if options.LogFile != "" {
		if err := logger.SetFile(options.LogFile); err != nil {
			log.Fatalf("Error setting log file: %v", err)
		}
	}

	logger.Info("Starting LazySQL...", nil)

	if err := mysql.SetLogger(log.New(io.Discard, "", 0)); err != nil {
		log.Fatalf("Error setting MySQL logger: %v", err)
	}

	// First load the config: the one that was named, or the one of the user and
	// the project file that is found from here (see docs/configuration.md).
	configFile := defaultConfigPath
	if options.ConfigPath != "" {
		configFile = options.ConfigPath
	}

	if err = app.LoadConfigWith(app.LoadOptions{File: configFile, Explicit: options.ConfigPath != "", NoLocal: options.NoConfig}); err != nil {
		log.Fatalf("Error loading config: %v", err)
	}

	// --theme is for this run and is stronger than any file.
	if options.Theme != "" {
		if err := app.UseThemePreset(options.Theme); err != nil {
			log.Fatal(err)
		}
	}

	if warning := app.App.PasswordWarning(); warning != "" {
		fmt.Fprintln(os.Stderr, warning)
	}

	// Now we can initialize the main pages.
	mainPages := components.MainPages()

	startupMode := telemetry.Picker

	switch {
	case options.Command == "connect":
		startupMode = telemetry.ConnectionArg

		if err := connect(options); err != nil {
			log.Fatal(err)
		}
	case options.URL != "":
		startupMode = telemetry.ConnectionArg
		// Set a connection from the command line.
		if err := components.InitFromArg(options.URL, options.ReadOnly); err != nil {
			log.Fatal(err)
		}
	}

	stopTelemetry := components.PrepareTelemetry(mainPages, telemetryEndpoint, version,
		filepath.Join(filepath.Dir(defaultConfigPath), "telemetry.toml"),
		options.NoTelemetry || !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())),
		startupMode, telemetry.DistributionChannel(distribution))
	err = app.App.Run(components.WithUpdates(mainPages, version), configFile)
	stopTelemetry()
	if err != nil {
		log.Fatalf("Error running app: %v", err)
	}
}

// connect opens the connection that the connect command asks for: a driver and
// its parts, the name of a connection of the config, or the [connection] of a
// config file. What the command line says wins over the file. The password is
// asked for, or read from where --password-env, --password-file and
// --password-stdin say; it is never an argument, and no message has it.
func connect(options *cli.Options) error {
	spec, err := cli.Resolve(options.Connect, app.App.Project().Connection, app.App.Connections())
	if err != nil {
		return err
	}

	source := cli.PasswordSource{
		Getenv:   os.Getenv,
		ReadFile: os.ReadFile,
		Stdin:    os.Stdin,
		Terminal: term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stderr.Fd())),
		Prompt:   askPassword,
	}

	if err := cli.GatherPassword(spec, options.Connect, source); err != nil {
		return errors.New(secret.Scrub(err.Error(), spec.Password))
	}

	connection, err := spec.Connection(options.ReadOnly)
	if err != nil {
		return errors.New(secret.Scrub(err.Error(), spec.Password))
	}

	if err := components.InitFromConnection(connection); err != nil {
		return errors.New(secret.Scrub(err.Error(), spec.Password))
	}

	return nil
}

// askPassword asks on the terminal, without showing what is typed.
func askPassword(label string) (string, error) {
	fmt.Fprint(os.Stderr, label)

	password, err := term.ReadPassword(int(os.Stdin.Fd()))

	fmt.Fprintln(os.Stderr)

	if err != nil {
		return "", err
	}

	return string(password), nil
}
