package harness

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/ai/attachment"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"horizon/internal/repository/dbgen"
)

// This key is outside the workflow and embedded page-tool namespaces.
const runAttachmentKey = "workbench:attachment"

func (s *Store) startWithAttachment(ctx context.Context, run Run, core *governance.Core, upload attachment.Upload) (*Run, error) {
	raw, err := json.Marshal(upload)
	if err != nil {
		return nil, err
	}
	var saved *Run
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		created, err := createRun(ctx, q, run)
		if err != nil {
			return err
		}
		sealed, err := core.Seal(run.TenantID, strconv.FormatInt(created.ID, 10), runAttachmentKey, string(raw))
		if err != nil {
			return err
		}
		if err = q.OrchPutCheckpoint(ctx, dbgen.OrchPutCheckpointParams{
			TenantID: run.TenantID, AccountID: run.AccountID, ID: created.ID, CheckpointKey: runAttachmentKey, Payload: sealed,
		}); err != nil {
			return err
		}
		created.HasAttachment = true
		saved = created
		return nil
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
}

// RunAttachment returns source material only to the identity that sent it.
func (s *Service) RunAttachment(ctx context.Context, runID int64) (*attachment.Upload, error) {
	p, err := s.authorize(ctx)
	if err != nil {
		return nil, err
	}
	if !s.runs.Available() {
		return nil, contracts.Problem("unavailable")
	}
	sealed, err := dbgen.New(s.runs.pool).AIGetRunAttachment(ctx, dbgen.AIGetRunAttachmentParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, DepartmentID: p.Account.DepartmentID,
		IdentityBindingID: p.IdentityBindingID, RunID: runID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, contracts.Problem("not_found")
	}
	if err != nil {
		return nil, err
	}
	raw, err := s.Core.Unseal(p.TenantID, strconv.FormatInt(runID, 10), runAttachmentKey, sealed)
	if err != nil {
		return nil, err
	}
	var upload attachment.Upload
	if err = json.Unmarshal([]byte(raw), &upload); err != nil {
		return nil, err
	}
	return &upload, nil
}
