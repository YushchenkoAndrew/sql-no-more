package keyproto

import "bytes"

// Wheel is one turn of the wheel to the side, as the terminal reported it.
type Wheel struct {
	// X and Y are the cell of the pointer, counted from 0.
	X, Y int
	// Right tells the way: to the right, or else to the left.
	Right bool
	// Button is the code of the report, for the log.
	Button int
}

// ExtractWheel takes the sideways wheel reports out of the input and returns
// the rest with the reports. The terminal library only knows the up and the
// down wheel; it reads a touchpad swipe (codes 66 and 67) as a click of
// another button and drops the rest, so the swipe never reaches the program
// as a wheel. A swipe is picked here instead. Ctrl and the up or down wheel is
// the same turn for a mouse that has no sideways wheel.
//
// Only the reports of the SGR kind ("ESC [ < code ; x ; y M") are looked at.
// All the other bytes are returned as they were.
func ExtractWheel(in []byte) ([]byte, []Wheel) {
	if !bytes.Contains(in, []byte("\x1b[<")) {
		return in, nil
	}

	var wheels []Wheel

	out := make([]byte, 0, len(in))

	for i := 0; i < len(in); {
		if !bytes.HasPrefix(in[i:], []byte("\x1b[<")) {
			out = append(out, in[i])
			i++
			continue
		}

		end, wheel, ok := sideways(in, i+3)
		if !ok {
			out = append(out, in[i])
			i++
			continue
		}

		wheels = append(wheels, wheel)
		i = end + 1
	}

	return out, wheels
}

// sideways reads "code ; x ; y M" from the given index. The index it returns is
// the one of the last byte of the report. The last result is false when the
// bytes are not a sideways wheel report.
func sideways(in []byte, from int) (int, Wheel, bool) {
	var numbers [3]int

	field, digits := 0, 0

	for i := from; i < len(in); i++ {
		c := in[i]

		switch {
		case c >= '0' && c <= '9':
			if digits++; digits > 6 {
				return 0, Wheel{}, false
			}

			numbers[field] = numbers[field]*10 + int(c-'0')
		case c == ';' && digits > 0 && field < 2:
			field, digits = field+1, 0
		case c == 'M' && field == 2 && digits > 0:
			return reportWheel(numbers, i)
		default:
			return 0, Wheel{}, false
		}
	}

	return 0, Wheel{}, false
}

func reportWheel(numbers [3]int, end int) (int, Wheel, bool) {
	button := numbers[0]
	if button&32 != 0 || numbers[1] < 1 || numbers[2] < 1 {
		// Motion, or a position that cannot be.
		return 0, Wheel{}, false
	}

	var right bool

	switch button & 0x43 {
	case 0x42:
		right = false
	case 0x43:
		right = true
	case 0x40, 0x41:
		if button&0x10 == 0 {
			return 0, Wheel{}, false
		}

		right = button&0x43 == 0x41
	default:
		return 0, Wheel{}, false
	}

	return end, Wheel{X: numbers[1] - 1, Y: numbers[2] - 1, Right: right, Button: button}, true
}

// ReadWheel is Read that also hands the sideways wheel reports to onWheel,
// instead of passing them on. Without onWheel it is Read.
func ReadWheel(r interface{ Read([]byte) (int, error) }, p []byte, onWheel func(Wheel)) (int, error) {
	for {
		n, err := r.Read(p)
		if n == 0 {
			return 0, err
		}

		in := p[:n]

		if onWheel != nil {
			var wheels []Wheel

			in, wheels = ExtractWheel(in)
			for _, wheel := range wheels {
				onWheel(wheel)
			}
		}

		n = copy(p, Translate(in))
		if n > 0 || err != nil {
			return n, err
		}
	}
}
