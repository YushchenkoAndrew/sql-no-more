package drivers

import (
	"context"
	"errors"
	"testing"

	"github.com/jorgerojas26/lazysql/models"
)

func TestSetURLParameterKeepsThePasswordAndReplacesTheName(t *testing.T) {
	cases := map[string]string{
		"postgres://u:p%3Fw@h:5432/db":              "postgres://u:p%3Fw@h:5432/db?k=on",
		"postgres://u:p@h/db?sslmode=disable":       "postgres://u:p@h/db?sslmode=disable&k=on",
		"postgres://u:p@h/db?k=off&sslmode=disable": "postgres://u:p@h/db?sslmode=disable&k=on",
		"mysql://u:a?b@h/db":                        "mysql://u:a?b@h/db?k=on",
	}

	for in, want := range cases {
		if got := setURLParameter(in, "k", "on"); got != want {
			t.Errorf("setURLParameter(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReadOnlyDriversRefusePendingChanges(t *testing.T) {
	changes := []models.DBDMLChange{{Type: models.DMLDeleteType, Table: "public.t"}}

	for name, driver := range map[string]interface {
		ExecutePendingChanges(context.Context, []models.DBDMLChange) error
	}{
		"postgres": &Postgres{ReadOnly: true}, "mysql": &MySQL{ReadOnly: true}, "sqlite": &SQLite{ReadOnly: true},
		"mssql": &MSSQL{ReadOnly: true}, "clickhouse": &ClickHouse{ReadOnly: true},
	} {
		if err := driver.ExecutePendingChanges(context.Background(), changes); !errors.Is(err, errReadOnlyConnection) {
			t.Errorf("%s: %v, want the read-only refusal", name, err)
		}
	}
}
