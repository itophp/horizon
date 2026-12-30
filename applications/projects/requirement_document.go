package projects

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strings"

	"horizon/foundation/kernel/capability/contracts"
)

var requirementKinds = []string{"features", "flows", "apps", "stories", "steps", "pages", "fields", "objects"}

// The transport field is a string. Validate its contents as a closed object
// before using the typed IDs to resolve references within this exact draft.
var requirementDocumentSchema = documentContract(false)
var libraryDocumentSchema = documentContract(true)

func documentContract(library bool) *contracts.Schema {
	object := func(fields map[string]*contracts.Schema) *contracts.Schema {
		return contracts.Object(fields, slices.Sorted(maps.Keys(fields))...)
	}
	array := func(item *contracts.Schema) *contracts.Schema {
		return &contracts.Schema{Type: "array", Items: item}
	}
	row := func(fields map[string]*contracts.Schema) *contracts.Schema {
		fields["id"], fields["name"], fields["version"] = contracts.Text(), contracts.Text(), contracts.Text()
		return array(object(fields))
	}
	str := contracts.Text()
	ids := array(str)
	edges := array(object(map[string]*contracts.Schema{"id": str, "to": str, "condition": str}))
	feature := map[string]*contracts.Schema{"status": contracts.Enum("add", "change", "dependency", "retained")}
	if library {
		feature = map[string]*contracts.Schema{"description": str, "acceptance": str, "storyIds": ids}
	}
	doc := object(map[string]*contracts.Schema{
		"schemaVersion": contracts.Int(1, 1),
		"features":      row(feature),
		"flows":         row(map[string]*contracts.Schema{"featureIds": ids}),
		"apps":          row(map[string]*contracts.Schema{"group": str}),
		"stories":       row(map[string]*contracts.Schema{"description": str, "source": str, "acceptance": str}),
		"steps": row(map[string]*contracts.Schema{
			"flowId": str, "role": str, "appId": str, "storyIds": ids, "pageIds": ids, "fieldIds": ids, "edges": edges,
		}),
		"pages": row(map[string]*contracts.Schema{
			"appId": str, "parentId": str, "role": str, "kind": str, "rule": str, "source": str, "fieldIds": ids, "jumps": edges,
		}),
		"fields": row(map[string]*contracts.Schema{
			"objectId": str, "kind": str, "rule": str, "source": str, "refObjectId": str,
		}),
		"objects": row(map[string]*contracts.Schema{}),
	})
	if library {
		developmentStatus := contracts.Enum("pending", "developing", "ready_for_test", "testing", "completed", "released")
		for _, kind := range []string{"stories", "flows"} {
			doc.Properties[kind].Items.Properties["developmentStatus"] = developmentStatus
		}
		// Older revisions lack these links. Declare them after capturing the
		// required keys so they remain optional, only in the independent library.
		maps.Copy(doc.Properties["flows"].Items.Properties, map[string]*contracts.Schema{
			"appId": str, "storyIds": ids, "pageIds": ids, "objectIds": ids,
		})
		maps.Copy(doc.Properties["steps"].Items.Properties, map[string]*contracts.Schema{
			"description": str, "objectIds": ids,
		})
		maps.Copy(doc.Properties["stories"].Items.Properties, map[string]*contracts.Schema{
			"role": str, "appId": str,
		})
		doc.Properties["objects"].Items.Properties["description"] = str
	}
	return object(map[string]*contracts.Schema{"document": doc})
}

type requirementIndex map[string]map[string]int

func validateRequirementDocument(raw []byte) error {
	return validateWorkspace(raw, requirementDocumentSchema)
}

func validateWorkspace(raw []byte, schema *contracts.Schema) error {
	// json/v2 rejects duplicate keys and malformed Unicode before PostgreSQL
	// jsonb can normalize either into a different document.
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return contracts.Invalid("format", "document", "JSON")
	}
	if err := schema.Validate(contracts.Input{"document": doc}); err != nil {
		return err
	}
	index := make(requirementIndex)
	for _, kind := range requirementKinds {
		rows := doc[kind].([]any)
		index[kind] = make(map[string]int, len(rows))
		for i, raw := range rows {
			row := raw.(map[string]any)
			path := fmt.Sprintf("document.%s[%d]", kind, i)
			for _, field := range []string{"id", "name", "version"} {
				if strings.TrimSpace(row[field].(string)) == "" {
					return contracts.Invalid("required", path+"."+field, "")
				}
			}
			id := row["id"].(string)
			if _, exists := index[kind][id]; exists {
				return contracts.Invalid("duplicate", path+".id", "")
			}
			index[kind][id] = i
		}
	}
	for _, kind := range requirementKinds {
		for i, raw := range doc[kind].([]any) {
			if err := index.validateLinks(raw.(map[string]any), fmt.Sprintf("document.%s[%d]", kind, i)); err != nil {
				return err
			}
		}
	}
	return index.validateDirectory(doc["pages"].([]any))
}

func (index requirementIndex) validateLinks(row map[string]any, path string) error {
	for _, ref := range []struct{ field, kind string }{
		{"flowId", "flows"}, {"appId", "apps"}, {"objectId", "objects"}, {"refObjectId", "objects"}, {"parentId", "pages"},
		{"featureIds", "features"}, {"storyIds", "stories"}, {"pageIds", "pages"}, {"fieldIds", "fields"},
		{"objectIds", "objects"}, {"edges", "steps"}, {"jumps", "pages"},
	} {
		check := func(id, field string) error {
			if _, exists := index[ref.kind][id]; !exists {
				return contracts.Invalid("format", field, "document."+ref.kind+"[].id")
			}
			return nil
		}
		field := path + "." + ref.field
		switch value := row[ref.field].(type) {
		case string:
			if value == "" && (ref.field == "parentId" || ref.field == "refObjectId") {
				continue
			}
			if err := check(value, field); err != nil {
				return err
			}
		case []any:
			seen := make(map[string]bool, len(value))
			for j, v := range value {
				item := fmt.Sprintf("%s[%d]", field, j)
				var key, target string
				targetPath := item
				if edge, ok := v.(map[string]any); ok {
					key, target = edge["id"].(string), edge["to"].(string)
					item += ".id"
					targetPath += ".to"
				} else {
					key, target = v.(string), v.(string)
				}
				if strings.TrimSpace(key) == "" {
					return contracts.Invalid("required", item, "")
				}
				if seen[key] {
					return contracts.Invalid("duplicate", item, "")
				}
				seen[key] = true
				if err := check(target, targetPath); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Only the directory must be acyclic. Explicit process loops, navigation
// loops, and parallel edges to one destination are valid.
func (index requirementIndex) validateDirectory(pages []any) error {
	done := make(map[string]bool, len(pages))
	for i, raw := range pages {
		id := raw.(map[string]any)["id"].(string)
		path := make(map[string]bool)
		for id != "" && !done[id] {
			if path[id] {
				return contracts.Invalid("format", fmt.Sprintf("document.pages[%d].parentId", i), "acyclic parentId")
			}
			path[id] = true
			id = pages[index["pages"][id]].(map[string]any)["parentId"].(string)
		}
		maps.Copy(done, path)
	}
	return nil
}
