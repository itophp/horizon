// Package runtimelabels checks the deployed Runtime vocabulary against both Web locales.
package runtimelabels

import (
	"encoding/json"
	"fmt"
	ar "horizon/foundation/kernel/applicationruntime"
	"os"
	"path/filepath"
	"strings"
)

// Catalog is shared by Runtime validation and the offline search vocabulary.
// It contains only the source language files, never tenant text or record data.
type Catalog map[string]map[string]any

var Locales = []string{"en", "zh-CN"}

func (c Catalog) load(root, lang, namespace string) error {
	key := lang + "/" + namespace
	if _, ok := c[key]; ok {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(root, "apps/web/src/i18n/locales", key+".json"))
	if err != nil {
		return err
	}
	var resource map[string]any
	if err := json.Unmarshal(raw, &resource); err != nil {
		return err
	}
	c[key] = resource
	return nil
}

func (c Catalog) Lookup(lang, label string) (any, bool) {
	namespace, path, ok := strings.Cut(label, ":")
	if !ok {
		return nil, false
	}
	var resource any = c[lang+"/"+namespace]
	for _, part := range strings.Split(path, ".") {
		object, valid := resource.(map[string]any)
		if !valid {
			return nil, false
		}
		resource, ok = object[part]
		if !ok {
			return nil, false
		}
	}
	return resource, true
}

func (c Catalog) Validate(root string, apps []ar.ApplicationV2) error {
	raw, err := json.Marshal(apps)
	if err != nil {
		return err
	}
	var data any
	if err = json.Unmarshal(raw, &data); err != nil {
		return err
	}
	labels := map[string]bool{}
	var visit func(any)
	visit = func(value any) {
		switch x := value.(type) {
		case map[string]any:
			for key, v := range x {
				if key == "labelKey" || key == "titleKey" || key == "confirmKey" || key == "successKey" {
					if s, ok := v.(string); ok && s != "" {
						labels[s] = true
					}
				}
				visit(v)
			}
		case []any:
			for _, v := range x {
				visit(v)
			}
		}
	}
	visit(data)
	for _, lang := range Locales {
		for _, namespace := range []string{"admin", "entity"} {
			if err := c.load(root, lang, namespace); err != nil {
				return err
			}
		}
		for label := range labels {
			namespace, _, ok := strings.Cut(label, ":")
			if !ok {
				return fmt.Errorf("invalid label %s", label)
			}
			if err := c.load(root, lang, namespace); err != nil {
				return err
			}
			if _, ok := c.Lookup(lang, label); !ok {
				return fmt.Errorf("missing label %s/%s", lang, label)
			}
		}
	}
	return nil
}
