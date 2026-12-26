package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"

	"horizon/foundation/kernel/capability/contracts"
)

// WithListPaging gives an existing snapshot read an optional page over its
// top-level lists. Authorization, ordering and filtering stay in the handler.
// Without a page, callers receive the original result unchanged.
func (e Entry) WithListPaging() Entry {
	d := &e.Definition
	if !d.ReadOnly || e.Handler.Execute == nil || d.Input.Type != "object" || d.Output.Type != "object" ||
		d.Input.Properties["page"] != nil || d.Output.Properties["nextOffset"] != nil {
		panic("invalid list paging declaration for " + d.Key())
	}
	page := contracts.Object(map[string]*contracts.Schema{
		"offset": contracts.Int(0, 1<<53-1), "limit": contracts.Int(1, 1<<53-1),
	}, "offset", "limit")
	page.Description = "Page every top-level list independently using the same offset and limit. Start at offset 0. Continue with nextOffset until it is absent."
	input, output := *d.Input, *d.Output
	input.Properties = map[string]*contracts.Schema{"page": page}
	maps.Copy(input.Properties, d.Input.Properties)
	output.Properties = maps.Clone(d.Output.Properties)
	output.Properties["nextOffset"] = contracts.Int(1, 1<<53-1)
	d.Input, d.Output = &input, &output
	run := e.Handler.Execute
	e.Handler.Execute = func(ctx context.Context, in contracts.Input) (contracts.Output, error) {
		if _, ok := in["page"]; !ok {
			return run(ctx, in)
		}
		var args struct{ Page struct{ Offset, Limit int64 } }
		if err := contracts.Bind(in, &args); err != nil {
			return contracts.Output{}, err
		}
		request := maps.Clone(in)
		delete(request, "page")
		out, err := run(ctx, request)
		if err != nil {
			return out, err
		}
		// Normalize typed structs and maps to the same wire representation,
		// preserving integer precision and the original field paths for masking.
		raw, err := json.Marshal(out.Data)
		if err != nil {
			return contracts.Output{}, err
		}
		var data map[string]any
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err = dec.Decode(&data); err != nil {
			return contracts.Output{}, err
		}
		offset, end := args.Page.Offset, args.Page.Offset+args.Page.Limit
		for field, schema := range output.Properties {
			if schema.Type != "array" {
				continue
			}
			values, ok := data[field].([]any)
			if !ok {
				continue
			}
			size := int64(len(values))
			data[field] = values[min(offset, size):min(end, size)]
			if end < size {
				data["nextOffset"] = end
			}
		}
		out.Data = data
		return out, nil
	}
	return e
}
