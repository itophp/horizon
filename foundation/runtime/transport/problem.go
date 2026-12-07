package transport

import (
	"context"
	"errors"
	"net/http"

	goahttp "goa.design/goa/v3/http"
	goa "goa.design/goa/v3/pkg"
	genai "horizon/foundation/gen/ai"
	genassistant "horizon/foundation/gen/assistant"
	genbranding "horizon/foundation/gen/branding"
	gencapability "horizon/foundation/gen/capability"
	genidentity "horizon/foundation/gen/identity"
)

type responseIssue struct {
	Reason     string  `json:"reason"`
	Field      *string `json:"field,omitempty"`
	Constraint *string `json:"constraint,omitempty"`
}

type responseProblem struct {
	Code   string         `json:"code"`
	Issue  *responseIssue `json:"issue,omitempty"`
	status int
}

func (p responseProblem) StatusCode() int { return p.status }

// Generated decode errors may include submitted passwords or tokens in Message.
// Use the typed rule and field, including when Goa merges several failures.
func formatProblem(ctx context.Context, err error) goahttp.Statuser {
	status := goahttp.NewErrorResponse(ctx, err).StatusCode()
	switch problem := err.(type) {
	case *gencapability.IAMProblem:
		return responseProblem{problem.Code, (*responseIssue)(problem.Issue), status}
	case *genidentity.IAMProblem:
		return responseProblem{problem.Code, (*responseIssue)(problem.Issue), status}
	case *genai.IAMProblem:
		return responseProblem{problem.Code, (*responseIssue)(problem.Issue), status}
	case *genassistant.IAMProblem:
		return responseProblem{problem.Code, (*responseIssue)(problem.Issue), status}
	case *genbranding.IAMProblem:
		return responseProblem{problem.Code, (*responseIssue)(problem.Issue), status}
	}
	var validation *goa.ServiceError
	if errors.As(err, &validation) {
		switch validation.Name {
		case goa.MissingField:
			return responseProblem{"invalid", &responseIssue{Reason: "required", Field: validation.Field}, status}
		case goa.InvalidFieldType, goa.InvalidEnumValue, goa.InvalidFormat, goa.InvalidPattern,
			goa.InvalidRange, goa.InvalidLength, goa.UnsupportedMediaType, goa.DecodePayload, goa.MissingPayload:
			return responseProblem{"invalid", &responseIssue{Reason: validation.Name, Field: validation.Field}, status}
		}
	}
	if status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout {
		return responseProblem{Code: "unavailable", status: status}
	}
	return responseProblem{Code: "internal", status: status}
}
