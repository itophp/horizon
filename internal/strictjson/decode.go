// Package strictjson reads typed design inputs. In particular, encoding/json
// otherwise accepts repeated properties and case-insensitive field matches.
package strictjson

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
	"unicode/utf8"
)

func Decode(raw []byte, dest any) error {
	if !utf8.Valid(raw) {
		return fmt.Errorf("invalid UTF-8")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := check(d, reflect.TypeOf(dest), "$"); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return fmt.Errorf("trailing JSON at byte %d", d.InputOffset())
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(dest)
}

func check(d *json.Decoder, typ reflect.Type, path string) error {
	for typ != nil && typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	tok, err := d.Token()
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if tok == nil && typ != nil && typ.Kind() != reflect.Interface {
		return fmt.Errorf("%s: null is not a value", path)
	}
	switch tok {
	case json.Delim('{'):
		seen := map[string]int64{}
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return err
			}
			name := key.(string)
			if at, ok := seen[name]; ok {
				return fmt.Errorf("%s.%s repeated (first at byte %d)", path, name, at)
			}
			seen[name] = d.InputOffset()
			var child reflect.Type
			if typ != nil && typ.Kind() == reflect.Struct {
				for i := 0; i < typ.NumField(); i++ {
					f := typ.Field(i)
					jsonName, _, _ := strings.Cut(f.Tag.Get("json"), ",")
					if f.IsExported() && jsonName != "-" && ((jsonName != "" && jsonName == name) || (jsonName == "" && f.Name == name)) {
						child = f.Type
						break
					}
				}
				if child == nil {
					return fmt.Errorf("%s.%s: unknown field", path, name)
				}
			} else if typ != nil && typ.Kind() == reflect.Map {
				child = typ.Elem()
			}
			if err := check(d, child, path+"."+name); err != nil {
				return err
			}
		}
		_, err = d.Token()
	case json.Delim('['):
		var elem reflect.Type
		if typ != nil && typ.Kind() == reflect.Slice {
			elem = typ.Elem()
		}
		for i := 0; d.More(); i++ {
			if err := check(d, elem, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
		_, err = d.Token()
	}
	return err
}
