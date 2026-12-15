package projectcfg

import (
	"reflect"
	"strings"
	"testing"
)

func TestFromTablesReadsTheConnectionAndTheUI(t *testing.T) {
	project, err := FromTables(
		map[string]any{
			"name": "focal", "driver": "postgres", "host": "localhost", "port": int64(5432),
			"username": "app", "password": "s3cret", "database": "focal",
			"options": map[string]any{"sslmode": "require", "connect_timeout": int64(10), "x": true, "ratio": 1.5},
		},
		map[string]any{"theme": " nord ", "max_query_rows": int64(5000)},
	)
	if err != nil {
		t.Fatal(err)
	}

	want := &Connection{
		Name: "focal", Driver: "postgres", Host: "localhost", Port: "5432", Username: "app", Password: "s3cret", Database: "focal",
		Options: map[string]string{"sslmode": "require", "connect_timeout": "10", "x": "true", "ratio": "1.5"},
	}
	if !reflect.DeepEqual(project.Connection, want) {
		t.Errorf("connection = %+v, want %+v", project.Connection, want)
	}

	if project.UI.Theme != "nord" || project.UI.MaxQueryRows == nil || *project.UI.MaxQueryRows != 5000 {
		t.Errorf("ui = %+v", project.UI)
	}

	if !project.HasPassword() {
		t.Error("the password is not seen")
	}
}

func TestNothingIsNotAProject(t *testing.T) {
	project, err := FromTables(nil, map[string]any{})
	if err != nil || project.Connection != nil || project.UI.Theme != "" || project.UI.MaxQueryRows != nil || project.HasPassword() {
		t.Errorf("project = %+v, %v", project, err)
	}

	var none *Project
	if none.HasPassword() {
		t.Error("nil has a password")
	}
}

func TestThePortIsANumberOrATextOfDigits(t *testing.T) {
	for in, want := range map[any]string{int64(5432): "5432", 3306: "3306", " 1433 ": "1433", "5432": "5432"} {
		project, err := FromTables(map[string]any{"driver": "postgres", "port": in}, nil)
		if err != nil || project.Connection.Port != want {
			t.Errorf("port %v = %v, %v; want %s", in, project, err, want)
		}
	}

	for _, bad := range []any{int64(0), int64(70000), int64(-1), "abc", "", 1.5, true, []any{}} {
		if _, err := FromTables(map[string]any{"port": bad}, nil); err == nil || !strings.Contains(err.Error(), "connection.port") {
			t.Errorf("port %v accepted: %v", bad, err)
		}
	}
}

func TestAnUnknownKeyIsToldAndNeverHasTheValue(t *testing.T) {
	_, err := FromTables(map[string]any{"driver": "postgres", "passwrd": "hunter2"}, nil)
	if err == nil || !strings.Contains(err.Error(), "connection.passwrd") {
		t.Fatalf("error = %v", err)
	}

	if strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("the value is in the error: %v", err)
	}

	if _, err := FromTables(nil, map[string]any{"colour": "red"}); err == nil || !strings.Contains(err.Error(), "ui.colour") {
		t.Errorf("error = %v", err)
	}
}

func TestWrongTypesAreToldByKey(t *testing.T) {
	cases := []struct {
		connection, ui map[string]any
		want           string
	}{
		{map[string]any{"host": 5}, nil, "connection.host"},
		{map[string]any{"password": int64(1)}, nil, "connection.password"},
		{map[string]any{"options": "x"}, nil, "connection.options must be a table"},
		{map[string]any{"options": map[string]any{"a": []any{1}}}, nil, "connection.options.a"},
		{nil, map[string]any{"theme": 3}, "ui.theme"},
		{nil, map[string]any{"theme": "  "}, "ui.theme"},
		{nil, map[string]any{"max_query_rows": "5"}, "ui.max_query_rows"},
		{nil, map[string]any{"max_query_rows": int64(-1)}, "ui.max_query_rows"},
	}

	for _, tc := range cases {
		_, err := FromTables(tc.connection, tc.ui)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v %v: error = %v, want %q", tc.connection, tc.ui, err, tc.want)
		}
	}
}

func TestZeroRowsIsAllowedAndMeansNoLimit(t *testing.T) {
	project, err := FromTables(nil, map[string]any{"max_query_rows": int64(0)})
	if err != nil || project.UI.MaxQueryRows == nil || *project.UI.MaxQueryRows != 0 {
		t.Errorf("project = %+v, %v", project, err)
	}
}
