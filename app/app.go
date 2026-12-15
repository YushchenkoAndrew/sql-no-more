package app

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/commands"
	"github.com/jorgerojas26/lazysql/helpers/logger"
	"github.com/jorgerojas26/lazysql/internal/framepace"
	"github.com/jorgerojas26/lazysql/internal/keyproto"
	"github.com/jorgerojas26/lazysql/internal/projectcfg"
	"github.com/jorgerojas26/lazysql/models"
)

var (
	App    *Application
	Styles *Theme
)

type Application struct {
	*tview.Application

	config    *Config
	context   context.Context
	cancelFn  context.CancelFunc
	waitGroup sync.WaitGroup

	// ownScreen is set when the screen was given with SetScreen (a test's simulated
	// one): Run then uses it as it is, and does not open a terminal of its own.
	ownScreen bool

	// Set before Run; invoked only on the UI event loop.
	OnUpdateRequest func()

	// OnSidewaysWheel is called, on the UI event loop, for a turn of the wheel
	// to the side (a touchpad swipe, or the wheel with Ctrl held) at the cell
	// (x, y). Set before Run.
	OnSidewaysWheel func(x, y int, right bool)

	onQuitRequestMu sync.RWMutex
	onQuitRequest   func()

	onThemePickerRequestMu sync.RWMutex
	onThemePickerRequest   func()

	// keyTty is the terminal that reports Ctrl-Enter; nil when the terminal
	// is the plain one of tview.
	keyTty *keyTty

	// pacer holds back the frames that come too fast while the wheel turns.
	pacer *framepace.Pacer

	wheelMu        sync.Mutex
	wheelQueue     []keyproto.Wheel
	wheelScheduled bool
}

func init() {
	ctx, cancel := context.WithCancel(context.Background())

	App = &Application{
		Application: tview.NewApplication(),
		config:      defaultConfig(),
		context:     ctx,
		cancelFn:    cancel,
	}

	App.register()
	App.EnableMouse(true)
	App.EnablePaste(true)
	App.SetAfterDrawFunc(afterDraw)
	applyBorders()

	// Start with the default theme; LoadConfig applies the configured one.
	if err := ApplyTheme(ThemeConfig{}); err != nil {
		panic(err)
	}
}

// Context returns the application context.
func (a *Application) Context() context.Context {
	return a.context
}

// Config returns the application configuration.
func (a *Application) Config() *models.AppConfig {
	if a.config == nil || a.config.AppConfig == nil {
		return defaultConfig().AppConfig
	}

	return a.config.AppConfig
}

// Connections returns the database connections.
func (a *Application) Connections() []models.Connection {
	return a.config.Connections
}

// SaveConnections saves the database connections.
func (a *Application) SaveConnections(connections []models.Connection) error {
	return a.config.SaveConnections(connections)
}

// ThemeConfig returns a copy of the active theme configuration.
func (a *Application) ThemeConfig() ThemeConfig {
	if a.config.Theme == nil {
		return ThemeConfig{}
	}
	cfg := *a.config.Theme
	cfg.Colors = cloneStringMap(cfg.Colors)
	return cfg
}

// Project is what the project config file says about a connection and the
// screen. It is never nil after the config is loaded.
func (a *Application) Project() *projectcfg.Project {
	if a.config == nil || a.config.Project == nil {
		return &projectcfg.Project{}
	}

	return a.config.Project
}

// PasswordWarning is the warning about a password in a config file, or "".
func (a *Application) PasswordWarning() string {
	if a.config == nil {
		return ""
	}

	return a.config.ProjectPasswordWarning()
}

// SaveThemePreset persists a built-in theme preset to the active config file.
func (a *Application) SaveThemePreset(preset string) error {
	return a.config.SaveThemePreset(preset)
}

// Register adds a task to the wait group and returns a
// function that decrements the task count when called.
//
// The application will not stop until all registered tasks
// have finished by calling the returned function!
func (a *Application) Register() func() {
	a.waitGroup.Add(1)
	return a.waitGroup.Done
}

// SetScreen gives the application a screen to use as it is: Run does not replace it
// with the terminal that it would open by itself (see useExtendedKeys).
func (a *Application) SetScreen(screen tcell.Screen) {
	a.ownScreen = true
	a.Application.SetScreen(screen)
}

