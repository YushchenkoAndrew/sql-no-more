package sqlstmt

import "testing"

func TestTables(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  []Ref
	}{
		{"one", "SELECT * FROM users", []Ref{{"", "users"}}},
		{"schema", `SELECT * FROM "public"."users" u`, []Ref{{"public", "users"}}},
		{"join", "SELECT * FROM users u JOIN orders o ON o.user_id = u.id", []Ref{{"", "users"}, {"", "orders"}}},
		{"left join with schemas", "SELECT * FROM a.users LEFT JOIN b.orders USING (id)", []Ref{{"a", "users"}, {"b", "orders"}}},
		{"comma list with aliases", "SELECT * FROM users AS u, orders o, items", []Ref{{"", "users"}, {"", "orders"}, {"", "items"}}},
		{"sub-query", "SELECT * FROM (SELECT id FROM users) t JOIN orders ON true", []Ref{{"", "users"}, {"", "orders"}}},
		{"same table twice", "SELECT * FROM users a JOIN users b ON a.id = b.parent", []Ref{{"", "users"}}},
		{"database schema table", "SELECT * FROM db.sch.t", []Ref{{"sch", "t"}}},
		{"extract is not a table", "SELECT extract(year FROM created) FROM users", []Ref{{"", "users"}}},
		{"cte", "WITH x AS (SELECT * FROM users) SELECT * FROM x", []Ref{{"", "users"}, {"", "x"}}},
		{"not a select", "DELETE FROM users", nil},
		{"empty", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Tables(Generic, tt.query)
			if len(got) != len(tt.want) {
				t.Fatalf("Tables(%q) = %v, want %v", tt.query, got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("Tables(%q) = %v, want %v", tt.query, got, tt.want)
				}
			}
		})
	}
}
