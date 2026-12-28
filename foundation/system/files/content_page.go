package files

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"maps"

	"horizon/foundation/kernel/capability/contracts"
)

// WithContentPaging adds an opt-in window to a file read. Owners still
// authorize and verify the complete file on every request.
func WithContentPaging(d contracts.Definition) contracts.Definition {
	cursor := contracts.Object(map[string]*contracts.Schema{
		"offset": contracts.Int(1, 1<<53-1), "digest": contracts.Str(64, 64),
	}, "offset", "digest")
	limit := contracts.Int(1, 1<<53-1)
	page := contracts.Object(map[string]*contracts.Schema{"bytes": limit, "cursor": cursor}, "bytes")
	page.Description = "Read binary content in parts. Start with {\"bytes\":6000} for a model tool. Base64-decode each part independently and concatenate the bytes. Pass nextContentPage as contentPage on the same resource until absent. Restart on conflict."
	input, output := *d.Input, *d.Output
	input.Properties, output.Properties = maps.Clone(input.Properties), maps.Clone(output.Properties)
	input.Properties["contentPage"] = page
	output.Properties["nextContentPage"] = contracts.Object(page.Properties, "bytes", "cursor")
	d.Input, d.Output = &input, &output
	return d
}

// ContentPage works on verified bytes only. No cursor contains a key or
// path to storage. Even a mutable binding such as a logo cannot mix versions.
func ContentPage(in contracts.Input, data []byte, fields map[string]any, summary string) (contracts.Output, error) {
	var args struct {
		ContentPage struct {
			Bytes  int64
			Cursor *struct {
				Offset int64
				Digest string
			}
		}
	}
	if err := contracts.Bind(in, &args); err != nil {
		return contracts.Output{}, err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	var offset int64
	if c := args.ContentPage.Cursor; c != nil {
		if c.Digest != digest {
			return contracts.Output{}, contracts.Problem("conflict")
		}
		if c.Offset >= int64(len(data)) {
			return contracts.Output{}, contracts.Invalid("invalid_format", "contentPage.cursor.offset", "")
		}
		offset = c.Offset
	}
	end := min(offset+args.ContentPage.Bytes, int64(len(data)))
	fields["content"] = base64.StdEncoding.EncodeToString(data[offset:end])
	if end < int64(len(data)) {
		fields["nextContentPage"] = map[string]any{"bytes": args.ContentPage.Bytes, "cursor": map[string]any{"offset": end, "digest": digest}}
	}
	return contracts.Output{Data: fields, Summary: summary}, nil
}
