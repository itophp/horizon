package mail

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/textproto"
	"testing"
)

type timeoutError struct{}

func (timeoutError) Error() string   { return "timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func TestMailEndpointsUseExactAllowlist(t *testing.T) {
	allowed := []string{"smtp.example.test:587", "pop.example.test:995"}
	for _, item := range []struct {
		host string
		port int
		ok   bool
	}{
		{"smtp.example.test", 587, true},
		{"pop.example.test", 995, true},
		{"smtp.example.test", 25, false},
		{"evil.example.test", 587, false},
	} {
		if got := allowedEndpoint(item.host, item.port, allowed); got != item.ok {
			t.Fatalf("allowedEndpoint(%s:%d)=%v", item.host, item.port, got)
		}
	}
}

func TestTimeoutClassifiesAmbiguousProviderOutcome(t *testing.T) {
	if !timeout(context.DeadlineExceeded) {
		t.Fatal("context deadline was not classified as timeout")
	}
	if !timeout(timeoutError{}) {
		t.Fatal("network timeout was not classified as timeout")
	}
	if timeout(errors.New("authentication failed")) {
		t.Fatal("ordinary provider failure was misclassified as timeout")
	}
}

func TestDeliveryOutcomeRetriesUntilLimitThenStops(t *testing.T) {
	status, code, event := deliveryOutcome(errors.New("authentication failed"), 1, 5)
	if status != "queued" || code != "unavailable" || event != DeliveryFailedEvent {
		t.Fatalf("retryable outcome=%s/%s/%s", status, code, event)
	}
	status, code, event = deliveryOutcome(errors.New("authentication failed"), 5, 5)
	if status != "failed" || code != "unavailable" || event != DeliveryFailedEvent {
		t.Fatalf("terminal outcome=%s/%s/%s", status, code, event)
	}
	status, code, event = deliveryOutcome(timeoutError{}, 1, 5)
	if status != "ambiguous" || code != "timeout" || event != DeliveryAmbiguous {
		t.Fatalf("timeout outcome=%s/%s/%s", status, code, event)
	}
}

func TestSMTPFinalReplyClassifiesDelivery(t *testing.T) {
	for _, test := range []struct {
		name                string
		reply               error
		status, code, event string
	}{
		{"missing reply", io.EOF, "ambiguous", "smtp_ambiguous", DeliveryAmbiguous},
		{"unexpected reply", &textproto.Error{Code: 354}, "ambiguous", "smtp_ambiguous", DeliveryAmbiguous},
		{"timeout", context.DeadlineExceeded, "ambiguous", "timeout", DeliveryAmbiguous},
		{"temporary rejection", &textproto.Error{Code: 451}, "queued", "unavailable", DeliveryFailedEvent},
		{"permanent rejection", &textproto.Error{Code: 550}, "queued", "unavailable", DeliveryFailedEvent},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := finishSMTP(test.reply, func() error {
				t.Fatal("QUIT attempted without acceptance")
				return nil
			})
			if !errors.Is(err, test.reply) {
				t.Fatal("lost SMTP error")
			}
			status, code, event := deliveryOutcome(err, 0, 5)
			if status != test.status || code != test.code || event != test.event {
				t.Fatalf("delivery outcome %s/%s/%s", status, code, event)
			}
		})
	}
	if status, _, _ := deliveryOutcome(io.EOF, 0, 5); status != "queued" {
		t.Fatal("disconnect before DATA should remain retryable")
	}
}

func TestSMTPAcceptanceSurvivesQuitFailure(t *testing.T) {
	for _, quitErr := range []error{nil, io.EOF, context.DeadlineExceeded} {
		called := false
		err := finishSMTP(nil, func() error {
			called = true
			return quitErr
		})
		if !called || err != nil {
			t.Fatalf("accepted message treated as failed after QUIT %v: %v", quitErr, err)
		}
	}
}

func TestSMTPAlternativeRoundTrip(t *testing.T) {
	var raw bytes.Buffer
	mixed := multipart.NewWriter(&raw)
	if err := writeAlternative(mixed, "公告正文", "<p>公告正文</p>"); err != nil {
		t.Fatal(err)
	}
	if err := mixed.Close(); err != nil {
		t.Fatal(err)
	}
	outer, err := multipart.NewReader(&raw, mixed.Boundary()).NextPart()
	if err != nil {
		t.Fatal(err)
	}
	kind, params, err := mime.ParseMediaType(outer.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/alternative" || params["boundary"] == "" {
		t.Fatalf("invalid alternative content type: %q %v", kind, err)
	}
	parts := multipart.NewReader(outer, params["boundary"])
	for _, want := range []struct{ kind, body string }{{"text/plain", "公告正文"}, {"text/html", "<p>公告正文</p>"}} {
		part, err := parts.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		kind, _, err := mime.ParseMediaType(part.Header.Get("Content-Type"))
		if err != nil || kind != want.kind {
			t.Fatalf("invalid body type %q: %v", kind, err)
		}
		body, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, part))
		if err != nil || string(body) != want.body {
			t.Fatalf("%s not readable: %v", kind, err)
		}
	}
}
