package params

import (
	"strings"
	"testing"
)

func TestConvert(t *testing.T) {
	tests := []struct {
		name string
		v    Value
		want any
		bad  bool
	}{
		{"text keeps everything", Value{Text, " 007 "}, " 007 ", false},
		{"text may be empty", Value{Text, ""}, "", false},
		{"auto integer", Value{Auto, "42"}, int64(42), false},
		{"auto negative", Value{Auto, "-7"}, int64(-7), false},
		{"auto zero", Value{Auto, "0"}, int64(0), false},
		{"auto keeps leading zeros as text", Value{Auto, "007"}, "007", false},
		{"auto keeps a plus as text", Value{Auto, "+5"}, "+5", false},
		{"auto keeps negative zero as text", Value{Auto, "-0"}, "-0", false},
		{"auto keeps a decimal as text", Value{Auto, "1.5"}, "1.5", false},
		{"auto keeps a long number as text", Value{Auto, "12345678901234567890"}, "12345678901234567890", false},
		{"auto trims for the test only", Value{Auto, " 5 "}, int64(5), false},
		{"auto words", Value{Auto, "abc"}, "abc", false},
		{"integer", Value{Integer, " 12 "}, int64(12), false},
		{"integer max", Value{Integer, "9223372036854775807"}, int64(9223372036854775807), false},
		{"integer too large", Value{Integer, "9223372036854775808"}, nil, true},
		{"integer with a point", Value{Integer, "1.0"}, nil, true},
		{"integer empty", Value{Integer, ""}, nil, true},
		{"float", Value{Float, "1.5e3"}, float64(1500), false},
		{"float NaN refused", Value{Float, "NaN"}, nil, true},
		{"float infinity refused", Value{Float, "Inf"}, nil, true},
		{"float words", Value{Float, "x"}, nil, true},
		{"decimal kept exact", Value{Decimal, " 12345678901234567890.123456789 "}, "12345678901234567890.123456789", false},
		{"decimal exponent", Value{Decimal, "-1e5"}, "-1e5", false},
		{"decimal leading point", Value{Decimal, ".5"}, ".5", false},
		{"decimal refuses words", Value{Decimal, "1,5"}, nil, true},
		{"decimal refuses an injection", Value{Decimal, "1; drop table t"}, nil, true},
		{"boolean yes", Value{Boolean, "Yes"}, true, false},
		{"boolean 0", Value{Boolean, "0"}, false, false},
		{"boolean refuses", Value{Boolean, "maybe"}, nil, true},
		{"date", Value{Timestamp, "2026-01-31"}, "2026-01-31", false},
		{"datetime", Value{Timestamp, "2026-01-31 10:00:05"}, "2026-01-31 10:00:05", false},
		{"datetime T and fraction", Value{Timestamp, "2026-01-31T10:00:05.123456"}, "2026-01-31T10:00:05.123456", false},
		{"datetime with offset", Value{Timestamp, "2026-01-31 10:00:05+02:00"}, "2026-01-31 10:00:05+02:00", false},
		{"datetime with Z", Value{Timestamp, "2026-01-31T10:00:05Z"}, "2026-01-31T10:00:05Z", false},
		{"time", Value{Timestamp, "10:00"}, "10:00", false},
		{"impossible date", Value{Timestamp, "2026-02-30"}, nil, true},
		{"not a date", Value{Timestamp, "tomorrow"}, nil, true},
		{"json", Value{JSON, `{"a":[1,2]}`}, `{"a":[1,2]}`, false},
		{"json scalar", Value{JSON, `"x"`}, `"x"`, false},
		{"json broken", Value{JSON, `{"a":`}, nil, true},
		{"null ignores the text", Value{Null, "anything"}, nil, false},
		{"unknown kind", Value{Kind(200), "x"}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.v.Convert()
			if (err != nil) != tt.bad {
				t.Fatalf("err = %v, want error %v", err, tt.bad)
			}
			if err == nil && got != tt.want {
				t.Fatalf("got %#v (%T), want %#v (%T)", got, got, tt.want, tt.want)
			}
			if (tt.v.Valid() != nil) != tt.bad {
				t.Fatalf("Valid() disagrees with Convert()")
			}
		})
	}
}

func TestAValueThatIsTooLongIsRefused(t *testing.T) {
	if _, err := (Value{Text, strings.Repeat("a", MaxValueBytes+1)}).Convert(); err == nil {
		t.Fatal("a value over the limit must be refused")
	}
	if _, err := (Value{Text, strings.Repeat("a", MaxValueBytes)}).Convert(); err != nil {
		t.Fatalf("a value at the limit is fine: %v", err)
	}
}

func TestKindNames(t *testing.T) {
	for _, k := range Kinds() {
		got, ok := ParseKind(k.String())
		if !ok || got != k {
			t.Fatalf("%v does not parse back: %v %v", k, got, ok)
		}
	}
	if _, ok := ParseKind("bogus"); ok {
		t.Fatal("bogus is not a kind")
	}
	if got, ok := ParseKind("  INTEGER "); !ok || got != Integer {
		t.Fatal("names are read without regard to case and blanks")
	}
	if Kind(99).String() != "text" {
		t.Fatal("an unknown kind is said to be text")
	}
}
