package applicationruntime

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// CapabilitySlot identifies a use, not a grant. Two controls invoking the same
// version are distinct review points. No payload or component text is returned.
type CapabilitySlot struct {
	Page      string        `json:"page,omitempty"`
	Component string        `json:"component,omitempty"`
	Path      string        `json:"slot"`
	Ref       CapabilityRef `json:"capability"`
	NeedsRead bool          `json:"needsRead,omitempty"`
}

func protocolCapabilityRefs(source any, includeReauthentication bool) []CapabilityRef {
	refs := []CapabilityRef{}
	seen := map[CapabilityRef]bool{}
	_ = walkCapabilitySlots(source, includeReauthentication, func(s CapabilitySlot) {
		if s.Ref.Name != "" && s.Ref.Version != "" && !seen[s.Ref] {
			seen[s.Ref] = true
			refs = append(refs, s.Ref)
		}
	})
	return refs
}

// ProtocolCapabilitySlots uses the discovery walker but includes proof steps,
// duplicates and incomplete references so an unassembled candidate can fail closed.
func ProtocolCapabilitySlots(app ApplicationV3) ([]CapabilitySlot, error) {
	var slots []CapabilitySlot
	err := walkCapabilitySlots(app, true, func(s CapabilitySlot) { slots = append(slots, s) })
	return slots, err
}

func walkCapabilitySlots(source any, includeReauthentication bool, emit func(CapabilitySlot)) error {
	raw, err := json.Marshal(source)
	if err != nil {
		return err
	}
	var document any
	if err = json.Unmarshal(raw, &document); err != nil {
		return err
	}
	var visit func(any, CapabilitySlot, string)
	visit = func(value any, at CapabilitySlot, field string) {
		switch node := value.(type) {
		case map[string]any:
			switch field {
			case "pages":
				at.Page = textValue(node["id"])
			case "component", "providers":
				at.Component = textValue(node["id"])
			}
			add := func(key, name, version string, read bool) {
				s := at
				s.Path += "." + key
				s.Ref = CapabilityRef{Name: name, Version: version}
				s.NeedsRead = read
				emit(s)
			}
			switch target := node["capability"].(type) {
			case map[string]any:
				name, ver := textValue(target["name"]), textValue(target["version"])
				// Empty commands and system adapters have no capability.
				if name != "" || ver != "" || field == "providers" && (node["adapter"] == nil || node["adapter"] == "capability") {
					add("capability", name, ver, field == "providers" || field == "reauthenticate")
				}
			case string:
				if target != "" {
					add("capability", target, textValue(node["version"]), false)
				}
			}
			if detail, ok := node["detailCapability"].(string); ok && detail != "" {
				add("detailCapability", detail, textValue(node["detailVersion"]), true)
			}
			if node["action"] == "invoke" {
				name, ver, _ := strings.Cut(textValue(node["target"]), "@")
				add("target", name, ver, false)
			}
			for _, key := range slices.Sorted(maps.Keys(node)) {
				if !includeReauthentication && key == "reauthenticate" && node["action"] == "invoke" {
					continue
				}
				child := at
				child.Path += "." + key
				visit(node[key], child, key)
			}
		case []any:
			for i, item := range node {
				child := at
				child.Path += fmt.Sprintf("[%d]", i)
				visit(item, child, field)
			}
		}
	}
	visit(document, CapabilitySlot{Path: "$"}, "")
	return nil
}
