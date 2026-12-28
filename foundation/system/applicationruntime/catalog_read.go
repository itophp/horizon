package applicationruntime

import (
	"context"
	"encoding/json"
	"sync"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

// Cache only decoded immutable documents. The revision, installation status,
// publication and principal projection are always read again, even in a Tx.
// Bound retained documents by their serialized size, not the tenant count.
const definitionCacheBytes = 16 << 20

type cachedDefinition struct {
	app   ar.ApplicationV2
	bytes int
}

type definitionCache struct {
	mu      sync.RWMutex
	tenants map[string]map[string]*cachedDefinition
	bytes   int
}

// The same snapshot must outlive the query: a concurrent publication or
// eviction cannot replace the document whose version we sent to PostgreSQL.
func (c *definitionCache) snapshot(tenant, id string) map[string]*cachedDefinition {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make(map[string]*cachedDefinition)
	if id != "" {
		if doc := c.tenants[tenant][id]; doc != nil {
			out[id] = doc
		}
		return out
	}
	for key, doc := range c.tenants[tenant] {
		out[key] = doc
	}
	return out
}

func (c *definitionCache) put(tenant string, app ar.ApplicationV2, size int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tenants == nil {
		c.tenants = make(map[string]map[string]*cachedDefinition)
	}
	if c.tenants[tenant] == nil {
		c.tenants[tenant] = make(map[string]*cachedDefinition)
	}
	if prev := c.tenants[tenant][app.ID]; prev != nil {
		c.bytes -= prev.bytes
	}
	c.tenants[tenant][app.ID] = &cachedDefinition{app, size}
	c.bytes += size
	for c.bytes > definitionCacheBytes {
		for key, docs := range c.tenants {
			for id, doc := range docs {
				delete(docs, id)
				c.bytes -= doc.bytes
				break
			}
			if len(docs) == 0 {
				delete(c.tenants, key)
			}
			break
		}
	}
}

type catalogApplication struct {
	app                ar.ApplicationV2
	installed, enabled bool
}

func (m *Module) readCatalog(ctx context.Context, q *dbgen.Queries, tenant, id string) ([]catalogApplication, error) {
	cached := m.documents.snapshot(tenant, id)
	known := make(map[string][2]string, len(cached))
	for key, doc := range cached {
		known[key] = [2]string{doc.app.ApplicationVersion, doc.app.DefinitionDigest}
	}
	encoded, err := json.Marshal(known)
	if err != nil {
		return nil, err
	}
	rows, err := q.RuntimeReadCatalog(ctx, dbgen.RuntimeReadCatalogParams{
		TenantID: tenant, ApplicationID: id, KnownVersions: encoded,
	})
	if err != nil {
		return nil, err
	}
	return m.catalogApplications(tenant, cached, rows)
}

func (m *Module) catalogApplications(tenant string, cached map[string]*cachedDefinition, rows []dbgen.RuntimeReadCatalogRow) ([]catalogApplication, error) {
	apps := make([]catalogApplication, 0, len(rows))
	for _, row := range rows {
		local := m.developmentPackage(tenant, row.ApplicationID, row.PluginID, row.InstallationVersion, row.VersionPolicy)
		local = local.forHead(row.ProposalVersion, row.Source, row.Version, row.Compatibility)
		if row.Compatibility != "compatible" && local.digest == "" {
			continue
		}
		var app ar.ApplicationV2
		if local.digest != "" {
			// Development overrides must never replace a cached immutable publication.
			app = ar.Canonical(local.source)
			app.ApplicationVersion, app.DefinitionDigest = row.Version, local.digest
		} else if row.Definition == nil {
			doc := cached[row.ApplicationID]
			if doc == nil || doc.app.ApplicationVersion != row.Version || doc.app.DefinitionDigest != row.Digest {
				return nil, contracts.Problem("unavailable")
			}
			app = doc.app
		} else {
			if json.Unmarshal(row.Definition, &app) != nil {
				return nil, contracts.Invalid("runtime_definition_json", "definition", "")
			}
			if app.Protocol == nil || !m.hasDefinitionSource(app) {
				continue
			}
			m.supplyPublishedImportTemplates(&app)
			app.ApplicationVersion = row.Version
			app.DefinitionDigest = row.Digest
			m.documents.put(tenant, app, len(row.Definition))
		}
		app.DefinitionRevision = row.Revision
		app.CatalogRevision = row.CatalogRevision
		app.ApplicationRevision = row.ApplicationRevision
		app.InstallationRevision = row.InstallationRevision
		apps = append(apps, catalogApplication{
			app:       app,
			installed: row.InstallationStatus == "enabled" && row.InstallationVersion == app.PluginVersion && row.PluginID == app.Source,
			enabled:   row.Enabled,
		})
	}
	return apps, nil
}

func (m *Module) enabledCatalogWith(ctx context.Context, p *identity.Principal, db dbgen.DBTX, id string) ([]ar.ApplicationV2, error) {
	if m.Pool == nil {
		return m.contributions(), nil // declaration-only/offline composition
	}
	current, err := identity.Current(ctx)
	if err != nil {
		return nil, err
	}
	if current.TenantID != p.TenantID {
		return nil, contracts.Problem("forbidden")
	}
	rows, err := m.readCatalog(ctx, dbgen.New(db), current.TenantID, id)
	if err != nil {
		return nil, err
	}
	apps := make([]ar.ApplicationV2, 0, len(rows))
	for _, row := range rows {
		if row.installed && row.enabled {
			apps = append(apps, row.app)
		}
	}
	return apps, nil
}
