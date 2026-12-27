package hr

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	identityapp "horizon/applications/identity"
	"horizon/applications/identity/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	iam "horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/hrdb"
)

func (p Plugin) provisionEntries() []registry.Entry {
	projection := c.Object(fields{"name": c.Text(), "employeeNo": c.Text(), "mobile": c.Text(), "job": c.Text()}, "name", "employeeNo", "mobile", "job")
	summary := c.Object(fields{"id": caseKey(), "revision": number(), "department": c.Text(), "profile": c.ConfidentialField(projection), "employee": c.ConfidentialField(c.FreeObject())}, "id", "revision", "department", "profile", "employee")
	get := entry(provisionGetName, "Check account setup for a confirmed employee", "provision", c.Object(fields{"id": caseKey()}, "id"), summary, c.Handler{Execute: p.getProvision})
	result := c.Object(fields{"id": caseKey(), "revision": number(), "state": c.Text(), "issue": c.Text()}, "id", "revision", "state", "issue")
	action := humanDecision(composite(entry(provisionName, "Provision a confirmed employee or verify an earlier attempt", "provision", changeInput(fields{"verifiedOwnership": c.Bool()}), result, c.Handler{Execute: p.provision}, "hr.provisioning.checked")))
	var service *iam.Service
	if p.Core != nil {
		service = p.Core.Identity
	}
	claim := private(entry(claimName, "Claim a confirmed employee provisioning attempt", "provision", changeInput(nil), ack(), c.Handler{ExecuteTx: service.AuthorizedWrite(p.claim)}, "hr.provisioning.claimed"), provisionName)
	receipt := private(entry(receiptName, "Record the directory write receipt", "provision", changeInput(nil), ack(), c.Handler{ExecuteTx: p.receipt}, "hr.provisioning.received"), provisionName)
	bind := private(entry(bindName, "Create the linked account and its main assignment", "provision", changeInput(nil), ack(), c.Handler{ExecuteTx: service.AuthorizedWrite(p.bind)}, "hr.provisioning.bound", "hr.provisioning.accountCreated", "hr.provisioning.assigned"), provisionName)
	bind.Definition.Entities = []string{onboarding, "account", "security_principal", "login_account", "password_credential", "tenant_membership", "identity_wecom_account", identityapp.AccountProfileEntity, "department"}
	return []registry.Entry{get, action, claim, receipt, bind}
}

// The connection and read-back are carried only in this invocation. They cannot
// be supplied as capability inputs, replayed from history or returned to a model.
type provisionSlot struct{}
type accessPlan struct {
	writer               port.MemberWriter
	request              port.NewMember
	observed             port.Member
	state, issue         string
	send, bind, attested bool
	sequence             int64
}

func (r record) confirmed() bool {
	return r.stage == "confirmed" && r.employeeID > 0 && r.employeeNo != "" && r.actualDate != ""
}
func (r record) request(external int64) port.NewMember {
	return port.NewMember{UserID: r.employeeNo, Name: str(r.profile, "name"), Mobile: str(r.profile, "mobile"), Position: str(r.profile, "job"), DepartmentID: external}
}
func (a *accessPlan) matches() bool {
	m, v := a.observed, a.request
	return strings.EqualFold(m.UserID, v.UserID) && m.Name == v.Name && m.MainDepartment == v.DepartmentID && len(m.Departments) == 1 && m.Departments[0] == v.DepartmentID
}
func (p Plugin) writer(ctx context.Context, db dbgen.DBTX, r record) (port.MemberWriter, error) {
	if p.Directory == nil {
		return nil, c.Problem("unavailable")
	}
	w, err := p.Directory.WriterForTenant(ctx, db, r.tenant)
	if err != nil || w == nil || w.CorpKey() == "" || w.Key() != r.connection || r.connection == "" {
		return nil, c.Invalid("hrDirectoryUnavailable", "id", "")
	}
	return w, nil
}

