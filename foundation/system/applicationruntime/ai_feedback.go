package applicationruntime

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

const (
	aiFeedbackRecord    = "application.runtime.ai.feedback.record"
	aiObservationList   = "application.runtime.ai.observations.list"
	aiFeedbackRecorded  = "application.runtime.ai.feedback.recorded"
	aiObservationEntity = "runtime_ai_observation"
)

func (m *Module) aiObservationEntries() []registry.Entry {
	definition := func(name, title string) contracts.Definition {
		return contracts.Definition{
			Name: name, Version: "1.0.0", Title: title, Description: "Runtime AI execution metadata scoped to the active user and identity.",
			Domain: "runtime", Entity: aiObservationEntity, Permission: aiPermission, Layer: contracts.LayerAtomic, Kind: contracts.KindSQL,
			Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, Executor: "go:" + name,
			Tags: []string{contracts.OrganizationScopedTag},
		}
	}
	record := definition(aiFeedbackRecord, "Record feedback for an AI result")
	record.Input = contracts.Object(map[string]*contracts.Schema{
		"invocationId": contracts.Str(1, 100), "recordId": contracts.Int(1, 1<<53-1),
		"signal": contracts.Enum("displayed", "applied", "submitted", "rating", "regenerated"),
		"fields": contracts.Array(contracts.Object(map[string]*contracts.Schema{
			"field":   contracts.Str(1, 100),
			"outcome": contracts.Enum("manual", "automatic", "unchanged", "edited", "removed"),
		}, "field", "outcome"), 1, 40),
		"submissionId": contracts.Str(1, 100),
		"rating":       contracts.Enum("helpful", "issue"),
		"reason":       contracts.Enum("incorrect", "insufficient", "other"),
	}, "invocationId", "signal")
	record.Output = contracts.Object(map[string]*contracts.Schema{"invocationId": contracts.Str(1, 100)}, "invocationId")
	record.Idempotency = contracts.Idempotency{Required: true, Scope: "tenant+account+operation+key"}
	record.SuccessEvents = []string{aiFeedbackRecorded}
	record.Loggable = []string{"invocationId", "signal"}
	list := definition(aiObservationList, "List your Runtime AI executions")
	list.ReadOnly, list.TransientResult = true, true
	list.Input = contracts.Object(map[string]*contracts.Schema{
		"componentKind": contracts.Enum("form", "detail", "column"),
		"applicationId": contracts.Str(1, 100), "pageId": contracts.Str(1, 100), "componentId": contracts.Str(1, 200),
		"sceneId": contracts.Str(1, 200), "configurationVersion": contracts.Str(1, 200),
	})
	list.Output = contracts.Object(map[string]*contracts.Schema{
		"items": contracts.Array(contracts.Object(map[string]*contracts.Schema{
			"invocationId": contracts.Str(1, 100), "traceId": contracts.Str(1, 200),
			"applicationId": contracts.Str(1, 100), "pageId": contracts.Str(1, 100), "componentId": contracts.Str(1, 200),
			"componentKind": contracts.Enum("form", "detail", "column"), "sceneId": contracts.Str(0, 200),
			"configurationVersion": contracts.Str(0, 200), "model": contracts.Str(0, 300), "modelConfiguration": contracts.Str(0, 200),
			"phase":   contracts.Enum("input", "model", "output", "complete"),
			"outcome": contracts.Enum("generated", "insufficient", "failed"),
			"status":  contracts.Str(1, 30), "errorCode": contracts.Str(0, 100),
			"capability": contracts.Str(1, 200), "createdAt": contracts.Str(1, 50),
			"durationMs": contracts.Int(0, 1<<31-1), "modelDurationMs": contracts.Int(0, 1<<31-1),
			"promptTokens": contracts.Int(0, 1<<31-1), "completionTokens": contracts.Int(0, 1<<31-1),
			"displayed": contracts.Bool(), "regenerated": contracts.Bool(), "rating": contracts.Enum("helpful", "issue"),
			"reason": contracts.Enum("incorrect", "insufficient", "other"),
			"manual": contracts.Int(0, 1000), "automatic": contracts.Int(0, 1000),
			"unchanged": contracts.Int(0, 1000), "edited": contracts.Int(0, 1000), "removed": contracts.Int(0, 1000),
		}, "invocationId", "traceId", "applicationId", "pageId", "componentId", "componentKind", "sceneId", "configurationVersion", "model", "modelConfiguration", "phase", "outcome", "status", "errorCode", "capability", "createdAt", "durationMs", "modelDurationMs", "displayed", "regenerated", "manual", "automatic", "unchanged", "edited", "removed"), 0, 100),
	}, "items")
	return []registry.Entry{
		{Definition: record, Handler: contracts.Handler{ExecuteTx: m.recordAIFeedback}},
		{Definition: list, Handler: contracts.Handler{Execute: m.listAIObservations}},
	}
}

