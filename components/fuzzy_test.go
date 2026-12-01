package components

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestFuzzyPositions(t *testing.T) {
	tests := []struct {
		name string
		term string
		text string
		want []int
	}{
		{"exact run", "adm", "an admin user", []int{3, 4, 5}},
		{"ignores case without capitals", "ADM", "an admin user", nil},
		{"lower term finds capitals", "adm", "Admin", []int{0, 1, 2}},
		{"capital term is exact", "Adm", "admin", nil},
		{"spread out but close", "jsn", "jason", []int{0, 2, 4}},
		{"too far apart", "ab", "a------------b", nil},
		{"absent", "xyz", "admin", nil},
		{"empty term", "", "admin", nil},
		{"longer than the text", "administrator", "admin", nil},
		{"best window wins", "ab", "a__b_ab", []int{5, 6}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := fuzzyPositions(tt.term, tt.text)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("fuzzyPositions(%q, %q) = %v, want %v", tt.term, tt.text, got, tt.want)
			}
		})
	}
}

func TestFuzzyFilterRecords(t *testing.T) {
	records := [][]string{
		{"id", "name", "role"},
		{"1", "ann", "admin"},
		{"2", "bob", "user"},
		{"3", "cat", "admin"},
	}

	tests := []struct {
		name  string
		query string
		want  [][]string
	}{
		{"empty keeps all", "", records},
		{"blank keeps all", "   ", records},
		{"one term", "adm", [][]string{records[0], records[1], records[3]}},
		{"terms in different cells", "bob usr", [][]string{records[0], records[2]}},
		{"all terms are needed", "ann user", [][]string{records[0]}},
		{"nothing matches", "zzz", [][]string{records[0]}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := fuzzyFilterRecords(records, tt.query); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("fuzzyFilterRecords(%q) = %v, want %v", tt.query, got, tt.want)
			}
		})
	}
}

func TestFuzzySearchOfBigTextIsFast(t *testing.T) {
	// A column with a long text must not make the search quadratic.
	long := strings.Repeat("a", 50000) + "needle"
	records := [][]string{{"id", "body"}}
	for i := 0; i < 1000; i++ {
		records = append(records, []string{strconv.Itoa(i), long})
	}

	started := time.Now()
	for _, query := range []string{"a", "aaaa b", "nd", "zzz", "ane"} {
		fuzzyFilterRecords(records, query)
	}

	if took := time.Since(started); took > 2*time.Second {
		t.Fatalf("searching 1000 long rows took %v", took)
	}
}
