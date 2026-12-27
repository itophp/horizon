package hr

import (
	"testing"
	"time"

	"horizon/foundation/system/governance"
)

func TestHRReminderCalendar(t *testing.T) {
	values := map[string]governance.Value{}
	for _, setting := range (Plugin{}).Manifest().Settings {
		values[setting.Key] = governance.Value{Raw: setting.Default}
	}
	now, err := time.Parse(time.DateOnly, "2028-02-26")
	if err != nil {
		t.Fatal(err)
	}
	targets, err := reminderDates(values, now)
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string][]int{
		"arrival": {1}, "probation": {15, 7, 3}, "agreement": {90, 60, 30},
		"birthday": {3}, "anniversary": {7}, "document": {30}, "departure": {0}, "transfer": {0, 1},
	}
	for _, item := range targets {
		kind := str(item, "kind")
		offsets := expected[kind]
		if len(offsets) == 0 || str(item, "due") != now.AddDate(0, 0, offsets[0]).Format(time.DateOnly) {
			t.Fatal(item)
		}
		expected[kind] = offsets[1:]
	}
	for kind, rules := range expected {
		if len(rules) != 0 {
			t.Fatal(kind, rules)
		}
	}
	delete(values, "hr.reminderBirthday")
	if _, err = reminderDates(values, now); err == nil {
		t.Fatal("missing configuration was ignored")
	}
}
