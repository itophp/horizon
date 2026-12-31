// Package contracts holds the stable vocabulary of the capability platform:
// definitions, schemas, invocation results and business events. It deliberately
// depends on no storage, transport or AI package, so UI, Agent, Workflow and
// external adapters can share it without dragging in the runtime.
package contracts

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Risk expresses how much damage a wrong execution can do. The policy package
// maps risk and origin to an approval requirement.
type Risk string

const (
	RiskLow      Risk = "low"
	RiskMedium   Risk = "medium"
	RiskHigh     Risk = "high"
	RiskCritical Risk = "critical"
)

// Approval is the human gate a capability needs.
type Approval string

const (
	ApprovalAuto      Approval = "auto"
	ApprovalConfirm   Approval = "confirm"
	ApprovalFourEyes  Approval = "four-eyes"
	ApprovalForbidden Approval = "forbidden"
)

// Origin is the trusted adapter that produced a call. It is never taken from a
// client supplied field; the transport decides it per entry point.
type Origin string

const (
	TagSealedApprovalInput       = "sealed-approval-input"
	TagSeparatePrincipalApproval = "separate-principal-approval"
	TagWorkbenchWrite            = "workbench-write"
	// TagAssistantWrite opts a confirmed workbench action into an explicitly
	// configured interactive assistant. Background profiles never inherit it.
	TagAssistantWrite = "assistant-write"
	TagPrivateContext = "private-context"
	// Interaction protocols implement a particular turn of a user/agent
	// exchange. They do not confer authority over a business operation.
	TagInteractionProtocol = "interaction-protocol"
	// TagSessionRequired describes an executor that checks the active browser
	// session, not just a durable account or role grant.
	TagSessionRequired   = "session-required"
	TagAssistantRequired = "assistant-required"
	// TagRemoteMCPRequired identifies actions that depend on a remote
	// credential context unavailable in a model session or workflow.
	TagRemoteMCPRequired = "remote-mcp-required"
)

const (
	OriginHumanUI    Origin = "human-ui"
	OriginAgent      Origin = "agent"
	OriginWorkflow   Origin = "workflow"
	OriginCapability Origin = "capability"
	OriginAPI        Origin = "api"
	OriginEvent      Origin = "event"
	OriginApproval   Origin = "approval"
	OriginAnonymous  Origin = "anonymous"
	// OriginAutomation identifies scheduled work launched by the runtime.
	// Direct Gateway calls from this origin require a Service credential and
	// a low-risk capability with an explicit origin opt-in.
	OriginAutomation Origin = "automation"
)

// Status is the invocation state machine.
type Status string

const (
	StatusRequested        Status = "requested"
	StatusAwaitingApproval Status = "awaiting_approval"
	StatusExecuting        Status = "executing"
	StatusSucceeded        Status = "succeeded"
	StatusFailed           Status = "failed"
	StatusCancelled        Status = "cancelled"
)

// Idempotency declares whether a write capability requires a caller supplied key
// and how broad the replay window is.
type Idempotency struct {
	Required bool
	Scope    string
}

// Definition is the registered contract of one capability.
type FieldAccess struct {
	Path       string
	Permission string
}

// OrganizationScopedTag identifies an executor that enforces the trusted
// acting organization in its data access, or exposes only that caller.
const OrganizationScopedTag = "organization-scoped"

// Discovery contains optional search vocabulary owned by the capability.
// It is never part of a public schema, policy, workflow hash or model prompt.
type Discovery struct {
	Keywords []string
	Examples []string
}

// ChoiceProjection opts a read into interactive disambiguation. Only these
// public item fields can be shown, after repeating the original authorized read.
type ChoiceProjection struct {
	Key, Label, Hint string
	// Target pins a dependent action and Scope binds it to the original resource.
	Target, Scope string
}

// CredentialProof binds a secure form to a registered, session-scoped
// verifier. Fields maps verifier inputs to original public input keys.
type CredentialProof struct {
	Capability, Version, Operation string
	Fields                         map[string]string `json:",omitempty"`
}

