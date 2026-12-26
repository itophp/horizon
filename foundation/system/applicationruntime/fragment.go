package applicationruntime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"unicode/utf8"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

// A JSON string containing already encoded JSON grows by at most one escape
// per byte. Keep the encoded page below the 10 kB inspection response budget.
const fragmentBytes = 4800

// withMetadataFragments applies only to transient definition reads. Every
// request reruns the same authorization and projection before selecting data.
// A cursor identifies the selected JSON, never an authorization or cached value.
func withMetadataFragments(e registry.Entry) registry.Entry {
	d := &e.Definition
	if !d.TransientResult || !d.ReadOnly || d.Output.HasConfidentialFields() || e.Handler.Execute == nil {
		panic("invalid Runtime metadata read " + d.Key())
	}
	cursor := contracts.Object(map[string]*contracts.Schema{
		"offset": contracts.Int(1, 1<<53-1), "digest": contracts.Str(64, 64),
	}, "offset", "digest")
	fragment := contracts.Object(map[string]*contracts.Schema{
		"path": {Type: "array", Items: contracts.Text()}, "cursor": cursor,
	}, "path")
	fragment.Description = "Read authorized JSON in parts. Use path [] for the whole result, or object keys and zero-based array indices as strings. Append fragment.json verbatim and pass fragment.next as cursor with the same path until next is absent. Restart on conflict."
	d.Input.Properties["fragment"] = fragment
	page := contracts.Object(map[string]*contracts.Schema{
		"json": contracts.Text(), "totalBytes": contracts.Int(1, 1<<53-1), "next": cursor,
	}, "json", "totalBytes")
	d.Output = &contracts.Schema{AnyOf: []*contracts.Schema{d.Output, contracts.Object(map[string]*contracts.Schema{"fragment": page}, "fragment")}}
	run := e.Handler.Execute
	e.Handler.Execute = func(ctx context.Context, in contracts.Input) (contracts.Output, error) {
		out, err := run(ctx, in)
		if err != nil || in["fragment"] == nil {
			return out, err
		}
		out.Data, err = metadataFragment(out.Data, in)
		return out, err
	}
	return e
}

func metadataFragment(value any, in contracts.Input) (map[string]any, error) {
	var args struct {
		Fragment struct {
			Path   []string
			Cursor *struct {
				Offset int64
				Digest string
			}
		}
	}
	if err := contracts.Bind(in, &args); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	if len(args.Fragment.Path) > 0 {
		// Select from wire fields only. Do not reflect into Go structs or
		// convert integer identifiers to floating point.
		var node any
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err = decoder.Decode(&node); err != nil {
			return nil, err
		}
		for _, key := range args.Fragment.Path {
			switch child := node.(type) {
			case map[string]any:
				var found bool
				if node, found = child[key]; !found {
					return nil, contracts.Problem("not_found")
				}
			case []any:
				index, parseErr := strconv.Atoi(key)
				if parseErr != nil || index < 0 || index >= len(child) || strconv.Itoa(index) != key {
					return nil, contracts.Problem("not_found")
				}
				node = child[index]
			default:
				return nil, contracts.Problem("not_found")
			}
		}
		raw, err = json.Marshal(node)
		if err != nil {
			return nil, err
		}
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	var offset int64
	if cursor := args.Fragment.Cursor; cursor != nil {
		if cursor.Digest != digest {
			return nil, contracts.Problem("conflict")
		}
		offset = cursor.Offset
		if offset >= int64(len(raw)) || !utf8.RuneStart(raw[offset]) {
			return nil, contracts.Invalid("invalid_format", "fragment.cursor.offset", "")
		}
	}
	end := min(offset+fragmentBytes, int64(len(raw)))
	for end < int64(len(raw)) && !utf8.RuneStart(raw[end]) {
		end--
	}
	part := map[string]any{"json": string(raw[offset:end]), "totalBytes": len(raw)}
	if end < int64(len(raw)) {
		part["next"] = map[string]any{"offset": end, "digest": digest}
	}
	return map[string]any{"fragment": part}, nil
}
