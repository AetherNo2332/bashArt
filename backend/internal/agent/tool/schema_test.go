package tool

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func rawSchema(t *testing.T, value map[string]any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestAgentToolSchemaReportsFieldPaths(t *testing.T) {
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"snapshotHash": map[string]any{"type": "string"},
			"mode":         map[string]any{"type": "string", "enum": []any{"row", "grid"}},
			"count":        map[string]any{"type": "integer", "minimum": 1, "maximum": 20},
			"nodeIds":      map[string]any{"type": "array", "maxItems": 2, "items": map[string]any{"type": "string"}},
		},
		"required":             []string{"snapshotHash"},
		"additionalProperties": false,
	}
	cases := []struct {
		name  string
		raw   string
		field string
		issue string
	}{
		{name: "missing required", raw: `{}`, field: "snapshotHash", issue: "required"},
		{name: "null required", raw: `{"snapshotHash":null}`, field: "snapshotHash", issue: "required"},
		{name: "wrong type", raw: `{"snapshotHash":12}`, field: "snapshotHash", issue: "type_mismatch"},
		{name: "unknown field", raw: `{"snapshotHash":"h","extra":1}`, field: "extra", issue: "unknown_field"},
		{name: "enum", raw: `{"snapshotHash":"h","mode":"circle"}`, field: "mode", issue: "invalid_value"},
		{name: "maximum", raw: `{"snapshotHash":"h","count":21}`, field: "count", issue: "invalid_value"},
		{name: "array max", raw: `{"snapshotHash":"h","nodeIds":["a","b","c"]}`, field: "nodeIds", issue: "item_count"},
		{name: "array item", raw: `{"snapshotHash":"h","nodeIds":[1]}`, field: "nodeIds[0]", issue: "type_mismatch"},
		{name: "invalid json", raw: `{"snapshotHash":`, field: "arguments", issue: "invalid_json"},
		{name: "not object", raw: `["snapshotHash"]`, field: "arguments", issue: "type_mismatch"},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			err := ValidateArguments(rawSchema(t, schema), item.raw)
			var fieldErr *FieldError
			if !errors.As(err, &fieldErr) {
				t.Fatalf("expected *FieldError, got %v", err)
			}
			if fieldErr.Field != item.field || fieldErr.Issue != item.issue {
				t.Fatalf("got %s/%s, want %s/%s", fieldErr.Field, fieldErr.Issue, item.field, item.issue)
			}
		})
	}
	if err := ValidateArguments(rawSchema(t, schema), `{"snapshotHash":"h","mode":"row","count":3,"nodeIds":["a"]}`); err != nil {
		t.Fatalf("valid arguments rejected: %v", err)
	}
}

func TestAgentToolSchemaConditionalBranches(t *testing.T) {
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"ops": map[string]any{"type": "array", "items": map[string]any{
				"oneOf": []map[string]any{
					{"properties": map[string]any{"type": map[string]any{"const": "add"}, "nodeType": map[string]any{"minLength": 1}}, "required": []string{"type", "nodeType"}},
					{"properties": map[string]any{"type": map[string]any{"const": "update"}, "patch": map[string]any{"type": "object"}}, "required": []string{"type", "patch"}},
				},
			}},
		},
		"required": []string{"ops"},
	}
	raw := rawSchema(t, schema)
	err := ValidateArguments(raw, `{"ops":[{"type":"add","nodeType":"text"}]}`)
	if err != nil {
		t.Fatalf("valid branch rejected: %v", err)
	}
	err = ValidateArguments(raw, `{"ops":[{"type":"add"}]}`)
	var fieldErr *FieldError
	if !errors.As(err, &fieldErr) || fieldErr.Field != "ops[0].nodeType" || fieldErr.Issue != "required" {
		t.Fatalf("missing branch field = %v", err)
	}
}

func TestAgentToolSchemaArgumentObject(t *testing.T) {
	if err := ValidateArgumentObject(`{"a":1}`); err != nil {
		t.Fatalf("object rejected: %v", err)
	}
	if err := ValidateArgumentObject(`[]`); err == nil || !strings.Contains(err.Error(), "JSON 对象") {
		t.Fatalf("array should be rejected: %v", err)
	}
}

func TestAgentToolSchemaContract(t *testing.T) {
	schema := map[string]any{
		"type": "function",
		"function": map[string]any{
			"name":        "demo_tool",
			"description": "demo",
			"parameters":  map[string]any{"type": "object"},
		},
	}
	if !ValidName("demo_tool") || ValidName("DemoTool") {
		t.Fatal("name contract mismatch")
	}
	raw := rawSchema(t, schema)
	if !SchemaValid("demo_tool", raw) {
		t.Fatal("valid schema rejected")
	}
	name, identity := SchemaIdentity(raw)
	if name != "demo_tool" || identity == "" || identity == "invalid" {
		t.Fatalf("identity = %q/%q", name, identity)
	}
	schema["function"].(map[string]any)["name"] = "other_tool"
	if SchemaValid("demo_tool", rawSchema(t, schema)) {
		t.Fatal("schema naming another tool accepted")
	}
}
