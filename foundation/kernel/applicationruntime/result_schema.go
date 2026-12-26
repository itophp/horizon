package applicationruntime

import (
	"fmt"
	"reflect"
	"strings"

	"horizon/foundation/kernel/capability/contracts"
)

// ResultSchema describes the JSON fields of a Runtime response. Marshaling a
// zero-value response loses omitted fields and does not produce JSON Schema.
func ResultSchema[T any]() *contracts.Schema {
	return resultType(reflect.TypeFor[T](), map[reflect.Type]bool{})
}

func resultType(t reflect.Type, parents map[reflect.Type]bool) *contracts.Schema {
	switch t.Kind() {
	case reflect.Pointer:
		return resultType(t.Elem(), parents)
	case reflect.Slice:
		return &contracts.Schema{Type: "array", Items: resultType(t.Elem(), parents)}
	case reflect.String:
		return &contracts.Schema{Type: "string"}
	case reflect.Int, reflect.Int64:
		return &contracts.Schema{Type: "integer"}
	case reflect.Float64:
		return &contracts.Schema{Type: "number"}
	case reflect.Bool:
		return &contracts.Schema{Type: "boolean"}
	case reflect.Map:
		return contracts.FreeObject()
	case reflect.Struct:
		// The component protocol validates recursive nodes and provider-specific
		// initial/default values. They are objects at the capability boundary.
		if parents[t] || t == reflect.TypeFor[DataSpec]() || t == reflect.TypeFor[ListFilterField]() {
			return contracts.FreeObject()
		}
		parents[t] = true
		defer delete(parents, t)
		properties := map[string]*contracts.Schema{}
		var required []string
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
			if !f.IsExported() || name == "-" {
				continue
			}
			if name == "" {
				name = f.Name
			}
			properties[name] = resultType(f.Type, parents)
			if !strings.Contains(options, "omitempty") {
				required = append(required, name)
			}
		}
		return contracts.Object(properties, required...)
	default:
		panic(fmt.Sprintf("unsupported runtime result type %s", t))
	}
}
