package components

import (
	"fmt"
	"strconv"
	"strings"
)

// duplicateTabName is the name of the copy of a tab: "Editor copy", then
// "Editor copy 2" and so on, whatever is free. A copy of a copy is a copy of the
// original, not "Editor copy copy".
func duplicateTabName(name string, taken func(string) bool) string {
	base := name

	if i := strings.LastIndex(base, " copy"); i >= 0 {
		rest := base[i+len(" copy"):]
		if _, err := strconv.Atoi(strings.TrimSpace(rest)); rest == "" || err == nil {
			base = base[:i]
		}
	}

	candidate := base + " copy"
	for number := 2; taken(candidate); number++ {
		candidate = fmt.Sprintf("%s copy %d", base, number)
	}

	return candidate
}
