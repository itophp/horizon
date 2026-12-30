package harness

import (
	"context"
	"slices"

	"github.com/cloudwego/eino/components/tool"
	aicontext "horizon/foundation/ai/context"
	"horizon/foundation/ai/discovery"
	"horizon/foundation/ai/tools"
	"horizon/foundation/kernel/capability/contracts"
)

// Discovery uses the resolved semantic snapshot. An untrusted browser route,
// record contents, attachments and previous messages are not search terms.
// Avoid enumerating grants and human-only page actions in the model prompt.
func discoveryContext(block aicontext.Context, eligible []tool.BaseTool) aicontext.Context {
	block.OmitPermissions = true
	allowed := make(map[string]bool)
	entities := make(map[string]bool)
	for _, t := range eligible {
		if provider, ok := t.(interface{ Definition() contracts.Definition }); ok {
			d := provider.Definition()
			allowed[d.Key()] = true
			for _, entity := range d.EntityNames() {
				entities[entity] = true
			}
		}
	}
	block.Entities = slices.DeleteFunc(slices.Clone(block.Entities), func(e aicontext.EntityContext) bool { return !entities[e.Name] })
	for i := range block.Entities {
		entity := &block.Entities[i]
		entity.Relations = slices.DeleteFunc(slices.Clone(entity.Relations), func(r contracts.Relation) bool { return !entities[r.Target] })
	}
	if block.Semantic != nil {
		page := *block.Semantic
		page.AvailableActions = nil
		for _, action := range block.Semantic.AvailableActions {
			if allowed[action.Capability.Name+"@"+action.Capability.Version] {
				page.AvailableActions = append(page.AvailableActions, action)
			}
		}
		block.Semantic = &page
	}
	return block
}

func remoteRefs(eligible []tool.BaseTool) []string {
	var refs []string
	for _, t := range eligible {
		if provider, ok := t.(discovery.RemoteRevision); ok {
			refs = append(refs, provider.DiscoveryRef())
		}
	}
	slices.Sort(refs)
	return refs
}

func discoveryQuery(question string, block aicontext.Context) discovery.Query {
	q := discovery.Query{Text: question, Semantic: block.Semantic}
	roots := map[string]bool{}
	if page := block.Semantic; page != nil {
		roots[page.EntityRef] = true
		for _, ref := range page.Selection {
			roots[ref.EntityRef] = true
		}
	}
	if block.Event != nil {
		q.EventType = block.Event.Type
		q.Aggregate = block.Event.AggregateType
		roots[q.Aggregate] = true
	}
	// Follow just one hop in the already projected entity graph. A relation
	// is a ranking hint, never an additional tool or data grant.
	q.Related = map[string]bool{}
	for _, e := range block.Entities {
		for _, r := range e.Relations {
			if roots[e.Name] {
				q.Related[r.Target] = true
			}
			if roots[r.Target] {
				q.Related[e.Name] = true
			}
		}
	}
	return q
}

// Distinguish a verified change of authority between rounds from failure to
// check authority, a changed remote catalog or an invalid checkpoint.
var errAuthorityChanged = contracts.Problem("context_changed")

func (s *Service) discoveryOptions(adapter *tools.Adapter, eligible []tool.BaseTool, authority, question string, block aicontext.Context) discovery.Options {
	q := discoveryQuery(question, block)
	remote := remoteRefs(eligible)
	var delegates []string
	for _, candidate := range eligible {
		if delegate, ok := candidate.(*delegateTool); ok {
			delegates = append(delegates, delegate.name)
		}
	}
	return discovery.Options{Query: q, Delegates: delegates, WaitForOwner: taskRequest + "@" + taskVersion, Check: func(ctx context.Context) error {
		current, err := s.authorityStamp(ctx)
		if err != nil {
			return contracts.Problem("context_changed")
		}
		if current != authority {
			return errAuthorityChanged
		}
		// Remote publication and grants can change independently of IAM.
		// Re-read the Gateway directory, without opening a remote session or
		// adopting new tools mid-run. Each invocation still checks its revision.
		if len(remote) > 0 {
			fresh, release, err := s.ToolProvider(ctx, s.gateway, adapter.Task, adapter.TraceID)
			if release != nil {
				defer release()
			}
			if err != nil {
				return err
			}
			if !slices.Equal(remoteRefs(fresh), remote) {
				return contracts.Problem("context_changed")
			}
		}
		return nil
	}}
}
