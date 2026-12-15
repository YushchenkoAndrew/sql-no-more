package components

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"

	"github.com/jorgerojas26/lazysql/app"
	"github.com/jorgerojas26/lazysql/internal/writeguard"
	"github.com/jorgerojas26/lazysql/models"
)

// writeGuardSettings is how a connection is protected: the tag it has and how
// much the person wants to be asked.
type writeGuardSettings struct {
	Env   writeguard.Env
	Level writeguard.Level
	// Name is what is typed to confirm what is dangerous on production.
	Name string
	// Note is what is wrong with the settings, for the log: a level that was
	// misspelled. The level is then the standard one, never off.
	Note string
}

// newWriteGuardSettings reads the tag and the level of a connection. The level of
// the connection wins over the one of the application, which is standard when it
// is not set.
func newWriteGuardSettings(connection models.Connection, config *models.AppConfig) writeGuardSettings {
	s := writeGuardSettings{Env: writeguard.ParseEnv(connection.Environment), Name: connection.Name}

	text := connection.WriteProtection
	where := "the connection"

	if strings.TrimSpace(text) == "" && config != nil {
		text, where = config.WriteProtection, "[application]"
	}

	level, ok := writeguard.ParseLevel(text)
	s.Level = level

	if !ok {
		s.Note = "write_protection " + strconvQuote(text) + " of " + where + " is not off, standard or strict: standard is used"
	}

	return s
}

func strconvQuote(text string) string { return `"` + strings.ReplaceAll(text, `"`, `'`) + `"` }

// envTitles are the words on the tree's border and the main window's: what the
// tag is, in the color of its kind. Empty when the connection is not tagged and not
// read-only.
type envTitles struct {
	Left, Right           string
	LeftColor, RightColor tcell.Color
}

// guardTitles is what is written on the borders of the home page for a connection.
func guardTitles(readOnly bool, env writeguard.Env) envTitles {
	var t envTitles

	t.LeftColor = app.Styles.ReadOnlyColor
	t.RightColor = app.Styles.ErrorColor

	left := ""
	if readOnly {
		left = "[READ-ONLY]"
	}

	if env.Tagged() {
		if left != "" {
			left += " "
		}

		left += "[" + env.Short() + "]"

		switch env.Kind {
		case writeguard.Production:
			t.LeftColor = app.Styles.ErrorColor
		case writeguard.Staging:
			t.LeftColor = app.Styles.TertiaryTextColor
		default:
			if !readOnly {
				t.LeftColor = app.Styles.SecondaryTextColor
			}
		}
	}

	if left != "" {
		t.Left = " " + left + " "
	}

	if env.Production() {
		t.Right = " PRODUCTION "
	}

	return t
}

// pendingChangesQuestion is what is asked before the changes made in the table
// (Ctrl-S) are sent: how many, and on which environment when the connection has one.
// They are the rows changed by their key, listed in the preview, so this is the
// whole of the protection they get: a yes or no, with the tag of the connection.
func pendingChangesQuestion(env writeguard.Env, count int) string {
	text := "Are you sure you want to execute " + plural(count, "query", "queries")

	switch {
	case env.Production():
		text += " on PRODUCTION"
	case env.Tagged():
		text += " on " + env.Name()
	}

	return text + "?"
}

// environmentPrefix marks a connection of the list with its tag: production in the
// error color, the others in the accent color. Nothing for a connection with no tag.
func environmentPrefix(tag string) string {
	env := writeguard.ParseEnv(tag)
	if !env.Tagged() {
		return ""
	}

	color := app.Styles.SecondaryTextColor

	switch env.Kind {
	case writeguard.Production:
		color = app.Styles.ErrorColor
	case writeguard.Staging:
		color = app.Styles.TertiaryTextColor
	}

	return fmt.Sprintf("[%s]%s[-] ", color, escapeText(env.Short()))
}
