package outbound

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

type Service struct {
	*governance.Core
	connect func(context.Context, string, string, string, string) (*remoteSession, error)
}

func New(core *governance.Core) *Service { return &Service{Core: core, connect: connect} }

type request struct {
	ID         int64
	Generation int32
	Revision   int32
	Name       string
	Scope      string
	Endpoint   string
	Transport  string
	Protocol   string
	TemplateID int64
	AccountID  int64
	Secret     string
	Digest     string
	Tools      []toolApproval
}

type toolApproval struct {
	Name     string
	Approved bool
}

func parse(in contracts.Input) (request, error) {
	var r request
	if err := contracts.Bind(in, &r); err != nil {
		return r, err
	}
	return r, nil
}

func actor(ctx context.Context) (*identity.Principal, error) {
	p, err := identity.Current(ctx)
	if err != nil || p.Account.ID <= 0 || p.MachineCredentialID() != "" {
		return nil, contracts.Problem("forbidden")
	}
	return p, nil
}

func tenant(p *identity.Principal) pgtype.Text { return pgtype.Text{String: p.TenantID, Valid: true} }
func revision(n int32) pgtype.Int4             { return pgtype.Int4{Int32: n, Valid: true} }

func (s *Service) platform(p *identity.Principal, action string) bool {
	return p.CanPermanent(action) && s.Identity.IsPlatformOperator(p)
}

func (s *Service) managed(ctx context.Context, q *dbgen.Queries, p *identity.Principal, action string, r request) (dbgen.McpConnection, error) {
	if !p.CanPermanent(action) {
		return dbgen.McpConnection{}, contracts.Problem("forbidden")
	}
	c, err := q.MCPOutboundManage(ctx, dbgen.MCPOutboundManageParams{
		ID: r.ID, TenantID: tenant(p), AccountID: governance.Int(p.Account.ID),
		Manage: p.HasTenantWideGrant(action), Platform: s.platform(p, action),
	})
	if err != nil {
		return c, databaseError(err)
	}
	if r.Generation != c.Generation {
		return c, contracts.Problem("conflict")
	}
	return c, nil
}

func databaseError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Problem("not_found")
	}
	return err
}

func changed(count int64, err error) error {
	if err != nil {
		return err
	}
	if count != 1 {
		return contracts.Problem("conflict")
	}
	return nil
}

func outcome(action string, id int64) contracts.Output {
	return contracts.Output{Data: contracts.Input{"id": id}, Events: []contracts.Event{
		{Type: action + ".completed", AggregateType: entity, AggregateID: strconv.FormatInt(id, 10), Payload: map[string]any{"id": id}},
	}}
}

