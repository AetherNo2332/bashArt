package protocol

import (
	"encoding/json"
	"fmt"
	"testing"

	"bashart/backend/capability/protocol/api"
	"bashart/backend/capability/protocol/api/contracttest"
)

func TestProtocolContractThroughModule(t *testing.T) {
	contracttest.Run(t, New)
}

func TestModuleCapabilitiesHitAndMiss(t *testing.T) {
	module, err := New(contracttest.DepsWithManifests(nil))
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	spec := module.Capabilities("openai-image")
	if spec == nil {
		t.Fatal("openai-image capability spec was not loaded")
	}
	if spec.Ratios == nil || spec.Ratios.Kind != "ratio" {
		t.Fatalf("openai-image ratios = %#v, want ratio field spec", spec.Ratios)
	}
	if module.Capabilities("unknown-protocol") != nil {
		t.Fatal("unknown protocol must miss")
	}
	if _, ok := module.Resolve("openai-image"); ok {
		t.Fatal("capability declaration must not be registered as an adapter")
	}
}

func TestModuleLoadsAllCapabilityDeclarations(t *testing.T) {
	module, err := New(contracttest.DepsWithManifests(nil))
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	cases := []struct {
		id    string
		check func(*api.CapabilitySpec) error
	}{
		{"deepseek-chat", func(spec *api.CapabilitySpec) error {
			field := spec.References["promptMaxChars"]
			if field == nil || field.Max == nil || *field.Max != 32000 {
				return fmt.Errorf("deepseek-chat references.promptMaxChars.max = %#v", field)
			}
			return nil
		}},
		{"chat-completion", func(spec *api.CapabilitySpec) error {
			field := spec.Parameters["maxOutputTokens"]
			if field == nil || field.Default != float64(16384) {
				return fmt.Errorf("chat-completion parameters.maxOutputTokens.default = %#v", field)
			}
			return nil
		}},
		{"openai-image", func(spec *api.CapabilitySpec) error {
			if spec.Ratios == nil || len(spec.Ratios.Values) != 10 || spec.Ratios.Default != "1:1" {
				return fmt.Errorf("openai-image ratios = %#v", spec.Ratios)
			}
			if spec.MaxOutputs == nil || spec.MaxOutputs.Max == nil || *spec.MaxOutputs.Max != 15 {
				return fmt.Errorf("openai-image maxOutputs = %#v", spec.MaxOutputs)
			}
			return nil
		}},
		{"seedance-videos-compatible", func(spec *api.CapabilitySpec) error {
			if spec.Durations == nil || spec.Durations.Default != float64(6) {
				return fmt.Errorf("seedance durations = %#v", spec.Durations)
			}
			if spec.Resolutions == nil || len(spec.Resolutions.Values) != 5 {
				return fmt.Errorf("seedance resolutions = %#v", spec.Resolutions)
			}
			return nil
		}},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			spec := module.Capabilities(tc.id)
			if spec == nil {
				t.Fatalf("capability spec for %s is missing", tc.id)
			}
			if err := tc.check(spec); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestModuleTokenLimitSpecsMarshalAsRootFields(t *testing.T) {
	module, err := New(contracttest.DepsWithManifests(nil))
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	for _, id := range []string{"chat-completion", "deepseek-chat", "newapi-chat"} {
		t.Run(id, func(t *testing.T) {
			raw, err := json.Marshal(module.Capabilities(id))
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			var got map[string]any
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			for _, key := range []string{"context_window", "max_output_tokens"} {
				field, ok := got[key].(map[string]any)
				if !ok {
					t.Fatalf("%s missing from wire JSON: %s", key, raw)
				}
				if field["control"] != "number" || field["kind"] != key || field["integer"] != true {
					t.Fatalf("%s = %#v", key, field)
				}
				if field["min"] != float64(1) || field["step"] != float64(1) {
					t.Fatalf("%s bounds = %#v", key, field)
				}
				if _, exists := field["default"]; exists {
					t.Fatalf("%s must not declare a default: %#v", key, field)
				}
			}
			spec := module.Capabilities(id)
			if spec == nil || spec.ContextWindow == nil || spec.MaxOutputTokens == nil {
				t.Fatalf("typed token limit specs = %+v", spec)
			}
		})
	}
}

func TestModuleLoadsManifestThroughDeps(t *testing.T) {
	raw := []byte(`{"apiVersion":"bashart.protocol/v1","id":"manifest.text","version":"1","name":"Manifest Text","categories":["text"],"create":{"method":"POST","path":"/v1/chat"},"poll":{"method":"GET","path":"/v1/tasks/{{task_id}}"}}`)
	module, err := New(contracttest.DepsWithManifests([][]byte{raw}))
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if !module.IsCapability("manifest.text", api.CapabilityText) {
		t.Fatal("manifest adapter was not registered")
	}
	if _, err := New(contracttest.DepsWithManifests([][]byte{[]byte(`{`)})); err == nil {
		t.Fatal("malformed manifest accepted")
	}
}
