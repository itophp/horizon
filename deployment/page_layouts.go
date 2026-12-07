package deployment

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sync"

	ar "horizon/foundation/kernel/applicationruntime"
)

// Frozen spatial fingerprints of deployment packages shipped before layout 1.1.
// This compatibility record is intentionally separate from regenerable catalogs.
//
//go:embed legacy_page_layouts.json
var legacyPageLayouts []byte

type pageDigests map[string]string

var historicalLayouts = sync.OnceValues(func() (map[string]map[string]pageDigests, error) {
	var records map[string]map[string]pageDigests
	err := json.Unmarshal(legacyPageLayouts, &records)
	return records, err
})

// ValidatePageLayouts checks deployment releases against the preceding layout.
// AssembleDeployment validates the complete protocol, providers and actions.
func ValidatePageLayouts(sources []ar.ApplicationV2) error {
	history, err := historicalLayouts()
	if err != nil {
		return err
	}
	packages := make(map[string]map[string]ar.ApplicationV2)
	for _, source := range sources {
		version := source.PluginVersion
		if version == "" {
			version = source.Version
		}
		if packages[source.ID] == nil {
			packages[source.ID] = make(map[string]ar.ApplicationV2)
		}
		if _, exists := packages[source.ID][version]; exists {
			return fmt.Errorf("duplicate application %s@%s", source.ID, version)
		}
		packages[source.ID][version] = source
	}
	for id, candidates := range packages {
		versions := make(map[string]bool)
		for version := range history[id] {
			versions[version] = true
		}
		for version := range candidates {
			versions[version] = true
		}
		ordered := slices.SortedFunc(maps.Keys(versions), func(a, b string) int {
			if ar.NewerVersion(a, b) {
				return 1
			}
			if ar.NewerVersion(b, a) {
				return -1
			}
			return 0
		})
		var previous pageDigests
		for _, version := range ordered {
			frozen := history[id][version]
			source, supplied := candidates[version]
			if !supplied {
				previous = frozen
				continue
			}
			if previous, err = checkLayoutRelease(source, version, previous, frozen); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkLayoutRelease(source ar.ApplicationV2, version string, previous, frozen pageDigests) (pageDigests, error) {
	if source.Protocol == nil {
		return nil, fmt.Errorf("application %s@%s requires a V3 protocol", source.ID, version)
	}
	current := make(pageDigests)
	for _, page := range source.Protocol.Pages {
		if page.LayoutVersion == ar.CurrentLayoutVersion && frozen == nil {
			continue
		}
		digest, err := ar.PageLayoutDigest(page.Root)
		if err != nil {
			return nil, fmt.Errorf("%s/%s@%s: %w", source.ID, page.ID, version, err)
		}
		if frozen != nil {
			if page.LayoutVersion != "" || digest != frozen[page.ID] {
				return nil, fmt.Errorf("%s/%s@%s changed a shipped layout; release a new package with layoutVersion %s", source.ID, page.ID, version, ar.CurrentLayoutVersion)
			}
		} else if page.LayoutVersion != "" || digest != previous[page.ID] {
			return nil, fmt.Errorf("%s/%s@%s requires layoutVersion %s", source.ID, page.ID, version, ar.CurrentLayoutVersion)
		}
		current[page.ID] = digest
	}
	if frozen != nil && len(frozen) != len(current) {
		return nil, fmt.Errorf("%s@%s changed its shipped pages; release a new package version", source.ID, version)
	}
	return current, nil
}
