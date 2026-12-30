package navigation

import (
	"sync"

	ar "horizon/foundation/kernel/applicationruntime"
)

var menuUIOnce sync.Once

// RegisterMenuUIContract contributes the trusted component contract for the
// management list. The component reads its bound provider, reorders rows
// locally and submits the new order; provider and action bindings stay page
// metadata.
func RegisterMenuUIContract() {
	menuUIOnce.Do(func() {
		ar.RegisterUIContracts(ar.UIContract{
			Name: "menu-order-panel", Version: "1.0", Category: "element",
			Description: "Ordered menu management list. Reads the projected menu items, moves rows with move events and submits the complete order.",
			PropsSchema: `{"type":"object","additionalProperties":false}`,
			Events:      []string{"save", "saved"},
			Slots:       []string{}, Binding: "data",
			ReadOnly: "Preview keeps the projected order and disables moving and saving.",
			Example:  `{"type":"component","component":{"id":"menu-order","kind":"menu-order-panel","version":"1.0","props":{}}}`,
		}, ar.UIContract{
			Name: "menu-order-panel", Version: "1.1", Category: "element",
			Description: "Preview and apply versioned menu placements across the visible domains and groups.",
			PropsSchema: `{"type":"object","additionalProperties":false}`,
			Events:      []string{"save", "saved"}, Slots: []string{}, Binding: "data",
			ReadOnly: "Preview does not load or modify the navigation catalog.",
			Example:  `{"type":"component","component":{"id":"menu-order","kind":"menu-order-panel","version":"1.1","props":{}}}`,
		})
	})
}
