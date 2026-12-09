package identity

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/internal/repository/dbgen"
)

const (
	subaccountEntityName    = "iam_subaccount"
	subaccountKeyEntityName = "iam_subaccount_key"
	subaccountPageSize      = 50
)

func subaccountArray(items *contracts.Schema) *contracts.Schema {
	return &contracts.Schema{Type: "array", Items: items}
}

func (s *Service) subaccountEntries() []registry.Entry {
	id := contracts.Str(36, 36)
	text := contracts.Text()
	mode := contracts.Enum("inherit", "selected")
	refs := subaccountArray(contracts.Text())
	password := contracts.Str(1, 128)
	item := contracts.Object(map[string]*contracts.Schema{"id": id, "name": text, "mode": mode, "capabilities": refs,
		"status": text, "createdAt": text, "lastUsedAt": text, "activeKeys": {Type: "integer"}}, "id", "name", "mode", "capabilities", "status", "createdAt", "activeKeys")
	keyItem := contracts.Object(map[string]*contracts.Schema{"id": id, "source": text, "fingerprint": text,
		"createdAt": text, "expiresAt": text, "revokedAt": text, "status": text}, "id", "source", "fingerprint", "createdAt", "status")
	page := func(schema *contracts.Schema) *contracts.Schema {
		return contracts.Object(map[string]*contracts.Schema{"items": subaccountArray(schema), "after": id}, "items")
	}
	read := func(name, title, entity string, input, output *contracts.Schema, fn contracts.Executor) registry.Entry {
		d := readDefinition(name, title, title+" for the current IAM account.", entity, "", output)
		d.Input = input
		d.Tags = []string{"identity", contracts.AuthenticatedActionTag}
		d.AllowedOrigins = []contracts.Origin{contracts.OriginHumanUI}
		return registry.Entry{Definition: d, Handler: contracts.Handler{Execute: fn}}
	}
	write := func(name, title, entity, event string, input, output *contracts.Schema, fn contracts.TxExecutor) registry.Entry {
		d := identityWrite(name, title, title+" for the current IAM account.", entity, "", []string{event}, input, "id", "keyId", "mode", "status")
		d.Tags = append(d.Tags, contracts.AuthenticatedActionTag)
		d.AllowedOrigins = []contracts.Origin{contracts.OriginHumanUI}
		d.Output = output
		return registry.Entry{Definition: d, Handler: contracts.Handler{ExecuteTx: fn}}
	}
	idOutput := contracts.Object(map[string]*contracts.Schema{"id": id}, "id")
	return []registry.Entry{
		read("identity.subaccount.list", "List IAM subaccounts", subaccountEntityName, contracts.Object(map[string]*contracts.Schema{"after": id}), page(item), s.listSubaccounts),
		read("identity.subaccount.eligible", "List eligible API capabilities", subaccountEntityName, contracts.Object(nil),
			contracts.Object(map[string]*contracts.Schema{"items": subaccountArray(contracts.Object(map[string]*contracts.Schema{"ref": text, "title": text}, "ref", "title"))}, "items"), s.eligibleSubaccountCapabilities),
		read("identity.subaccount.key.list", "List subaccount public keys", subaccountKeyEntityName, contracts.Object(map[string]*contracts.Schema{"id": id, "after": id}, "id"), page(keyItem), s.listSubaccountKeys),
		write("identity.subaccount.create", "Create an IAM subaccount", subaccountEntityName, "identity.subaccount.created",
			contracts.Object(map[string]*contracts.Schema{"name": text, "mode": mode, "capabilities": refs}, "name", "mode"), idOutput, s.createSubaccount),
		write("identity.subaccount.update", "Update an IAM subaccount", subaccountEntityName, "identity.subaccount.updated",
			contracts.Object(map[string]*contracts.Schema{"id": id, "name": text, "mode": mode, "capabilities": refs, "password": password}, "id", "name", "mode"), idOutput, s.updateSubaccount),
		write("identity.subaccount.setStatus", "Change IAM subaccount status", subaccountEntityName, "identity.subaccount.statusChanged",
			contracts.Object(map[string]*contracts.Schema{"id": id, "status": contracts.Enum("active", "disabled")}, "id", "status"), idOutput, s.setSubaccountStatus),
		write("identity.subaccount.key.register", "Register a subaccount public key", subaccountKeyEntityName, "identity.subaccount.key.registered",
			contracts.Object(map[string]*contracts.Schema{"id": id, "source": text, "publicKey": text, "expiresAt": text, "neverExpires": contracts.Bool(), "password": password}, "id", "source", "publicKey"), keyItem, s.registerSubaccountKey),
		write("identity.subaccount.key.revoke", "Revoke a subaccount public key", subaccountKeyEntityName, "identity.subaccount.key.revoked",
			contracts.Object(map[string]*contracts.Schema{"id": id, "keyId": id}, "id", "keyId"), idOutput, s.revokeSubaccountKey),
	}
}

