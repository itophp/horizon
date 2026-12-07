package transport

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	goahttp "goa.design/goa/v3/http"
	goa "goa.design/goa/v3/pkg"
	capabilityhttp "horizon/foundation/gen/http/capability/server"
	"horizon/foundation/kernel/capability/contracts"
)

func TestGeneratedInvokeErrorReturnsOnlyPublicReason(t *testing.T) {
	for _, tc := range []struct {
		err           error
		status        int
		reason, field string
	}{
		{capabilityProblem(contracts.Invalid("required", "input.name", "")), 400, "required", "input.name"},
		{goa.InvalidPatternError("body.password", "secret-sentinel", "pattern"), 400, "invalid_pattern", "body.password"},
		{errors.New("secret-sentinel"), 500, "", ""},
	} {
		w := httptest.NewRecorder()
		encode := capabilityhttp.EncodeInvokeError(goahttp.ResponseEncoder, formatProblem)
		if err := encode(t.Context(), w, tc.err); err != nil {
			t.Fatal(err)
		}
		var body responseProblem
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if w.Code != tc.status || strings.Contains(w.Body.String(), "secret-sentinel") {
			t.Fatalf("unsafe or unexpected response %d %s", w.Code, w.Body)
		}
		if tc.reason == "" {
			if body.Code != "internal" || body.Issue != nil {
				t.Fatalf("unexpected internal error %s", w.Body)
			}
		} else if body.Code != "invalid" || body.Issue == nil || body.Issue.Reason != tc.reason || body.Issue.Field == nil || *body.Issue.Field != tc.field {
			t.Fatalf("wrong validation response %s", w.Body)
		}
	}
}
