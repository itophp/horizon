package mail

import (
	"horizon/foundation/system/governance"
	"testing"
)

func TestMailOptionsDefaultsAndValidation(t *testing.T) {
	t.Setenv("MAIL_ALLOWED_ENDPOINTS", "smtp.example.test:583, pop.example.test:995")
	options, err := OptionsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if len(options.AllowedEndpoints) != 2 || options.AllowedEndpoints[0] != "smtp.example.test:583" || options.AllowedEndpoints[1] != "pop.example.test:995" {
		t.Fatalf("mail endpoints = %v", options.AllowedEndpoints)
	}
	t.Setenv("MAIL_ALLOWED_ENDPOINTS", "https://example.test")
	if _, err := OptionsFromEnv(); err == nil {
		t.Fatal("endpoint without an explicit port was accepted")
	}
}

func TestMailOptionsUseSafeProductionDefaults(t *testing.T) {
	values := map[string]governance.Value{}
	for _, d := range (Plugin{}).Manifest().Settings {
		def := governance.Definition{Key: d.Key, Kind: d.Kind, Min: d.Min, Max: d.Max}
		if err := def.Validate(d.Default); err != nil {
			t.Fatal(err)
		}
		if def.Validate("0") == nil {
			t.Fatalf("%s accepted zero", d.Key)
		}
		values[d.Key] = governance.Value{Raw: d.Default}
	}
	options, err := decodeLimits(values)
	if err != nil {
		t.Fatal(err)
	}
	if options.MaxMessageBytes != 26214400 ||
		options.MaxAttachmentBytes != 10485760 ||
		options.MaxAttachments != 20 ||
		options.SendMaxRecipients != 200 ||
		options.SyncBatch != 20 ||
		options.RetryMax != 5 {
		t.Fatalf("mail defaults = %+v", options)
	}
}
