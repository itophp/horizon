package gateway

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

type AIComponent struct {
	ApplicationID, PageID, ComponentID, Kind, SceneID, ConfigurationVersion string
	SubmitCapability, SubmitVersion                                         string
	LabelResult                                                             bool
}

type aiObservationKey struct{}

type aiObservation struct {
	component                        AIComponent
	phase, model, modelConfiguration string
	modelDuration                    time.Duration
	promptTokens, completionTokens   pgtype.Int4
}

// ObserveAIComponent accepts metadata from the executor after it resolves the
// source component. Nothing from the prompt or the model response is retained.
func ObserveAIComponent(ctx context.Context, component AIComponent) {
	observation, ok := ctx.Value(aiObservationKey{}).(*aiObservation)
	if !ok {
		return
	}
	observation.component = component
	observation.phase = "input"
}

func ObserveAIModel(ctx context.Context, model, configuration string) {
	if observation, ok := ctx.Value(aiObservationKey{}).(*aiObservation); ok && observation.component.Kind != "" {
		observation.model = model
		observation.modelConfiguration = configuration
		observation.phase = "model"
	}
}

func ObserveAIModelResult(ctx context.Context, elapsed time.Duration, prompt, completion *int, returned bool) {
	observation, ok := ctx.Value(aiObservationKey{}).(*aiObservation)
	if !ok || observation.component.Kind == "" {
		return
	}
	observation.modelDuration += elapsed
	if returned {
		observation.phase = "output"
	}
	if prompt != nil && completion != nil {
		observation.promptTokens = pgtype.Int4{Int32: int32(*prompt), Valid: true}
		observation.completionTokens = pgtype.Int4{Int32: int32(*completion), Valid: true}
	}
}

func (g *Gateway) persistAIObservation(ctx context.Context, tenant, invocation string, observation *aiObservation, output any, failed bool) {
	component := observation.component
	if component.Kind == "" {
		return
	}
	data, _ := output.(map[string]any)
	outcome, phase := "failed", observation.phase
	fields := []string{}
	if !failed {
		phase, outcome = "complete", "generated"
		if component.Kind == "form" {
			suggestions, _ := data["suggestions"].([]any)
			for _, value := range suggestions {
				item, _ := value.(map[string]any)
				if field, ok := item["field"].(string); ok {
					fields = append(fields, field)
				}
			}
			if len(fields) == 0 {
				outcome = "insufficient"
			}
		} else if rows, ok := data["results"].([]any); ok && component.Kind == "column" {
			// Only identifiers of returned cells can be targets of per-row feedback.
			for _, raw := range rows {
				item := raw.(map[string]any)
				fields = append(fields, "record:"+strconv.FormatInt(int64(item["recordId"].(float64)), 10))
				if item["status"] == "insufficient" || item["label"] == "insufficient" {
					outcome = "insufficient"
				}
			}
		} else if data["label"] == "insufficient" || component.LabelResult && data["value"] == "insufficient" {
			outcome = "insufficient"
		}
	}
	write, cancel := context.WithTimeout(context.WithoutCancel(ctx), 500*time.Millisecond)
	defer cancel()
	err := dbgen.New(g.pool).RuntimeAIObserve(write, dbgen.RuntimeAIObserveParams{
		TenantID: tenant, InvocationID: invocation, ApplicationID: component.ApplicationID,
		PageID: component.PageID, ComponentID: component.ComponentID, ComponentKind: component.Kind,
		SceneID: component.SceneID, ConfigurationVersion: component.ConfigurationVersion,
		Phase: phase, Outcome: outcome, Model: observation.model, ModelConfiguration: observation.modelConfiguration,
		ModelDurationMs: int32(observation.modelDuration.Milliseconds()),
		PromptTokens:    observation.promptTokens, CompletionTokens: observation.completionTokens,
		SubmitCapability: component.SubmitCapability, SubmitVersion: component.SubmitVersion, SuggestedFields: fields,
	})
	if err != nil {
		slog.Warn("Runtime AI observation unavailable", "invocationId", invocation, "error", err)
	}
}

func AIModelConfiguration(provider, profile, protocol, name, endpoint string) string {
	return contracts.Digest(contracts.Input{"provider": provider, "profile": profile, "protocol": protocol, "model": name, "endpoint": endpoint})
}
