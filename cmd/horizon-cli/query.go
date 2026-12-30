package main

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/workflow/spec"
)

// Discovery filters run on registered definitions before any fields are removed.
type catalogQuery struct {
	kind, target, search, id string
	domain, layer, risk      string
	readOnly, full           bool
	format                   string
	fields                   []string
}

var identityFields = []string{"kind", "id", "version"}
var summaryFields = []string{"title", "description", "route", "tags"}
var capabilityFields = []string{"domain", "layer", "risk", "readOnly", "executor", "authorization", "permission", "approval"}

func parseQuery(name string, args []string, out output) (catalogQuery, error) {
	var q catalogQuery
	switch name {
	case "refs":
		if len(args) == 0 {
			return q, fmt.Errorf("expected capability:<name[@version]>")
		}
		key, ok := strings.CutPrefix(args[0], "capability:")
		if !ok || key == "" {
			return q, fmt.Errorf("expected capability:<name[@version]>")
		}
		q.target, args = key, args[1:]
	case "search":
		if len(args) == 0 || strings.TrimSpace(args[0]) == "" || args[0] == "--jsonl" || args[0] == "--table" {
			return q, fmt.Errorf("usage: horizon-cli search <query> [--json | --jsonl | --table]")
		}
		q.search, args = args[0], args[1:]
	case "catalog":
	default:
		q.kind = name
	}

	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard) // main reports the error once, on stderr.
	lines := flags.Bool("jsonl", false, "one JSON record per line")
	table := flags.Bool("table", false, "human-readable table")
	filter := func(key string, dest *string) {
		flags.Func(key, "filter by "+key, func(value string) error {
			if strings.TrimSpace(value) == "" || strings.HasPrefix(value, "--") {
				return fmt.Errorf("--%s requires a value", key)
			}
			*dest = value
			return nil
		})
	}
	if name != "refs" {
		flags.BoolVar(&q.full, "full", false, "include definitions")
		flags.Func("fields", "select summary fields", q.selectFields)
		filter("id", &q.id)
		if name != "search" {
			filter("search", &q.search)
		}
		if q.kind == "" || q.kind == "capability" {
			filter("domain", &q.domain)
			filter("layer", &q.layer)
			filter("risk", &q.risk)
			flags.BoolVar(&q.readOnly, "read-only", false, "only read-only capabilities")
		}
	}
	if err := flags.Parse(args); err != nil {
		return q, fmt.Errorf("%w, see horizon-cli %s --help", err, name)
	}
	if flags.NArg() != 0 {
		return q, fmt.Errorf("unexpected %s argument %q, see horizon-cli %s --help", name, flags.Arg(0), name)
	}
	if *lines && *table || out.json && (*lines || *table) {
		return q, fmt.Errorf("choose one output format: --json, --jsonl or --table")
	}
	if q.full && (*table || len(q.fields) > 0) {
		return q, fmt.Errorf("--full cannot be combined with --table or --fields. Use --json or --jsonl")
	}
	q.search = strings.ToLower(q.search)
	if q.filtersCapabilities() {
		// A capability-only search need not assemble every application and page.
		q.kind = "capability"
	}
	switch {
	case *lines:
		q.format = "jsonl"
	case *table || !out.json && !out.piped && !q.full:
		q.format = "table"
	default:
		q.format = "json"
	}
	return q, nil
}

func (q *catalogQuery) selectFields(value string) error {
	available := summaryFields
	if q.kind == "" || q.kind == "capability" {
		available = slices.Concat(summaryFields, capabilityFields)
	}
	q.fields = slices.Clone(identityFields)
	for field := range strings.SplitSeq(value, ",") {
		field = strings.TrimSpace(field)
		if slices.Contains(q.fields, field) {
			continue
		}
		if !slices.Contains(available, field) {
			return fmt.Errorf("unknown field %q, choose from %s", field, strings.Join(slices.Concat(identityFields, available), ","))
		}
		q.fields = append(q.fields, field)
	}
	return nil
}