// Run starts and blocks until the application is stopped.
func (a *Application) Run(root *tview.Pages, configFile string) error {
	a.SetRoot(framepace.Root{Primitive: root}, true)
	a.config.ConfigFile = configFile

	if !a.ownScreen {
		a.useExtendedKeys()
	}

	return a.Application.Run()
}

// Suspend leaves terminal mode for f, like tview does. The extended keys are
// given back first, while the alternate screen is still shown, and asked for
// again with the next frame.
func (a *Application) Suspend(f func()) bool {
	if a.keyTty != nil {
		a.keyTty.disengage()
	}

	return a.Application.Suspend(f)
}

// Stop cancels the application context, waits for all
// tasks to finish, and then stops the application.
func (a *Application) Stop() {
	a.cancelFn()
	a.waitGroup.Wait()

	if a.keyTty != nil {
		a.keyTty.disengage()
	}

	a.Application.Stop()
}

// SetOnQuitRequest sets a callback to be invoked when the user requests to quit
// via OS signal (Ctrl+C) or interrupt.
func (a *Application) SetOnQuitRequest(fn func()) {
	a.onQuitRequestMu.Lock()
	defer a.onQuitRequestMu.Unlock()
	a.onQuitRequest = fn
}

func (a *Application) getOnQuitRequest() func() {
	a.onQuitRequestMu.RLock()
	defer a.onQuitRequestMu.RUnlock()
	return a.onQuitRequest
}

// SetOnThemePickerRequest sets the callback invoked by the global theme shortcut.
func (a *Application) SetOnThemePickerRequest(fn func()) {
	a.onThemePickerRequestMu.Lock()
	defer a.onThemePickerRequestMu.Unlock()
	a.onThemePickerRequest = fn
}

func (a *Application) getOnThemePickerRequest() func() {
	a.onThemePickerRequestMu.RLock()
	defer a.onThemePickerRequestMu.RUnlock()
	return a.onThemePickerRequest
}

// register listens for interrupt and termination signals to
// gracefully handle shutdowns by calling the Stop method.
func (a *Application) register() {
	c := make(chan os.Signal, 2)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)

	requestQuit := func() {
		if fn := a.getOnQuitRequest(); fn != nil {
			fn()
			return
		}
		a.Stop()
	}

	go func() {
		<-c
		// This runs outside the UI event loop.
		a.QueueUpdateDraw(requestQuit)
		<-c
		os.Exit(1)
	}()

	// Override the default input capture to listen for Ctrl+C
	// and make it send an interrupt signal to the channel to
	// trigger a graceful shutdown instead of closing the app
	// immediately without waiting for tasks to finish.
	a.SetInputCapture(func(event *tcell.EventKey) *tcell.EventKey {
		markKeyArrived()
		logKey(event)

		if event.Key() == tcell.KeyCtrlC {
			// Ctrl-C leaves at once, without asking. Stop waits for the
			// running tasks, which may be waiting for this very event loop,
			// so it must not run on it.
			go a.Stop()
			return nil
		}
		if Keymaps.Resolve(event) == commands.CheckForUpdates {
			if a.OnUpdateRequest != nil {
				a.OnUpdateRequest()
			}
			return nil
		}
		if Keymaps.Resolve(event) == commands.ThemePicker {
			if fn := a.getOnThemePickerRequest(); fn != nil {
				fn()
			}
			return nil
		}
		return event
	})
}

func cloneStringMap(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	clone := make(map[string]string, len(values))
	for key, value := range values {
		clone[key] = value
	}
	return clone
}

// frameLogEnv switches on logging of how long every frame takes to build and
// to show. It is meant for finding out where a slow scroll spends its time.
const frameLogEnv = "SQL_NO_MORE_FRAME_LOG"

// pace puts the pacer between the application and its screen.
func (a *Application) pace(screen tcell.Screen) tcell.Screen {
	a.pacer = framepace.New(func() {
		a.QueueUpdateDraw(func() {})
	})

	paced := framepace.NewScreen(screen, a.pacer)

	if os.Getenv(frameLogEnv) != "" {
		paced.Observe = func(built, shown time.Duration) {
			logger.Debug("frame", map[string]any{
				"build_ms": float64(built.Microseconds()) / 1000,
				"show_ms":  float64(shown.Microseconds()) / 1000,
			})
		}
	}

	return paced
}
