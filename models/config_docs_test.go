package models

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// optionName is the name of a field in the file: the name of its toml tag, or
// the name of the field.
func optionName(field reflect.StructField) string {
	if tag, _, _ := strings.Cut(field.Tag.Get("toml"), ","); tag != "" && tag != "-" {
		return tag
	}

	return field.Name
}

// Every option of the settings is in docs/configuration.md. A setting that was
// added and not written down is the usual way for that file to go out of date.
func TestEveryOptionIsDocumented(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "docs", "configuration.md"))
	if err != nil {
		t.Skipf("docs/configuration.md is not there: %v", err)
	}

	text := string(data)

	for _, kind := range []reflect.Type{reflect.TypeOf(AppConfig{}), reflect.TypeOf(Connection{}), reflect.TypeOf(Command{})} {
		for i := 0; i < kind.NumField(); i++ {
			field := kind.Field(i)
			if !field.IsExported() {
				continue
			}

			if name := optionName(field); !strings.Contains(text, "`"+name+"`") {
				t.Errorf("%s.%s is not in docs/configuration.md (looked for `%s`)", kind.Name(), field.Name, name)
			}
		}
	}
}
