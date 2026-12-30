package internal

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"bashart/backend/capability/protocol/api"
)

// This file is the declarative body transformation DSL. It is a pure,
// stateless tree evaluator: no IO, no package-level mutable state, no clock.
// Unknown operators and malformed operands fail closed with ErrInvalidManifest
// instead of being silently dropped.

// omission is the internal marker produced by $omitEmpty. It is a value, not a
// sentinel var, so the evaluator keeps zero package-level state.
type omission struct{}

func invalidDSL(reason string) error {
	return fmt.Errorf("%w: body dsl: %s", api.ErrInvalidManifest, reason)
}

// evaluateBody evaluates the transformation DSL against a structured request
// context. The caller expands legacy {{placeholders}} before calling, so
// existing manifests keep their exact behavior. It never mutates its inputs.
func evaluateBody(expanded any, request api.GenerationRequest) (any, error) {
	return evalExpr(expanded, dslContext(request))
}

// dslContext projects the neutral request into the namespace the declaration
// expressions address: request.<field> and media.<field> for $map loop vars.
func dslContext(request api.GenerationRequest) map[string]any {
	req := map[string]any{
		"model":           request.Model,
		"prompt":          request.Prompt,
		"instructions":    request.Instructions,
		"operation":       request.Operation,
		"capability":      string(request.Capability),
		"duration":        float64(request.Duration),
		"aspectRatio":     request.AspectRatio,
		"resolution":      request.Resolution,
		"quality":         request.Quality,
		"generateAudio":   request.GenerateAudio,
		"watermark":       request.Watermark,
		"imageCount":      float64(request.ImageCount),
		"images":          mediaList(request.Images),
		"videos":          mediaList(request.Videos),
		"audios":          mediaList(request.Audios),
		"inputs":          mediaList(request.Inputs),
		"providerOptions": providerOptions(request.ProviderOptions),
		"extra":           request.Extra,
	}
	if request.Operation == "" {
		req["operation"] = string(request.Capability)
	}
	if request.Output.AspectRatio != "" {
		req["aspectRatio"] = request.Output.AspectRatio
	}
	if request.Output.Duration != 0 {
		req["duration"] = float64(request.Output.Duration)
	}
	if request.Output.Resolution != "" {
		req["resolution"] = request.Output.Resolution
	}
	return map[string]any{"request": req}
}

func mediaList(refs []api.MediaReference) []any {
	out := make([]any, 0, len(refs))
	for _, ref := range refs {
		value := ref.URL
		if value == "" {
			value = ref.DataURL
		}
		out = append(out, map[string]any{
			"id": ref.ID, "url": ref.URL, "dataUrl": ref.DataURL,
			"value": value, "role": ref.Role, "kind": ref.Kind,
			"order": float64(ref.Order), "mimeType": ref.MIMEType, "name": ref.Name,
		})
	}
	return out
}

func providerOptions(opts map[string]map[string]any) map[string]any {
	out := make(map[string]any, len(opts))
	for provider, values := range opts {
		out[provider] = values
	}
	return out
}

// evalExpr recursively evaluates one node. Plain scalars and ordinary objects
// are returned structurally; a map with exactly one $-prefixed key is an
// operator application.
func evalExpr(node any, ctx map[string]any) (any, error) {
	switch typed := node.(type) {
	case string:
		return typed, nil
	case []any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			value, err := evalExpr(item, ctx)
			if err != nil {
				return nil, err
			}
			if _, skip := value.(omission); skip {
				continue
			}
			out = append(out, value)
		}
		return out, nil
	case map[string]any:
		if op, ok := singleDslKey(typed); ok {
			return evalOperator(op, typed[op], ctx)
		}
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			value, err := evalExpr(item, ctx)
			if err != nil {
				return nil, err
			}
			if _, skip := value.(omission); skip {
				continue
			}
			out[key] = value
		}
		return out, nil
	default:
		return node, nil
	}
}

func singleDslKey(object map[string]any) (string, bool) {
	if len(object) != 1 {
		return "", false
	}
	for key := range object {
		if strings.HasPrefix(key, "$") {
			return key, true
		}
	}
	return "", false
}

