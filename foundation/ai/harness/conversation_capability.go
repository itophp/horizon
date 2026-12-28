package harness

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/internal/repository/dbgen"
)

const conversationDeleted = "ai.conversation.deleted"

func Entries() []registry.Entry {
	return []registry.Entry{{
		Definition: contracts.Definition{
			Name: "ai.conversation.delete", Version: "1.0.0", Title: "Delete an archived conversation",
			Description: "Remove a settled archived conversation from its owner's AI workbench.",
			Domain:      "ai", Entity: "ai_conversation", Layer: contracts.LayerAtomic, Authorization: contracts.AuthorizationAuthenticated,
			Risk: contracts.RiskHigh, Approval: contracts.ApprovalConfirm, Effect: contracts.EffectIrreversible,
			Executor:    "go:ai.conversation.delete",
			Idempotency: contracts.Idempotency{Required: true, Scope: "tenant+account+key"},
			Input: contracts.Object(map[string]*contracts.Schema{
				"sessionId": contracts.Str(1, maxSessionRunes),
			}, "sessionId"),
			Output:        contracts.Object(nil),
			SuccessEvents: []string{conversationDeleted},
		},
		Handler: contracts.Handler{ExecuteTx: deleteConversation},
	}}
}

func deleteConversation(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	// A private workbench operation uses the same assistant access as archive and restore.
	p, err := workbenchPrincipal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	var payload struct {
		SessionID string `json:"sessionId"`
	}
	if err := contracts.Bind(in, &payload); err != nil {
		return contracts.Output{}, err
	}
	sessionID := strings.TrimSpace(payload.SessionID)
	if sessionID == "" {
		return contracts.Output{}, contracts.Invalid("required", "sessionId", "")
	}
	q := dbgen.New(tx)
	id, err := q.AILockConversationForDeletion(ctx, dbgen.AILockConversationForDeletionParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, SessionID: sessionID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	if err != nil {
		return contracts.Output{}, err
	}
	// Read run state in a fresh statement after acquiring the conversation lock.
	if _, err = ownedConversation(ctx, q, p, sessionID); err != nil {
		return contracts.Output{}, err
	}
	rows, err := q.AIDeleteConversation(ctx, dbgen.AIDeleteConversationParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, ID: id,
	})
	if err != nil {
		return contracts.Output{}, err
	}
	if rows == 0 {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	return contracts.Output{Data: map[string]any{}, Events: []contracts.Event{{
		Type: conversationDeleted, AggregateType: "ai_conversation", AggregateID: strconv.FormatInt(id, 10),
	}}}, nil
}
