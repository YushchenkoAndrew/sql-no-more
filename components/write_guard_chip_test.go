package components

import (
	"strings"
	"testing"

	"github.com/rivo/tview"

	"github.com/jorgerojas26/lazysql/internal/writeguard"
	"github.com/jorgerojas26/lazysql/models"
)

// untag is the text of a tagged string as the screen shows it, with every color
// and attribute tag taken out.
func untag(tagged string) string {
	var b strings.Builder

	for i := 0; i < len(tagged); i++ {
		if tagged[i] == '[' {
			if end := strings.IndexByte(tagged[i:], ']'); end > 0 {
				if end == 1 {
					b.WriteByte(']') // "[]" is an escaped bracket
				}

				i += end

				continue
			}
		}

		b.WriteByte(tagged[i])
	}

	return b.String()
}

func TestTheChipShowsTheEnvironmentFirstAmongTheWords(t *testing.T) {
	info := postgresInfo
	info.Env = writeguard.ParseEnv("production")

	raw := renderChip(info, "", connConnected, 90, testChipColors)

	if got := untag(raw); got != "● PostgreSQL · localhost:5432 · focalpoint ·  PROD " {
		t.Fatalf("got %q", got)
	}

	if !strings.Contains(raw, "[red::r]") || !strings.Contains(raw, "[-:-:-]") {
		t.Fatalf("production is the error color in reverse video, and the attribute is reset: %q", raw)
	}

	info.ReadOnly = true

	if got := untag(renderChip(info, "", connDisconnected, 120, testChipColors)); !strings.Contains(got, " PROD  · DISCONNECTED · READ ONLY") {
		t.Fatalf("the environment, then the link, then read only: %q", got)
	}
}

func TestTheChipNeverLosesProductionForLackOfRoom(t *testing.T) {
	info := postgresInfo
	info.Env = writeguard.ParseEnv("prod")
	info.ReadOnly = true

	// Connected: production outlasts the host, the database and READ ONLY, down to
	// the width of its own word.
	for width := 60; width >= 6; width-- {
		got := renderChip(info, "", connConnected, width, testChipColors)
		if tview.TaggedStringWidth(got) > width {
			t.Fatalf("width %d: %q is wider", width, untag(got))
		}

		if !strings.Contains(untag(got), "PROD") {
			t.Fatalf("width %d: production is not said: %q", width, untag(got))
		}
	}

	// A link that is lost is said too; the two share what room there is, and the
	// link is kept alone only where they do not fit together.
	for width := 60; width >= 5; width-- {
		got := untag(renderChip(info, "", connDisconnected, width, testChipColors))
		if tview.TaggedStringWidth(got) > width {
			t.Fatalf("width %d: %q is wider", width, got)
		}

		if width >= len(" PROD  · DISCONNECTED") && !strings.Contains(got, "PROD") {
			t.Fatalf("width %d: production is not said: %q", width, got)
		}

		if width >= len("DISCONNECTED") && !strings.Contains(got, "DISCONNECTED") {
			t.Fatalf("width %d: the lost link is not said: %q", width, got)
		}
	}
}

func TestOtherEnvironmentsAreQuieterAndALabelIsShownAsWritten(t *testing.T) {
	for tag, want := range map[string]string{"staging": "STAGING", "dev": "DEV", "testing": "TEST", "EU replica": "EU replica"} {
		info := postgresInfo
		info.Env = writeguard.ParseEnv(tag)

		raw := renderChip(info, "", connConnected, 90, testChipColors)

		if !strings.HasSuffix(untag(raw), " · "+want) {
			t.Errorf("%s: %q", tag, untag(raw))
		}

		if strings.Contains(raw, "::r") {
			t.Errorf("%s is not in reverse video: %q", tag, raw)
		}
	}
}

func TestACustomLabelCannotInjectATag(t *testing.T) {
	info := postgresInfo
	info.Env = writeguard.ParseEnv("[red]x")

	if raw := renderChip(info, "", connConnected, 90, testChipColors); !strings.Contains(raw, "[red[]x") {
		t.Fatalf("a bracket in a label is text, not a color: %q", raw)
	}
}

func TestAConnectionWithoutATagIsDrawnAsBefore(t *testing.T) {
	if got := untag(renderChip(postgresInfo, "", connConnected, 90, testChipColors)); got != "● PostgreSQL · localhost:5432 · focalpoint" {
		t.Fatalf("%q", got)
	}
}

