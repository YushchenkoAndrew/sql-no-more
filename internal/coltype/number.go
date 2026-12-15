package coltype

// IsJSONNumber is true for the text that is a number in the grammar of JSON:
// an optional minus sign, no leading zero, no plus sign, no bare point, an
// optional fraction and exponent. A number that is written like this can be
// put in JSON or in SQL as it is, whatever its size, without going through a
// float, so 9007199254740993 stays 9007199254740993.
func IsJSONNumber(text string) bool {
	i := 0
	if i < len(text) && text[i] == '-' {
		i++
	}

	switch {
	case i >= len(text):
		return false
	case text[i] == '0':
		i++
	case text[i] >= '1' && text[i] <= '9':
		for i < len(text) && text[i] >= '0' && text[i] <= '9' {
			i++
		}
	default:
		return false
	}

	digits := func() bool {
		start := i
		for i < len(text) && text[i] >= '0' && text[i] <= '9' {
			i++
		}

		return i > start
	}

	if i < len(text) && text[i] == '.' {
		i++

		if !digits() {
			return false
		}
	}

	if i < len(text) && (text[i] == 'e' || text[i] == 'E') {
		i++

		if i < len(text) && (text[i] == '+' || text[i] == '-') {
			i++
		}

		if !digits() {
			return false
		}
	}

	return i == len(text)
}
