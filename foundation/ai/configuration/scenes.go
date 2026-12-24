package configuration

import (
	"context"
	"encoding/json"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"maps"
	"slices"
	"strconv"
	"strings"
)

const WorkbenchSlot = "workbench:default"
const BrowserSlot = "assistant:browser"
const ChatSlot = "assistant:chat"
const KnowledgeSlot = "knowledge:answer"

var standardSlots = []string{WorkbenchSlot, BrowserSlot, ChatSlot, KnowledgeSlot, "component:table-column", "component:detail-analysis", "component:form-assistant", "component:batch-import", "component:mail-analysis"}

func validScene(slot string) bool {
	if slices.Contains(standardSlots, slot) {
		return true
	}
	kind, key, ok := strings.Cut(slot, ":")
	if !ok || strings.HasSuffix(slot, ":") || !agentSlotPattern.MatchString(slot) {
		return false
	}
	if (kind == "workflow" || kind == "graph") && slices.Contains(strings.Split(key, "/"), "") {
		return false
	}
	switch kind {
	case "component", "automation", "event":
		return true
	case "workflow":
		return strings.Count(key, "/") == 2
	case "graph":
		return strings.Count(key, "/") == 1
	}
	return false
}

// UsageAgents only projects immutable version labels. The caller applies its
// directory permissions to the versions found in an authorized result set.
func UsageAgents(ctx context.Context, q *dbgen.Queries, tenant string) ([]PublishedAgentOption, error) {
	catalog, err := loadAgents(ctx, q, tenant)
	if err != nil {
		return nil, err
	}
	out := make([]PublishedAgentOption, 0, len(catalog.Agents))
	for _, a := range catalog.Agents {
		out = append(out, PublishedAgentOption{Ref: a.Ref(), Name: a.Name, Version: a.Version, SceneOnly: a.SceneOnly})
	}
	return out, nil
}

func (c AgentCatalog) sceneInventory(ctx context.Context, q *dbgen.Queries, p *identity.Principal, slots []string) ([]map[string]any, error) {
	names := map[string]string{}
	events, err := q.AgentTriggerScenes(ctx, p.TenantID)
	if err != nil {
		return nil, err
	}
	for _, event := range events {
		names["event:"+event.PolicyID] = event.EventType
	}
	if p.Can("automation:read") {
		tasks, err := q.AgentTaskScenes(ctx, dbgen.AgentTaskScenesParams{TenantID: p.TenantID, OwnerID: p.Account.ID, DepartmentID: p.Account.DepartmentID, BindingID: p.IdentityBindingID})
		if err != nil {
			return nil, err
		}
		for _, task := range tasks {
			names["automation:"+strconv.FormatInt(task.ID, 10)] = task.Name
		}
	}
	if !p.Can("applications:read") {
		return c.scenes(slots, names), nil
	}
	published, err := q.RuntimePublishedDefinitions(ctx, p.TenantID)
	if err != nil {
		return nil, err
	}
	var fixed []map[string]any
	seen := make(map[string]bool)
	for _, row := range published {
		var app ar.ApplicationV2
		if err = json.Unmarshal(row.Definition, &app); err != nil {
			return nil, err
		}
		if app.Protocol == nil {
			continue
		}
		for _, page := range app.Protocol.Pages {
			ar.VisitAIAgentBindings(page.Root, func(slot, ref string) {
				if slot != "" && !seen[page.Route+"|"+slot] {
					seen[page.Route+"|"+slot] = true
					if names[slot] != "" {
						names[slot] += " · "
					}
					names[slot] += page.Route
				}
				key := "fixed:" + app.ID + "/" + page.ID + "/" + ref
				if ref != "" && !seen[key] {
					seen[key] = true
					fixed = append(fixed, map[string]any{"slot": key, "kind": "component", "name": page.Route, "ref": ref, "required": true, "fixed": true})
				}
			})
		}
	}
	return append(c.scenes(slots, names), fixed...), nil
}

func sceneSchema() *contracts.Schema {
	return contracts.Object(map[string]*contracts.Schema{
		"slot": contracts.Text(), "name": contracts.Text(), "kind": contracts.Text(), "ref": contracts.Text(), "required": contracts.Bool(), "fixed": contracts.Bool(),
	}, "slot", "name", "kind", "required")
}

func (c AgentCatalog) scenes(slots []string, names map[string]string) []map[string]any {
	for _, slot := range standardSlots {
		names[slot] = ""
	}
	for _, slot := range slots {
		_, key, _ := strings.Cut(slot, ":")
		names[slot] = strings.NewReplacer("-", " ", "_", " ", "/", " · ").Replace(key)
	}
	for slot := range c.Bindings {
		if _, ok := names[slot]; !ok {
			names[slot] = ""
		}
	}
	out := make([]map[string]any, 0, len(names))
	for _, slot := range slices.Sorted(maps.Keys(names)) {
		kind, _, _ := strings.Cut(slot, ":")
		ref, migrated := c.Bindings[slot]
		item := map[string]any{"slot": slot, "name": names[slot], "kind": kind, "required": migrated || kind == "component"}
		if ref != "" {
			item["ref"] = ref
		}
		out = append(out, item)
	}
	return out
}
