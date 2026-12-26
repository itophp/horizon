package identity

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// TaskCompletion is installed by the workbench at startup. A linked IAM
// decision and its proof must either both commit or both roll back.
type TaskCompletion func(context.Context, pgx.Tx, string, int64, string, string) error

func (s *Service) SetTaskCompletion(f TaskCompletion) { s.taskCompletion = f }

func allowTaskHandoff(d *contracts.Definition) {
	d.Input.Properties["handoffRef"] = contracts.Str(36, 36)
	d.Input.Properties["handoffRevision"] = contracts.Int(1, 1<<53-1)
}

func (s *Service) completeTask(ctx context.Context, tx pgx.Tx, input contracts.Input, capability, resource string) error {
	if input["handoffRef"] == nil && input["handoffRevision"] == nil {
		return nil
	}
	var proof struct {
		HandoffRef      string
		HandoffRevision int64
	}
	if err := contracts.Bind(input, &proof); err != nil {
		return err
	}
	if proof.HandoffRef == "" || proof.HandoffRevision == 0 {
		return contracts.Invalid("required", "handoffRef", "handoffRef and handoffRevision")
	}
	if s.taskCompletion == nil {
		return contracts.Problem("unavailable")
	}
	return s.taskCompletion(ctx, tx, proof.HandoffRef, proof.HandoffRevision, capability, resource)
}

// TaskTarget verifies a specific, currently visible IAM resource. This is a
// precondition only. The existing IAM actions still perform the full decision.
func (s *Service) TaskTarget(ctx context.Context, tx pgx.Tx, deviceID string, reviewID int64) (string, string, error) {
	p, err := Current(ctx)
	if err != nil {
		return "", "", err
	}
	loginID, subject, err := sessionLoginSubject(p)
	if err != nil {
		return "", "", err
	}
	q := dbgen.New(tx)
	if deviceID != "" {
		rows, err := q.IAMListDeviceSessions(ctx, dbgen.IAMListDeviceSessionsParams{LoginAccountID: loginID, CurrentToken: p.TokenHash})
		if err != nil {
			return "", "", safe(err)
		}
		for _, r := range rows {
			if r.PublicID.String() == deviceID && r.TenantID == p.TenantID && !r.CurrentDevice {
				return "identity.session.revoke", identityVersion, nil
			}
		}
		return "", "", contracts.Problem("not_found")
	}
	if _, err = s.workspaceIAMAdmin(ctx, q); err != nil {
		return "", "", err
	}
	if !p.Can("identity.review.list") || !p.Can("identity.review.decide") {
		return "", "", contracts.Problem("forbidden")
	}
	_, err = q.IAMReviewLock(ctx, dbgen.IAMReviewLockParams{TenantID: p.TenantID, ID: reviewID, ReviewerPrincipal: subject})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", contracts.Problem("not_found")
	}
	if err != nil {
		return "", "", safe(err)
	}
	return "identity.review.decide", identityVersion, nil
}
