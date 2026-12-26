package applicationruntime

import (
	"fmt"
	"horizon/foundation/kernel/capability/contracts"
	"sort"
	"strconv"
	"strings"
)

// AssembleDeployment checks every retained version against the same authoritative
// capability/entity catalog. Only versioned presentation contributions coexist.
func AssembleDeployment(sources []ApplicationV2, _ []contracts.Entity, defs []contracts.Definition) ([]ApplicationV2, []ApplicationV2, error) {
	versions, err := compileApplications(sources, defs)
	if err != nil {
		return nil, nil, err
	}
	latest := map[string]ApplicationV2{}
	packages := map[string]ApplicationV2{}
	seen := map[string]bool{}
	for _, app := range versions {
		packages[app.Source+"@"+app.PluginVersion] = app
		key := app.ID + "@" + app.PluginVersion
		if seen[key] {
			return nil, nil, fmt.Errorf("schema_invalid: duplicate application version")
		}
		seen[key] = true
		if prior, ok := latest[app.ID]; ok {
			if prior.Source != app.Source {
				return nil, nil, fmt.Errorf("schema_invalid: application source changed")
			}
			if !newer(app.PluginVersion, prior.PluginVersion) {
				continue
			}
		}
		latest[app.ID] = app
	}
	visiting, done := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(key string) error {
		if visiting[key] {
			return fmt.Errorf("schema_invalid: plugin dependency cycle")
		}
		if done[key] {
			return nil
		}
		visiting[key] = true
		for _, dependency := range packages[key].PluginDependencies {
			target := dependency.ID + "@" + dependency.Version
			if _, ok := packages[target]; !ok {
				return fmt.Errorf("schema_invalid: missing plugin version")
			}
			if err := visit(target); err != nil {
				return err
			}
		}
		visiting[key] = false
		done[key] = true
		return nil
	}
	for key := range packages {
		if err := visit(key); err != nil {
			return nil, nil, err
		}
	}
	// Validate every historical combination against the latest siblings
	// without rebuilding unrelated pages, schemas and metadata each time.
	if err := validateDependencies(latest); err != nil {
		return nil, nil, err
	}
	for _, candidate := range versions {
		current := latest[candidate.ID]
		if current.PluginVersion == candidate.PluginVersion {
			continue
		}
		latest[candidate.ID] = candidate
		if err := validateDependencies(latest); err != nil {
			return nil, nil, err
		}
		latest[candidate.ID] = current
	}
	active := make([]ApplicationV2, 0, len(latest))
	for _, app := range latest {
		active = append(active, app)
	}
	sort.Slice(active, func(i, j int) bool { return active[i].ID < active[j].ID })
	// Active projections must not share mutable protocol data with snapshots.
	return Canonical(active), versions, nil
}

// NewerVersion reports whether left is a newer semantic version than right.
// Retained deployment sources keep multiple versions, so reconcilers need the
// same ordering rule as assembly.
func NewerVersion(left, right string) bool { return newer(left, right) }

func newer(left, right string) bool {
	l, r := strings.Split(left, "."), strings.Split(right, ".")
	if len(l) != 3 || len(r) != 3 {
		return left > right
	}
	for i := range l {
		a, _ := strconv.Atoi(l[i])
		b, _ := strconv.Atoi(r[i])
		if a != b {
			return a > b
		}
	}
	return false
}