func (q catalogQuery) filtersCapabilities() bool {
	return q.domain != "" || q.layer != "" || q.risk != "" || q.readOnly
}

func (q catalogQuery) matches(e item) bool {
	if q.id != "" && q.id != e.ID {
		return false
	}
	if q.filtersCapabilities() {
		d, ok := e.Definition.(contracts.Definition)
		if !ok || q.readOnly && !d.ReadOnly ||
			q.domain != "" && d.Domain != q.domain ||
			q.layer != "" && string(d.Layer) != q.layer ||
			q.risk != "" && string(d.Risk) != q.risk {
			return false
		}
	}
	if q.search == "" {
		return true
	}
	text := strings.Join([]string{e.Kind, e.ID, e.Title, e.Description, e.Route, strings.Join(e.Tags, " ")}, " ")
	return strings.Contains(strings.ToLower(text), q.search)
}

func loadEntry(kind, ref string) (item, error) {
	c, _, err := loadCatalogKind(kind)
	if err != nil {
		return item{}, err
	}
	return findItem(c.Items, kind, ref)
}

func inspectEntry(kind string, args []string, out output) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "--") {
		return fmt.Errorf("usage: horizon-cli %s get <id[@version]> [--json]", kind)
	}
	sections := args[1:]
	for _, section := range sections {
		if kind == "capability" && (section == "--input" || section == "--output" || section == "--policy") ||
			kind == "workflow" && section == "--steps" {
			continue
		}
		return fmt.Errorf("unsupported %s get option %q, see horizon-cli %s --help", kind, section, kind)
	}
	e, err := loadEntry(kind, args[0])
	if err != nil {
		return err
	}
	if len(sections) == 0 {
		return out.writeJSON(e)
	}
	return out.writeJSON(e.sections(sections))
}

func (e item) identity() map[string]any {
	return map[string]any{"kind": e.Kind, "id": e.ID, "version": e.Version}
}

func (e item) sections(flags []string) map[string]any {
	result := e.identity()
	for _, flag := range flags {
		switch flag {
		case "--input":
			result["input"] = e.Definition.(contracts.Definition).Input
		case "--output":
			result["output"] = e.Definition.(contracts.Definition).Output
		case "--policy":
			result["policy"] = declaredPolicy(e.Definition.(contracts.Definition))
		case "--steps":
			result["steps"] = e.Definition.(spec.Definition).Steps
		}
	}
	return result
}

// These are registered constraints. The offline catalog cannot evaluate a caller's grants.
func declaredPolicy(d contracts.Definition) map[string]any {
	policy := map[string]any{
		"authorization": d.AuthorizationMode(), "permission": d.Permission, "authority": d.Authority(), "allowedOrigins": d.AllowedOrigins,
		"risk": d.Risk, "approval": d.Approval, "readOnly": d.ReadOnly, "idempotency": d.Idempotency,
		"effect": d.Effect, "retrySafe": d.RetrySafe, "machineCallable": d.MachineCallable,
		"inputAccess": d.InputAccess, "outputAccess": d.OutputAccess, "secureInputFields": d.SecureInputFields, "requiresSecureExchange": d.RequiresSecureExchange(), "credentialProof": d.CredentialProof,
		"transientResult": d.TransientResult, "loggable": d.Loggable,
	}
	if d.DelegationResourceID != "" {
		policy["delegationResourceId"] = d.DelegationResourceID
	}
	if d.DelegationBindingType != "" {
		policy["delegationBindingType"] = d.DelegationBindingType
		policy["delegationBindingAttribute"] = d.DelegationBindingAttribute
	}
	if d.ResourceAttributeID != "" {
		policy["resourceAttributeId"] = d.ResourceAttributeID
	}
	if len(d.RowFilterAttributes) > 0 {
		policy["rowFilterAttributes"] = d.RowFilterAttributes
	}
	return policy
}
