package hr

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

const (
	issueSupplementName  = "hr.onboarding.issueSupplement"
	supplementFieldsName = "hr.onboarding.supplementFields"
	supplementName       = "hr.onboarding.supplement"
	supplementIssued     = "hr.onboarding.supplementIssued"
	supplemented         = "hr.onboarding.supplemented"
)

func (p Plugin) supplementEntries() []registry.Entry {
	token := c.ConfidentialField(c.Str(64, 64))
	issued := ack()
	issued.Properties["supplementExpiresAt"] = c.Text()
	issued.Required = append(issued.Required, "supplementExpiresAt")
	issue := entry(issueSupplementName, "Replace the one-use onboarding supplement link", "write",
		changeInput(fields{"supplementToken": token}, "supplementToken"), issued, c.Handler{ExecuteTx: p.reissueSupplement}, supplementIssued)
	groupSchema := c.Object(fields{"key": c.Text(), "multiple": c.Bool(), "fields": many(c.Text())}, "key", "fields")
	read := entry(supplementFieldsName, "List missing onboarding form fields", "",
		c.Object(fields{"token": token}, "token"), c.Object(fields{"groups": many(groupSchema)}, "groups"),
		c.Handler{Execute: p.readSupplement})
	read.Definition.Description = "A valid link reveals only the names and layout of unfilled employee fields."
	submit := entry(supplementName, "Complete missing onboarding details", "",
		c.Object(fields{"token": token, "profile": c.ConfidentialField(supplementProfileSchema())}, "token", "profile"),
		c.Object(fields{"submitted": c.Bool()}, "submitted"), c.Handler{ExecuteTx: p.submitSupplement}, supplemented)
	submit.Definition.Description = "An employee without an account may fill missing personal details once with a valid onboarding link."
	for _, e := range []*registry.Entry{&read, &submit} {
		e.Definition.Permission = ""
		e.Definition.Authorization = c.AuthorizationAnonymous
		e.Definition.AllowedOrigins = []c.Origin{c.OriginAnonymous}
		e.Definition.Risk = c.RiskLow
	}
	return []registry.Entry{issue, read, submit}
}

var supplementTokenPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func supplementDigest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// The caller has inserted the new case or locked the authorized draft.
// Keep the browser-generated secret out of receipts, history and events.
func issueSupplement(ctx context.Context, tx pgx.Tx, tenant, id, token string) (string, error) {
	if tenant != identity.InteractiveTenant(ctx) {
		return "", c.Problem("forbidden")
	}
	if !supplementTokenPattern.MatchString(token) {
		return "", c.Invalid("format", "supplementToken", "")
	}
	var expires time.Time
	err := tx.QueryRow(ctx, `UPDATE hr_onboardings SET supplement_token_hash=$3, supplement_expires_at=clock_timestamp()+interval '24 hours'
		WHERE tenant_id=$1 AND id=$2 AND stage='draft' AND supplement_token_hash IS DISTINCT FROM $3
		RETURNING supplement_expires_at`, tenant, id, supplementDigest(token)).Scan(&expires)
	var failure *pgconn.PgError
	if errors.Is(err, pgx.ErrNoRows) || (errors.As(err, &failure) && failure.Code == "23505") {
		return "", c.Problem("conflict")
	}
	if err != nil {
		return "", err
	}
	return expires.UTC().Format(time.RFC3339Nano), nil
}

func revokeSupplement(ctx context.Context, tx pgx.Tx, r record) error {
	_, err := tx.Exec(ctx, `UPDATE hr_onboardings SET supplement_token_hash=NULL, supplement_expires_at=NULL
		WHERE tenant_id=$1 AND id=$2 AND revision=$3 AND supplement_token_hash IS NOT NULL`, r.tenant, r.id, r.revision)
	return err
}

func (p Plugin) reissueSupplement(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.current(ctx, tx, issueSupplementName, in)
	if err != nil {
		return c.Output{}, err
	}
	expiry, err := issueSupplement(ctx, tx, r.tenant, r.id, str(in, "supplementToken"))
	if err != nil {
		return c.Output{}, err
	}
	out, err := r.store(ctx, tx, supplementIssued, nil)
	if err != nil {
		return c.Output{}, err
	}
	out.Data.(object)["supplementExpiresAt"] = expiry
	return out, nil
}

const activeSupplement = `tenant_id=$1 AND supplement_token_hash=$2 AND stage='draft' AND supplement_expires_at>clock_timestamp()`

func supplementProfile(ctx context.Context, db dbgen.DBTX, tenant, digest string, lock bool) (object, error) {
	query := "SELECT profile FROM hr_onboardings WHERE " + activeSupplement
	if lock {
		query += " FOR UPDATE"
	}
	var profile object
	err := db.QueryRow(ctx, query, tenant, digest).Scan(&profile)
	return profile, readError(err)
}

func (p Plugin) readSupplement(ctx context.Context, in c.Input) (c.Output, error) {
	actor, err := identity.Current(ctx)
	if err != nil {
		return c.Output{}, err
	}
	profile, err := supplementProfile(ctx, p.Core.Pool, actor.TenantID, supplementDigest(str(in, "token")), false)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"groups": supplementGroups(profile)}}, nil
}

func (p Plugin) submitSupplement(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	actor, err := identity.Current(ctx)
	if err != nil {
		return c.Output{}, err
	}
	digest := supplementDigest(str(in, "token"))
	profile, err := supplementProfile(ctx, tx, actor.TenantID, digest, true)
	if err != nil {
		return c.Output{}, err
	}
	patch := in["profile"].(object)
	if err = validateSupplement(profile, patch); err != nil {
		return c.Output{}, err
	}
	raw, err := json.Marshal(patch)
	if err != nil {
		return c.Output{}, err
	}
	var id string
	var revision int64
	err = tx.QueryRow(ctx, `UPDATE hr_onboardings SET
		profile=profile||$3::jsonb, revision=revision+1, updated_at=clock_timestamp(),
		supplement_token_hash=NULL, supplement_expires_at=NULL,
		history=history||jsonb_build_object('event',$4::text,'at',clock_timestamp(),'revision',revision+1)
		WHERE `+activeSupplement+` RETURNING id, revision`, actor.TenantID, digest, raw, supplemented).Scan(&id, &revision)
	if err != nil {
		return c.Output{}, readError(err)
	}
	out := changed(id, revision, supplemented)
	out.Data = object{"submitted": true}
	return out, nil
}
