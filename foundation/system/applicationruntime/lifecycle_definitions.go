package applicationruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

func (m *Module) lifecycleDefinitions(ctx context.Context, q *dbgen.Queries, p *identity.Principal, action string, candidate ar.Candidate, in contracts.Input) error {
	for _, id := range candidate.Applications {
		if action == "application.enable" || action == "application.disable" {
			if in["applicationId"] != id {
				continue
			}
		}
		var source ar.ApplicationV2
		for _, app := range m.contributions() {
			if app.ID == id && app.Source == candidate.PluginID && app.PluginVersion == candidate.Version {
				source = app
				break
			}
		}
		head, err := q.RuntimeDefinitionHeadLock(ctx, dbgen.RuntimeDefinitionHeadLockParams{TenantID: p.TenantID, ApplicationID: id})
		if err == pgx.ErrNoRows {
			if source.ID == "" {
				return contracts.Problem("unavailable")
			}
			source, digest, e := m.registerDeploymentSnapshot(ctx, q, source)
			if e != nil {
				return e
			}
			if _, e = q.RuntimeInitializeHead(ctx, dbgen.RuntimeInitializeHeadParams{TenantID: p.TenantID, ApplicationID: id, PluginID: source.Source, BaseDigest: digest, RouteRoot: source.Route}); e != nil {
				return e
			}
			source.ApplicationVersion = source.Version + ".0"
			if action == "upgrade" || action == "rollback" {
				source, e = m.validateDefinition(ctx, q, p, source, p.Account.ID == 0)
				if e != nil {
					return e
				}
			}
			raw, e := json.Marshal(source)
			if e != nil {
				return e
			}
			if e = q.RuntimeDefinitionInsert(ctx, dbgen.RuntimeDefinitionInsertParams{TenantID: p.TenantID, ApplicationID: id, Version: source.ApplicationVersion, BaseDigest: digest, Definition: raw, Digest: contracts.Digest(contracts.Input{"definition": source}), Source: "deployment", CreatedBy: p.Account.ID}); e != nil {
				return e
			}
			if _, e = q.RuntimeDefinitionInitializePublished(ctx, dbgen.RuntimeDefinitionInitializePublishedParams{TenantID: p.TenantID, ApplicationID: id, PublishedVersion: source.ApplicationVersion}); e != nil {
				return e
			}
			head, e = q.RuntimeDefinitionHeadLock(ctx, dbgen.RuntimeDefinitionHeadLockParams{TenantID: p.TenantID, ApplicationID: id})
			if e != nil {
				return e
			}
		} else if err != nil {
			return err
		}
		version := head.PublishedVersion
		// Uninstall retains the published head. A later install can select a
		// different package, so switch its deployment head before enabling it.
		if (action == "install" || action == "upgrade" || action == "rollback") && version != "" {
			current, e := q.RuntimeDefinitionGet(ctx, dbgen.RuntimeDefinitionGetParams{TenantID: p.TenantID, ApplicationID: id, Version: version})
			if e != nil {
				return e
			}
			app, e := decodeDefinition(current.Definition)
			if e != nil {
				return e
			}
			if app.PluginVersion != candidate.Version {
				selected := ""
				selectedDigest := ""
				var revision int64
				if reviews, ok := in["definitions"].([]any); ok {
					for _, raw := range reviews {
						review, ok := raw.(map[string]any)
						if !ok {
							return contracts.Invalid("type", "definitions[]", "object")
						}
						if review["applicationId"] == id {
							selected, _ = review["version"].(string)
							selectedDigest, _ = review["digest"].(string)
							revision = inputInt(review["revision"])
						}
					}
				}
				if selected != "" {
					if action == "install" || selected != head.ProposalVersion || revision != head.Revision {
						return contracts.Problem("conflict")
					}
					reviewed, e := q.RuntimeDefinitionGet(ctx, dbgen.RuntimeDefinitionGetParams{TenantID: p.TenantID, ApplicationID: id, Version: selected})
					if e != nil {
						return e
					}
					replacement, e := decodeDefinition(reviewed.Definition)
					if e != nil {
						return e
					}
					if reviewed.Digest != selectedDigest || replacement.PluginVersion != candidate.Version {
						return contracts.Problem("conflict")
					}
					if action == "upgrade" {
						if e := ar.RequireCurrentPageLayouts(app.Protocol, replacement.Protocol); e != nil {
							return e
						}
					}
					if _, e = m.validateCandidate(ctx, q, p, replacement); e != nil {
						return e
					}
					version = selected
				} else {
					if head.ProposalVersion != "" {
						return contracts.Problem("conflict")
					}
					parsed, e := ar.ParseConfigurationVersion(current.Version)
					if e != nil {
						return e
					}
					if parsed[3] != 0 || current.Source != "deployment" || source.ID == "" {
						return contracts.Problem("conflict")
					}
					version = source.Version + ".0"
					if version == current.Version {
						return contracts.Problem("conflict")
					}
					if e := m.ensureDeploymentVersion(ctx, q, p, source, current.Version); e != nil {
						return e
					}
				}
				changed, e := q.RuntimeDefinitionPublish(ctx, dbgen.RuntimeDefinitionPublishParams{TenantID: p.TenantID, ApplicationID: id, Revision: head.Revision, PublishedVersion: version})
				if e != nil {
					return e
				}
				if changed != 1 {
					return contracts.Problem("conflict")
				}
			}
		}
		if action == "enable" || action == "application.enable" {
			if version == "" {
				return contracts.Problem("unavailable")
			}
			row, e := q.RuntimeDefinitionGet(ctx, dbgen.RuntimeDefinitionGetParams{TenantID: p.TenantID, ApplicationID: id, Version: version})
			if e != nil {
				return e
			}
			app, e := decodeDefinition(row.Definition)
			if e != nil {
				return e
			}
			if app.PluginVersion != candidate.Version {
				return contracts.Problem("conflict")
			}
		}
		meta, _ := gateway.CurrentInvocation(ctx)
		digest := ""
		if version != "" {
			written, e := q.RuntimeDefinitionGet(ctx, dbgen.RuntimeDefinitionGetParams{TenantID: p.TenantID, ApplicationID: id, Version: version})
			if e != nil {
				return e
			}
			digest = written.Digest
		}
		if err = q.RuntimeDefinitionChange(ctx, dbgen.RuntimeDefinitionChangeParams{TenantID: p.TenantID, ApplicationID: id, Action: "lifecycle." + action, Version: version, Digest: digest, AccountID: p.Account.ID, CorrelationID: meta.CorrelationID}); err != nil {
			return fmt.Errorf("runtime lifecycle history: %w", err)
		}
	}
	return nil
}