func (s *Service) list(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := actor(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	if !p.CanPermanent(listName) {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	var filter struct{ AfterID int64 }
	if err := contracts.Bind(in, &filter); err != nil {
		return contracts.Output{}, err
	}
	rows, err := s.Q.MCPOutboundList(ctx, dbgen.MCPOutboundListParams{TenantID: tenant(p), AccountID: governance.Int(p.Account.ID),
		Manage: p.HasTenantWideGrant(listName), Platform: s.platform(p, listName), AfterID: filter.AfterID})
	if err != nil {
		return contracts.Output{}, err
	}
	items := make([]contracts.Input, 0, min(len(rows), 50))
	next := int64(0)
	for i, row := range rows {
		if i == 50 {
			next = rows[49].ID
			break
		}
		var tools []remoteTool
		var approved []remoteTool
		if err := json.Unmarshal(row.Manifest, &tools); err != nil {
			return contracts.Output{}, err
		}
		if err := json.Unmarshal(row.Approved, &approved); err != nil {
			return contracts.Output{}, err
		}
		publicTools := make([]contracts.Input, 0, len(tools))
		for _, t := range tools {
			publicTools = append(publicTools, contracts.Input{"name": t.Name, "description": t.Description, "digest": t.digest(), "schema": string(t.Schema), "readOnlyHint": t.ReadOnlyHint != nil && *t.ReadOnlyHint,
				"approved": slices.ContainsFunc(approved, func(a remoteTool) bool { return a.Name == t.Name && a.digest() == t.digest() })})
		}
		item := contracts.Input{"id": row.ID, "name": row.Name, "scope": row.Scope, "generation": row.Generation, "revision": row.DraftRevision,
			"publishedRevision": row.PublishedRevision.Int32, "enabled": row.Enabled, "endpoint": row.Endpoint, "transport": row.Transport,
			"protocol": row.ProtocolPolicy, "version": row.ProtocolVersion, "session": row.SessionMode, "digest": row.ProbeDigest,
			"hasCredential": row.HasCredential, "templateId": row.TemplateID.Int64, "tools": publicTools,
			"editable": row.Scope != "template" || s.platform(p, listName)}
		items = append(items, item)
	}
	return contracts.Output{Data: contracts.Input{"items": items, "nextAfterId": next}}, nil
}

func (s *Service) accountOptions(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := actor(ctx)
	if err != nil || !p.CanPermanent(accountOptionsName) || !(p.HasTenantWideGrant(grantName) || p.HasTenantWideGrant(revokeName)) {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	var filter struct{ Keyword string }
	if err := contracts.Bind(in, &filter); err != nil {
		return contracts.Output{}, err
	}
	keyword := strings.TrimSpace(filter.Keyword)
	if keyword == "" {
		return contracts.Output{}, contracts.Invalid("required", "keyword", "")
	}
	rows, err := s.Q.AccountSearch(ctx, dbgen.AccountSearchParams{TenantID: p.TenantID, Keyword: pgtype.Text{String: keyword, Valid: true}, MaxRows: 20})
	if err != nil {
		return contracts.Output{}, err
	}
	items := make([]contracts.Input, 0, len(rows))
	for _, row := range rows {
		items = append(items, contracts.Input{"id": row.ID, "name": row.Name, "email": row.Email})
	}
	return contracts.Output{Data: contracts.Input{"items": items}}, nil
}

func (s *Service) create(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := actor(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	r, err := parse(in)
	if err != nil {
		return contracts.Output{}, err
	}
	if !p.CanPermanent(createName) {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	q := dbgen.New(tx)
	params := dbgen.MCPOutboundCreateParams{TenantID: tenant(p), Scope: r.Scope, Name: strings.TrimSpace(r.Name)}
	draft := dbgen.MCPOutboundDraftParams{Revision: 1, Endpoint: r.Endpoint, Transport: r.Transport, ProtocolPolicy: r.Protocol}
	switch r.Scope {
	case "personal":
		params.OwnerID = governance.Int(p.Account.ID)
	case "organization", "global":
		if !p.HasTenantWideGrant(createName) {
			return contracts.Output{}, contracts.Problem("forbidden")
		}
		if r.Scope == "global" {
			if err := useTemplate(ctx, q, r.TemplateID, &draft); err != nil {
				return contracts.Output{}, err
			}
			params.TemplateID = governance.Int(r.TemplateID)
		}
	case "template":
		if !s.platform(p, createName) {
			return contracts.Output{}, contracts.Problem("forbidden")
		}
		params.TenantID = pgtype.Text{}
	default:
		return contracts.Output{}, contracts.Invalid("mcpScope", "scope", "")
	}
	if params.Name == "" {
		return contracts.Output{}, contracts.Invalid("required", "name", "")
	}
	if err := validateDraft(draft); err != nil {
		return contracts.Output{}, err
	}
	id, err := q.MCPOutboundCreate(ctx, params)
	if err != nil {
		return contracts.Output{}, err
	}
	draft.ConnectionID = id
	if err := q.MCPOutboundDraft(ctx, draft); err != nil {
		return contracts.Output{}, err
	}
	return outcome(createName, id), nil
}

func useTemplate(ctx context.Context, q *dbgen.Queries, id int64, draft *dbgen.MCPOutboundDraftParams) error {
	t, err := q.MCPOutboundTemplate(ctx, id)
	if err != nil {
		return databaseError(err)
	}
	source, err := q.MCPOutboundRevision(ctx, dbgen.MCPOutboundRevisionParams{ConnectionID: t.ID, Revision: t.PublishedRevision.Int32})
	if err != nil {
		return databaseError(err)
	}
	draft.TemplateRevision = t.PublishedRevision
	draft.Endpoint, draft.Transport, draft.ProtocolPolicy = source.Endpoint, source.Transport, source.ProtocolPolicy
	return nil
}

func validateDraft(d dbgen.MCPOutboundDraftParams) error {
	if _, err := endpointURL(d.Endpoint); err != nil {
		return err
	}
	if d.Transport != "sse" && d.Transport != "streamable_http" || d.ProtocolPolicy != "auto" && d.ProtocolPolicy != "legacy" && d.ProtocolPolicy != "modern" || d.Transport == "sse" && d.ProtocolPolicy == "modern" {
		return contracts.Invalid("mcpProtocol", "", "")
	}
	return nil
}

type change func(context.Context, *dbgen.Queries, *identity.Principal, dbgen.McpConnection, request) error

func (s *Service) mutate(action string, apply change) contracts.TxExecutor {
	return func(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
		p, err := actor(ctx)
		if err != nil {
			return contracts.Output{}, err
		}
		r, err := parse(in)
		if err != nil {
			return contracts.Output{}, err
		}
		q := dbgen.New(tx)
		c, err := s.managed(ctx, q, p, action, r)
		if err != nil {
			return contracts.Output{}, err
		}
		if err := apply(ctx, q, p, c, r); err != nil {
			return contracts.Output{}, err
		}
		return outcome(action, c.ID), nil
	}
}

func update(ctx context.Context, q *dbgen.Queries, _ *identity.Principal, c dbgen.McpConnection, r request) error {
	d := dbgen.MCPOutboundDraftParams{ConnectionID: c.ID, Revision: c.DraftRevision + 1, Endpoint: r.Endpoint, Transport: r.Transport, ProtocolPolicy: r.Protocol}
	if c.TemplateID.Valid {
		if err := useTemplate(ctx, q, c.TemplateID.Int64, &d); err != nil {
			return err
		}
	}
	if err := validateDraft(d); err != nil {
		return err
	}
	return saveDraft(ctx, q, c, d)
}

func saveDraft(ctx context.Context, q *dbgen.Queries, c dbgen.McpConnection, d dbgen.MCPOutboundDraftParams) error {
	if err := changed(q.MCPOutboundAdvance(ctx, dbgen.MCPOutboundAdvanceParams{ID: c.ID, ExpectedGeneration: c.Generation, DraftRevision: d.Revision})); err != nil {
		return err
	}
	return q.MCPOutboundDraft(ctx, d)
}

func (s *Service) credential(ctx context.Context, q *dbgen.Queries, _ *identity.Principal, c dbgen.McpConnection, r request) error {
	var cipher, endpoint string
	if r.Secret != "" {
		if strings.ContainsAny(r.Secret, "\r\n\x00") || strings.TrimSpace(r.Secret) != r.Secret {
			return contracts.Invalid("secretWhitespace", "secret", "")
		}
		d, err := q.MCPOutboundRevision(ctx, dbgen.MCPOutboundRevisionParams{ConnectionID: c.ID, Revision: c.DraftRevision})
		if err != nil {
			return databaseError(err)
		}
		endpoint = d.Endpoint
		cipher, err = s.Seal(c.TenantID.String, credentialScope(c.ID), credentialKey(c.CredentialVersion+1, endpoint), r.Secret)
		if err != nil {
			return err
		}
	}
	// Revoke or rotate immediately. Disable until the new credential has passed a probe and release.
	if c.Enabled && c.Scope != "template" {
		if err := changed(q.MCPOutboundDisable(ctx, dbgen.MCPOutboundDisableParams{ID: c.ID, ExpectedGeneration: c.Generation})); err != nil {
			return err
		}
		c.Generation++
	}
	if err := changed(q.MCPOutboundCredential(ctx, dbgen.MCPOutboundCredentialParams{ID: c.ID, ExpectedGeneration: c.Generation, Credential: cipher, CredentialOrigin: endpoint})); err != nil {
		return err
	}
	d, err := q.MCPOutboundRevision(ctx, dbgen.MCPOutboundRevisionParams{ConnectionID: c.ID, Revision: c.DraftRevision})
	if err != nil || !d.Released {
		return err
	}
	// A new review is needed because the remote tool catalog can depend on the credential.
	c.Generation++
	return saveDraft(ctx, q, c, dbgen.MCPOutboundDraftParams{
		ConnectionID: c.ID, Revision: c.DraftRevision + 1, Endpoint: d.Endpoint,
		Transport: d.Transport, ProtocolPolicy: d.ProtocolPolicy, TemplateRevision: d.TemplateRevision,
	})
}

func credentialScope(id int64) string { return "mcp_connection:" + strconv.FormatInt(id, 10) }

func credentialKey(version int32, endpoint string) string {
	return strconv.FormatInt(int64(version), 10) + ":" + endpoint
}

func (s *Service) token(tenantID string, id int64, version int32, cipher, bound, endpoint string) (string, error) {
	if cipher == "" {
		return "", nil
	}
	if bound != endpoint {
		return "", contracts.Problem("forbidden")
	}
	return s.Unseal(tenantID, credentialScope(id), credentialKey(version, endpoint), cipher)
}

func (s *Service) probe(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := actor(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	r, err := parse(in)
	if err != nil {
		return contracts.Output{}, err
	}
	c, err := s.managed(ctx, s.Q, p, probeName, r)
	if err != nil {
		return contracts.Output{}, err
	}
	d, err := s.Q.MCPOutboundRevision(ctx, dbgen.MCPOutboundRevisionParams{ConnectionID: c.ID, Revision: c.DraftRevision})
	if err != nil {
		return contracts.Output{}, databaseError(err)
	}
	if d.Released {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	token, err := s.token(c.TenantID.String, c.ID, c.CredentialVersion, c.Credential, c.CredentialOrigin, d.Endpoint)
	if err != nil {
		return contracts.Output{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	session, err := s.connect(ctx, d.Endpoint, d.Transport, d.ProtocolPolicy, token)
	if err != nil {
		return contracts.Output{}, err
	}
	defer session.Close()
	tools, err := listTools(ctx, session.client)
	if err != nil {
		return contracts.Output{}, err
	}
	data, err := json.Marshal(tools)
	if err != nil {
		return contracts.Output{}, err
	}
	digest := contracts.Digest(contracts.Input{"tools": json.RawMessage(data), "version": session.version, "session": session.mode})
	err = changed(s.Q.MCPOutboundSaveProbe(ctx, dbgen.MCPOutboundSaveProbeParams{ID: c.ID, Generation: c.Generation, CredentialVersion: c.CredentialVersion,
		ProtocolVersion: session.version, SessionMode: session.mode, Manifest: data, ProbeDigest: digest}))
	return outcome(probeName, c.ID), err
}

func publish(ctx context.Context, q *dbgen.Queries, _ *identity.Principal, c dbgen.McpConnection, r request) error {
	d, err := q.MCPOutboundRevision(ctx, dbgen.MCPOutboundRevisionParams{ConnectionID: c.ID, Revision: c.DraftRevision})
	if err != nil {
		return databaseError(err)
	}
	if d.Released || r.Digest != d.ProbeDigest || d.ProbeDigest == "" || d.ProbeCredentialVersion != c.CredentialVersion {
		return contracts.Problem("conflict")
	}
	approved, err := selectTools(d.Manifest, r.Tools)
	if err != nil {
		return err
	}
	if c.TemplateID.Valid {
		if err := checkTemplate(ctx, q, c, d, approved); err != nil {
			return err
		}
	}
	data, err := json.Marshal(approved)
	if err != nil {
		return err
	}
	if err := changed(q.MCPOutboundRelease(ctx, dbgen.MCPOutboundReleaseParams{ConnectionID: c.ID, Revision: d.Revision,
		Approved: data, ProbeDigest: r.Digest, CredentialVersion: c.CredentialVersion})); err != nil {
		return err
	}
	return activate(ctx, q, c, d.Revision)
}

func selectTools(manifest []byte, choices []toolApproval) ([]remoteTool, error) {
	var tools []remoteTool
	if err := json.Unmarshal(manifest, &tools); err != nil {
		return nil, err
	}
	out := make([]remoteTool, 0, len(choices))
	chosen := map[string]bool{}
	for _, choice := range choices {
		if !choice.Approved {
			continue
		}
		name := choice.Name
		i := slices.IndexFunc(tools, func(t remoteTool) bool { return t.Name == name && t.reviewable() })
		if i < 0 || chosen[name] {
			return nil, contracts.Invalid("mcpToolSelection", "tools", "")
		}
		out = append(out, tools[i])
		chosen[name] = true
	}
	return out, nil
}

func checkTemplate(ctx context.Context, q *dbgen.Queries, c dbgen.McpConnection, d dbgen.McpConnectionRevision, approved []remoteTool) error {
	if _, err := q.MCPOutboundTemplate(ctx, c.TemplateID.Int64); err != nil {
		return databaseError(err)
	}
	ref, err := q.MCPOutboundRevision(ctx, dbgen.MCPOutboundRevisionParams{ConnectionID: c.TemplateID.Int64, Revision: d.TemplateRevision.Int32})
	if err != nil {
		return databaseError(err)
	}
	var allowed []remoteTool
	if err := json.Unmarshal(ref.Approved, &allowed); err != nil {
		return err
	}
	for _, tool := range approved {
		if !slices.ContainsFunc(allowed, func(t remoteTool) bool { return t.digest() == tool.digest() }) {
			return contracts.Problem("forbidden")
		}
	}
	return nil
}

func activate(ctx context.Context, q *dbgen.Queries, c dbgen.McpConnection, rev int32) error {
	return changed(q.MCPOutboundActivate(ctx, dbgen.MCPOutboundActivateParams{ID: c.ID, ExpectedGeneration: c.Generation, PublishedRevision: revision(rev)}))
}

func rollback(ctx context.Context, q *dbgen.Queries, _ *identity.Principal, c dbgen.McpConnection, r request) error {
	d, err := q.MCPOutboundRevision(ctx, dbgen.MCPOutboundRevisionParams{ConnectionID: c.ID, Revision: r.Revision})
	if err != nil {
		return databaseError(err)
	}
	if !d.Released || d.ProbeCredentialVersion != c.CredentialVersion {
		return contracts.Problem("conflict")
	}
	if c.TemplateID.Valid {
		if _, err := q.MCPOutboundTemplate(ctx, c.TemplateID.Int64); err != nil {
			return databaseError(err)
		}
	}
	return activate(ctx, q, c, r.Revision)
}

func disable(ctx context.Context, q *dbgen.Queries, _ *identity.Principal, c dbgen.McpConnection, _ request) error {
	return changed(q.MCPOutboundDisable(ctx, dbgen.MCPOutboundDisableParams{ID: c.ID, ExpectedGeneration: c.Generation}))
}

func setGrant(ctx context.Context, q *dbgen.Queries, p *identity.Principal, c dbgen.McpConnection, r request) error {
	if c.OwnerID.Valid || !c.TenantID.Valid || !p.HasTenantWideGrant(grantName) {
		return contracts.Problem("forbidden")
	}
	return q.MCPOutboundGrant(ctx, dbgen.MCPOutboundGrantParams{TenantID: tenant(p), ConnectionID: c.ID, AccountID: r.AccountID})
}

func revokeGrant(ctx context.Context, q *dbgen.Queries, p *identity.Principal, c dbgen.McpConnection, r request) error {
	if c.OwnerID.Valid || !c.TenantID.Valid || !p.HasTenantWideGrant(revokeName) {
		return contracts.Problem("forbidden")
	}
	return q.MCPOutboundRevoke(ctx, dbgen.MCPOutboundRevokeParams{TenantID: p.TenantID, ConnectionID: c.ID, AccountID: r.AccountID})
}
