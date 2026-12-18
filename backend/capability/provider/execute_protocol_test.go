package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"testing"

	protocolapi "bashart/backend/capability/protocol/api"
	providerapi "bashart/backend/capability/provider/api"
	"bashart/backend/capability/provider/api/contracttest"
)

// fullProtocolRequestSpec populates every RequestSpec, RequestFilePart and
// MediaReference field with a non-zero value.
func fullProtocolRequestSpec() protocolapi.RequestSpec {
	return protocolapi.RequestSpec{
		Method:      "POST",
		Path:        "/v1/generate",
		OriginPath:  true,
		ContentType: "multipart/form-data; boundary=bashart-fixture",
		Headers:     map[string]string{"X-Trace": "trace-1", "X-Mode": "full"},
		Query:       map[string][]string{"beta": {"true"}, "tag": {"a", "b"}},
		Body:        map[string]any{"model": "model-1", "count": 2},
		Files: []protocolapi.RequestFilePart{
			{
				Name:     "image[]",
				Filename: "cover.png",
				MIMEType: "image/png",
				Reference: protocolapi.MediaReference{
					ID:       "asset-1",
					URL:      "https://cdn.example.com/cover.png",
					DataURL:  "data:image/png;base64,AAAA",
					Kind:     "image",
					Role:     "reference",
					MIMEType: "image/png",
					Name:     "cover.png",
					Order:    3,
					Weight:   0.75,
					Metadata: map[string]any{"slot": "first", "pinned": true},
				},
			},
		},
	}
}

// assertFullyPopulated fails when any part of a full-field fixture is zero. A
// field later added to RequestSpec, RequestFilePart or MediaReference turns this
// test red until the fixture and the translation both cover it.
func assertFullyPopulated(t *testing.T, path string, value reflect.Value) {
	t.Helper()
	for value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer {
		if value.IsNil() {
			t.Fatalf("%s must be non-nil in the full-field fixture", path)
		}
		value = value.Elem()
	}
	switch value.Kind() {
	case reflect.Struct:
		for i := 0; i < value.NumField(); i++ {
			field := value.Type().Field(i)
			if !field.IsExported() {
				continue
			}
			assertFullyPopulated(t, path+"."+field.Name, value.Field(i))
		}
	case reflect.Slice, reflect.Array:
		if value.Len() == 0 {
			t.Fatalf("%s must have at least one element in the full-field fixture", path)
		}
		for i := 0; i < value.Len(); i++ {
			assertFullyPopulated(t, fmt.Sprintf("%s[%d]", path, i), value.Index(i))
		}
	case reflect.Map:
		if value.Len() == 0 {
			t.Fatalf("%s must have at least one entry in the full-field fixture", path)
		}
		iter := value.MapRange()
		for iter.Next() {
			assertFullyPopulated(t, fmt.Sprintf("%s[%q]", path, iter.Key()), iter.Value())
		}
	default:
		if value.IsZero() {
			t.Fatalf("%s is zero: the full-field fixture must populate every field", path)
		}
	}
}

func TestExecuteProtocolPreservesEveryRequestSpecField(t *testing.T) {
	input := fullProtocolRequestSpec()
	assertFullyPopulated(t, "protocolapi.RequestSpec", reflect.ValueOf(input))

	extraHeaders := map[string]string{"Authorization": "Bearer test-secret"}
	request := protocolExecuteRequest("https://api.example.com/base", input, extraHeaders)

	assertFullyPopulated(t, "providerapi.RequestSpec", reflect.ValueOf(request.Spec))
	got := protocolapi.RequestSpec(request.Spec)
	if !reflect.DeepEqual(got, input) {
		t.Fatalf("RequestSpec round-trip lost fields:\n got: %#v\nwant: %#v", got, input)
	}
	if request.BaseURL != "https://api.example.com/base" {
		t.Fatalf("BaseURL = %q", request.BaseURL)
	}
	if !reflect.DeepEqual(request.ExtraHeaders, extraHeaders) {
		t.Fatalf("ExtraHeaders = %#v", request.ExtraHeaders)
	}

	// The fields the previous hand-rolled copy silently dropped.
	if !got.OriginPath {
		t.Fatal("OriginPath was lost")
	}
	ref := got.Files[0].Reference
	if ref.Name != "cover.png" || ref.Order != 3 || ref.Weight != 0.75 ||
		ref.Metadata["slot"] != "first" || ref.Metadata["pinned"] != true {
		t.Fatalf("MediaReference fields were lost: %#v", ref)
	}
}

func TestExecuteProtocolForwardsObservableSpecFieldsThroughModule(t *testing.T) {
	fetch := &contracttest.MemoryFetch{Body: []byte(`{"ok":true}`)}
	module, err := New(contracttest.DepsWithFetch(fetch))
	if err != nil {
		t.Fatal(err)
	}
	spec := protocolapi.RequestSpec{
		Method:      "POST",
		Path:        "/v1/generate",
		OriginPath:  true,
		ContentType: "application/json",
		Headers:     map[string]string{"X-Request": "one"},
		Query:       map[string][]string{"beta": {"true"}, "tag": {"a", "b"}},
		Body:        map[string]any{"model": "model-1", "count": 2},
	}
	result, err := module.ExecuteProtocol(context.Background(), "https://api.example.com/root", spec,
		map[string]string{"Authorization": "Bearer test-secret"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != 200 || string(result.Body) != `{"ok":true}` {
		t.Fatalf("result = %+v", result)
	}
	if fetch.Request.Method != "POST" {
		t.Fatalf("method = %q", fetch.Request.Method)
	}
	parsed, err := url.Parse(fetch.Request.URL)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Scheme != "https" || parsed.Host != "api.example.com" || parsed.Path != "/root/v1/generate" {
		t.Fatalf("url = %s", fetch.Request.URL)
	}
	if got := parsed.Query(); !reflect.DeepEqual(got, url.Values{"beta": {"true"}, "tag": {"a", "b"}}) {
		t.Fatalf("query = %#v", got)
	}
	if fetch.Request.Headers["X-Request"] != "one" || fetch.Request.Headers["Authorization"] != "Bearer test-secret" ||
		fetch.Request.Headers["Content-Type"] != "application/json" {
		t.Fatalf("headers = %#v", fetch.Request.Headers)
	}
	var body map[string]any
	if err := json.Unmarshal(fetch.Request.Body, &body); err != nil {
		t.Fatalf("body = %q: %v", fetch.Request.Body, err)
	}
	if body["model"] != "model-1" || body["count"] != float64(2) {
		t.Fatalf("body = %#v", body)
	}
}

func TestExecuteProtocolForwardsFilesToTransport(t *testing.T) {
	fetch := &contracttest.MemoryFetch{Body: []byte(`{}`)}
	module, err := New(contracttest.DepsWithFetch(fetch))
	if err != nil {
		t.Fatal(err)
	}
	_, err = module.ExecuteProtocol(context.Background(), "https://api.example.com", fullProtocolRequestSpec(), nil)
	if !errors.Is(err, providerapi.ErrInvalidRequest) {
		t.Fatalf("err = %v, want ErrInvalidRequest for multipart files", err)
	}
	if !strings.Contains(err.Error(), "multipart") {
		t.Fatalf("err = %v, want multipart refusal from the transport", err)
	}
	if fetch.Request.URL != "" {
		t.Fatalf("transport fetched %q even though files were present", fetch.Request.URL)
	}
}