func subaccountOwner(ctx context.Context, s *Service) (*Principal, error) {
	p, err := Current(ctx)
	if err != nil || p.TokenHash == "" || p.IdentityBindingID != "" {
		return nil, problem("forbidden")
	}
	return s.PrincipalForSessionInvocation(ctx, p, false)
}

func (s *Service) reauthenticateSubaccount(ctx context.Context, p *Principal, password string) error {
	if password != "" {
		return s.VerifyCurrentPassword(ctx, p, password)
	}
	recent, err := s.repo.q.IAMRecentFederatedSubaccountSession(ctx, dbgen.IAMRecentFederatedSubaccountSessionParams{
		TokenHash: p.TokenHash, TenantID: p.TenantID, AccountID: p.Account.ID,
	})
	if err != nil {
		return safe(err)
	}
	if !recent {
		return invalid("subaccountReauthentication", "password", "")
	}
	return nil
}

func subaccountUUID(raw, field string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if raw == "" && field == "after" {
		return id, nil
	}
	if id.Scan(raw) != nil || !id.Valid {
		return id, invalid("format", field, "UUID")
	}
	return id, nil
}

func (s *Service) selectableSubaccountCapability(p *Principal, ref string) (registry.Entry, bool) {
	name, version, ok := strings.Cut(ref, "@")
	if !ok || version == "" || s.authorizationCatalog == nil {
		return registry.Entry{}, false
	}
	entry, ok := s.authorizationCatalog.Resolve(name, version)
	return entry, ok && SubaccountTarget(entry) && p.MayInvoke(entry.Definition)
}

func (s *Service) eligibleSubaccountCapabilities(ctx context.Context, _ contracts.Input) (contracts.Output, error) {
	p, err := subaccountOwner(ctx, s)
	if err != nil {
		return contracts.Output{}, err
	}
	items := []any{}
	for _, definition := range s.authorizationCatalog.All() {
		if _, ok := s.selectableSubaccountCapability(p, definition.Key()); ok {
			items = append(items, map[string]any{"ref": definition.Key(), "title": definition.Title})
		}
	}
	return contracts.Output{Data: map[string]any{"items": items}}, nil
}

type subaccountInput struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Mode         string   `json:"mode"`
	Capabilities []string `json:"capabilities"`
	Password     string   `json:"password"`
}

func (s *Service) validateSubaccountInput(p *Principal, request *subaccountInput) error {
	request.Name = strings.TrimSpace(request.Name)
	if request.Name == "" {
		return invalid("required", "name", "")
	}
	if request.Mode == "inherit" && len(request.Capabilities) > 0 {
		return invalid("subaccountMode", "capabilities", "inherit")
	}
	request.Capabilities = append([]string{}, request.Capabilities...)
	slices.Sort(request.Capabilities)
	request.Capabilities = slices.Compact(request.Capabilities)
	for _, ref := range request.Capabilities {
		if _, ok := s.selectableSubaccountCapability(p, ref); !ok {
			return invalid("subaccountCapability", "capabilities", ref)
		}
	}
	return nil
}

func (s *Service) createSubaccount(ctx context.Context, tx pgx.Tx, input contracts.Input) (contracts.Output, error) {
	var request subaccountInput
	if err := contracts.Bind(input, &request); err != nil {
		return contracts.Output{}, err
	}
	q := dbgen.New(tx)
	p, err := subaccountOwner(ctx, s.WithReadQueries(q))
	if err != nil {
		return contracts.Output{}, err
	}
	if err = s.validateSubaccountInput(p, &request); err != nil {
		return contracts.Output{}, err
	}
	row, err := q.IAMCreateSubaccount(ctx, dbgen.IAMCreateSubaccountParams{TenantID: p.TenantID, AccountID: p.Account.ID,
		Name: request.Name, Mode: request.Mode, Capabilities: request.Capabilities})
	if err != nil {
		return contracts.Output{}, safe(err)
	}
	return subaccountChange(ctx, q, p, "identity.subaccount.created", subaccountEntityName, row.ID.String(), row.ID.String(), map[string]any{"id": row.ID.String()})
}

