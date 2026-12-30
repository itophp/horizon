package applicationruntime

import (
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

func (m *Module) receiptEntry() registry.Entry {
	return designAction("receipt", "Check an original design run against its immutable version and historical validation.", []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent},
		contracts.Object(map[string]*contracts.Schema{"runId": contracts.Int(1, 1<<53-1)}, "runId"),
		ar.ResultSchema[ar.DefinitionReceipt](), m.readDesignReceipt)
}

func (m *Module) readDesignReceipt(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	can, err := p.PermanentAccess()
	if err != nil {
		return contracts.Output{}, err
	}
	if !mayReviewDesign(can) || m.Workflow == nil {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	tx, err := m.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return contracts.Output{}, err
	}
	defer tx.Rollback(ctx)
	q := dbgen.New(tx)
	id := inputInt(in["runId"])
	evidence, err := m.Workflow.DesignEvidence(ctx, q, p, id)
	if err != nil {
		return contracts.Output{}, err
	}
	out := ar.DefinitionReceipt{RunID: id, Target: evidence.Target, Status: evidence.Status, Validation: "unverified", Diagnostic: "unconfirmed",
		Changes: []ar.DefinitionImpact{}, Additions: []ar.DefinitionImpact{}, Bindings: []ar.DesignBinding{}}
	rows, err := q.RuntimeDesignCandidates(ctx, dbgen.RuntimeDesignCandidatesParams{TenantID: p.TenantID, CreatedBy: p.Account.ID, RunID: id})
	if err != nil {
		return contracts.Output{}, err
	}
	if len(rows) != 1 || evidence.Version == "" {
		if len(rows) == 0 && evidence.Version == "" {
			switch evidence.Status {
			case "running", "awaiting_approval":
				out.Diagnostic = "pending"
			case "failed", "cancelled":
				out.Diagnostic = designDiagnostic(evidence.Diagnostic)
			}
		}
		return projection(out)
	}
	row := rows[0]
	if row.CorrelationID != evidence.Correlation || row.ApplicationID != evidence.ApplicationID || row.Version != evidence.Version {
		return projection(out)
	}
	app, err := decodeDefinition(row.Definition)
	if err != nil {
		return contracts.Output{}, err
	}
	if !can(app.Permission) || m.isBasePlugin(app.Source) || app.Protocol == nil {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	if app.ID != row.ApplicationID || app.ApplicationVersion != row.Version || contracts.Digest(contracts.Input{"definition": app}) != row.Digest {
		return projection(out)
	}
	if evidence.Target == "create" {
		if app.Source != runtimeHost || !strings.HasPrefix(app.ID, "app_") || app.Route != "/apps/"+evidence.Slug || row.Version != "0.1.0.1" || row.ParentVersion != "0.1.0.0" {
			return projection(out)
		}
	} else if evidence.ParentVersion != row.ParentVersion {
		return projection(out)
	}
	head, err := q.RuntimeDefinitionHead(ctx, dbgen.RuntimeDefinitionHeadParams{TenantID: p.TenantID, ApplicationID: app.ID})
	if err != nil {
		return contracts.Output{}, err
	}
	state, err := q.RuntimeApplication(ctx, dbgen.RuntimeApplicationParams{TenantID: p.TenantID, ApplicationID: app.ID})
	if err != nil {
		return contracts.Output{}, err
	}
	parentRow, err := q.RuntimeDefinitionGet(ctx, dbgen.RuntimeDefinitionGetParams{TenantID: p.TenantID, ApplicationID: app.ID, Version: row.ParentVersion})
	if err != nil {
		return contracts.Output{}, err
	}
	parent, err := decodeDefinition(parentRow.Definition)
	if err != nil {
		return contracts.Output{}, err
	}
	if parent.ID != app.ID || parent.Protocol == nil || !can(parent.Permission) {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	available, err := m.designBindings(ctx, q, p)
	if err != nil {
		return contracts.Output{}, err
	}
	prior, err := ar.ProtocolCapabilitySlots(*parent.Protocol)
	if err != nil {
		return contracts.Output{}, err
	}
	counts := map[ar.CapabilityRef]int{}
	if evidence.Target != "create" {
		for _, slot := range prior {
			counts[slot.Ref]++
		}
	}
	slots, err := ar.ProtocolCapabilitySlots(*app.Protocol)
	if err != nil {
		return contracts.Output{}, err
	}
	seen := map[string]bool{}
	for _, slot := range slots {
		ref := refKey(slot.Ref)
		d, ok := m.Definitions[ref]
		if !ok || d.Authority() != "" && !can(d.Authority()) {
			return contracts.Output{}, contracts.Problem("forbidden")
		}
		counts[slot.Ref]--
		if counts[slot.Ref] >= 0 || seen[ref] {
			continue
		}
		seen[ref] = true
		_, active := available[ref]
		out.Bindings = append(out.Bindings, ar.DesignBinding{Ref: ref, Permission: d.Authority(), ReadOnly: d.ReadOnly, Available: active})
	}
	out.ApplicationID, out.Version, out.Digest, out.ParentVersion = app.ID, row.Version, row.Digest, row.ParentVersion
	out.Revision, out.IsCurrentProposal, out.PublishedVersion, out.Enabled = head.Revision, head.ProposalVersion == row.Version, head.PublishedVersion, state.Enabled
	out.Changes = ar.DefinitionImpacts(parent, app)
	if head.PublishedVersion == "" {
		out.Additions = ar.DefinitionImpacts(ar.ApplicationV2{}, app)
	}
	out.Diagnostic = "missing_validation"
	if evidence.Validated == nil && evidence.Diagnostic == "context_changed" {
		// A stopped worker may have committed a new application, which
		// itself changes the scope stamp. Preserve the exact candidate.
		out.Diagnostic = "context_changed"
	}
	if evidence.Validated != nil {
		if *evidence.Validated {
			out.Validation, out.Diagnostic = "passed", ""
		} else {
			out.Validation, out.Diagnostic = "failed", "invalid_candidate"
		}
	}
	return projection(out)
}

func designDiagnostic(reason string) string {
	if slices.Contains([]string{"conflict", "context_changed", "maxBytes", "runtime_assembly", "page_layout_schema"}, reason) {
		return reason
	}
	if strings.HasPrefix(reason, "runtime_design_") {
		code := strings.TrimPrefix(reason, "runtime_design_")
		if slices.Contains([]string{"missing_read", "missing_write", "missing_template", "missing_workflow", "unsupported_layout", "ambiguous_scope", "ambiguous_target", "field", "labels", "provider", "reference", "relation", "required", "page", "mapping", "constant", "pagination", "form", "scope", "intent"}, code) {
			return code
		}
	}
	return "stopped"
}
