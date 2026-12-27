package hr

import (
	"fmt"
	"strconv"
	"strings"
)

// Pay inputs and projections are decimal strings. Only whole cents are used
// in arithmetic and amounts never pass through a JSON floating-point number.
func payCents(raw string) (int64, bool) {
	whole, part, has := strings.Cut(raw, ".")
	if len(whole) == 0 || len(whole) > 13 || len(part) > 2 || has && part == "" {
		return 0, false
	}
	for _, d := range whole + part {
		if d < '0' || d > '9' {
			return 0, false
		}
	}
	digits := whole + part + strings.Repeat("0", 2-len(part))
	n, err := strconv.ParseInt(digits, 10, 64)
	return n, err == nil
}
func payAmount(cents int64) string {
	if cents < 0 {
		return "-" + payAmount(-cents)
	}
	return fmt.Sprintf("%d.%02d", cents/100, cents%100)
}