type Definition struct {
	Choice    ChoiceProjection `json:"-"`
	Discovery Discovery        `json:"-"`
	// Installation/Application are deployment-owned activation references, never client authority.
	AllowedOrigins    []Origin
	Installation      string
	Application       string
	InputAccess       []FieldAccess
	OutputAccess      []FieldAccess
	CredentialProof   *CredentialProof `json:",omitempty"`
	SecureInputFields []string         `json:",omitempty"`
	Layer             Layer
	Kind              Kind
	Reads             []string
	Writes            []string
	Effect            Effect
	RetrySafe         bool
	Name              string
	Version           string
	Title             string
	Description       string
	Domain            string
	Entity            string
	// Entities lists every business object this capability reads or writes, the
	// primary Entity first. Empty means the capability touches exactly one
	// entity, which keeps single-entity capabilities unchanged.
	Entities []string
	Input    *Schema
	Output   *Schema
	// Permission names the capability's policy group: the scope and temporary
	// eligibility policy declared by the owning module, and the key a plugin
	// manifest must reference. It is never the grant a caller holds; the
	// grantable permission point of a capability is its own name, see
	// Authority. Inherent member access requires an explicit Authorization.
	Permission    string
	Authorization Authorization `json:",omitempty"`
	Risk          Risk
	Approval      Approval
	Idempotency   Idempotency
	// SuccessEvents must be produced by the executor in Output.Events. They are
	// declared so the registry can validate and so UI/tooling can show the
	// closed loop before the capability ever runs.
	SuccessEvents []string
	// ObjectKey names the ID namespace within Entity. Both the producing
	// action and a read that resolves its aggregate ID must opt in. Two
	// record kinds in one table need distinct keys, even for a shared event.
	ObjectKey string `json:",omitempty"`
	// ReadEvents narrows an object query to the lifecycle stages at which
	// that projection exists, e.g. a record available only after confirmation.
	ReadEvents []string `json:",omitempty"`
	// ObjectEvents is the subset whose aggregate is Entity and whose ID
	// addresses that object. Batch receipts, other aggregates and events
	// without a stable object key must not be used for object lookups.
	// A deletion cannot be resolved through a live-record read.
	ObjectEvents []string `json:",omitempty"`
	Tags         []string
	Executor     string
	// WorkflowHash is assigned by deployment assembly from the resolved workflow.
	WorkflowHash string `json:"-"`
	ReadOnly     bool
	// TransientResult omits result data from persistence and replay. Writes
	// still use idempotency keys to prevent duplicate side effects.
	TransientResult bool
	// Loggable lists input fields allowed into the audit projection. Everything
	// else is replaced by the payload digest.
	Loggable                   []string
	DelegationResourceID       string   `json:",omitempty"`
	DelegationBindingType      string   `json:",omitempty"`
	DelegationBindingAttribute string   `json:",omitempty"`
	ResourceAttributeID        string   `json:",omitempty"`
	RowFilterAttributes        []string `json:",omitempty"`
	MachineCallable            bool     `json:",omitempty"`
}

// Key identifies a capability version.
func (d Definition) Key() string { return d.Name + "@" + d.Version }

// Authority is the permission a caller must hold to invoke this capability:
// the capability's own name, so every capability is the finest grantable
// permission point. It is empty exactly when Permission is empty.
func (d Definition) Authority() string {
	if d.Permission == "" {
		return ""
	}
	return d.Name
}

// ToolName is the model facing name. Chat completion tool names only accept word
// characters, so the dotted capability name is flattened.
func (d Definition) ToolName() string {
	name := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			return r
		default:
			return '_'
		}
	}, d.Name)
	name = strings.Trim(name, "_")
	if len(name) > 64 {
		name = name[:64]
	}
	return name
}

// Input is a decoded argument object.
type Input map[string]any

// Event is a business fact produced by a successful capability.
type Event struct {
	Type          string
	AggregateType string
	AggregateID   string
	Payload       map[string]any
}

// Output is what an executor returns on success.
type Output struct {
	Data    any
	Summary string
	Events  []Event
}

// Result is the uniform invocation result returned to every caller.
type Result struct {
	InvocationID string           `json:"invocationId"`
	Status       Status           `json:"status"`
	Data         any              `json:"data,omitempty"`
	EventIDs     []string         `json:"eventIds"`
	ApprovalID   int64            `json:"approvalId,omitempty"`
	ErrorCode    string           `json:"errorCode,omitempty"`
	Issue        *ValidationIssue `json:"issue,omitempty"`
	TraceID      string           `json:"traceId"`
	Replayed     bool             `json:"replayed,omitempty"`
}

