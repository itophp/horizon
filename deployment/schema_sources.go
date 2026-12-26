package deployment

import (
	"io/fs"

	"horizon/foundation/kernel/plugin"
)

// SchemaSources collects only explicitly declared forward SQL. Parsing a
// migration for the entity checker never installs or starts a plugin.
func SchemaSources(manager *plugin.Manager) []fs.FS {
	var sources []fs.FS
	for _, p := range manager.Plugins() {
		if source, ok := p.(interface{ SchemaSource() fs.FS }); ok {
			sources = append(sources, source.SchemaSource())
		}
	}
	return sources
}

// SharedEntityReason describes reviewed logical names backed by another
// declared entity. Both developer checks use the same inventory.
func SharedEntityReason(name string) (string, bool) {
	reason, ok := map[string]string{
		"dictionary_version": "shares gov_versions with settings_version; modelled as one entity",
		"dictionary_draft":   "shares gov_drafts with settings_draft; rows differ only by domain",
		"settings_account":   "per-account rows of gov_values; settings already models the table",
	}[name]
	return reason, ok
}