func evalOperator(op string, arg any, ctx map[string]any) (any, error) {
	switch op {
	case "$ref":
		path, ok := arg.(string)
		if !ok || strings.TrimSpace(path) == "" || strings.Contains(path, "..") {
			return nil, invalidDSL("$ref requires a safe path")
		}
		value, _ := lookup(ctx, path)
		return value, nil
	case "$toString":
		value, err := evalExpr(arg, ctx)
		if err != nil {
			return nil, err
		}
		if emptyValue(value) {
			return "", nil
		}
		return scalarString(value), nil
	case "$coalesce":
		items, ok := arg.([]any)
		if !ok {
			return nil, invalidDSL("$coalesce requires an array")
		}
		for _, item := range items {
			value, err := evalExpr(item, ctx)
			if err != nil {
				return nil, err
			}
			if !emptyValue(value) {
				return value, nil
			}
		}
		return nil, nil
	case "$omitEmpty":
		value, err := evalExpr(arg, ctx)
		if err != nil {
			return nil, err
		}
		if emptyValue(value) {
			return omission{}, nil
		}
		return value, nil
	case "$concatArrays":
		items, ok := arg.([]any)
		if !ok {
			return nil, invalidDSL("$concatArrays requires an array")
		}
		out := []any{}
		for _, item := range items {
			value, err := evalExpr(item, ctx)
			if err != nil {
				return nil, err
			}
			if emptyValue(value) {
				continue
			}
			array, ok := value.([]any)
			if !ok {
				return nil, invalidDSL("$concatArrays element is not an array")
			}
			out = append(out, array...)
		}
		return out, nil
	case "$map":
		return evalMap(arg, ctx)
	case "$sortByOrder":
		value, err := evalExpr(arg, ctx)
		if err != nil {
			return nil, err
		}
		if emptyValue(value) {
			return []any{}, nil
		}
		array, ok := value.([]any)
		if !ok {
			array = []any{value}
		}
		sorted := append([]any(nil), array...)
		sort.SliceStable(sorted, func(i, j int) bool { return orderOf(sorted[i]) < orderOf(sorted[j]) })
		return sorted, nil
	case "$if":
		spec, ok := arg.(map[string]any)
		if !ok {
			return nil, invalidDSL("$if requires an object")
		}
		condition, ok := spec["condition"]
		if !ok {
			return nil, invalidDSL("$if requires condition")
		}
		value, err := evalExpr(condition, ctx)
		if err != nil {
			return nil, err
		}
		branch, exists := spec["else"]
		if truthy(value) {
			branch, exists = spec["then"]
			if !exists {
				return nil, invalidDSL("$if requires then")
			}
		}
		return evalExpr(branch, ctx)
	case "$gt":
		items, ok := arg.([]any)
		if !ok || len(items) != 2 {
			return nil, invalidDSL("$gt requires two operands")
		}
		left, err := evalExpr(items[0], ctx)
		if err != nil {
			return nil, err
		}
		right, err := evalExpr(items[1], ctx)
		if err != nil {
			return nil, err
		}
		leftNum, leftOK := numericValue(left)
		rightNum, rightOK := numericValue(right)
		if !leftOK || !rightOK {
			return nil, invalidDSL("$gt requires numeric operands")
		}
		return leftNum > rightNum, nil
	case "$filter":
		return evalFilter(arg, ctx)
	case "$len":
		return evalLen(arg, ctx)
	case "$eq":
		return evalEquality(arg, ctx)
	case "$in":
		return evalIn(arg, ctx)
	case "$and":
		return evalAnd(arg, ctx)
	case "$dataMime", "$dataPayload":
		return evalDataPart(op, arg, ctx)
	default:
		return nil, invalidDSL("unsupported operator " + op)
	}
}

// evalFilter keeps the array items for which the where condition holds, binding
// each item to the declared name in the child scope.
func evalFilter(arg any, ctx map[string]any) (any, error) {
	spec, ok := arg.(map[string]any)
	if !ok {
		return nil, invalidDSL("$filter requires an object")
	}
	from, ok := spec["from"]
	if !ok {
		return nil, invalidDSL("$filter requires from")
	}
	name, ok := spec["as"].(string)
	if !ok || strings.TrimSpace(name) == "" || strings.HasPrefix(name, "$") {
		return nil, invalidDSL("$filter requires a binding name")
	}
	where, ok := spec["where"]
	if !ok {
		return nil, invalidDSL("$filter requires where")
	}
	source, err := evalExpr(from, ctx)
	if err != nil {
		return nil, err
	}
	if emptyValue(source) {
		return []any{}, nil
	}
	items, ok := source.([]any)
	if !ok {
		items = []any{source}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		child := make(map[string]any, len(ctx)+1)
		for key, value := range ctx {
			child[key] = value
		}
		child[name] = item
		condition, err := evalExpr(where, child)
		if err != nil {
			return nil, err
		}
		if truthy(condition) {
			out = append(out, item)
		}
	}
	return out, nil
}

