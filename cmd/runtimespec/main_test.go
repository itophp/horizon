package main

import "testing"

func TestDecodeContributionsRejectsUnknownLayoutPropsAndTrailingJSON(t *testing.T) {
	for _, raw := range []string{
		`[{"protocol":{"pages":[{"root":{"layout":{"props":{"gapPx":12}}}}]}}]`,
		`[{"protocol":{"pages":[{"layoutVersion":"1.1","root":{"type":"layout","layout":{"kind":"stack","id":"test","props":{"padding":null}}}}]}}]`,
		`[] []`,
	} {
		if _, err := decodeContributions([]byte(raw)); err == nil {
			t.Errorf("accepted malformed contribution %s", raw)
		}
	}
}