func (p Plugin) prepareAccess(ctx context.Context, r record, attest bool) (*accessPlan, error) {
	a := &accessPlan{state: str(r.provision, "state"), sequence: r.sequence}
	mayCreate := a.state == "pending" || a.state == "failed"
	if mayCreate {
		a.state = "failed"
	} else if a.state == "sending" {
		a.state = "unknown"
	}
	if attest && (str(r.provision, "state") != "unknown" || str(r.provision, "issue") != "verifyOwner") {
		return nil, c.Problem("conflict")
	}
	w, err := p.writer(ctx, p.Core.Pool, r)
	if err != nil {
		a.issue = "configuration"
		return a, nil
	}
	a.writer = w
	external, issue, err := identityapp.NewMemberTarget(ctx, p.Core.Pool, p.Core.Identity, w.CorpKey(), r.department, r.employeeNo)
	if err != nil {
		return nil, err
	}
	if issue != "" {
		a.issue = issue
		return a, nil
	}
	if !mayCreate && (str(r.provision, "corp") != w.CorpKey() || integer(r.provision, "department") != external) {
		a.issue = "mappingChanged"
		return a, nil
	}
	a.request = r.request(external)
	dept, err := w.Department(ctx, external)
	if err != nil || dept.ID != external {
		a.issue = "department"
		return a, nil
	}
	m, found, err := w.Lookup(ctx, r.employeeNo)
	if err != nil {
		a.issue = "lookup"
		return a, nil
	}
	if mayCreate {
		if found {
			a.issue = "memberConflict"
			return a, nil
		}
		a.state = "sending"
		return a, nil
	}
	if !found {
		a.issue = "notFound"
		return a, nil
	}
	a.observed = m
	if !a.matches() {
		a.issue = "mismatch"
		return a, nil
	}
	if a.state == "unknown" {
		// Even matching name, ID and department do not prove a timed-out create
		// belongs to this attempt. Require an explicit human reconciliation.
		if !attest {
			a.issue = "verifyOwner"
			return a, nil
		}
		a.attested = true
	}
	a.state = "memberReady"
	return a, nil
}

func (p Plugin) provision(ctx context.Context, in c.Input) (c.Output, error) {
	r, err := p.load(ctx, p.Core.Pool, provisionName, str(in, "id"), false)
	if err != nil {
		return c.Output{}, err
	}
	if !r.confirmed() || r.revision != integer(in, "revision") || r.accountID != 0 {
		return c.Output{}, c.Problem("conflict")
	}
	if r.obsolete {
		return c.Output{}, c.Invalid("hrProvisionChanged", "id", "")
	}
	if err = p.liveApproved(ctx, r); err != nil {
		return c.Output{}, err
	}
	a, err := p.prepareAccess(ctx, r, in["verifiedOwnership"] == true)
	if err != nil {
		return c.Output{}, err
	}
	ctx = context.WithValue(ctx, provisionSlot{}, a)
	data, err := p.child(ctx, claimName, c.Input{"id": r.id, "revision": r.revision})
	if err != nil {
		return c.Output{}, err
	}
	if a.send {
		// Only a newly committed claim sets send. Never retry a POST on timeout.
		a.send = false
		err = a.writer.CreateMember(ctx, a.request)
		switch {
		case errors.Is(err, port.ErrMemberUncertain):
			a.state, a.issue = "unknown", "uncertain"
		case err != nil:
			a.state, a.issue = "failed", "rejected"
		default:
			a.state, a.issue = "memberReady", "binding"
			m, found, readErr := a.writer.Lookup(ctx, r.employeeNo)
			a.observed = m
			switch {
			case readErr != nil:
				a.issue = "lookup"
			case !found:
				a.issue = "notFound"
			case !a.matches():
				a.issue = "mismatch"
			default:
				a.bind = true
			}
		}
		receiptCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		data, err = p.child(receiptCtx, receiptName, c.Input{"id": r.id, "revision": data["revision"]})
		if err != nil {
			return c.Output{}, err
		}
	}
	if a.bind {
		data, err = p.child(ctx, bindName, c.Input{"id": r.id, "revision": data["revision"]})
		if err != nil {
			return c.Output{}, err
		}
		a.state, a.issue = "complete", ""
	}
	out := changed(r.id, integer(data, "revision"), "hr.provisioning.checked")
	out.Data = object{"id": r.id, "revision": data["revision"], "state": a.state, "issue": a.issue}
	return out, nil
}

func (p Plugin) accessTask(ctx context.Context, tx pgx.Tx, in c.Input) (record, *accessPlan, error) {
	a, ok := ctx.Value(provisionSlot{}).(*accessPlan)
	if !ok {
		return record{}, nil, c.Problem("forbidden")
	}
	r, err := p.current(ctx, tx, provisionName, in)
	if err != nil {
		return r, nil, err
	}
	if !r.confirmed() || r.accountID != 0 {
		return r, nil, c.Problem("conflict")
	}
	// A receipt must still be recorded if the external request was in flight.
	// Serialize each new claim and local binding with personnel changes.
	meta, _ := gateway.CurrentInvocation(ctx)
	if meta.Capability != receiptName {
		var blocked bool
		err = tx.QueryRow(ctx, `SELECT `+obsoleteAccess+` FROM hr_employees e JOIN hr_onboardings h
            ON e.tenant_id=h.tenant_id AND e.onboarding_id=h.id
            WHERE e.tenant_id=$1 AND e.id=$2 FOR UPDATE OF e`, r.tenant, r.employeeID).Scan(&blocked)
		if err != nil {
			return r, nil, readError(err)
		}
		if blocked {
			return r, nil, c.Invalid("hrProvisionChanged", "id", "")
		}
	}
	return r, a, nil
}

