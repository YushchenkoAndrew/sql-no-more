package components

import "testing"

func TestFormatUpdateQuery(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  string
	}{
		{
			name:  "set and where on their own lines",
			query: `UPDATE "public"."users" SET "name" = 'Ann', "age" = 3 WHERE "id" = 7`,
			want:  "UPDATE \"public\".\"users\"\nSET \"name\" = 'Ann', \"age\" = 3\nWHERE \"id\" = 7;",
		},
		{
			name:  "a value that holds the word WHERE stays in the set list",
			query: `UPDATE t SET a = 'x WHERE y' WHERE id = 1;`,
			want:  "UPDATE t\nSET a = 'x WHERE y'\nWHERE id = 1;",
		},
		{
			name:  "no where",
			query: `UPDATE t SET a = 1`,
			want:  "UPDATE t\nSET a = 1;",
		},
		{
			name:  "not an update",
			query: `DELETE FROM t`,
			want:  "DELETE FROM t;",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := formatUpdateQuery(test.query); got != test.want {
				t.Errorf("formatUpdateQuery(%q)\n got %q\nwant %q", test.query, got, test.want)
			}
		})
	}
}
