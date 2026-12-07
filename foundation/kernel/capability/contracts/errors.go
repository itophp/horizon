package contracts

import "errors"

// Error carries a stable service code across every layer. Codes are part of the
// public contract: adapters, agents and UI all branch on them.
type Error struct {
	Code  string
	Issue *ValidationIssue
}

// ValidationIssue contains only published field names, constraints and stable reason
// identifiers. Never include submitted values, undeclared keys or driver errors.
type ValidationIssue struct {
	Reason     string `json:"reason"`
	Field      string `json:"field,omitempty"`
	Constraint string `json:"constraint,omitempty"`
}

// ValidationIssueSchema describes public diagnostics embedded in capability outputs.
func ValidationIssueSchema() *Schema {
	return Object(map[string]*Schema{"reason": Text(), "field": Text(), "constraint": Text()}, "reason")
}

func Invalid(reason, field, constraint string) error {
	return &Error{Code: "invalid", Issue: &ValidationIssue{Reason: reason, Field: field, Constraint: constraint}}
}

func IssueOf(err error) *ValidationIssue {
	var coded *Error
	if errors.As(err, &coded) {
		return coded.Issue
	}
	return nil
}

// Problem reconstructs the public failure when a capability invokes another capability.
func (r *Result) Problem() error {
	return &Error{Code: r.ErrorCode, Issue: r.Issue}
}

func (e *Error) Error() string {
	if e.Issue == nil {
		return e.Code
	}
	text := e.Code + ": " + e.Issue.Reason
	if e.Issue.Field != "" {
		text += " (" + e.Issue.Field + ")"
	}
	if e.Issue.Constraint != "" {
		text += ", expected " + e.Issue.Constraint
	}
	return text
}

// Problem builds a coded error.
func Problem(code string) error { return &Error{Code: code} }

// Code extracts the stable code, defaulting to internal.
func Code(err error) string {
	var coded *Error
	if err != nil && errors.As(err, &coded) {
		return coded.Code
	}
	return "internal"
}
