package internal

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"bashart/backend/capability/protocol/api"
)

func docWithCapabilities(capabilities string) string {
	return `{"id":"cap.test","version":"1","name":"Cap Test","categories":["image"],` +
		`"create":{"method":"POST","path":"/x"},"poll":{"method":"GET","path":"/x"},` +
		`"capabilities":` + capabilities + `}`
}

func TestCapabilitiesParseAndValidate(t *testing.T) {
	doc := docWithCapabilities(`{
		"image": {
			"ratios": {"control":"select","kind":"ratio","values":["1:1","16:9"],"default":"1:1"},
			"maxOutputs": {"control":"number","kind":"count","min":1,"max":15,"step":1,"default":1},
			"references": {"maxImages":{"control":"number","kind":"reference","min":0,"max":16,"default":16}},
			"parameters": {"bg":{"control":"switch","kind":"parameter","default":false}}
		}
	}`)
	parsed, err := New(Deps{Data: []byte(doc)})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	spec := parsed.adapter.doc.Capabilities.Image
	if spec == nil || spec.Ratios == nil || spec.Ratios.Default != "1:1" || len(spec.Ratios.Values) != 2 {
		t.Fatalf("ratios = %+v", spec)
	}
	if spec.MaxOutputs == nil || spec.MaxOutputs.Default != float64(1) || spec.MaxOutputs.Max == nil || *spec.MaxOutputs.Max != 15 {
		t.Fatalf("maxOutputs = %+v", spec.MaxOutputs)
	}
	if spec.References["maxImages"].Default != float64(16) || spec.Parameters["bg"].Control != controlSwitch {
		t.Fatalf("nested fields = %+v / %+v", spec.References, spec.Parameters)
	}
}

func TestCapabilitiesAcceptsEmptySection(t *testing.T) {
	for _, capabilities := range []string{`null`, `{}`, `{"text":null}`} {
		if _, err := New(Deps{Data: []byte(docWithCapabilities(capabilities))}); err != nil {
			t.Fatalf("capabilities %s: %v", capabilities, err)
		}
	}
}

func TestCapabilitiesParseTokenLimitDeclarations(t *testing.T) {
	doc := docWithCapabilities(`{
		"text": {
			"context_window": {"control":"number","kind":"context_window","min":1,"step":1,"integer":true},
			"max_output_tokens": {"control":"number","kind":"max_output_tokens","min":1,"step":1,"integer":true},
			"parameters": {"frameBudget":{"control":"number","kind":"parameter","integer":true}}
		}
	}`)
	parsed, err := New(Deps{Data: []byte(doc)})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	spec := parsed.adapter.doc.Capabilities.Text
	if spec.ContextWindow == nil || spec.MaxOutputTokens == nil {
		t.Fatalf("token limit fields = %+v / %+v", spec.ContextWindow, spec.MaxOutputTokens)
	}
	for name, field := range map[string]*fieldSpec{
		"context_window":    spec.ContextWindow,
		"max_output_tokens": spec.MaxOutputTokens,
	} {
		if field.Control != controlNumber || field.Kind != name || !field.Integer {
			t.Fatalf("%s = %+v", name, field)
		}
		if field.Min == nil || *field.Min != 1 || field.Step == nil || *field.Step != 1 {
			t.Fatalf("%s bounds = min %v step %v", name, field.Min, field.Step)
		}
		if field.Default != nil || field.Max != nil {
			t.Fatalf("%s must leave max/default unset, got max=%v default=%v", name, field.Max, field.Default)
		}
	}
	if param := spec.Parameters["frameBudget"]; param == nil || !param.Integer {
		t.Fatalf("nested integer passthrough = %+v", param)
	}
}

