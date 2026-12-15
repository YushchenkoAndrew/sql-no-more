package objnav

import (
	"reflect"
	"testing"
)

func TestMatchNeedsEveryCharacterInOrder(t *testing.T) {
	cases := []struct {
		query, text string
		ok          bool
	}{
		{"usr", "users", true},
		{"usr", "u_s_r", true},
		{"rsu", "users", false},
		{"userss", "users", false},
		{"", "anything", true},
		{"x", "", false},
		{"users", "users", true},
		{"Üser", "Üser", true},
		{"ü", "Üser", true},    // case is ignored unless the query has a capital
		{"Ü", "üser", false},   // and then it is not
		{"u s", "users", true}, // words are matched apart
		{"s u", "users", true}, // in any order
		{"zz u", "users", false},
	}

	for _, c := range cases {
		if _, _, ok := Match(c.query, c.text); ok != c.ok {
			t.Errorf("Match(%q, %q) = %v, want %v", c.query, c.text, ok, c.ok)
		}
	}
}

func TestMatchPositions(t *testing.T) {
	_, at, ok := Match("usr", "users")
	if !ok || !reflect.DeepEqual(at, []int{0, 1, 3}) {
		t.Fatalf("%v %v", at, ok)
	}

	// The start of a word wins over a place inside one.
	_, at, _ = Match("ou", "public.order_users")
	want := []int{7, 13} // o of order, u of users
	if !reflect.DeepEqual(at, want) {
		t.Fatalf("positions %v, want %v", at, want)
	}
}

func score(t *testing.T, query, text string) int {
	t.Helper()

	s, _, ok := Match(query, text)
	if !ok {
		t.Fatalf("%q does not match %q", query, text)
	}

	return s
}

func TestMatchPrefersTheBetterPlace(t *testing.T) {
	order := []struct{ query, high, low string }{
		{"user", "users", "superuser"},      // a prefix beats the middle of a word
		{"user", "users", "accounts_users"}, // the start of the text beats the start of a later word
		{"ord", "orders", "o_r_d"},          // letters together beat letters apart
		{"ou", "order_users", "route"},      // two word starts beat letters inside a word
		{"users", "users", "users_archive"}, // the whole text beats a longer one
		{"ui", "user_id", "quick"},          // starts of words beat inner letters
		{"gc", "GitCommit", "magic"},        // camel case humps count as word starts
	}

	for _, c := range order {
		if high, low := score(t, c.query, c.high), score(t, c.query, c.low); high <= low {
			t.Errorf("%q: %q scores %d, not above %q at %d", c.query, c.high, high, c.low, low)
		}
	}
}

func TestMatchIsDeterministicAndFast(t *testing.T) {
	text := "some_very_long_schema_name.and_a_table_with_a_name_that_goes_on_and_on_and_on_forever_and_a_day"

	first, at, _ := Match("sntgoe", text)

	for i := 0; i < 100; i++ {
		s, again, _ := Match("sntgoe", text)
		if s != first || !reflect.DeepEqual(at, again) {
			t.Fatal("the same query gave another answer")
		}
	}
}

func TestMatchHandlesAWordLongerThanTheText(t *testing.T) {
	if _, _, ok := Match("abcdefghij", "abc"); ok {
		t.Fatal("a term longer than the text cannot match")
	}
}

func BenchmarkMatchFiveThousandObjects(b *testing.B) {
	texts := make([]string, 5000)
	for i := range texts {
		texts[i] = "public.table_number_" + string(rune('a'+i%26)) + "_with_a_longish_suffix"
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		for _, text := range texts {
			Match("tnwls", text)
		}
	}
}