func TestNewConnectionInfoReadsTheTag(t *testing.T) {
	info := newConnectionInfo(models.Connection{URL: "postgres://u:p@h:5432/d", Environment: " Prod "}, "postgres")
	if !info.Env.Production() {
		t.Fatalf("%+v", info.Env)
	}

	if info := newConnectionInfo(models.Connection{URL: "postgres://u:p@h:5432/d"}, "postgres"); info.Env.Tagged() {
		t.Fatal("no tag")
	}
}

func TestReverseTag(t *testing.T) {
	for in, want := range map[string]string{"[#ff0000]": "[#ff0000::r]", "[red]": "[red::r]", "[-]": "[-::r]", "": "", "x": "x"} {
		if got := reverseTag(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestTheListOfConnectionsMarksTheTag(t *testing.T) {
	if environmentPrefix("") != "" || environmentPrefix("  ") != "" {
		t.Fatal("no tag, no prefix")
	}

	if got := untag(environmentPrefix("production")); got != "PROD " {
		t.Fatalf("%q", got)
	}

	if got := untag(environmentPrefix("EU replica")); got != "EU replica " {
		t.Fatalf("%q", got)
	}

	if got := environmentPrefix("[red]x"); !strings.Contains(got, "[red[]x") {
		t.Fatalf("a bracket in a label is escaped: %q", got)
	}
}

func TestSettingsOfAConnection(t *testing.T) {
	config := &models.AppConfig{WriteProtection: "strict"}

	s := newWriteGuardSettings(models.Connection{Name: "shop", Environment: "prod"}, config)
	if s.Level != writeguard.Strict || !s.Env.Production() || s.Name != "shop" || s.Note != "" {
		t.Fatalf("the application's level is the default: %+v", s)
	}

	s = newWriteGuardSettings(models.Connection{WriteProtection: "off"}, config)
	if s.Level != writeguard.Off {
		t.Fatalf("the connection's level wins: %+v", s)
	}

	s = newWriteGuardSettings(models.Connection{}, nil)
	if s.Level != writeguard.Standard || s.Note != "" {
		t.Fatalf("no configuration is the standard level: %+v", s)
	}

	s = newWriteGuardSettings(models.Connection{WriteProtection: "of"}, config)
	if s.Level != writeguard.Standard || !strings.Contains(s.Note, `"of"`) || !strings.Contains(s.Note, "connection") {
		t.Fatalf("a typo is the standard level, and is said: %+v", s)
	}

	s = newWriteGuardSettings(models.Connection{}, &models.AppConfig{WriteProtection: "stirct"})
	if s.Level != writeguard.Standard || !strings.Contains(s.Note, "[application]") {
		t.Fatalf("%+v", s)
	}
}

func TestGuardTitles(t *testing.T) {
	if got := guardTitles(false, writeguard.Env{}); got.Left != "" || got.Right != "" {
		t.Fatalf("nothing to say: %+v", got)
	}

	if got := guardTitles(true, writeguard.Env{}); got.Left != " [READ-ONLY] " || got.Right != "" {
		t.Fatalf("%+v", got)
	}

	got := guardTitles(false, writeguard.ParseEnv("production"))
	if got.Left != " [PROD] " || got.Right != " PRODUCTION " {
		t.Fatalf("%+v", got)
	}

	got = guardTitles(true, writeguard.ParseEnv("prod"))
	if got.Left != " [READ-ONLY] [PROD] " {
		t.Fatalf("%+v", got)
	}

	if got := guardTitles(false, writeguard.ParseEnv("staging")); got.Left != " [STAGING] " || got.Right != "" {
		t.Fatalf("only production is written across the window: %+v", got)
	}
}

func TestPendingChangesQuestion(t *testing.T) {
	cases := []struct {
		env   string
		count int
		want  string
	}{
		{"", 1, "Are you sure you want to execute 1 query?"},
		{"", 3, "Are you sure you want to execute 3 queries?"},
		{"production", 2, "Are you sure you want to execute 2 queries on PRODUCTION?"},
		{"staging", 1, "Are you sure you want to execute 1 query on staging?"},
	}

	for _, c := range cases {
		if got := pendingChangesQuestion(writeguard.ParseEnv(c.env), c.count); got != c.want {
			t.Errorf("%q", got)
		}
	}
}

func TestAffectedRows(t *testing.T) {
	for in, want := range map[string]int{"12 rows affected": 12, "0 rows affected": 0, "1 rows affected": 1, "": -1, "ok": -1, "-1 rows affected": -1, "many rows affected": -1} {
		if got := affectedRows(in); got != want {
			t.Errorf("%q: %d, want %d", in, got, want)
		}
	}
}