func TestCapabilitiesRejectsInvalidDeclarations(t *testing.T) {
	cases := []struct {
		name         string
		capabilities string
	}{
		{"wrong field type", `{"image":{"ratios":"select"}}`},
		{"unsupported control", `{"image":{"ratios":{"control":"picker","kind":"ratio","values":["1:1"]}}}`},
		{"unsupported kind", `{"image":{"ratios":{"control":"select","kind":"color","values":["1:1"]}}}`},
		{"default outside values", `{"image":{"ratios":{"control":"select","kind":"ratio","values":["1:1"],"default":"4:3"}}}`},
		{"empty value domain", `{"image":{"ratios":{"control":"select","kind":"ratio","values":[]}}}`},
		{"duplicate value", `{"image":{"ratios":{"control":"select","kind":"ratio","values":["1:1","1:1"]}}}`},
		{"default above max", `{"image":{"maxOutputs":{"control":"number","kind":"count","min":1,"max":5,"default":9}}}`},
		{"default below min", `{"image":{"maxOutputs":{"control":"number","kind":"count","min":1,"max":5,"default":0}}}`},
		{"default not numeric", `{"image":{"maxOutputs":{"control":"number","kind":"count","default":"many"}}}`},
		{"max below min", `{"image":{"maxOutputs":{"control":"number","kind":"count","min":5,"max":1}}}`},
		{"non-positive step", `{"image":{"maxOutputs":{"control":"number","kind":"count","step":0}}}`},
		{"default not boolean", `{"image":{"parameters":{"bg":{"control":"switch","kind":"parameter","default":"yes"}}}}`},
		{"default not text", `{"image":{"parameters":{"note":{"control":"text","kind":"parameter","default":7}}}}`},
		{"null map entry", `{"image":{"parameters":{"bg":null}}}`},
		{"integer on non-number control", `{"text":{"context_window":{"control":"text","kind":"context_window","integer":true}}}`},
		{"integer default is fractional", `{"text":{"context_window":{"control":"number","kind":"context_window","integer":true,"default":1.5}}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New(Deps{Data: []byte(docWithCapabilities(tc.capabilities))})
			if !errors.Is(err, api.ErrInvalidManifest) {
				t.Fatalf("err = %v, want ErrInvalidManifest", err)
			}
		})
	}
}

func loadDeclaration(t *testing.T, name string) *document {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "manifests", name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	parsed, err := New(Deps{Data: raw})
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return &parsed.adapter.doc
}

func TestTextDeclarationFiles(t *testing.T) {
	for _, name := range []string{"deepseek-chat.json", "chat-completion.json", "newapi-chat.json"} {
		t.Run(name, func(t *testing.T) {
			doc := loadDeclaration(t, name)
			if len(doc.Categories) != 1 || doc.Categories[0] != api.CapabilityText {
				t.Fatalf("categories = %v", doc.Categories)
			}
			spec := doc.Capabilities.Text
			if spec == nil {
				t.Fatal("missing text capability spec")
			}
			if got := spec.Parameters["maxOutputTokens"].Default; got != float64(16384) {
				t.Fatalf("maxOutputTokens default = %v", got)
			}
			if got, want := spec.Parameters["stream"].Default, name != "newapi-chat.json"; got != want {
				t.Fatalf("stream default = %v, want %v", got, want)
			}
			if got := spec.References["promptMaxChars"].Default; got != float64(32000) {
				t.Fatalf("promptMaxChars default = %v", got)
			}
			for _, field := range []string{"temperature", "top_p"} {
				param := spec.Parameters[field]
				if param == nil || param.Control != controlNumber || param.Kind != kindParameter {
					t.Fatalf("%s = %+v", field, param)
				}
			}
			for _, want := range []struct {
				name  string
				field *fieldSpec
			}{
				{"context_window", spec.ContextWindow},
				{"max_output_tokens", spec.MaxOutputTokens},
			} {
				if want.field == nil {
					t.Fatalf("%s declaration is missing", want.name)
				}
				if want.field.Control != controlNumber || want.field.Kind != want.name || !want.field.Integer {
					t.Fatalf("%s = %+v", want.name, want.field)
				}
				if want.field.Default != nil {
					t.Fatalf("%s default = %v, want unset (platform fallback)", want.name, want.field.Default)
				}
				if want.field.Min == nil || *want.field.Min != 1 || want.field.Step == nil || *want.field.Step != 1 {
					t.Fatalf("%s bounds = min %v step %v", want.name, want.field.Min, want.field.Step)
				}
			}
		})
	}
}

func TestImageDeclarationFile(t *testing.T) {
	doc := loadDeclaration(t, "openai-image.json")
	if doc.ID != "openai-image" || doc.Categories[0] != api.CapabilityImage {
		t.Fatalf("metadata = %s / %v", doc.ID, doc.Categories)
	}
	spec := doc.Capabilities.Image
	if spec == nil {
		t.Fatal("missing image capability spec")
	}
	if len(spec.Ratios.Values) != 10 || spec.Ratios.Default != "1:1" || spec.Ratios.Kind != kindRatio {
		t.Fatalf("ratios = %+v", spec.Ratios)
	}
	if len(spec.Resolutions.Values) != 3 || spec.Resolutions.Default != nil {
		t.Fatalf("resolutions = %+v", spec.Resolutions)
	}
	if spec.Quality.Default != "auto" || len(spec.Quality.Values) != 4 {
		t.Fatalf("quality = %+v", spec.Quality)
	}
	if spec.MaxOutputs.Default != float64(1) || *spec.MaxOutputs.Max != 15 {
		t.Fatalf("maxOutputs = %+v", spec.MaxOutputs)
	}
	if len(spec.Parameters["size"].Values) != 39 {
		t.Fatalf("size values = %d", len(spec.Parameters["size"].Values))
	}
	if spec.References["maskSupported"].Default != true {
		t.Fatalf("maskSupported = %v", spec.References["maskSupported"].Default)
	}
}

func TestVideoDeclarationFile(t *testing.T) {
	doc := loadDeclaration(t, "seedance-videos-compatible.json")
	if doc.ID != "seedance-videos-compatible" || doc.Categories[0] != api.CapabilityVideo {
		t.Fatalf("metadata = %s / %v", doc.ID, doc.Categories)
	}
	spec := doc.Capabilities.Video
	if spec == nil {
		t.Fatal("missing video capability spec")
	}
	if spec.Durations.Control != controlNumber || spec.Durations.Kind != kindDuration || spec.Durations.Default != float64(6) || *spec.Durations.Max != 15 {
		t.Fatalf("durations = %+v", spec.Durations)
	}
	if spec.Ratios.Default != "16:9" || len(spec.Ratios.Values) != 6 {
		t.Fatalf("ratios = %+v", spec.Ratios)
	}
	if spec.Resolutions.Default != "720p" || len(spec.Resolutions.Values) != 5 {
		t.Fatalf("resolutions = %+v", spec.Resolutions)
	}
	if spec.References["maxImages"].Default != float64(9) || spec.Parameters["operation"].Default != "text_to_video" {
		t.Fatalf("references/parameters = %+v / %+v", spec.References, spec.Parameters)
	}
}

func TestDeclarationFilesKeepJSONStable(t *testing.T) {
	for _, name := range []string{"deepseek-chat.json", "chat-completion.json", "openai-image.json", "seedance-videos-compatible.json"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "manifests", name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("%s is not valid JSON: %v", name, err)
		}
	}
}
