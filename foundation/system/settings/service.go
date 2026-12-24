package settings

import (
	"fmt"
	"horizon/foundation/kernel/capability/contracts"
	"strconv"

	"context"
	"encoding/json"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"slices"
	"sort"
	"strings"
	"time"
)

type Service struct {
	*governance.Core
	applicationID string
}

const applicationResource = "settings:application:"

// Values retain their workspace scope. Each owner has a separate revision,
// draft queue and snapshot, so restoring one owner cannot reset another.
func (s *Service) resource(scope string) string {
	if s.applicationID != "" {
		return applicationResource + s.applicationID
	}
	return "settings:" + scope
}

func (s *Service) owns(d *governance.Definition) bool {
	if d == nil {
		return false
	}
	if s.applicationID == "" {
		return d.Installation == ""
	}
	return d.ApplicationID == s.applicationID
}

func (s *Service) scoped(ctx context.Context, id string) (*Service, error) {
	if id == "" {
		return s, nil
	}
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, err
	}
	states, err := s.Q.RuntimeScopeStamp(ctx, p.TenantID)
	if err != nil {
		return nil, err
	}
	for _, state := range states {
		if state.ApplicationID != id || state.Status == "uninstalled" {
			continue
		}
		for _, d := range s.Definitions {
			if d.ApplicationID == id && d.Installation == state.PluginID && d.InstallationVersion == state.Version {
				return &Service{Core: s.Core, applicationID: id}, nil
			}
		}
	}
	return nil, governance.Problem("not_found")
}