func (m *Module) recordAIFeedback(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil || p.Account.ID <= 0 || !p.Can(aiPermission) {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	patch, fields, kind, err := aiFeedbackPatch(in)
	if err != nil {
		return contracts.Output{}, err
	}
	organization, portal := aiFeedbackPlacement(p)
	id, err := dbgen.New(tx).RuntimeAIRecordFeedback(ctx, dbgen.RuntimeAIRecordFeedbackParams{
		Patch: patch, TenantID: p.TenantID, AccountID: p.Account.ID, Binding: p.IdentityBindingID,
		Organization: organization, Portal: portal, InvocationID: aiFeedbackString(in, "invocationId"),
		ComponentKind: kind, Fields: fields, SubmissionID: aiFeedbackString(in, "submissionId"),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	if err != nil {
		return contracts.Output{}, err
	}
	return contracts.Output{
		Data: map[string]any{"invocationId": id},
		Events: []contracts.Event{{Type: aiFeedbackRecorded, AggregateType: aiObservationEntity, AggregateID: id,
			Payload: map[string]any{"signal": in["signal"]}}},
	}, nil
}

func aiFeedbackPatch(in contracts.Input) ([]byte, []string, string, error) {
	signal := aiFeedbackString(in, "signal")
	submission, rating, reason := aiFeedbackString(in, "submissionId"), aiFeedbackString(in, "rating"), aiFeedbackString(in, "reason")
	entries, _ := in["fields"].([]any)
	fields := []string{}
	kind := ""
	patch := map[string]any{}
	switch signal {
	case "displayed", "regenerated":
		if len(entries) != 0 || submission != "" || rating != "" || reason != "" {
			return nil, nil, "", contracts.Invalid("runtime_feedback_display", "signal", "")
		}
		patch[signal] = true
	case "rating":
		if len(entries) != 0 || submission != "" || rating == "" || reason != "" && rating != "issue" {
			return nil, nil, "", contracts.Invalid("runtime_feedback_rating", "rating", "")
		}
		patch["rating"] = map[string]string{"value": rating, "reason": reason}
	case "applied", "submitted":
		if len(entries) == 0 || rating != "" || reason != "" || (signal == "submitted") != (submission != "") {
			return nil, nil, "", contracts.Invalid("runtime_feedback_submission", "fields", "")
		}
		kind = "form"
		for _, entry := range entries {
			item := entry.(map[string]any)
			field, outcome := item["field"].(string), item["outcome"].(string)
			key := signal + ":" + field
			if _, duplicate := patch[key]; duplicate || (signal == "applied") != (outcome == "manual" || outcome == "automatic") {
				return nil, nil, "", contracts.Invalid("runtime_feedback_outcome", "fields", "")
			}
			fields = append(fields, field)
			patch[key] = outcome
		}
	default:
		return nil, nil, "", contracts.Invalid("enum", "signal", "displayed, regenerated, rating, applied, submitted")
	}
	if id := aiInteger(in, "recordId"); id > 0 {
		if kind == "form" {
			return nil, nil, "", contracts.Invalid("runtime_feedback_submission", "recordId", "")
		}
		kind = "column"
		key := "record:" + strconv.FormatInt(id, 10)
		fields = []string{key}
		patch[key+":"+signal] = patch[signal]
		if signal == "rating" {
			delete(patch, signal)
		}
	}
	data, err := json.Marshal(patch)
	return data, fields, kind, err
}

func aiFeedbackString(input contracts.Input, key string) string {
	value, _ := input[key].(string)
	return value
}

func aiFeedbackPlacement(p *identity.Principal) (string, string) {
	if p.ActingOrganization.OrganizationID == 0 {
		return "0", ""
	}
	return strconv.FormatInt(p.ActingOrganization.OrganizationID, 10), p.ActingOrganization.Portal
}

func (m *Module) listAIObservations(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil || p.Account.ID <= 0 || !p.Can(aiPermission) {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	if m.Pool == nil {
		return contracts.Output{}, contracts.Problem("unavailable")
	}
	org, portal := aiFeedbackPlacement(p)
	rows, err := dbgen.New(m.Pool).RuntimeAIListObservations(ctx, dbgen.RuntimeAIListObservationsParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, Binding: p.IdentityBindingID, Organization: org, Portal: portal,
		ComponentKind: aiFeedbackString(in, "componentKind"), ApplicationID: aiFeedbackString(in, "applicationId"),
		PageID: aiFeedbackString(in, "pageId"), ComponentID: aiFeedbackString(in, "componentId"),
		SceneID: aiFeedbackString(in, "sceneId"), ConfigurationVersion: aiFeedbackString(in, "configurationVersion"),
	})
	if err != nil {
		return contracts.Output{}, err
	}
	items := make([]any, 0, len(rows))
	for _, row := range rows {
		item := map[string]any{
			"invocationId": row.InvocationID, "traceId": row.TraceID,
			"applicationId": row.ApplicationID, "pageId": row.PageID, "componentId": row.ComponentID,
			"componentKind": row.ComponentKind, "sceneId": row.SceneID, "configurationVersion": row.ConfigurationVersion,
			"phase": row.Phase, "outcome": row.Outcome, "model": row.Model, "modelConfiguration": row.ModelConfiguration,
			"modelDurationMs": row.ModelDurationMs, "durationMs": row.DurationMs,
			"status": row.Status, "errorCode": row.ErrorCode, "capability": row.Capability,
			"createdAt": row.CreatedAt.Time.UTC().Format(time.RFC3339),
		}
		if row.PromptTokens.Valid {
			item["promptTokens"], item["completionTokens"] = row.PromptTokens.Int32, row.CompletionTokens.Int32
		}
		if err := projectAIFeedback(item, row.Feedback); err != nil {
			return contracts.Output{}, err
		}
		items = append(items, item)
	}
	return contracts.Output{Data: map[string]any{"items": items}}, nil
}

func projectAIFeedback(item map[string]any, raw []byte) error {
	var feedback map[string]any
	if err := json.Unmarshal(raw, &feedback); err != nil {
		return err
	}
	item["displayed"] = feedback["displayed"] == true
	item["regenerated"] = feedback["regenerated"] == true
	if rating, ok := feedback["rating"].(map[string]any); ok {
		item["rating"] = rating["value"]
		if rating["reason"] != "" {
			item["reason"] = rating["reason"]
		}
	}
	counts := map[string]int{"manual": 0, "automatic": 0, "unchanged": 0, "edited": 0, "removed": 0}
	for _, outcome := range feedback {
		if value, ok := outcome.(string); ok {
			if _, counted := counts[value]; counted {
				counts[value]++
			}
		}
	}
	for outcome, count := range counts {
		item[outcome] = count
	}
	return nil
}
