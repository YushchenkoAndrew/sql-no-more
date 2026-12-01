package keyproto

import (
	"bytes"
	"reflect"
	"testing"
)

func TestExtractWheel(t *testing.T) {
	tests := []struct {
		name   string
		in     string
		want   string
		wheels []Wheel
	}{
		{"nothing", "select 1", "select 1", nil},
		{"wheel up is the tcell one", "\x1b[<64;10;5M", "\x1b[<64;10;5M", nil},
		{"wheel down is the tcell one", "\x1b[<65;10;5M", "\x1b[<65;10;5M", nil},
		{"click", "\x1b[<0;10;5M", "\x1b[<0;10;5M", nil},
		{"release", "\x1b[<0;10;5m", "\x1b[<0;10;5m", nil},
		{"swipe left", "\x1b[<66;10;5M", "", []Wheel{{9, 4, false, 66}}},
		{"swipe right", "\x1b[<67;10;5M", "", []Wheel{{9, 4, true, 67}}},
		{"swipe right with ctrl", "\x1b[<83;3;2M", "", []Wheel{{2, 1, true, 83}}},
		{"ctrl wheel up goes left", "\x1b[<80;7;8M", "", []Wheel{{6, 7, false, 80}}},
		{"ctrl wheel down goes right", "\x1b[<81;7;8M", "", []Wheel{{6, 7, true, 81}}},
		{"ctrl shift wheel down", "\x1b[<85;7;8M", "", []Wheel{{6, 7, true, 85}}},
		{"motion is not a wheel", "\x1b[<98;10;5M", "\x1b[<98;10;5M", nil},
		{"broken report", "\x1b[<66;10M", "\x1b[<66;10M", nil},
		{"empty field", "\x1b[<66;;5M", "\x1b[<66;;5M", nil},
		{"zero position", "\x1b[<66;0;5M", "\x1b[<66;0;5M", nil},
		{"cut report", "\x1b[<66;10;", "\x1b[<66;10;", nil},
		{"keys around", "a\x1b[<67;1;1Mb", "ab", []Wheel{{0, 0, true, 67}}},
		{"two swipes and a click", "\x1b[<66;4;4M\x1b[<0;1;1M\x1b[<67;5;5M", "\x1b[<0;1;1M", []Wheel{{3, 3, false, 66}, {4, 4, true, 67}}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, wheels := ExtractWheel([]byte(test.in))
			if string(got) != test.want {
				t.Errorf("rest = %q, want %q", got, test.want)
			}

			if !reflect.DeepEqual(wheels, test.wheels) {
				t.Errorf("wheels = %v, want %v", wheels, test.wheels)
			}
		})
	}
}

func TestReadWheel(t *testing.T) {
	var got []Wheel

	r := bytes.NewReader([]byte("\x1b[<67;2;3M\x1b[<66;4;5Mx"))
	p := make([]byte, 64)

	n, err := ReadWheel(r, p, func(w Wheel) { got = append(got, w) })
	if err != nil || string(p[:n]) != "x" {
		t.Fatalf("read %q, %v", p[:n], err)
	}

	if len(got) != 2 || !got[0].Right || got[1].Right {
		t.Errorf("wheels = %v", got)
	}

	// A read of nothing but swipes is read again, not returned empty.
	r = bytes.NewReader([]byte("\x1b[<67;2;3M\x1b[<66;4;5M"))

	got = nil
	if n, err = ReadWheel(r, p, func(w Wheel) { got = append(got, w) }); n != 0 || err == nil {
		t.Errorf("read %d, %v; want the end of the input", n, err)
	}

	if len(got) != 2 {
		t.Errorf("wheels = %v", got)
	}

	// Without a handler the reports pass.
	r = bytes.NewReader([]byte("\x1b[<67;2;3M"))
	if n, _ = ReadWheel(r, p, nil); string(p[:n]) != "\x1b[<67;2;3M" {
		t.Errorf("read %q", p[:n])
	}
}