func (s *Service) updateSubaccount(ctx context.Context, tx pgx.Tx, input contracts.Input) (contracts.Output, error) {
	var request subaccountInput
	if err := contracts.Bind(input, &request); err != nil {
		return contracts.Output{}, err
	}
	q := dbgen.New(tx)
	id, p, row, err := s.lockOwnedSubaccount(ctx, q, request.ID)
	if err != nil {
		return contracts.Output{}, err
	}
	if err = s.validateSubaccountInput(p, &request); err != nil {
		return contracts.Output{}, err
	}
	expands := request.Mode == "inherit" && row.Mode != "inherit" || row.Mode == "selected" && slices.ContainsFunc(request.Capabilities, func(ref string) bool {
		return !slices.Contains(row.Capabilities, ref)
	})
	if expands {
		if err = s.reauthenticateSubaccount(ctx, p, request.Password); err != nil {
			return contracts.Output{}, err
		}
	}
	if _, err = q.IAMUpdateSubaccount(ctx, dbgen.IAMUpdateSubaccountParams{TenantID: p.TenantID, AccountID: p.Account.ID, ID: id,
		Name: request.Name, Mode: request.Mode, Capabilities: request.Capabilities}); err != nil {
		return contracts.Output{}, safe(err)
	}
	return subaccountChange(ctx, q, p, "identity.subaccount.updated", subaccountEntityName, request.ID, request.ID, map[string]any{"id": request.ID})
}

