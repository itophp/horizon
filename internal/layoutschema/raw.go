package layoutschema

import (
	"encoding/json"
	"fmt"
	"sync"

	js "github.com/google/jsonschema-go/jsonschema"
)

var resolvedPage = sync.OnceValues(func() (*js.Resolved, error) {
	schema, err := Page(CLI)
	if err != nil {
		return nil, err
	}
	return schema.Resolve(nil)
})

// ValidatePage checks JSON before decoding into Go strings or pointers, which
// would otherwise erase the distinction between an omitted field and null.
func ValidatePage(raw json.RawMessage) error {
	var page map[string]any
	if err := json.Unmarshal(raw, &page); err != nil {
		return err
	}
	schema, err := resolvedPage()
	if err != nil {
		return err
	}
	return schema.Validate(page)
}

// ValidateApplication checks authored V3 pages in a complete definition.
// Retained definitions continue through their existing read path.
func ValidateApplication(raw []byte) error {
	var app struct {
		Protocol struct {
			Pages []json.RawMessage `json:"pages"`
		} `json:"protocol"`
	}
	if err := json.Unmarshal(raw, &app); err != nil {
		return err
	}
	for i, page := range app.Protocol.Pages {
		if err := ValidatePage(page); err != nil {
			return fmt.Errorf("protocol.pages[%d]: %w", i, err)
		}
	}
	return nil
}
