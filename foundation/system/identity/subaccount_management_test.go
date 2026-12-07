package identity

import (
	"testing"
	"time"
)

func TestSubaccountKeyExpiry(t *testing.T) {
	now := time.Now()
	defaultExpiry, err := subaccountKeyExpiry("", false)
	if err != nil || !defaultExpiry.Valid || defaultExpiry.Time.Before(now.AddDate(0, 0, 30)) {
		t.Fatalf("invalid 30-day default: %v, %v", defaultExpiry, err)
	}
	longExpiry := now.AddDate(10, 0, 0).UTC().Truncate(time.Second)
	custom, err := subaccountKeyExpiry(longExpiry.Format(time.RFC3339), false)
	if err != nil || !custom.Valid || !custom.Time.Equal(longExpiry) {
		t.Fatalf("custom end date is capped: %v, %v", custom, err)
	}
	permanent, err := subaccountKeyExpiry("", true)
	if err != nil || permanent.Valid {
		t.Fatalf("permanent key requires expiration: %v, %v", permanent, err)
	}
	if _, err = subaccountKeyExpiry(now.Add(-time.Hour).Format(time.RFC3339), false); err == nil {
		t.Fatal("past expiry accepted")
	}
}
