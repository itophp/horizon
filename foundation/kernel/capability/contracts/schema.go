package contracts

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/eino-contrib/jsonschema"
)

// Schema is the compact JSON Schema subset a capability may declare as its
// input or output contract. It is intentionally small: the platform must be able to validate the
// same document it publishes to the UI, the agent and external adapters, so every
// keyword used here has one deterministic check.
type Schema struct {
	Type         string    `json:"type"`
	AnyOf        []*Schema `json:"anyOf,omitempty"`
	Description  string    `json:"description,omitempty"`
	Confidential bool      `json:"x-confidential,omitempty"`
	// BusinessData is available to authorized callers but excluded from logs
	// and clear-text approval envelopes. Credentials remain Confidential.
	BusinessData bool `json:"x-business-data,omitempty"`
	// ModelProjection suppresses storage annotations only during JSON encoding.
	ModelProjection bool `json:"-"`
	// UIOnly omits optional presentation parameters from model-facing
	// schemas. The executor still checks the trusted origin.
	UIOnly     bool               `json:"x-ui-only,omitempty"`
	Properties map[string]*Schema `json:"properties,omitempty"`
	Required   []string           `json:"required,omitempty"`
	Items      *Schema            `json:"items,omitempty"`
	Enum       []string           `json:"enum,omitempty"`
	Format     string             `json:"format,omitempty"`
	MinLength  *int               `json:"minLength,omitempty"`
	MaxLength  *int               `json:"maxLength,omitempty"`
	Minimum    *float64           `json:"minimum,omitempty"`
	Maximum    *float64           `json:"maximum,omitempty"`
	MinItems   *int               `json:"minItems,omitempty"`
	MaxItems   *int               `json:"maxItems,omitempty"`
	// AdditionalProperties is always published explicitly. Capability inputs are
	// closed by default: an agent that invents a field is rejected instead of
	// having the value silently ignored.
	AdditionalProperties bool `json:"additionalProperties"`
}

// Validate checks a decoded argument object against the contract.
func (s *Schema) Validate(in Input) error {
	if s == nil || s.Type != "object" {
		return Invalid("type", "input", "object")
	}
	return s.validate(map[string]any(in), "input")
}

// ValidateValue checks a decoded output value against its declared schema.
func (s *Schema) ValidateValue(value any) error {
	return s.validate(value, "result")
}

func (s *Schema) validate(value any, path string) error {
	if s == nil {
		return Invalid("unsupportedSchema", path, "")
	}
	if len(s.AnyOf) > 0 {
		for _, alternative := range s.AnyOf {
			if alternative.validate(value, path) == nil {
				return nil
			}
		}
		return Invalid("anyOf", path, "")
	}
	switch s.Type {
	case "object":
		object, ok := value.(map[string]any)
		if !ok {
			return Invalid("type", path, s.Type)
		}
		for _, key := range s.Required {
			if _, present := object[key]; !present {
				return Invalid("required", path+"."+key, "")
			}
		}
		for _, key := range slices.Sorted(maps.Keys(object)) {
			raw := object[key]
			child, declared := s.Properties[key]
			if !declared {
				if s.AdditionalProperties {
					continue
				}
				return Invalid("additionalProperties", path, "")
			}
			if err := child.validate(raw, path+"."+key); err != nil {
				return err
			}
		}
	case "array":
		items, ok := value.([]any)
		if !ok {
			return Invalid("type", path, s.Type)
		}
		if s.MinItems != nil && len(items) < *s.MinItems {
			return Invalid("minItems", path, strconv.Itoa(*s.MinItems))
		}
		if s.MaxItems != nil && len(items) > *s.MaxItems {
			return Invalid("maxItems", path, strconv.Itoa(*s.MaxItems))
		}
		for index, item := range items {
			if err := s.Items.validate(item, fmt.Sprintf("%s[%d]", path, index)); err != nil {
				return err
			}
		}
	case "string":
		text, ok := value.(string)
		if !ok {
			return Invalid("type", path, s.Type)
		}
		length := len([]rune(text))
		if s.MinLength != nil && length < *s.MinLength {
			return Invalid("minLength", path, strconv.Itoa(*s.MinLength))
		}
		if s.MaxLength != nil && length > *s.MaxLength {
			return Invalid("maxLength", path, strconv.Itoa(*s.MaxLength))
		}
		if s.Format == "date" {
			if _, err := time.Parse(time.DateOnly, text); err != nil {
				return Invalid("format", path, "YYYY-MM-DD")
			}
		}
		if len(s.Enum) > 0 {
			matched := false
			for _, allowed := range s.Enum {
				if allowed == text {
					matched = true
					break
				}
			}
			if !matched {
				return Invalid("enum", path, strings.Join(s.Enum, ", "))
			}
		}
	case "integer":
		number, ok := numeric(value)
		if !ok || math.Trunc(number) != number {
			return Invalid("type", path, s.Type)
		}
		return s.bounds(number, path)
	case "number":
		number, ok := numeric(value)
		if !ok {
			return Invalid("type", path, s.Type)
		}
		return s.bounds(number, path)
	case "boolean":
		if _, ok := value.(bool); !ok {
			return Invalid("type", path, s.Type)
		}
	default:
		return Invalid("unsupportedSchema", path, "")
	}
	return nil
}

func (s *Schema) bounds(value float64, path string) error {
	if s.Minimum != nil && value < *s.Minimum {
		return Invalid("minimum", path, strconv.FormatFloat(*s.Minimum, 'g', -1, 64))
	}
	if s.Maximum != nil && value > *s.Maximum {
		return Invalid("maximum", path, strconv.FormatFloat(*s.Maximum, 'g', -1, 64))
	}
	return nil
}

func numeric(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	}
	return 0, false
}

// JSON renders the published contract. Map keys are sorted by encoding/json, so
// repeated renders are byte stable and the UI can diff them.
func (s *Schema) JSON() json.RawMessage {
	raw, err := json.Marshal(s)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return raw
}

// A pure union has no enclosing object constraints. Each alternative owns its
// additionalProperties policy.
func (s Schema) MarshalJSON() ([]byte, error) {
	if s.ModelProjection {
		// The adapters accept only public JSON Schema keywords. The server
		// still needs the classification when rechecking a projected input.
		s.BusinessData = false
	}
	if len(s.AnyOf) > 0 {
		return json.Marshal(struct {
			AnyOf        []*Schema `json:"anyOf"`
			Description  string    `json:"description,omitempty"`
			Confidential bool      `json:"x-confidential,omitempty"`
			BusinessData bool      `json:"x-business-data,omitempty"`
			UIOnly       bool      `json:"x-ui-only,omitempty"`
		}{s.AnyOf, s.Description, s.Confidential, s.BusinessData, s.UIOnly})
	}
	type plain Schema
	return json.Marshal(plain(s))
}

// Document converts the contract to the JSON Schema type used by Eino tools and
// by external MCP adapters. The conversion is a round trip through JSON, which
// keeps a single source of truth for the contract.
func (s *Schema) Document() (*jsonschema.Schema, error) {
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, fmt.Errorf("capability schema: %w", err)
	}
	document := &jsonschema.Schema{}
	if err = json.Unmarshal(raw, document); err != nil {
		return nil, fmt.Errorf("capability schema: %w", err)
	}
	return document, nil
}

// Object builds the root contract with required fields derived from the
// properties that must always be present.
func Object(properties map[string]*Schema, required ...string) *Schema {
	sort.Strings(required)
	return &Schema{Type: "object", Properties: properties, Required: required, AdditionalProperties: false}
}