// A deployment revision is immutable. Provisioning stores the original
// snapshot, while upgrades store the assembled, validated definition. Only
// these two forms of the same deployment may be selected without a review.
func (m *Module) ensureDeploymentVersion(ctx context.Context, q *dbgen.Queries, p *identity.Principal, source ar.ApplicationV2, parent string) error {
	source, baseDigest, err := m.registerDeploymentSnapshot(ctx, q, source)
	if err != nil {
		return err
	}
	source.ApplicationVersion = source.Version + ".0"
	originalDigest := deploymentDigest(source)
	validated, err := m.validateDefinition(ctx, q, p, source, p.Account.ID == 0)
	if err != nil {
		return err
	}
	digest := deploymentDigest(validated)
	existing, err := q.RuntimeDefinitionGet(ctx, dbgen.RuntimeDefinitionGetParams{
		TenantID: p.TenantID, ApplicationID: source.ID, Version: source.ApplicationVersion,
	})
	if err == nil {
		if existing.Source != "deployment" || existing.BaseDigest != baseDigest ||
			(existing.Digest != originalDigest && existing.Digest != digest) {
			return contracts.Problem("conflict")
		}
		saved, err := decodeDefinition(existing.Definition)
		if err != nil {
			return err
		}
		if deploymentDigest(saved) != existing.Digest {
			return contracts.Problem("conflict")
		}
		return nil
	}
	if err != pgx.ErrNoRows {
		return err
	}
	raw, err := json.Marshal(validated)
	if err != nil {
		return err
	}
	return q.RuntimeDefinitionInsert(ctx, dbgen.RuntimeDefinitionInsertParams{
		TenantID: p.TenantID, ApplicationID: source.ID, Version: source.ApplicationVersion,
		ParentVersion: parent, BaseDigest: baseDigest, Definition: raw, Digest: digest,
		Source: "deployment", CreatedBy: p.Account.ID,
	})
}