func (s *Service) lockOwnedSubaccount(ctx context.Context, q *dbgen.Queries, rawID string) (pgtype.UUID, *Principal, dbgen.IAMLockSubaccountRow, error) {
	id, err := subaccountUUID(rawID, "id")
	if err != nil {
		return id, nil, dbgen.IAMLockSubaccountRow{}, err
	}
	p, err := subaccountOwner(ctx, s.WithReadQueries(q))
	if err != nil {
		return id, nil, dbgen.IAMLockSubaccountRow{}, err
	}
	row, err := q.IAMLockSubaccount(ctx, dbgen.IAMLockSubaccountParams{TenantID: p.TenantID, AccountID: p.Account.ID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return id, nil, row, problem("not_found")
	}
	if err != nil {
		return id, nil, row, safe(err)
	}
	return id, p, row, nil
}

func (s *Service) setSubaccountStatus(ctx context.Context, tx pgx.Tx, input contracts.Input) (contracts.Output, error) {
	rawID, _ := input["id"].(string)
	status, _ := input["status"].(string)
	q := dbgen.New(tx)
	id, p, row, err := s.lockOwnedSubaccount(ctx, q, rawID)
	if err != nil {
		return contracts.Output{}, err
	}
	data := map[string]any{"id": id.String()}
	if row.Status == status {
		return contracts.Output{Data: data}, nil
	}
	if _, err = q.IAMSetSubaccountStatus(ctx, dbgen.IAMSetSubaccountStatusParams{TenantID: p.TenantID, AccountID: p.Account.ID, ID: id, Status: status}); err != nil {
		return contracts.Output{}, safe(err)
	}
	return subaccountChange(ctx, q, p, "identity.subaccount.statusChanged", subaccountEntityName, id.String(), id.String(), data)
}

func parseSubaccountPublicKey(value string) (ed25519.PublicKey, error) {
	block, rest := pem.Decode([]byte(strings.TrimSpace(value)))
	if block == nil || block.Type != "PUBLIC KEY" || len(block.Headers) != 0 || len(strings.TrimSpace(string(rest))) != 0 ||
		!strings.HasPrefix(strings.TrimSpace(value), "-----BEGIN PUBLIC KEY-----") {
		return nil, invalid("subaccountPublicKey", "publicKey", "Ed25519 public PEM")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	public, ok := key.(ed25519.PublicKey)
	if err != nil || !ok {
		return nil, invalid("subaccountPublicKey", "publicKey", "Ed25519 public PEM")
	}
	return public, nil
}

func subaccountKeyExpiry(raw string, never bool) (pgtype.Timestamptz, error) {
	if never {
		if raw != "" {
			return pgtype.Timestamptz{}, invalid("subaccountExpiry", "expiresAt", "")
		}
		return pgtype.Timestamptz{}, nil
	}
	now := time.Now()
	expiry := now.AddDate(0, 0, 30)
	if raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil || !parsed.After(now) {
			return pgtype.Timestamptz{}, invalid("subaccountExpiry", "expiresAt", "future RFC3339 timestamp")
		}
		expiry = parsed
	}
	return pgtype.Timestamptz{Time: expiry.UTC(), Valid: true}, nil
}

func (s *Service) registerSubaccountKey(ctx context.Context, tx pgx.Tx, input contracts.Input) (contracts.Output, error) {
	var request struct {
		ID           string `json:"id"`
		Source       string `json:"source"`
		PublicKey    string `json:"publicKey"`
		ExpiresAt    string `json:"expiresAt"`
		NeverExpires bool   `json:"neverExpires"`
		Password     string `json:"password"`
	}
	if err := contracts.Bind(input, &request); err != nil {
		return contracts.Output{}, err
	}
	source := strings.TrimSpace(request.Source)
	if source == "" {
		return contracts.Output{}, invalid("required", "source", "")
	}
	public, err := parseSubaccountPublicKey(request.PublicKey)
	if err != nil {
		return contracts.Output{}, err
	}
	expiry, err := subaccountKeyExpiry(request.ExpiresAt, request.NeverExpires)
	if err != nil {
		return contracts.Output{}, err
	}
	q := dbgen.New(tx)
	id, p, _, err := s.lockOwnedSubaccount(ctx, q, request.ID)
	if err != nil {
		return contracts.Output{}, err
	}
	if err = s.reauthenticateSubaccount(ctx, p, request.Password); err != nil {
		return contracts.Output{}, err
	}
	digest := sha256.Sum256(public)
	fingerprint := "SHA256:" + base64.RawStdEncoding.EncodeToString(digest[:])
	row, err := q.IAMRegisterSubaccountKey(ctx, dbgen.IAMRegisterSubaccountKeyParams{TenantID: p.TenantID, AccountID: p.Account.ID,
		SubaccountID: id, Source: source, PublicKey: public, Fingerprint: fingerprint, ExpiresAt: expiry})
	if err != nil {
		return contracts.Output{}, safe(err)
	}
	data := subaccountKeyData(row.ID, row.Source, row.Fingerprint, row.CreatedAt, row.ExpiresAt, pgtype.Timestamptz{}, "active")
	return subaccountChange(ctx, q, p, "identity.subaccount.key.registered", subaccountKeyEntityName, row.ID.String(), id.String(), data)
}

func (s *Service) revokeSubaccountKey(ctx context.Context, tx pgx.Tx, input contracts.Input) (contracts.Output, error) {
	rawID, _ := input["id"].(string)
	rawKey, _ := input["keyId"].(string)
	keyID, err := subaccountUUID(rawKey, "keyId")
	if err != nil {
		return contracts.Output{}, err
	}
	q := dbgen.New(tx)
	id, p, _, err := s.lockOwnedSubaccount(ctx, q, rawID)
	if err != nil {
		return contracts.Output{}, err
	}
	count, err := q.IAMRevokeSubaccountKey(ctx, dbgen.IAMRevokeSubaccountKeyParams{TenantID: p.TenantID, AccountID: p.Account.ID, SubaccountID: id, KeyID: keyID})
	if err != nil {
		return contracts.Output{}, safe(err)
	}
	if count == 0 {
		return contracts.Output{}, problem("not_found")
	}
	return subaccountChange(ctx, q, p, "identity.subaccount.key.revoked", subaccountKeyEntityName, keyID.String(), id.String(), map[string]any{"id": keyID.String()})
}

func subaccountChange(ctx context.Context, q *dbgen.Queries, p *Principal, event, entity, id, subaccountID string, data map[string]any) (contracts.Output, error) {
	var authority []byte
	if entity == subaccountKeyEntityName {
		authority, _ = json.Marshal(map[string]string{"keyId": id, "origin": "human-ui"})
	}
	if err := q.SecurityAuditAppend(ctx, dbgen.SecurityAuditAppendParams{TenantID: p.TenantID, AccountID: p.Account.ID,
		Action: event, Outcome: "allowed", CorrelationID: audit.Correlation(ctx), ResourceType: subaccountEntityName, ResourceID: subaccountID, Authority: authority}); err != nil {
		return contracts.Output{}, safe(err)
	}
	return contracts.Output{Data: data, Events: []contracts.Event{{Type: event, AggregateType: entity, AggregateID: id,
		Payload: map[string]any{"accountId": p.Account.ID, "subaccountId": subaccountID}}}}, nil
}
