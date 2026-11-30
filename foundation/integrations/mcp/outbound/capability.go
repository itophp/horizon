package outbound

import (
	"maps"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	Version            = "1.0.0"
	entity             = "mcp_connection"
	listName           = "mcp.connection.list"
	createName         = "mcp.connection.create"
	updateName         = "mcp.connection.update"
	probeName          = "mcp.connection.probe"
	publishName        = "mcp.connection.publish"
	rollbackName       = "mcp.connection.rollback"
	disableName        = "mcp.connection.disable"
	credentialName     = "mcp.connection.setCredential"
	grantName          = "mcp.connection.grant"
	revokeName         = "mcp.connection.revoke"
	accountOptionsName = "mcp.connection.accountOptions"
	directoryName      = "mcp.connection.tools"
	invokeName         = "mcp.connection.invokeRead"
)

func definition(name, title, description string, read bool, input, output *contracts.Schema) contracts.Definition {
	d := contracts.Definition{
		Name: name, Version: Version, Title: title, Description: description,
		Domain: "mcp", Entity: entity, Permission: name,
		Layer: contracts.LayerAtomic, Executor: "go:" + name, AllowedOrigins: []contracts.Origin{contracts.OriginHumanUI},
		Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, ReadOnly: read,
		Input: input, Output: output,
	}
	if !read {
		d.Risk = contracts.RiskMedium
		d.Idempotency = contracts.Idempotency{Required: true, Scope: "tenant+operation+key"}
		d.SuccessEvents = []string{name + ".completed"}
	}
	return d
}