// evalLen returns the size of an array, object or rune string; other scalars
// report zero, mirroring the schema's stateless truthy/falsy model.
func evalLen(arg any, ctx map[string]any) (any, error) {
	value, err := evalExpr(arg, ctx)
	if err != nil {
		return nil, err
	}
	switch typed := value.(type) {
	case []any:
		return float64(len(typed)), nil
	case map[string]any:
		return float64(len(typed)), nil
	case string:
		return float64(len([]rune(typed))), nil
	default:
		return 0, nil
	}
}

func evalEquality(arg any, ctx map[string]any) (any, error) {
	items, ok := arg.([]any)
	if !ok || len(items) != 2 {
		return nil, invalidDSL("$eq requires two operands")
	}
	left, err := evalExpr(items[0], ctx)
	if err != nil {
		return nil, err
	}
	right, err := evalExpr(items[1], ctx)
	if err != nil {
		return nil, err
	}
	return valuesEqual(left, right), nil
}

func evalIn(arg any, ctx map[string]any) (any, error) {
	items, ok := arg.([]any)
	if !ok || len(items) != 2 {
		return nil, invalidDSL("$in requires two operands")
	}
	left, err := evalExpr(items[0], ctx)
	if err != nil {
		return nil, err
	}
	right, err := evalExpr(items[1], ctx)
	if err != nil {
		return nil, err
	}
	options, ok := right.([]any)
	if !ok {
		return nil, invalidDSL("$in requires an array of options")
	}
	for _, option := range options {
		if valuesEqual(left, option) {
			return true, nil
		}
	}
	return false, nil
}

func evalAnd(arg any, ctx map[string]any) (any, error) {
	items, ok := arg.([]any)
	if !ok {
		return nil, invalidDSL("$and requires an array")
	}
	for _, item := range items {
		value, err := evalExpr(item, ctx)
		if err != nil {
			return nil, err
		}
		if !truthy(value) {
			return false, nil
		}
	}
	return true, nil
}

func evalDataPart(op string, arg any, ctx map[string]any) (any, error) {
	value, err := evalExpr(arg, ctx)
	if err != nil {
		return nil, err
	}
	text := scalarString(value)
	if op == "$dataMime" {
		return dataMIME(text), nil
	}
	return dataPayload(text), nil
}

// valuesEqual compares two decoded values structurally via their JSON
// encoding, so strings, numbers, booleans and arrays compare without type
// coercion between the wire forms.
func valuesEqual(left, right any) bool {
	leftJSON, _ := json.Marshal(left)
	rightJSON, _ := json.Marshal(right)
	return string(leftJSON) == string(rightJSON)
}

func dataMIME(value string) string {
	if strings.HasPrefix(value, "data:") {
		if index := strings.Index(value, ";"); index > 5 {
			return value[5:index]
		}
	}
	return "application/octet-stream"
}

func dataPayload(value string) string {
	if strings.HasPrefix(value, "data:") {
		if index := strings.Index(value, ","); index >= 0 {
			return value[index+1:]
		}
	}
	return value
}

func evalMap(arg any, ctx map[string]any) (any, error) {
	spec, ok := arg.(map[string]any)
	if !ok {
		return nil, invalidDSL("$map requires an object")
	}
	from, ok := spec["from"]
	if !ok {
		return nil, invalidDSL("$map requires from")
	}
	name, ok := spec["as"].(string)
	if !ok || strings.TrimSpace(name) == "" || strings.HasPrefix(name, "$") {
		return nil, invalidDSL("$map requires a binding name")
	}
	in, ok := spec["in"]
	if !ok {
		return nil, invalidDSL("$map requires in")
	}
	source, err := evalExpr(from, ctx)
	if err != nil {
		return nil, err
	}
	if emptyValue(source) {
		return []any{}, nil
	}
	items, ok := source.([]any)
	if !ok {
		items = []any{source}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		child := make(map[string]any, len(ctx)+1)
		for key, value := range ctx {
			child[key] = value
		}
		child[name] = item
		value, err := evalExpr(in, child)
		if err != nil {
			return nil, err
		}
		if _, skip := value.(omission); skip {
			continue
		}
		out = append(out, value)
	}
	return out, nil
}

func emptyValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case omission:
		return true
	case string:
		return strings.TrimSpace(typed) == ""
	case []any:
		return len(typed) == 0
	case map[string]any:
		return len(typed) == 0
	default:
		return false
	}
}

func truthy(value any) bool {
	if emptyValue(value) {
		return false
	}
	switch typed := value.(type) {
	case bool:
		return typed
	case float64:
		return typed != 0
	case int:
		return typed != 0
	default:
		return true
	}
}

func orderOf(value any) float64 {
	if object, ok := value.(map[string]any); ok {
		if order, ok := numericValue(object["order"]); ok {
			return order
		}
	}
	return 0
}
