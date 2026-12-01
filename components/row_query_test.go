package components

import (
	"reflect"
	"testing"

	"github.com/jorgerojas26/lazysql/models"
)

func TestPrimaryKeyInfo(t *testing.T) {
	headers := []string{"id", "name", "role"}
	row := []string{"7", "ann", "admin"}

	tests := []struct {
		name string
		keys []string
		want []models.PrimaryKeyInfo
	}{
		{"key in the result", []string{"id"}, []models.PrimaryKeyInfo{{Name: "id", Value: "7"}}},
		{"composite key", []string{"id", "role"}, []models.PrimaryKeyInfo{{Name: "id", Value: "7"}, {Name: "role", Value: "admin"}}},
		{"key missing from the result uses the row", []string{"uuid"}, []models.PrimaryKeyInfo{{Name: "id", Value: "7"}, {Name: "name", Value: "ann"}, {Name: "role", Value: "admin"}}},
		{"half of the key missing uses the row", []string{"id", "uuid"}, []models.PrimaryKeyInfo{{Name: "id", Value: "7"}, {Name: "name", Value: "ann"}, {Name: "role", Value: "admin"}}},
		{"no key uses the row", nil, []models.PrimaryKeyInfo{{Name: "id", Value: "7"}, {Name: "name", Value: "ann"}, {Name: "role", Value: "admin"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := primaryKeyInfo(headers, row, tt.keys); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("primaryKeyInfo(%v) = %v, want %v", tt.keys, got, tt.want)
			}
		})
	}
}

func TestFormatDeleteQuery(t *testing.T) {
	tests := map[string]string{
		`DELETE FROM "public"."users" WHERE "id" = 7`: "DELETE FROM \"public\".\"users\"\nWHERE \"id\" = 7;",
		`DELETE FROM users WHERE a = 1 AND b = 2;`:    "DELETE FROM users\nWHERE a = 1 AND b = 2;",
		`DELETE FROM users`:                           "DELETE FROM users;",
		"  DELETE FROM users WHERE id = 1  ":          "DELETE FROM users\nWHERE id = 1;",
	}
	for query, want := range tests {
		if got := formatDeleteQuery(query); got != want {
			t.Errorf("formatDeleteQuery(%q) = %q, want %q", query, got, want)
		}
	}
}
