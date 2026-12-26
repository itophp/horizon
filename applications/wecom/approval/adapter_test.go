package approval

import (
	"horizon/applications/approval/port"
	"testing"
	"time"
)

func TestEncodeSubmittedContent(t *testing.T) {
	values := []port.Content{
		{Kind: "table", ID: "Table-1", Rows: [][]port.Content{{{Kind: "number", ID: "Number-1", Number: "2"}, {Kind: "money", ID: "Money-1", Money: "6800.00"}}}},
		{Kind: "date", ID: "Date-1", Date: time.Date(2026, 1, 1, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))},
		{Kind: "file", ID: "File-1", Files: []port.File{{ID: "media-file"}}},
		{Kind: "single", ID: "Selector-1", Choices: []string{"a"}},
	}
	out := (mappedContacts{}).encode(values)
	row := out[0].Value.Rows[0].List
	if row[0].Value.Number != "2" || row[1].Value.Money != "6800.00" || out[1].Value.Date.Timestamp != "1767196800" || out[2].Value.Files[0].ID != "media-file" || out[3].Value.Selector.Options[0].Key != "a" {
		t.Fatalf("unexpected submitted fields: %+v", out)
	}
}

func TestSubmissionRequiresVerifiedMembers(t *testing.T) {
	if _, err := (connection{}).Prepare(t.Context(), nil, port.Submission{CreatorID: 1}); err == nil {
		t.Fatal("submitted without a verified member directory")
	}
}
