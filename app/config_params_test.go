package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestQueryParametersAreOnUnlessTurnedOff(t *testing.T) {
	if !defaultConfig().AppConfig.QueryParameters {
		t.Fatal("asking for the values of a query is on by default")
	}

	path := filepath.Join(t.TempDir(), "config.toml")
	write := func(text string) {
		t.Helper()

		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	write("[application]\nmax_query_rows = 10\n")
	App.config = defaultConfig()

	if err := LoadConfig(path); err != nil {
		t.Fatal(err)
	}
	if !App.config.AppConfig.QueryParameters {
		t.Error("a file that does not say keeps the default")
	}

	write("[application]\nquery_parameters = false\n")
	App.config = defaultConfig()

	if err := LoadConfig(path); err != nil {
		t.Fatal(err)
	}
	if App.config.AppConfig.QueryParameters {
		t.Error("query_parameters = false was not read")
	}
}