// Executor runs a capability outside a caller supplied transaction. Existing
// domain services own their transactions this way.
type Executor func(ctx context.Context, in Input) (Output, error)

// TxExecutor runs inside the gateway transaction, which lets the executor write
// business data and outbox events in one commit. New modules should prefer it.
type TxExecutor func(ctx context.Context, tx pgx.Tx, in Input) (Output, error)

// RowPredicate restricts a trusted resource attribute to an exact value.
// Each predicate is required. The executor maps attributes to fixed SQL and
// binds values as parameters before selecting, counting or exporting rows.
type RowPredicate struct {
	Attribute string `json:"attribute"`
	Equals    string `json:"equals"`
}

var rowFilterName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,199}$`)

func ValidRowFilterName(name string) bool { return rowFilterName.MatchString(name) }

type ScopedTxExecutor func(context.Context, pgx.Tx, Input, []RowPredicate) (Output, error)

type RuntimeReference struct {
	ApplicationVersion, DefinitionDigest   string
	CatalogRevision                        int64
	ApplicationID, PageID, MetadataVersion string
	InstallationRevision                   int64
}
type Activation struct {
	Installation string
	Application  string
}
type Handler struct {
	NeedsProof func(context.Context, string, Input) (bool, error)
	// ActivationSources resolves only trusted static catalog references from a validated input.
	ActivationSources func(Input) ([]Activation, error)
	Execute           Executor
	ExecuteTx         TxExecutor
	ExecuteScopedTx   ScopedTxExecutor
}

func (h Handler) Matches(definition Definition) bool {
	executors := 0
	for _, present := range []bool{h.Execute != nil, h.ExecuteTx != nil, h.ExecuteScopedTx != nil} {
		if present {
			executors++
		}
	}
	if _, owned := definition.WorkflowExecutorRef(); owned {
		return executors == 0
	}
	return executors == 1 && (len(definition.RowFilterAttributes) > 0) == (h.ExecuteScopedTx != nil)
}

// Caller is the resolved subject of a call. It is built from a trusted
// principal, never from request bodies.
type Caller struct {
	TenantID  string
	AccountID int64
	Admin     bool
	// Machine identifies an independently authorized machine credential.
	Machine bool
	// RestrictAdmin requires even administrators to use their resolved catalog grants.
	RestrictAdmin bool
	Grants        []string
}

// Allowed reports whether the caller holds the permission a capability needs.
func (c Caller) Allowed(permission string) bool {
	if permission == "" {
		return true
	}
	if c.Admin && !c.RestrictAdmin {
		return true
	}
	for _, granted := range c.Grants {
		if granted == permission {
			return true
		}
	}
	return false
}

// Redact projects arguments for the audit trail.
func (d Definition) Redact(in Input) map[string]any {
	out := map[string]any{}
	for _, key := range d.Loggable {
		value, ok := in[key]
		var field *Schema
		if d.Input != nil {
			field = d.Input.Properties[key]
		}
		if !ok || d.Input != nil && d.Input.BusinessData || confidentialField(key, field) || field.HasSensitiveFields() || field.NeedsConfidentialInput(value) {
			continue
		}
		if text, isText := value.(string); isText {
			if len([]rune(text)) > 200 {
				text = string([]rune(text)[:200])
			}
			out[key] = text
			continue
		}
		out[key] = value
	}
	return out
}

// Digest binds idempotency and approvals to the exact payload.
func Digest(in Input) string {
	raw, err := json.Marshal(in)
	if err != nil {
		raw = []byte("{}")
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Validate checks the declared preconditions of a definition.
//
// The error is a stable code because callers map it onto a transport response.
// Tooling that has to tell a human what is wrong uses Problems instead.
func (d Definition) Validate() error {
	if err := d.validateAccess(); err != nil {
		return err
	}
	if problems := d.Problems(); len(problems) > 0 {
		return fmt.Errorf("%w: %s", Invalid("definitionContract", "definition", ""), problems[0])
	}
	return nil
}

// Problems lists every declaration mistake with a reason that names the field,
// so a failed startup or a failed check says which capability to fix.
func (d Definition) Problems() []string {
	var out []string
	out = append(out, d.authorizationProblems()...)
	out = append(out, d.taxonomyProblems()...)
	out = append(out, d.workflowExecutorProblems()...)
	if !d.IsInteractionProtocol() && !slices.Contains(d.Tags, TagRemoteMCPRequired) &&
		slices.Contains(d.AllowedOrigins, OriginAgent) != slices.Contains(d.AllowedOrigins, OriginHumanUI) {
		out = append(out, "business actions must share human and Agent origins")
	}
	if len(d.SecureInputFields) > 0 && !d.validSecureInput() {
		out = append(out, "secure input requires an idempotent atomic write with required confidential string fields and a public result")
	}
	if d.AllowsAnonymous() {
		if len(d.AllowedOrigins) != 1 || d.Layer != LayerAtomic || d.Permission != "" ||
			d.Risk != RiskLow || d.Approval != ApprovalAuto || d.MachineCallable ||
			d.ResourceAttributeID != "" || len(d.RowFilterAttributes) != 0 || d.Output == nil {
			out = append(out, "anonymous capabilities require a dedicated atomic, low-risk, auto-approved definition with an explicit output schema")
		}
		for _, tag := range d.Tags {
			if tag == "system-only" || tag == "internal-only" || tag == "durable-system" ||
				tag == "platform-operator" || tag == OrganizationScopedTag || strings.HasPrefix(tag, "parent:") {
				out = append(out, "anonymous origin is incompatible with tag "+tag)
			}
		}
	}
	if d.TransientResult && !d.ReadOnly && d.Layer != LayerAtomic {
		out = append(out, "transient writes must be atomic")
	}
	if len(d.RowFilterAttributes) > 0 {
		if !d.TransientResult || d.Layer != LayerAtomic || d.Entity == "" {
			out = append(out, "row filters require a transient atomic resource")
		}
		seen := map[string]bool{}
		for _, name := range d.RowFilterAttributes {
			if !ValidRowFilterName(name) || seen[name] {
				out = append(out, "invalid or duplicate row filter attribute "+name)
			}
			seen[name] = true
		}
	}
	if d.DelegationBindingType != "" || d.DelegationBindingAttribute != "" {
		if !d.MachineCallable || d.DelegationResourceID == "" ||
			!ValidRowFilterName(d.DelegationBindingType) || !ValidRowFilterName(d.DelegationBindingAttribute) {
			out = append(out, "a delegated binding requires a machine-callable resource, binding type and resource attribute")
		}
		if d.ResourceAttributeID != "" && d.ResourceAttributeID != d.DelegationResourceID {
			out = append(out, "attribute and delegation selectors must identify the same bound resource")
		}
	}
	if d.Name == "" || d.Version == "" {
		out = append(out, "name and version are required")
	}
	if d.Input == nil || d.Input.Type != "object" {
		out = append(out, "input must be an object schema")
	}
	if d.Input != nil {
		for _, field := range []struct{ name, selector string }{
			{"delegation resource", d.DelegationResourceID},
			{"attribute resource", d.ResourceAttributeID},
		} {
			if field.selector == "" {
				continue
			}
			property := d.Input.Properties[field.selector]
			if d.Entity == "" || property == nil || property.Type != "integer" || !slices.Contains(d.Input.Required, field.selector) {
				out = append(out, field.name+" must be a required integer input selecting the primary entity")
			}
		}
	}
	if d.Risk != RiskLow && d.Risk != RiskMedium && d.Risk != RiskHigh && d.Risk != RiskCritical {
		out = append(out, "risk must be low, medium, high or critical")
	}
	if d.Approval != ApprovalAuto && d.Approval != ApprovalConfirm && d.Approval != ApprovalFourEyes && d.Approval != ApprovalForbidden {
		out = append(out, "approval must be auto, confirm, four-eyes or forbidden")
	}
	if !d.ReadOnly && !d.Idempotency.Required {
		// A write that cannot be replayed safely must not be exposed as a tool.
		out = append(out, "write capabilities require an idempotency key")
	}
	if d.Choice != (ChoiceProjection{}) && !d.validChoiceProjection() {
		out = append(out, "choice projection requires a public, replayable low risk read with an integer key and string label")
	}
	if len(d.SuccessEvents) == 0 && !d.ReadOnly {
		out = append(out, "write capabilities must declare at least one success event")
	}
	if d.ObjectKey != "" {
		if d.Entity == "" || strings.TrimSpace(d.ObjectKey) != d.ObjectKey {
			out = append(out, "an object key requires an entity and a nonblank namespace")
		}
		if d.ReadOnly {
			var id *Schema
			if d.Input != nil {
				id = d.Input.Properties["id"]
			}
			if id == nil || (id.Type != "string" && id.Type != "integer") {
				out = append(out, "object queries require a string or integer id")
			}
		} else if len(d.ObjectEvents) == 0 {
			out = append(out, "an object producer must declare its addressable events")
		}
	}
	for _, event := range d.ReadEvents {
		if !d.ReadOnly || d.ObjectKey == "" || event == "" {
			out = append(out, "read events require a keyed object query and named events")
		}
	}
	for _, event := range d.ObjectEvents {
		if event == "" || d.ReadOnly || d.ObjectKey == "" || !containsName(d.SuccessEvents, event) {
			out = append(out, "object events require a write with an object key and a declared success event")
		}
	}
	if len(d.Entities) > 0 && !containsName(d.Entities, d.Entity) {
		// The primary entity must be part of the declared set, otherwise the
		// permission projection and the audit trail disagree about the object.
		out = append(out, "primary entity "+d.Entity+" is not listed in Entities")
	}
	return out
}

// EntityNames returns every entity the capability touches.
func (d Definition) EntityNames() []string {
	if len(d.Entities) == 0 {
		if d.Entity == "" {
			return nil
		}
		return []string{d.Entity}
	}
	return d.Entities
}

func containsName(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// SortedDefinitions returns a stable copy ordered by name and version.
func SortedDefinitions(definitions []Definition) []Definition {
	out := append([]Definition{}, definitions...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Name == out[j].Name {
			return out[i].Version < out[j].Version
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// AllowsAnonymous reports the explicit opt-in to the anonymous endpoint.
func (d Definition) AllowsAnonymous() bool {
	return slices.Contains(d.AllowedOrigins, OriginAnonymous)
}

// AllowsOrigin is a declaration filter, never a replacement for Gateway policy.
func (d Definition) IsInteractionProtocol() bool {
	return slices.Contains(d.Tags, TagInteractionProtocol)
}

// BusinessOrigin is used only for entry authorization. Audit, task binding,
// external credential transport and proof of user participation keep the origin.
func (d Definition) BusinessOrigin(origin Origin) Origin {
	if origin == OriginAgent && !d.IsInteractionProtocol() && !slices.Contains(d.Tags, TagRemoteMCPRequired) {
		return OriginHumanUI
	}
	return origin
}

func (d Definition) AllowsOrigin(origin Origin) bool {
	return slices.Contains(d.AllowedOrigins, origin) || (origin != OriginAnonymous && len(d.AllowedOrigins) == 0)
}

func (d Definition) validChoiceProjection() bool {
	if !d.ReadOnly || d.Risk != RiskLow || d.Approval != ApprovalAuto || d.Input == nil || d.Output == nil || d.Input.HasConfidentialFields() || d.Output.HasConfidentialFields() || !strings.Contains(d.Choice.Target, "@") || !slices.Contains(d.Input.Required, d.Choice.Scope) {
		return false
	}
	items := d.Output.Properties["items"]
	if items == nil || items.Type != "array" || items.Items == nil {
		return false
	}
	fields := items.Items.Properties
	if fields[d.Choice.Key] == nil || fields[d.Choice.Key].Type != "integer" || fields[d.Choice.Label] == nil || fields[d.Choice.Label].Type != "string" {
		return false
	}
	if d.Choice.Hint != "" && (fields[d.Choice.Hint] == nil || fields[d.Choice.Hint].Type != "string") {
		return false
	}
	for name := range d.Input.Properties {
		if !slices.Contains(d.Loggable, name) {
			return false
		}
	}
	return true
}
