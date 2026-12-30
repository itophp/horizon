package usage

import (
	"context"
	"log/slog"
	"strings"

	"horizon/foundation/ai/configuration"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

// Names have a distinct authorization boundary from usage and message bodies.
// Load the tenant catalog at most once per capability invocation, never by row.
type usageNames struct {
	versions map[string]configuration.PublishedAgentOption
	admin    bool
	status   string
	err      error
}

func userProjection(ctx context.Context) bool {
	meta, ok := gateway.CurrentInvocation(ctx)
	origin := meta.AuthorizationOrigin()
	return ok && (origin == contracts.OriginHumanUI || origin == contracts.OriginAgent)
}

func loadNames(ctx context.Context, core *governance.Core, p *identity.Principal) usageNames {
	admin := p.HasTenantWideGrant("ai.config.read")
	if !userProjection(ctx) || (!admin && !p.Can("assistant:use")) {
		return usageNames{status: "restricted"}
	}
	agents, err := configuration.UsageAgents(ctx, core.Q, p.TenantID)
	if err != nil {
		slog.Error("AI usage Agent catalog unavailable")
		return usageNames{status: "error", err: err}
	}
	names := usageNames{versions: make(map[string]configuration.PublishedAgentOption, len(agents)), admin: admin}
	for _, agent := range agents {
		names.versions[agent.Ref] = agent
	}
	return names
}

func (n usageNames) label(id, version, origin, source string) (string, string) {
	switch {
	case source == "direct":
		return "", "direct"
	case id == "":
		return "", "unrecorded"
	case id == "workspace_agent":
		return "", "builtin"
	case origin == "workflow" && strings.Contains(id, "/"):
		// Older workflow rows carry a workflow/step pair, not a catalog ID.
		return "", "workflow"
	case n.status != "":
		return "", n.status
	}
	a, ok := n.versions[id+"@"+version]
	if a.SceneOnly && !n.admin {
		return "", "restricted"
	}
	name := strings.TrimSpace(a.Name)
	if !ok || name == "" || name == id || name == a.Ref {
		return "", "unverified"
	}
	return name, "published"
}

func (n usageNames) project(out map[string]any, id, version, origin, source string) {
	name, status := n.label(id, version, origin, source)
	out["agentNameStatus"] = status
	if name != "" {
		out["agentName"] = name
	}
	if status == "restricted" || status == "error" {
		for _, key := range []string{"agent", "runAgent", "dimension"} {
			if out[key] == id {
				out[key] = ""
			}
		}
	}
}

// A missing/unnamed version may be shown by this filter. A version hidden
// from the viewer must never be mistaken for a historical naming problem.
func (n usageNames) excludedRefs() []string {
	refs := make([]string, 0, len(n.versions))
	for ref := range n.versions {
		id, version, _ := strings.Cut(ref, "@")
		if _, status := n.label(id, version, "", ""); status != "unverified" {
			refs = append(refs, ref)
		}
	}
	return refs
}

func (n usageNames) bucket(out map[string]any, row dbgen.AIModelUsageBucketsRow, group string) {
	out["agentCount"], out["versionCount"] = row.AgentCount, row.VersionCount
	out["directRequests"], out["unattributedRequests"] = row.DirectRequests, row.UnattributedRequests
	switch {
	case row.AgentCount > 1:
		out["agentNameStatus"] = "multiple"
	case row.DirectRequests == row.Requests:
		out["agentNameStatus"] = "direct"
	default:
		version := row.RunVersion
		if group == "agent" {
			version = row.LabelVersion
		}
		if group == "run" && row.VersionCount > 1 {
			out["agentNameStatus"] = "multiple"
			delete(out, "runAgent")
			return
		}
		n.project(out, row.RunAgent, version, row.RunOrigin, "")
	}
}

func agentOptions(ctx context.Context, core *governance.Core, p *identity.Principal, q dbgen.AIModelUsageBucketsParams, in contracts.Input) (any, error) {
	names := loadNames(ctx, core, p)
	if names.err != nil {
		return nil, governance.PublicError(names.err)
	}
	refs := make([]string, 0, len(names.versions))
	for ref, a := range names.versions {
		if !a.SceneOnly || names.admin {
			refs = append(refs, ref)
		}
	}
	rows, err := core.Q.AIModelUsageAgentOptions(ctx, dbgen.AIModelUsageAgentOptionsParams{
		Tenant: q.Tenant, TenantWide: q.TenantWide, Account: q.Account, Binding: q.Binding,
		Organization: q.Organization, Portal: q.Portal, FromAt: q.FromAt, ToAt: q.ToAt, AgentFilter: q.AgentFilter, AgentRefs: refs,
	})
	if err != nil {
		return nil, err
	}
	selected, keyword := str(in, "selected"), strings.ToLower(strings.TrimSpace(str(in, "keyword")))
	items := make([]map[string]any, 0, 40)
	seen := map[string]bool{}
	for _, row := range rows {
		name, status := names.label(row.Agent, row.AgentVersion, "", "")
		if seen[row.Agent] || (status != "published" && status != "builtin") {
			continue
		}
		if row.Agent != selected && status != "builtin" && !strings.Contains(strings.ToLower(name), keyword) {
			continue
		}
		seen[row.Agent] = true
		option := map[string]any{"value": row.Agent, "label": name, "agentNameStatus": status}
		if row.Agent == selected {
			items = append([]map[string]any{option}, items...)
		} else if len(items) < 40 {
			items = append(items, option)
		}
	}
	return map[string]any{"items": items[:min(40, len(items))]}, nil
}
