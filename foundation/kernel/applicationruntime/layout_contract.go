package applicationruntime

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
	"horizon/foundation/kernel/capability/contracts"
)

const CurrentLayoutVersion = "1.1"
const ComponentClassNameProp = "className"

// ComponentOuterMarginPattern matches complete Tailwind margin utilities on
// the component boundary. Semantic class names and descendant styling belong
// to the component and need to be checked on the rendered page.
const ComponentOuterMarginPattern = `(^|\s)([^\s]+:)*!?-?m[trblxyse]?-(auto|px|[0-9]+(\.[0-9]+)?|\[[^\s\]]+\]|\([^\s)]+\))!?(\s|$)`

var componentOuterMargin = regexp.MustCompile(ComponentOuterMarginPattern)

func validateComponentSpacing(component *ComponentSpec) error {
	class, _ := component.Props[ComponentClassNameProp].(string)
	if componentOuterMargin.MatchString(class) {
		return fmt.Errorf("schema_invalid: component %s outer margin requires container gap or padding", component.ID)
	}
	for _, binding := range component.Bindings {
		if binding.Target == ComponentClassNameProp {
			return fmt.Errorf("schema_invalid: component %s className must be static", component.ID)
		}
	}
	return nil
}

func LayoutDirections() []string { return []string{"row", "column"} }
func LayoutWrapModes() []string  { return []string{"nowrap", "wrap"} }
func LayoutJustifications() []string {
	return []string{"start", "center", "end", "space-between", "space-around", "space-evenly"}
}
func LayoutAlignments() []string { return []string{"start", "center", "end", "stretch"} }
func LayoutWidths() []string     { return []string{"full", "reading", "form", "auto"} }
func LayoutSpacingTokens() []string {
	return []string{"0", "0px", "4px", "8px", "12px", "16px", "20px", "24px", "32px"}
}

// LayoutSpacingPattern is shared by the validation and authoring contracts.
func LayoutSpacingPattern(maxValues int) string {
	token := "(" + strings.Join(LayoutSpacingTokens(), "|") + ")"
	return fmt.Sprintf("^%s( +%s){0,%d}$", token, token, maxValues-1)
}

// LayoutPropsSchema describes authorable props for one kind in the current
// layout version. Each breakpoint overrides individual base properties once.
func LayoutPropsSchema(kind string) map[string]any {
	enum := func(values []string) map[string]any { return map[string]any{"type": "string", "enum": values} }
	fields := map[string]any{
		"columnSpan": map[string]any{"type": "integer", "minimum": 1, "maximum": 24},
		"gap":        map[string]any{"type": "string", "pattern": LayoutSpacingPattern(2)},
		"padding":    map[string]any{"type": "string", "pattern": LayoutSpacingPattern(4)},
		"width":      enum(LayoutWidths()),
		"align":      enum(LayoutAlignments()),
	}
	if kind == "stack" {
		fields["direction"] = enum(LayoutDirections())
		fields["wrap"] = enum(LayoutWrapModes())
		fields["justifyContent"] = enum(LayoutJustifications())
	} else {
		for _, key := range []string{"columns", "rows", "areas"} {
			fields[key] = map[string]any{"type": "string", "maxLength": 500}
		}
		fields["justify"] = enum(LayoutAlignments())
	}
	if kind == "grid" {
		fields["gridColumns"] = map[string]any{"type": "integer", "enum": []int{12, 24}}
	}
	object := func(properties map[string]any) map[string]any {
		return map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	}
	override := object(maps.Clone(fields))
	breakpoints := map[string]any{}
	for _, breakpoint := range layoutBreakpoints {
		breakpoints[breakpoint] = override
	}
	fields["responsive"] = object(breakpoints)
	return object(fields)
}

