package internal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"

	"bashart/backend/capability/channeladmin/api"
)

// normalizeLegacyEnvelope maps camelCase export keys onto the canonical
// snake_case DTO names while preserving opaque JSON values verbatim. Field
// names come from the api DTO json tags (single declaration): any key that is
// neither canonical nor a camelCase spelling of a declared field is left
// untouched so the strict decoder still rejects it with its original name.
func normalizeLegacyEnvelope(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // int64 microcredits must never round-trip through float64
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("trailing content after JSON object")
	}
	return json.Marshal(normalizeValue(value, reflect.TypeOf(api.ChannelTransferFile{})))
}

func normalizeValue(value any, typ reflect.Type) any {
	for typ.Kind() == reflect.Ptr {
		typ = typ.Elem()
	}
	if typ == reflect.TypeOf(json.RawMessage{}) {
		return value // capability_config / token_price_rules are opaque JSON
	}
	switch typ.Kind() {
	case reflect.Struct:
		obj, ok := value.(map[string]any)
		if !ok {
			return value
		}
		tierType := reflect.TypeOf(api.ChannelTransferTier{})
		fields := declaredFields(typ)
		out := make(map[string]any, len(obj))
		for key, child := range obj {
			if fieldType, ok := fields[key]; ok {
				out[key] = normalizeValue(child, fieldType)
				continue
			}
			snake := camelToSnake(key)
			if fieldType, ok := fields[snake]; ok {
				out[snake] = normalizeValue(child, fieldType)
				continue
			}
			// The previous deployment nests upstream cost legs under
			// costPricing; this deployment carries flat cost_* legs on the tier.
			if typ == tierType && snake == "cost_pricing" {
				flattenCostPricing(child, fields, out)
				continue
			}
			out[key] = child // strict decoder reports the unknown key
		}
		return out
	case reflect.Slice, reflect.Array:
		arr, ok := value.([]any)
		if !ok {
			return value
		}
		for i, item := range arr {
			arr[i] = normalizeValue(item, typ.Elem())
		}
		return arr
	default:
		return value
	}
}

func declaredFields(typ reflect.Type) map[string]reflect.Type {
	fields := make(map[string]reflect.Type, typ.NumField())
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if !field.IsExported() {
			continue
		}
		name := strings.Split(field.Tag.Get("json"), ",")[0]
		if name == "" {
			name = field.Name
		}
		if name == "-" {
			continue
		}
		fields[name] = field.Type
	}
	return fields
}

func flattenCostPricing(child any, tierFields map[string]reflect.Type, out map[string]any) {
	obj, ok := child.(map[string]any)
	if !ok {
		out["cost_pricing"] = child // strict decoder reports the bad field
		return
	}
	for key, val := range obj {
		target := "cost_" + camelToSnake(key)
		if _, ok := tierFields[target]; !ok {
			out["cost_pricing"] = child
			return
		}
		if _, exists := out[target]; exists {
			out["cost_pricing"] = child
			return
		}
		out[target] = val
	}
}

func camelToSnake(key string) string {
	var out strings.Builder
	out.Grow(len(key) + 4)
	for i := 0; i < len(key); i++ {
		c := key[i]
		if c >= 'A' && c <= 'Z' {
			if i > 0 {
				out.WriteByte('_')
			}
			out.WriteByte(c + ('a' - 'A'))
		} else {
			out.WriteByte(c)
		}
	}
	return out.String()
}
