package orchestration

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"horizon/foundation/ai/configuration"
	"horizon/foundation/ai/usage"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

func workflowScene(d Definition, step string) string {
	return d.Name + "/" + d.Version + "/" + step
}

func graphSlot(ref string) string {
	return "graph:" + strings.Replace(ref, "@", "/", 1)
}

// AgentSlots includes private execution plans as well as standalone flows.
// A graph shared by several workflows has one binding per graph version.
func AgentSlots(definitions []Definition, graphs []GraphDefinition) []string {
	var slots []string
	for _, d := range definitions {
		for _, s := range d.Steps {
			if s.Agent != nil {
				slots = append(slots, "workflow:"+workflowScene(d, s.ID))
			}
		}
	}
	for _, g := range graphs {
		slots = append(slots, graphSlot(g.Key()))
	}
	slices.Sort(slots)
	return slots
}

// Only references and non-secret fingerprints enter the sealed checkpoint.
// An absent pin keeps the original inline step, including runs accepted before
// a scene was first bound. Resuming a run never selects a new binding.
type agentPin struct {
	Ref                string `json:"ref"`
	ModelConfiguration string `json:"modelConfiguration"`
}

func (m manifest) agentSlot(s Step) string {
	if s.Graph != nil {
		return graphSlot(s.Graph.Ref)
	}
	return "workflow:" + workflowScene(m.Definition, s.ID)
}

func (m *manifest) pinAgents(ctx context.Context, core *governance.Core, p *identity.Principal) error {
	for _, s := range m.Definition.Steps {
		if s.Agent == nil && s.Graph == nil {
			continue
		}
		slot := m.agentSlot(s)
		if _, exists := m.AgentPins[slot]; exists {
			continue
		}
		agent, bound, err := configuration.ResolveAgent(ctx, core, p.TenantID, slot, "")
		if err != nil {
			return err
		}
		if !bound {
			continue
		}
		cfg, err := core.ResolveAgentModel(ctx, p, governance.ModelWorkflow, agent.ModelProfile)
		if err != nil {
			return err
		}
		if m.AgentPins == nil {
			m.AgentPins = make(map[string]agentPin)
		}
		m.AgentPins[slot] = agentPin{Ref: agent.Ref(), ModelConfiguration: modelDigest(cfg)}
	}
	return nil
}

type modelBinding struct {
	profile, digest string
}

type modelBindingKey struct{}

func modelDigest(cfg governance.AIModel) string {
	return gateway.AIModelConfiguration(cfg.ProviderID, cfg.Profile, cfg.Protocol, cfg.Name, cfg.BaseURL)
}

// ResolveModel rechecks the route before the model factory creates a client.
// A credential rotation can proceed, but a changed endpoint or model cannot.
func ResolveModel(ctx context.Context, core *governance.Core, p *identity.Principal) (governance.AIModel, error) {
	b, _ := ctx.Value(modelBindingKey{}).(modelBinding)
	cfg, err := core.ResolveAgentModel(ctx, p, governance.ModelWorkflow, b.profile)
	if err != nil {
		return governance.AIModel{}, err
	}
	if b.digest != "" && b.digest != modelDigest(cfg) {
		return governance.AIModel{}, contracts.Problem("context_changed")
	}
	return cfg, nil
}

func (state execution) attribution(s Step, agent *configuration.Agent) usage.Attribution {
	d := state.Manifest.Definition
	attr := usage.Attribution{
		Origin: "workflow", Scene: workflowScene(d, s.ID), RunRef: fmt.Sprintf("workflow:%d", state.ID),
		AgentSource: "workflow", Purpose: "generation",
	}
	if s.Graph != nil {
		attr.Origin, attr.AgentSource = "graph", "direct"
	} else {
		attr.Agent, attr.Version = d.Name+"/"+s.ID, d.Version
	}
	if agent != nil {
		attr.Agent, attr.Version, attr.AgentSource = agent.ID, strconv.Itoa(agent.Version), "binding"
	}
	return attr
}

func (e *Engine) stepAgent(ctx context.Context, state execution, s Step) (context.Context, *configuration.Agent, error) {
	slot := state.Manifest.agentSlot(s)
	pin, bound := state.Manifest.AgentPins[slot]
	if !bound {
		return usage.WithAttribution(ctx, state.attribution(s, nil)), nil, nil
	}
	agent, found, err := configuration.ResolveAgent(ctx, e.Core, state.Tenant, slot, pin.Ref)
	if err != nil {
		return ctx, nil, err
	}
	if !found || agent.Ref() != pin.Ref || pin.ModelConfiguration == "" {
		return ctx, nil, contracts.Problem("context_changed")
	}
	ctx = context.WithValue(ctx, modelBindingKey{}, modelBinding{profile: agent.ModelProfile, digest: pin.ModelConfiguration})
	return usage.WithAttribution(ctx, state.attribution(s, &agent)), &agent, nil
}

func boundStep(step Agent, profile *configuration.Agent) Agent {
	if profile == nil {
		return step
	}
	step.Instruction = profile.Instruction + "\n\n" + step.Instruction
	step.MaxIterations = min(step.MaxIterations, profile.MaxIterations)
	if !profile.AllTools {
		step.Tools = slices.DeleteFunc(slices.Clone(step.Tools), func(ref string) bool {
			return !slices.Contains(profile.Tools, ref)
		})
	}
	return step
}