var resolvedLayoutContracts = sync.OnceValues(func() (map[string]*jsonschema.Resolved, error) {
	result := make(map[string]*jsonschema.Resolved, len(validLayoutKinds))
	for kind := range validLayoutKinds {
		raw, err := json.Marshal(LayoutPropsSchema(kind))
		if err != nil {
			return nil, err
		}
		var schema jsonschema.Schema
		if err := json.Unmarshal(raw, &schema); err != nil {
			return nil, err
		}
		result[kind], err = schema.Resolve(nil)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
})

func validateVersionedLayout(layout *LayoutSpec, version string) error {
	if version == "" {
		return validateLegacyStackProps(layout.Props)
	}
	if len(layout.Children) > 1 {
		if slices.ContainsFunc(layout.Children, func(n Node) bool { return n.Type == "component" }) {
			return fmt.Errorf("a component must be the only child of its layout")
		}
		if layout.Props.Gap == "" {
			return fmt.Errorf("gap is required for sibling layouts; use 0 for a flush layout")
		}
	}
	schemas, err := resolvedLayoutContracts()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(layout.Props)
	if err != nil {
		return err
	}
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	return schemas[layout.Kind].Validate(value)
}

func validateLegacyStackProps(props LayoutProps) error {
	if props.Direction != "" || props.Wrap != "" || props.JustifyContent != "" {
		return fmt.Errorf("direction, wrap and justifyContent require layoutVersion %s", CurrentLayoutVersion)
	}
	for _, override := range props.Responsive {
		if err := validateLegacyStackProps(override); err != nil {
			return err
		}
	}
	return nil
}

// PageLayoutDigest identifies the ordered spatial composition. Updating a
// provider, translated label, visibility rule or event does not edit the layout.
func PageLayoutDigest(root Node) (string, error) {
	type shape struct {
		Type          string       `json:"type"`
		ID            string       `json:"id"`
		Kind          string       `json:"kind"`
		ClassName     string       `json:"className,omitempty"`
		ClassBindings []Expression `json:"classBindings,omitempty"`
		Props         *LayoutProps `json:"props,omitempty"`
		Children      []shape      `json:"children,omitempty"`
	}
	var visit func(Node, int) (shape, error)
	visit = func(node Node, depth int) (shape, error) {
		// A layout level can contain a component and its content layout.
		if depth > 22 {
			return shape{}, fmt.Errorf("layout nesting depth exceeded")
		}
		result := shape{Type: node.Type}
		var children []Node
		switch {
		case node.Type == "layout" && node.Layout != nil:
			result.ID, result.Kind, result.Props = node.Layout.ID, node.Layout.Kind, &node.Layout.Props
			children = node.Layout.Children
		case node.Type == "component" && node.Component != nil:
			result.ID, result.Kind = node.Component.ID, node.Component.Kind
			result.ClassName, _ = node.Component.Props[ComponentClassNameProp].(string)
			for _, binding := range node.Component.Bindings {
				if binding.Target == ComponentClassNameProp {
					result.ClassBindings = append(result.ClassBindings, binding.Value)
				}
			}
			if node.Component.Content != nil {
				children = []Node{{Type: "layout", Layout: node.Component.Content}}
			}
		default:
			return shape{}, fmt.Errorf("invalid layout node %q", node.Type)
		}
		for _, child := range children {
			item, err := visit(child, depth+1)
			if err != nil {
				return shape{}, err
			}
			result.Children = append(result.Children, item)
		}
		return result, nil
	}
	result, err := visit(root, 0)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw)), nil
}

// RequireCurrentPageLayouts checks the version boundary on new definitions and
// edits to a page's root. Metadata-only edits may retain a published layout.
// Callers still validate the complete candidate with ValidateProtocol/Assemble.
func RequireCurrentPageLayouts(previous, candidate *ApplicationV3) error {
	if candidate == nil {
		return fmt.Errorf("expected V3 application: %w", contracts.Problem("schema_version_unsupported"))
	}
	existing := map[string]PageV3{}
	if previous != nil {
		for _, page := range previous.Pages {
			existing[page.ID] = page
		}
	}
	for _, page := range candidate.Pages {
		if page.LayoutVersion == CurrentLayoutVersion {
			continue
		}
		if prior, ok := existing[page.ID]; ok && page.LayoutVersion == "" && prior.LayoutVersion == "" {
			before, err := PageLayoutDigest(prior.Root)
			if err != nil {
				return fmt.Errorf("%v: %w", err, contracts.Invalid("page_layout_schema", "protocol.pages.root", ""))
			}
			after, err := PageLayoutDigest(page.Root)
			if err != nil {
				return fmt.Errorf("%v: %w", err, contracts.Invalid("page_layout_schema", "protocol.pages.root", ""))
			}
			if before == after {
				continue
			}
		}
		return fmt.Errorf("page %s requires layoutVersion %s: %w", page.ID, CurrentLayoutVersion, contracts.Invalid("page_layout_version", "protocol.pages.layoutVersion", CurrentLayoutVersion))
	}
	return nil
}
