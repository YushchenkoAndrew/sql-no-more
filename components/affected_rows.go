package components

import "fmt"

// affectedRows is how many rows a statement that changes data said it changed
// ("12 rows affected"); -1 when it said nothing of the kind.
func affectedRows(result string) int {
	var n int

	if _, err := fmt.Sscanf(result, "%d rows affected", &n); err != nil || n < 0 {
		return -1
	}

	return n
}