func (s *Service) Entries() []registry.Entry {
	id, gen := contracts.Int(1, 1<<52), contracts.Int(1, 1<<31-1)
	ref := map[string]*contracts.Schema{"id": id, "generation": gen}
	config := map[string]*contracts.Schema{"endpoint": contracts.Str(1, 2048), "transport": contracts.Enum("streamable_http", "sse"), "protocol": contracts.Enum("auto", "legacy", "modern")}
	base := func(extra map[string]*contracts.Schema, required ...string) *contracts.Schema {
		fields := maps.Clone(ref)
		maps.Copy(fields, extra)
		return contracts.Object(fields, append([]string{"id", "generation"}, required...)...)
	}
	created := contracts.Object(map[string]*contracts.Schema{"id": id}, "id")
	toolSummary := contracts.Object(map[string]*contracts.Schema{
		"name": contracts.Text(), "description": contracts.Text(), "digest": contracts.Text(),
		"schema": contracts.Text(), "readOnlyHint": contracts.Bool(), "approved": contracts.Bool(),
	}, "name", "description", "digest", "schema", "readOnlyHint", "approved")
	item := contracts.Object(map[string]*contracts.Schema{
		"id": id, "name": contracts.Text(), "scope": contracts.Text(), "generation": gen, "revision": gen,
		"publishedRevision": contracts.Int(0, 1<<31-1), "enabled": contracts.Bool(), "endpoint": contracts.Text(),
		"transport": contracts.Text(), "protocol": contracts.Text(), "version": contracts.Text(), "session": contracts.Text(),
		"digest": contracts.Text(), "hasCredential": contracts.Bool(), "templateId": contracts.Int(0, 1<<52),
		"tools": contracts.Array(toolSummary, 0, maxTools), "editable": contracts.Bool(),
	}, "id", "name", "scope", "generation", "revision", "publishedRevision", "enabled", "endpoint", "transport", "protocol", "version", "session", "digest", "hasCredential", "templateId", "tools", "editable")
	list := definition(listName, "List external MCP connections", "Read managed connections and published platform templates.", true,
		contracts.Object(map[string]*contracts.Schema{"afterId": contracts.Int(0, 1<<52)}),
		contracts.Object(map[string]*contracts.Schema{"items": contracts.Array(item, 0, 50), "nextAfterId": contracts.Int(0, 1<<52)}, "items", "nextAfterId"))
	list.TransientResult = true
	list.AllowedOrigins = append(list.AllowedOrigins, contracts.OriginCapability)
	probe := definition(probeName, "Test MCP connection", "Verify credentials and discover the tools of a draft connection.", false, base(nil), created)
	probe.TransientResult = true
	createConfig := maps.Clone(config)
	createConfig["scope"] = contracts.Enum("personal", "organization", "global", "template")
	createConfig["name"] = contracts.Str(1, 100)
	createConfig["templateId"] = id
	create := definition(createName, "Create MCP connection", "Save a personal, organization, or platform MCP connection draft.", false,
		contracts.Object(createConfig, "scope", "name"), created)
	accountOption := contracts.Object(map[string]*contracts.Schema{"id": id, "name": contracts.Text(), "email": contracts.Text()}, "id", "name", "email")
	accountOptions := definition(accountOptionsName, "Find MCP connection grantees", "Search the account directory for organization connection grant management.", true,
		contracts.Object(map[string]*contracts.Schema{"keyword": contracts.Str(1, 100)}, "keyword"),
		contracts.Object(map[string]*contracts.Schema{"items": contracts.Array(accountOption, 0, 20)}, "items"))
	accountOptions.TransientResult = true
	entries := []registry.Entry{
		{Definition: accountOptions, Handler: contracts.Handler{Execute: s.accountOptions}},
		{Definition: list, Handler: contracts.Handler{Execute: s.list}},
		{Definition: create, Handler: contracts.Handler{ExecuteTx: s.create}},
		{Definition: probe, Handler: contracts.Handler{Execute: s.probe}},
	}
	for _, item := range []struct {
		name, title, description string
		input                    *contracts.Schema
		apply                    change
	}{
		{updateName, "Revise MCP connection", "Create a new candidate connection revision.", base(config), update},
		{publishName, "Publish MCP connection", "Publish a tested revision and its approved read-only tools.", base(map[string]*contracts.Schema{"digest": contracts.Str(64, 64), "tools": contracts.Array(contracts.Object(toolSummary.Properties, "name", "approved"), 0, maxTools)}, "digest", "tools"), publish},
		{rollbackName, "Restore MCP connection revision", "Make a previously published connection revision active.", base(map[string]*contracts.Schema{"revision": gen}, "revision"), rollback},
		{disableName, "Disable MCP connection", "Stop this connection from appearing or executing in agents.", base(nil), disable},
		{credentialName, "Set MCP connection credential", "Set or clear the connection-scoped bearer credential.", base(map[string]*contracts.Schema{"secret": contracts.ConfidentialField(contracts.Str(0, 4096))}, "secret"), s.credential},
		{grantName, "Grant MCP connection access", "Allow an account to use approved tools of this organization connection.", base(map[string]*contracts.Schema{"accountId": id}, "accountId"), setGrant},
		{revokeName, "Revoke MCP connection access", "Remove an account's access to this organization connection.", base(map[string]*contracts.Schema{"accountId": id}, "accountId"), revokeGrant},
	} {
		d := definition(item.name, item.title, item.description, false, item.input, created)
		if item.name == credentialName {
			d.Risk = contracts.RiskHigh
			d.TransientResult = true
		}
		d.Loggable = []string{"id", "generation"}
		entries = append(entries, registry.Entry{Definition: d, Handler: contracts.Handler{ExecuteTx: s.mutate(item.name, item.apply)}})
	}
	directory := definition(directoryName, "Discover approved MCP tools", "Provide the authorized remote tool descriptors for an interactive Agent run.", true, contracts.Object(nil), contracts.FreeObject())
	invoke := definition(invokeName, "Invoke an approved MCP read tool", "Invoke the pinned remote read-only tool selected by the Agent.", true,
		contracts.Object(map[string]*contracts.Schema{"id": id, "revision": gen, "name": contracts.Str(1, 128), "digest": contracts.Str(64, 64), "arguments": contracts.FreeObject()},
			"id", "revision", "name", "digest", "arguments"), contracts.Object(map[string]*contracts.Schema{"text": contracts.Text()}, "text"))
	for _, d := range []*contracts.Definition{&directory, &invoke} {
		d.AllowedOrigins = []contracts.Origin{contracts.OriginAgent}
		d.Tags = []string{contracts.RuntimeToolTag}
		d.TransientResult = true
	}
	invoke.Loggable = []string{"id", "revision", "name"}
	return append(entries, registry.Entry{Definition: directory, Handler: contracts.Handler{Execute: s.directory}}, registry.Entry{Definition: invoke, Handler: contracts.Handler{Execute: s.invoke}})
}
