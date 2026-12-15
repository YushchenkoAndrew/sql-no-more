// Package writeguard decides when a statement is to be confirmed before it is
// run, from what the statement is (internal/sqlstmt reads it from the tokens, never
// by pattern matching its text), the environment the connection is tagged with,
// and the level of protection the person chose. It holds no screen and no
// database.
package writeguard

import (
	"strings"
	"unicode/utf8"
)

// Kind is the kind of environment a connection is tagged as.
type Kind uint8

const (
	// None is a connection that is not tagged.
	None Kind = iota
	Development
	Testing
	Staging
	Production
	// Custom is any other label the person wrote. It is not production: protection
	// of a custom label is the same as of an untagged connection.
	Custom
)

// Env is the tag of a connection.
type Env struct {
	Kind  Kind
	Label string
}

// ParseEnv reads the tag written in the configuration. The usual names and their
// short forms (dev, test, stage, prod) are the four kinds, in any case; any other
// text is a custom label, kept as it was written.
func ParseEnv(text string) Env {
	text = strings.TrimSpace(text)
	if text == "" {
		return Env{}
	}

	switch strings.ToLower(text) {
	case "dev", "development":
		return Env{Kind: Development}
	case "test", "testing":
		return Env{Kind: Testing}
	case "stage", "staging":
		return Env{Kind: Staging}
	case "prod", "production":
		return Env{Kind: Production}
	}

	return Env{Kind: Custom, Label: text}
}

// Production is the one environment that is protected more.
func (e Env) Production() bool { return e.Kind == Production }

// Tagged says that the connection has a tag.
func (e Env) Tagged() bool { return e.Kind != None }

// MaxLabel is how many characters of a custom label are shown.
const MaxLabel = 16

// Short is what the bar and the tree show: DEV, TEST, STAGING, PROD, or the
// label. It is never longer than MaxLabel characters.
func (e Env) Short() string {
	switch e.Kind {
	case Development:
		return "DEV"
	case Testing:
		return "TEST"
	case Staging:
		return "STAGING"
	case Production:
		return "PROD"
	case Custom:
		return cut(e.Label, MaxLabel)
	}

	return ""
}

// Name is the environment in words, for a question: "production", "staging".
func (e Env) Name() string {
	switch e.Kind {
	case Development:
		return "development"
	case Testing:
		return "testing"
	case Staging:
		return "staging"
	case Production:
		return "production"
	case Custom:
		return cut(e.Label, 40)
	}

	return ""
}

func cut(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}

	runes := []rune(text)

	return string(runes[:limit-1]) + "…"
}

// Level is how much the person wants to be asked.
type Level uint8

const (
	// Standard asks before what is plainly dangerous (UPDATE or DELETE that
	// reaches every row, DROP, TRUNCATE...), and, on a production connection,
	// before every statement that changes anything. It is the default.
	Standard Level = iota
	// Off never asks. The tag is still shown.
	Off
	// Strict asks before every statement that changes anything, in every
	// environment, and before DDL that may lose data.
	Strict
)

// ParseLevel reads the setting. An empty text is the default. ok is false for a
// text that is none of the levels, which is then Standard: a typo in this setting
// must not turn the protection off.
func ParseLevel(text string) (level Level, ok bool) {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "", "standard", "default", "on":
		return Standard, true
	case "off", "none", "false", "never":
		return Off, true
	case "strict", "all", "always":
		return Strict, true
	}

	return Standard, false
}

func (l Level) String() string {
	switch l {
	case Off:
		return "off"
	case Strict:
		return "strict"
	}

	return "standard"
}
