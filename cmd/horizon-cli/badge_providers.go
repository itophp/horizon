package main

import (
	"errors"
	"fmt"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
)

func (p project) checkBadgeProviders() error {
	catalog, registry, err := loadCatalogKind("application")
	if err != nil {
		return err
	}
	if err := checkBadgeProviderOrigins(catalog.Items, registry.All()); err != nil {
		return err
	}
	fmt.Println("Navigation badge providers verified: deployment bindings and Agent origin eligibility.")
	return nil
}

func checkBadgeProviderOrigins(items []item, definitions []contracts.Definition) error {
	byVersion := make(map[string]contracts.Definition, len(definitions))
	for _, definition := range definitions {
		byVersion[definition.Name+"@"+definition.Version] = definition
	}

	var problems []error
	for _, entry := range items {
		app := entry.Definition.(ar.ApplicationV2)
		providers := make(map[string]ar.Provider, len(app.Protocol.Providers))
		for _, provider := range app.Protocol.Providers {
			providers[provider.ID] = provider
		}
		for _, nav := range app.Protocol.Navigation {
			if nav.Badge == nil {
				continue
			}
			provider := providers[nav.Badge.Provider]
			ref := provider.Capability.Name + "@" + provider.Capability.Version
			// Deployment assembly has already verified that the binding allows low-risk browser reads.
			definition, ok := byVersion[ref]
			if !ok || !definition.AllowsOrigin(contracts.OriginAgent) {
				problems = append(problems, fmt.Errorf("%s@%s navigation %s: badge provider %s must bind a capability eligible for Agent calls (%s)", app.ID, app.Version, nav.PageID, nav.Badge.Provider, ref))
			}
		}
	}
	return errors.Join(problems...)
}