func (p Plugin) claim(service *iam.Service, ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, a, err := p.accessTask(ctx, tx, in)
	if err != nil {
		return c.Output{}, err
	}
	if a.sequence != r.sequence {
		return c.Output{}, c.Problem("conflict")
	}
	if err = r.lockDecision(ctx, tx); err != nil {
		return c.Output{}, err
	}
	if a.issue == "" {
		w, err := p.writer(ctx, tx, r)
		if err != nil {
			return c.Output{}, err
		}
		dept, issue, err := identityapp.NewMemberTarget(ctx, tx, service, w.CorpKey(), r.department, r.employeeNo)
		if err != nil {
			return c.Output{}, err
		}
		if w.CorpKey() != a.writer.CorpKey() || issue != "" || r.request(dept) != a.request {
			return c.Output{}, c.Problem("conflict")
		}
		a.writer = w
		switch a.state {
		case "sending":
			if s := str(r.provision, "state"); s != "pending" && s != "failed" {
				return c.Output{}, c.Problem("conflict")
			}
			r.provision = object{"corp": w.CorpKey(), "department": dept}
			a.send = true
		case "memberReady":
			a.issue = "binding"
			a.bind = true
		default:
			return c.Output{}, c.Problem("conflict")
		}
	}
	return r.persistAccess(ctx, tx, a, "hr.provisioning.claimed")
}
func (p Plugin) receipt(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, a, err := p.accessTask(ctx, tx, in)
	if err != nil {
		return c.Output{}, err
	}
	if str(r.provision, "state") != "sending" {
		return c.Output{}, c.Problem("conflict")
	}
	return r.persistAccess(ctx, tx, a, "hr.provisioning.received")
}
func (p Plugin) bind(service *iam.Service, ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, a, err := p.accessTask(ctx, tx, in)
	if err != nil {
		return c.Output{}, err
	}
	if !a.bind || !a.matches() || r.sequence != a.sequence || str(r.provision, "state") != "memberReady" {
		return c.Output{}, c.Problem("conflict")
	}
	if err = r.lockDecision(ctx, tx); err != nil {
		return c.Output{}, err
	}
	w, err := p.writer(ctx, tx, r)
	if err != nil {
		return c.Output{}, err
	}
	if w.CorpKey() != str(r.provision, "corp") || a.request != r.request(integer(r.provision, "department")) {
		return c.Output{}, c.Problem("conflict")
	}
	id, events, err := identityapp.CreateLinkedMember(ctx, tx, service, w.CorpKey(), r.department, a.observed)
	if err != nil {
		return c.Output{}, err
	}
	r.accountID = id
	a.state, a.issue = "complete", ""
	out, err := r.persistAccess(ctx, tx, a, "hr.provisioning.bound")
	if err != nil {
		return c.Output{}, err
	}
	// Each plugin owns its own event names. Preserve the identity aggregates
	// and payloads while identifying the provisioning transaction that made them.
	for _, event := range events {
		switch event.Type {
		case "identity.account.created":
			event.Type = "hr.provisioning.accountCreated"
		case "identity.departmentMembership.added":
			event.Type = "hr.provisioning.assigned"
		default:
			return c.Output{}, c.Problem("internal")
		}
		out.Events = append(out.Events, event)
	}
	return out, nil
}
func (r record) persistAccess(ctx context.Context, tx pgx.Tx, a *accessPlan, event string) (c.Output, error) {
	r.provision["state"], r.provision["issue"] = a.state, a.issue
	if a.matches() {
		r.provision["activation"] = a.observed.Status
	}
	raw, err := json.Marshal(r.provision)
	if err != nil {
		return c.Output{}, err
	}
	n, err := hrdb.New(tx).RecordProvision(ctx, hrdb.RecordProvisionParams{TenantID: r.tenant, OnboardingID: r.id, ID: r.employeeID, Provision: raw, AccountID: r.accountID})
	if err != nil {
		return c.Output{}, err
	}
	if n != 1 {
		return c.Output{}, c.Problem("conflict")
	}
	return r.store(ctx, tx, event, object{"state": a.state, "issue": a.issue, "attested": a.attested})
}
