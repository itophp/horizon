package configuration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// TriggerPolicy is the entire enabled policy selected by the publisher.
type TriggerPolicy struct {
	ID          string
	Version     int
	TenantID    string
	EventType   string
	Agent       string
	Mode        string
	Instruction string
	MaxDepth    int
}

func triggerDigest[T TriggerPolicy | Agent](value T) string {
	// Both closed structures consist exclusively of JSON scalar fields and slices.
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func (p TriggerPolicy) Digest() string { return triggerDigest(p) }

// PublishedPolicy never reselects a higher version or changes tenant precedence.
func PublishedPolicy(ctx context.Context, q *dbgen.Queries, tenant, source, id string, version int32, eventType, digest string) (TriggerPolicy, error) {
	if source != "*" && source != tenant {
		return TriggerPolicy{}, contracts.Problem("forbidden")
	}
	row, err := q.AITriggerPolicyAtVersion(ctx, dbgen.AITriggerPolicyAtVersionParams{TenantID: source, PolicyID: id, Version: version})
	if errors.Is(err, pgx.ErrNoRows) {
		return TriggerPolicy{}, contracts.Problem("not_found")
	}
	if err != nil {
		return TriggerPolicy{}, err
	}
	policy := TriggerPolicy{ID: id, TenantID: source, Version: int(version), EventType: row.EventType, Agent: row.Agent, Mode: row.Mode, Instruction: row.Instruction, MaxDepth: int(row.MaxDepth)}
	if policy.EventType != eventType || policy.Digest() != digest {
		return TriggerPolicy{}, contracts.Problem("conflict")
	}
	return policy, nil
}

// EventAgentPin distinguishes an explicitly unbound slot from a first claim.
type EventAgentPin struct{ Mode, Ref, Digest string }

func PinAgent(agent Agent, bound bool) EventAgentPin {
	if !bound {
		return EventAgentPin{Mode: "native"}
	}
	return EventAgentPin{Mode: "managed", Ref: agent.Ref(), Digest: triggerDigest(agent)}
}

func CurrentEventAgent(ctx context.Context, q *dbgen.Queries, tenant, policyID string) (EventAgentPin, error) {
	agent, bound, err := ResolveAgentTx(ctx, q, tenant, "event:"+policyID, "")
	if err != nil {
		return EventAgentPin{}, err
	}
	return PinAgent(agent, bound), nil
}
