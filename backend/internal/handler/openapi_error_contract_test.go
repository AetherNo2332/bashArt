package handler

import (
	"sort"
	"strings"
	"testing"

	"yingce/backend/internal/apierr"
	"yingce/backend/internal/retrypolicy"

	"github.com/goccy/go-yaml"
)

type openAPIProperty struct {
	Type  string   `yaml:"type"`
	Enum  []string `yaml:"enum"`
	Items struct {
		Type string `yaml:"type"`
	} `yaml:"items"`
}

type openAPIErrorSchema struct {
	Properties map[string]openAPIProperty `yaml:"properties"`
	AllOf      []struct {
		Ref        string                     `yaml:"$ref"`
		Properties map[string]openAPIProperty `yaml:"properties"`
	} `yaml:"allOf"`
}

func loadOpenAPIErrorSchemas(t *testing.T) map[string]openAPIErrorSchema {
	t.Helper()
	var document struct {
		Components struct {
			Schemas map[string]openAPIErrorSchema `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(openAPISpec, &document); err != nil {
		t.Fatal(err)
	}
	return document.Components.Schemas
}

// schemaProperties 合并 allOf 内联属性，并解析同文档内的 $ref（如 ErrorEnvelope -> Envelope）。
func schemaProperties(schemas map[string]openAPIErrorSchema, schema openAPIErrorSchema) map[string]openAPIProperty {
	out := map[string]openAPIProperty{}
	for key, value := range schema.Properties {
		out[key] = value
	}
	for _, part := range schema.AllOf {
		if ref, ok := strings.CutPrefix(part.Ref, "#/components/schemas/"); ok {
			for key, value := range schemas[ref].Properties {
				out[key] = value
			}
		}
		for key, value := range part.Properties {
			out[key] = value
		}
	}
	return out
}

func enumStrings(values ...string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

func assertEnum(t *testing.T, property openAPIProperty, want []string, label string) {
	t.Helper()
	got := append([]string(nil), property.Enum...)
	sort.Strings(got)
	if len(got) != len(want) {
		t.Fatalf("%s enum = %v, want %v", label, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%s enum = %v, want %v", label, got, want)
		}
	}
}

func TestOpenAPIErrorEnvelopeFreezesRetryFields(t *testing.T) {
	schemas := loadOpenAPIErrorSchemas(t)
	envelope, ok := schemas["ErrorEnvelope"]
	if !ok {
		t.Fatal("ErrorEnvelope schema missing")
	}
	properties := schemaProperties(schemas, envelope)
	for _, name := range []string{"reasonSurface", "retryDisposition", "retryable", "retryAfterMs"} {
		if _, ok := properties[name]; !ok {
			t.Fatalf("ErrorEnvelope missing %q", name)
		}
	}
	assertEnum(t, properties["reasonSurface"], enumStrings(string(apierr.SurfaceHTTP), string(apierr.SurfaceCanvas), string(apierr.SurfaceAgent)), "reasonSurface")
	assertEnum(t, properties["retryDisposition"], enumStrings(
		string(retrypolicy.NotSubmitted), string(retrypolicy.Retryable),
		string(retrypolicy.RetryableUncertain), string(retrypolicy.Terminal),
	), "retryDisposition")
	if properties["retryable"].Type != "boolean" {
		t.Fatalf("retryable type = %q", properties["retryable"].Type)
	}
	if properties["retryAfterMs"].Type != "integer" {
		t.Fatalf("retryAfterMs type = %q", properties["retryAfterMs"].Type)
	}
}

func TestOpenAPIErrorReasonIsNotAClosedSet(t *testing.T) {
	schemas := loadOpenAPIErrorSchemas(t)
	properties := schemaProperties(schemas, schemas["ErrorEnvelope"])
	if len(properties["reason"].Enum) != 0 {
		t.Fatalf("ErrorEnvelope.reason must defer to apierr registry, got enum %v", properties["reason"].Enum)
	}
}

func TestOpenAPIHTTPReasonRegistryMatchesDocumentedSubset(t *testing.T) {
	for _, spec := range apierr.Snapshot() {
		if spec.Surface != apierr.SurfaceHTTP || !spec.OpenAPI {
			continue
		}
		if err := apierr.Validate(apierr.SurfaceHTTP, spec.Value); err != nil {
			t.Fatalf("openapi http reason %q not registered: %v", spec.Value, err)
		}
	}
}

func TestOpenAPIPlatformErrorEnvelopeExposesTopLevelRetryable(t *testing.T) {
	schemas := loadOpenAPIErrorSchemas(t)
	properties := schemaProperties(schemas, schemas["PlatformErrorEnvelope"])
	if properties["retryable"].Type != "boolean" {
		t.Fatalf("PlatformErrorEnvelope.retryable type = %q", properties["retryable"].Type)
	}
	assertEnum(t, properties["reasonSurface"], enumStrings(string(apierr.SurfaceHTTP)), "platform reasonSurface")
	assertEnum(t, properties["retryDisposition"], enumStrings(
		string(retrypolicy.NotSubmitted), string(retrypolicy.Retryable),
		string(retrypolicy.RetryableUncertain), string(retrypolicy.Terminal),
	), "platform retryDisposition")
}
