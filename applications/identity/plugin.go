package identityapp

import (
	"context"
	_ "embed"
	"io/fs"
	"sort"

	identityschema "horizon/applications/identity/migrations"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/plugin"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

//go:embed plugin.yaml
var manifestYAML []byte

// installation is the persistent deployment key for the identity application.
const installation = "system.identity"
const runtimeVersion = "2.3.10"

type Plugin struct {
	IAM       *identity.Service
	DB        dbgen.DBTX
	directory *directoryLink
	Employees DirectoryEmployees
}

func (Plugin) SchemaSource() fs.FS { return identityschema.Files }

func (Plugin) Manifest() plugin.Manifest {
	manifest, err := plugin.ParseManifest(manifestYAML)
	if err != nil {
		panic(err)
	}
	return manifest
}

func (p Plugin) Register(_ context.Context, r *plugin.Registrar) error {
	entries := p.Entries()
	r.Entities([]contracts.Entity{wecomSnapshotEntity(), wecomAccountEntity(), accountProfileEntity(), organizationEntity(), departmentEntity(), departmentRoleEntity(), reportingEntity(false), reportingEntity(true)})
	r.Capabilities(entries)
	events := make(map[string]struct{})
	for _, entry := range entries {
		for _, event := range entry.Definition.SuccessEvents {
			events[event] = struct{}{}
		}
	}
	names := make([]string, 0, len(events))
	for event := range events {
		names = append(names, event)
	}
	sort.Strings(names)
	r.Events(names...)
	// The protocol example is part of the same installation. Keep the
	// original 2.3.1 deployment snapshot and also ship it in this package.
	protocol := identity.RuntimeProtocolApplication()
	protocol.PluginVersion, protocol.Version, protocol.Protocol.Version = runtimeVersion, runtimeVersion, runtimeVersion
	r.Applications(AccountsRuntimeApplication(), OrganizationsRuntimeApplication(), PermissionsRuntimeApplication(), protocol)
	return nil
}

func (Plugin) Start(context.Context) error { return nil }
func (Plugin) Stop(context.Context) error  { return nil }
