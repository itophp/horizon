package hr

import "testing"

func TestPayAmountUsesExactCents(t *testing.T) {
	for value, want := range map[string]string{"0": "0.00", "01.3": "1.30", "0.01": "0.01", "9999999999999.99": "9999999999999.99"} {
		cents, ok := payCents(value)
		if !ok || payAmount(cents) != want {
			t.Fatalf("amount %q got %d", value, cents)
		}
	}
	for _, v := range []string{"", "-1", "1e4", "1.", "1.000", ".01", "NaN", "+9.90", " 4", "10000000000000"} {
		if _, ok := payCents(v); ok {
			t.Errorf("accepted %q", v)
		}
	}
}