func New(c *governance.Core) *Service { return &Service{Core: c} }
func apiError(err *error) {
	if *err != nil {
		*err = governance.PublicError(*err)
	}
}
func target(t governance.Target) *ConfigTarget {
	return &ConfigTarget{Kind: t.Kind, ID: t.ID}
}
func (s *Service) definitions(kind string) []*ConfigDefinition {
	out := []*ConfigDefinition{}
	for _, d := range s.Definitions {
		if !s.owns(&d) || !governance.Has(d.Scopes, kind) {
			continue
		}
		choices := append([]string{}, d.Choices...)
		out = append(out, &ConfigDefinition{Min: d.Min, Max: d.Max, Key: d.Key, Group: d.Group, Kind: d.Kind, DefaultValue: d.Default, Scopes: d.Scopes, Choices: choices, Sensitive: d.Sensitive, Secret: d.Secret})
	}
	return out
}
func (s *Service) redact(changes []*ChangeEntry) []*ChangeEntry {
	out := []*ChangeEntry{}
	for _, ch := range changes {
		if !s.owns(s.Definition(ch.Key)) {
			continue
		}
		copy := *ch
		if d := s.Definition(ch.Key); d != nil && d.Secret {
			copy.Value = ""
		}
		out = append(out, &copy)
	}
	return out
}
func decodeChanges(raw []byte) ([]*ChangeEntry, error) {
	out := []*ChangeEntry{}
	err := json.Unmarshal(raw, &out)
	return out, err
}
func (s *Service) draftRecord(ctx context.Context, row dbgen.GovDraftRow) (*ChangeRecord, error) {
	t, err := s.ScopeTarget(ctx, tenantFrom(ctx), row.ScopeKey)
	if err != nil {
		return nil, err
	}
	ch, err := decodeChanges(row.Payload)
	if err != nil {
		return nil, err
	}
	// Drafts staged before migration may include AI writes. Keep their audit
	// record intact and omit the whole draft from the system publishing queue.
	if slices.ContainsFunc(ch, func(change *ChangeEntry) bool { return !s.owns(s.Definition(change.Key)) }) {
		ch = nil
	}
	return &ChangeRecord{ID: row.ID, Target: target(t), Domain: row.Domain, BaseRevision: row.BaseRevision, Status: row.Status, Reason: row.Reason, ActorID: row.ActorID, CreatedAt: governance.Time(row.CreatedAt), Sensitive: row.Sensitive, Changes: s.redact(ch)}, nil
}
func tenantFrom(ctx context.Context) string {
	p, err := identity.Current(ctx)
	if err != nil {
		return ""
	}
	return p.TenantID
}
func (s *Service) versionRecord(ctx context.Context, row dbgen.GovVersionRow) (*ChangeRecord, error) {
	t, err := s.ScopeTarget(ctx, tenantFrom(ctx), row.ScopeKey)
	if err != nil {
		return nil, err
	}
	ch, err := decodeChanges(row.Payload)
	if err != nil {
		return nil, err
	}
	return &ChangeRecord{ID: row.ID, Target: target(t), Domain: row.Domain, Revision: row.Revision, BaseRevision: row.Revision - 1, Status: "published", Reason: row.Reason, ActorID: row.ActorID, CreatedAt: governance.Time(row.CreatedAt), Sensitive: true, Changes: s.redact(ch)}, nil
}
func (s *Service) entries(values map[string]governance.Value, kind, own string, ui bool) []*ConfigEntry {
	out := []*ConfigEntry{}
	for _, d := range s.Definitions {
		if ui && !d.UI || !ui && (!s.owns(&d) || !governance.Has(d.Scopes, kind)) {
			continue
		}
		v := values[d.Key]
		raw := v.Raw
		if d.Secret {
			raw = ""
		}
		out = append(out, &ConfigEntry{Key: d.Key, Value: raw, Source: v.Source, Overridden: v.Source == own, Configured: v.Configured})
	}
	return out
}
func (s *Service) Workspace(ctx context.Context, payload *WorkspacePayload) (res *SettingsWorkspace, err error) {
	defer apiError(&err)
	s, err = s.scoped(ctx, payload.ApplicationID)
	if err != nil {
		return nil, err
	}
	p, t, err := s.Check(ctx, "settings.workspace.read", payload.TargetKind, payload.TargetID, true)
	if err != nil {
		return nil, err
	}
	chain, err := s.Chain(ctx, p.TenantID, t, p)
	if err != nil {
		return nil, err
	}
	values, err := s.Values(ctx, p.TenantID, chain)
	if err != nil {
		return nil, err
	}
	rev, err := s.Revision(ctx, p.TenantID, s.resource(t.Key))
	if err != nil {
		return nil, err
	}
	res = &SettingsWorkspace{Target: target(t), Revision: rev, Definitions: s.definitions(t.Kind), Entries: s.entries(values, t.Kind, t.Key, false), Drafts: []*ChangeRecord{}, History: []*ChangeRecord{}}
	if p.Can("settings.draft.create") {
		_, _, authErr := s.Check(ctx, "settings.draft.create", t.Kind, t.ID, true)
		if authErr == nil {
			rows, e := s.Q.GovDrafts(ctx, dbgen.GovDraftsParams{TenantID: p.TenantID, ResourceKey: s.resource(t.Key)})
			if e != nil {
				return nil, e
			}
			for _, row := range rows {
				r, e := s.draftRecord(ctx, dbgen.GovDraftRow(row))
				if e != nil {
					return nil, e
				}
				if len(r.Changes) > 0 {
					res.Drafts = append(res.Drafts, r)
				}
			}
		} else if governance.Code(authErr) != "forbidden" {
			return nil, authErr
		}
	}
	if p.Can("settings.history.rollback") {
		_, _, authErr := s.Check(ctx, "settings.history.rollback", t.Kind, t.ID, true)
		if authErr == nil {
			rows, e := s.Q.GovVersions(ctx, dbgen.GovVersionsParams{TenantID: p.TenantID, ResourceKey: s.resource(t.Key)})
			if e != nil {
				return nil, e
			}
			for _, row := range rows {
				r, e := s.versionRecord(ctx, dbgen.GovVersionRow(row))
				if e != nil {
					return nil, e
				}
				res.History = append(res.History, r)
			}
		} else if governance.Code(authErr) != "forbidden" {
			return nil, authErr
		}
	}
	return res, nil
}
func (s *Service) effective(ctx context.Context, p *identity.Principal) (*EffectiveConfiguration, error) {
	chain, err := s.ContextChain(ctx, p)
	if err != nil {
		return nil, err
	}
	v, err := s.Values(ctx, p.TenantID, chain)
	if err != nil {
		return nil, err
	}
	entries := s.entries(v, "account", governance.TargetKey("account", p.Account.ID), true)
	raw, err := json.Marshal(entries)
	if err != nil {
		return nil, err
	}
	return &EffectiveConfiguration{Entries: entries, Revision: governance.Hash(string(raw))}, nil
}
func (s *Service) Effective(ctx context.Context, _ *EffectivePayload) (res *EffectiveConfiguration, err error) {
	defer apiError(&err)
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, err
	}
	return s.effective(ctx, p)
}
func (s *Service) validate(ctx context.Context, p *identity.Principal, t governance.Target, changes []*ChangeEntry, stored bool) ([]*ChangeEntry, bool, error) {
	out := []*ChangeEntry{}
	sensitive := false
	seen := map[string]bool{}
	for i, ch := range changes {
		d := s.Definition(ch.Key)
		if d == nil {
			return nil, false, contracts.Invalid("setting_unknown", fmt.Sprintf("changes[%d].key", i), "")
		}
		if seen[ch.Key] {
			return nil, false, contracts.Invalid("setting_duplicate_key", fmt.Sprintf("changes[%d].key", i), "")
		}
		if !s.owns(d) || !governance.Has(d.Scopes, t.Kind) {
			return nil, false, contracts.Invalid("setting_scope", fmt.Sprintf("changes[%d].key", i), "")
		}
		seen[ch.Key] = true
		sensitive = sensitive || d.Sensitive
		copy := *ch
		if ch.Operation == "reset" {
			copy.Value = ""
			out = append(out, &copy)
			continue
		}
		raw := ch.Value
		if ch.Operation == "clear" {
			raw = `""`
			copy.Operation = "set"
		}
		if d.Secret && stored {
			encoded, e := governance.String(raw)
			if e != nil {
				return nil, false, e
			}
			if encoded != "" {
				raw, e = s.Unseal(p.TenantID, t.Key, d.Key, encoded)
				if e != nil {
					return nil, false, e
				}
			}
		}
		if e := d.Validate(raw); e != nil {
			return nil, false, e
		}
		if d.Key == "branding.logo" {
			id, e := governance.Number(raw)
			if e != nil {
				return nil, false, e
			}
			if id > 0 {
				if s.Logos == nil {
					return nil, false, governance.Problem("unavailable")
				}
				if e = s.Logos.ValidateLogo(ctx, p, id, t); e != nil {
					return nil, false, e
				}
			}
		}
		copy.Value = raw
		if d.Secret && raw != `""` {
			encoded, e := s.Seal(p.TenantID, t.Key, d.Key, raw)
			if e != nil {
				return nil, false, e
			}
			j, e := json.Marshal(encoded)
			if e != nil {
				return nil, false, e
			}
			copy.Value = string(j)
		}
		out = append(out, &copy)
	}
	return out, sensitive, nil
}
func (s *Service) combined(ctx context.Context, q *dbgen.Queries, p *identity.Principal, t governance.Target, changes []*ChangeEntry) (map[string]governance.Value, error) {
	chain, err := s.ChainWith(ctx, q, p.TenantID, t, p)
	if err != nil {
		return nil, err
	}
	baseChain := chain[:len(chain)-1]
	if t.Kind == "workspace" {
		baseChain = []string{}
	}
	base, err := s.ValuesWith(ctx, q, p.TenantID, baseChain)
	if err != nil {
		return nil, err
	}
	rows, err := q.GovValues(ctx, dbgen.GovValuesParams{TenantID: p.TenantID, Column2: []string{t.Key}})
	if err != nil {
		return nil, err
	}
	current := map[string]string{}
	for _, r := range rows {
		if !governance.IsAISetting(r.ConfigKey) && !s.RetiredSettings[r.ConfigKey] {
			current[r.ConfigKey] = string(r.ValueJson)
		}
	}
	for _, ch := range changes {
		if ch.Operation == "reset" {
			delete(current, ch.Key)
		} else {
			current[ch.Key] = ch.Value
		}
	}
	for key, raw := range current {
		if key == "files.maxBytes" || key == "files.logoMaxBytes" {
			parent, e := governance.Number(base[key].Raw)
			if e != nil {
				return nil, e
			}
			next, e := governance.Number(raw)
			if e != nil {
				return nil, contracts.Invalid("type", key, "integer")
			}
			if next > parent {
				return nil, contracts.Invalid("maximum", key, strconv.FormatInt(parent, 10))
			}
		}
		if key == "files.extensions" {
			var next, allowed []string
			if e := json.Unmarshal([]byte(raw), &next); e != nil {
				return nil, e
			}
			if e := json.Unmarshal([]byte(base[key].Raw), &allowed); e != nil {
				return nil, e
			}
			for _, v := range next {
				if !governance.Has(allowed, v) {
					return nil, contracts.Invalid("file_extension_parent", "files.extensions", "")
				}
			}
		}
		base[key] = governance.Value{Raw: raw, Source: t.Key, Configured: raw != `""`}
	}
	return base, s.ValidateCombined(base)
}
func (s *Service) Draft(ctx context.Context, payload *DraftPayload) (res *ChangeRecord, err error) {
	defer apiError(&err)
	s, err = s.scoped(ctx, payload.ApplicationID)
	if err != nil {
		return nil, err
	}
	p, t, err := s.Check(ctx, "settings.draft.create", payload.Target.Kind, payload.Target.ID, true)
	if err != nil {
		return nil, err
	}
	changes, sensitive, err := s.validate(ctx, p, t, payload.Changes, false)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(changes)
	if err != nil {
		return nil, err
	}
	var id int64
	err = s.Transaction(ctx, func(q *dbgen.Queries) error {
		if e := s.Lock(ctx, q, p, t, s.resource(t.Key), payload.BaseRevision); e != nil {
			return e
		}
		if _, e := s.combined(ctx, q, p, t, changes); e != nil {
			return e
		}
		var e error
		id, e = q.GovCreateDraft(ctx, dbgen.GovCreateDraftParams{TenantID: p.TenantID, Domain: "settings", ResourceKey: s.resource(t.Key), ScopeKey: t.Key, BaseRevision: payload.BaseRevision, Payload: raw, Reason: strings.TrimSpace(payload.Reason), Sensitive: sensitive, ActorID: p.Account.ID})
		return e
	})
	if err != nil {
		return nil, err
	}
	row, err := s.Core.Draft(ctx, "settings.draft.create", id)
	if err != nil {
		return nil, err
	}
	return s.draftRecord(ctx, row)
}
func (s *Service) write(ctx context.Context, q *dbgen.Queries, p *identity.Principal, t governance.Target, changes []*ChangeEntry, base int64, reason string) (int64, error) {
	for _, ch := range changes {
		var err error
		if ch.Operation == "reset" {
			err = q.GovResetValue(ctx, dbgen.GovResetValueParams{TenantID: p.TenantID, ScopeKey: t.Key, ConfigKey: ch.Key})
		} else {
			err = q.GovSetValue(ctx, dbgen.GovSetValueParams{TenantID: p.TenantID, ScopeKey: t.Key, ConfigKey: ch.Key, ValueJson: []byte(ch.Value)})
		}
		if err != nil {
			return 0, err
		}
	}
	rows, err := q.GovValues(ctx, dbgen.GovValuesParams{TenantID: p.TenantID, Column2: []string{t.Key}})
	if err != nil {
		return 0, err
	}
	snapshot := []*ChangeEntry{}
	for _, row := range rows {
		if !s.owns(s.Definition(row.ConfigKey)) {
			continue
		}
		snapshot = append(snapshot, &ChangeEntry{Key: row.ConfigKey, Operation: "set", Value: string(row.ValueJson)})
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return 0, err
	}
	detail, err := json.Marshal(s.redact(changes))
	if err != nil {
		return 0, err
	}
	if t.Kind == "workspace" && s.applicationID == "" {
		values, e := s.ValuesWith(ctx, q, p.TenantID, []string{t.Key})
		if e != nil {
			return 0, e
		}
		maximum, e := governance.Number(values["security.sessionMinutes"].Raw)
		if e != nil {
			return 0, e
		}
		idle, e := governance.Number(values["security.idleMinutes"].Raw)
		if e != nil {
			return 0, e
		}
		if e = q.GovClampSessions(ctx, dbgen.GovClampSessionsParams{TenantID: p.TenantID, MaximumMinutes: int32(maximum)}); e != nil {
			return 0, e
		}
		if e = q.GovExpireIdleSessions(ctx, dbgen.GovExpireIdleSessionsParams{TenantID: p.TenantID, IdleMinutes: int32(idle)}); e != nil {
			return 0, e
		}
	}
	id, err := s.CommitVersion(ctx, q, p, t, "settings", s.resource(t.Key), 0, base, raw, reason, detail)
	if err != nil {
		return 0, err
	}
	for _, ch := range changes {
		if ch.Key == "branding.logo" && ch.Operation != "reset" {
			file, e := governance.Number(ch.Value)
			if e != nil {
				return 0, e
			}
			if file > 0 {
				if e = q.GovBindFile(ctx, dbgen.GovBindFileParams{TenantID: p.TenantID, FileID: file, ScopeKey: t.Key, Revision: base + 1}); e != nil {
					return 0, e
				}
			}
		}
	}
	return id, nil
}
func (s *Service) Publish(ctx context.Context, payload *PublishPayload) (res *ChangeRecord, err error) {
	defer apiError(&err)
	s, err = s.scoped(ctx, payload.ApplicationID)
	if err != nil {
		return nil, err
	}
	row, err := s.Core.Draft(ctx, "settings.draft.publish", payload.ID)
	if err != nil {
		return nil, err
	}
	if row.ResourceKey != s.resource(row.ScopeKey) || row.Domain != "settings" || row.Status != "draft" || row.BaseRevision != payload.BaseRevision {
		return nil, governance.Problem("conflict")
	}
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, err
	}
	t, err := s.ScopeTarget(ctx, p.TenantID, row.ScopeKey)
	if err != nil {
		return nil, err
	}
	rawChanges, err := decodeChanges(row.Payload)
	if err != nil {
		return nil, err
	}
	changes, sensitive, err := s.validate(ctx, p, t, rawChanges, true)
	if err != nil {
		return nil, err
	}
	row.Sensitive = row.Sensitive || sensitive
	var id int64
	err = s.Transaction(ctx, func(q *dbgen.Queries) error {
		var e error
		id, e = s.publishWithin(ctx, q, p, t, row, changes, payload.BaseRevision, payload.Proof, false)
		return e
	})
	if err != nil {
		return nil, err
	}
	v, err := s.Version(ctx, "settings.draft.publish", id)
	if err != nil {
		return nil, err
	}
	return s.versionRecord(ctx, v)
}
func (s *Service) Rollback(ctx context.Context, payload *RollbackPayload) (res *ChangeRecord, err error) {
	defer apiError(&err)
	s, err = s.scoped(ctx, payload.ApplicationID)
	if err != nil {
		return nil, err
	}
	row, err := s.Version(ctx, "settings.history.rollback", payload.ID)
	if err != nil {
		return nil, err
	}
	if row.ResourceKey != s.resource(row.ScopeKey) || row.Domain != "settings" {
		return nil, contracts.Invalid("settings_version_required", "versionId", "")
	}
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, err
	}
	t, err := s.ScopeTarget(ctx, p.TenantID, row.ScopeKey)
	if err != nil {
		return nil, err
	}
	snapshot, err := decodeChanges(row.Payload)
	if err != nil {
		return nil, err
	}
	// Historical revisions may contain values that migrated to AI configuration.
	snapshot = slices.DeleteFunc(snapshot, func(change *ChangeEntry) bool { return !s.owns(s.Definition(change.Key)) })
	changes, _, err := s.validate(ctx, p, t, snapshot, true)
	if err != nil {
		return nil, err
	}
	present := map[string]bool{}
	for _, ch := range changes {
		present[ch.Key] = true
	}
	rows, err := s.Q.GovValues(ctx, dbgen.GovValuesParams{TenantID: p.TenantID, Column2: []string{t.Key}})
	if err != nil {
		return nil, err
	}
	for _, v := range rows {
		if !present[v.ConfigKey] && s.owns(s.Definition(v.ConfigKey)) {
			changes = append(changes, &ChangeEntry{Key: v.ConfigKey, Operation: "reset", Value: ""})
		}
	}
	var id int64
	err = s.Transaction(ctx, func(q *dbgen.Queries) error {
		if e := s.Lock(ctx, q, p, t, row.ResourceKey, payload.BaseRevision); e != nil {
			return e
		}
		if values, e := s.combined(ctx, q, p, t, changes); e != nil {
			return e
		} else if e = s.validateStorage(ctx, p, values, changes); e != nil {
			return e
		}
		if e := s.Consume(ctx, q, p, payload.Proof, "settings.rollback", payload.ID, payload.BaseRevision); e != nil {
			return e
		}
		var e error
		id, e = s.write(ctx, q, p, t, changes, payload.BaseRevision, payload.Reason)
		return e
	})
	if err != nil {
		return nil, err
	}
	v, err := s.Version(ctx, "settings.history.rollback", id)
	if err != nil {
		return nil, err
	}
	return s.versionRecord(ctx, v)
}
func (s *Service) Preferences(ctx context.Context, payload *PreferencesPayload) (res *EffectiveConfiguration, err error) {
	defer apiError(&err)
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, err
	}
	t, err := s.Resolve(ctx, p.TenantID, "account", p.Account.ID)
	if err != nil {
		return nil, err
	}
	changes, _, err := s.validate(ctx, p, t, payload.Changes, false)
	if err != nil {
		return nil, err
	}
	base, err := s.Revision(ctx, p.TenantID, s.resource(t.Key))
	if err != nil {
		return nil, err
	}
	err = s.Transaction(ctx, func(q *dbgen.Queries) error {
		if e := s.Lock(ctx, q, p, t, s.resource(t.Key), base); e != nil {
			return e
		}
		_, e := s.write(ctx, q, p, t, changes, base, "preferences.update")
		return e
	})
	if err != nil {
		return nil, err
	}
	return s.effective(ctx, p)
}
func (s *Service) Export(ctx context.Context, payload *ExportPayload) (res []*ChangeEntry, err error) {
	defer apiError(&err)
	p, t, err := s.Check(ctx, "settings.export.read", payload.TargetKind, payload.TargetID, true)
	if err != nil {
		return nil, err
	}
	chain, err := s.Chain(ctx, p.TenantID, t, p)
	if err != nil {
		return nil, err
	}
	values, err := s.Values(ctx, p.TenantID, chain)
	if err != nil {
		return nil, err
	}
	res = []*ChangeEntry{}
	for _, entry := range s.entries(values, t.Kind, t.Key, false) {
		if d := s.Definition(entry.Key); d != nil && !d.Secret {
			res = append(res, &ChangeEntry{Key: entry.Key, Operation: "set", Value: entry.Value})
		}
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Key < res[j].Key })
	return res, nil
}
func (s *Service) Reauthenticate(ctx context.Context, payload *ReauthenticatePayload) (res *ReauthProof, err error) {
	defer apiError(&err)
	s, err = s.scoped(ctx, payload.ApplicationID)
	if err != nil {
		return nil, err
	}
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, err
	}
	var resource string
	switch payload.Operation {
	case "settings.publish", "settings.schedule":
		r, e := s.Core.Draft(ctx, "settings.draft.publish", payload.ResourceID)
		if e != nil {
			return nil, e
		}
		if r.ResourceKey != s.resource(r.ScopeKey) || r.Domain != "settings" || r.Status != "draft" {
			return nil, contracts.Invalid("settings_draft_required", "resourceId", "")
		}
		resource = r.ResourceKey
	case "settings.rollback", "dictionaries.rollback":
		permission := "settings.history.rollback"
		if payload.Operation == "dictionaries.rollback" {
			permission = "dictionary.history.rollback"
		}
		r, e := s.Version(ctx, permission, payload.ResourceID)
		if e != nil {
			return nil, e
		}
		if payload.Operation == "settings.rollback" && (r.Domain != "settings" || r.ResourceKey != s.resource(r.ScopeKey)) || payload.Operation == "dictionaries.rollback" && r.Domain == "settings" {
			return nil, contracts.Invalid("version_domain_mismatch", "resourceId", "")
		}
		resource = r.ResourceKey
	default:
		return nil, contracts.Invalid("verification_operation_unsupported", "operation", "")
	}
	revision, err := s.Revision(ctx, p.TenantID, resource)
	if err != nil {
		return nil, err
	}
	if revision != payload.Revision {
		return nil, governance.Problem("conflict")
	}
	if err = s.Identity.VerifyCurrentPassword(ctx, p, payload.Password); err != nil {
		return nil, err
	}
	token, err := governance.Token()
	if err != nil {
		return nil, err
	}
	_, err = s.Q.GovCreateProof(ctx, dbgen.GovCreateProofParams{TokenHash: governance.Hash(token), TenantID: p.TenantID, SessionHash: p.TokenHash, ExpectedCsrf: p.CSRF, Operation: payload.Operation, ResourceID: payload.ResourceID, Revision: payload.Revision})
	if err != nil {
		return nil, err
	}
	return &ReauthProof{Proof: token, ExpiresAt: time.Now().UTC().Add(5 * time.Minute).Format(time.RFC3339)}, nil
}

func (s *Service) validateStorage(ctx context.Context, p *identity.Principal, values map[string]governance.Value, changes []*ChangeEntry) error {
	for _, change := range changes {
		if strings.HasPrefix(change.Key, "storage.") {
			if s.Storage == nil {
				return governance.Problem("unavailable")
			}
			return s.Storage.ValidateStorage(ctx, p.TenantID, values)
		}
	}
	return nil
}

func (s *Service) Logo(ctx context.Context, _ *LogoPayload) (res *FileContent, err error) {
	defer apiError(&err)
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, err
	}
	if s.Logos == nil {
		return nil, governance.Problem("unavailable")
	}
	name, mime, data, err := s.Logos.ContextLogo(ctx, p)
	if err != nil {
		return nil, err
	}
	return &FileContent{Name: name, Mime: mime, Content: data}, nil
}
