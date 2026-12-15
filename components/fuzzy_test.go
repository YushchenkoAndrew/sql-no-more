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

// fuzzyMatcher is fuzzyPositions for a yes or a no, without allocating for
// every cell. It must say yes exactly when fuzzyPositions finds the term.
func TestFuzzyMatcherAgreesWithFuzzyPositions(t *testing.T) {
	alphabet := []rune("abAB_ -é1")
	next := uint32(12345)
	random := func(n int) int {
		next = next*1664525 + 1013904223

		return int(next>>16) % n
	}
	word := func(maxLen int) string {
		runes := make([]rune, random(maxLen+1))
		for i := range runes {
			runes[i] = alphabet[random(len(alphabet))]
		}

		return string(runes)
	}

	for i := range 20000 {
		term, text := word(4), word(14)
		if i%50 == 0 {
			text = strings.Repeat("ab ", 120) + text // past the cut of the text
		}

		if term == "" || strings.ContainsAny(term, " ") {
			continue
		}

		matcher := newFuzzyMatcher([]string{term})
		want := fuzzyPositions(term, text) != nil

		if got := matcher.matches(0, text); got != want {
			t.Fatalf("term %q in %q: matcher says %v, fuzzyPositions says %v", term, text, got, want)
		}
	}
}

func TestFuzzyMatcherNeedsEveryTermInSomeCell(t *testing.T) {
	matcher := newFuzzyMatcher(fuzzyTerms("ann 2024"))

	if !matcher.rowMatches([]string{"1", "Ann Lee", "2024-01-01"}) {
		t.Error("both terms are in the row, in different cells")
	}

	if matcher.rowMatches([]string{"1", "Ann Lee", "2023-01-01"}) {
		t.Error("one term is not in the row")
	}
}
