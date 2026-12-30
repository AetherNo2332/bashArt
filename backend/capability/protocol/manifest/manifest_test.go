package manifest

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bashart/backend/capability/protocol/api"
)

const sampleManifest = `{
  "apiVersion": "bashart.protocol/v1",
  "id": "acme.video.v1",
  "version": "1.2.0",
  "name": "Acme Video",
  "vendor": "Acme",
  "categories": ["video"],
  "scopes": ["canvas"],
  "legacyAliases": ["acme-video"],
  "create": {
    "method": "POST",
    "path": "/v1/videos",
    "headers": {"X-Client": "bashart"},
    "body": {"model": "{{model}}", "prompt": "{{prompt}}", "first_frame": "{{first_frame}}"}
  },
  "poll": {"method": "GET", "path": "/v1/videos/{{task_id}}"},
  "cancel": {"method": "DELETE", "path": "/v1/videos/{{task_id}}"},
  "response": {
    "taskIdPath": "id",
    "statusPath": "status",
    "statusMap": {"queued": "pending", "running": "processing", "done": "succeeded", "error": "failed"},
    "videosPath": "data.videos",
    "textPath": "data.text"
  }
}`

func TestManifestBuildsAndParsesDeclarativeAdapter(t *testing.T) {
	m, err := New(Deps{Data: []byte(sampleManifest)})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	adapter, err := m.Adapter()
	if err != nil {
		t.Fatalf("adapter: %v", err)
	}
	if meta := adapter.Metadata(); meta.ID != "acme.video.v1" || len(meta.Categories) != 1 || !meta.Enabled {
		t.Fatalf("metadata = %+v", meta)
	}
	spec, err := adapter.BuildCreate(context.Background(), api.RequestContext{
		Request: api.GenerationRequest{
			Model: "acme-video-1", Prompt: "a cat", Capability: api.CapabilityVideo,
			Images: []api.MediaReference{{Kind: "image", Role: "first_frame", URL: "https://cdn.example/first.png"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Method != "POST" || spec.Path != "/v1/videos" || spec.Headers["X-Client"] != "bashart" {
		t.Fatalf("request spec = %+v", spec)
	}
	body := spec.Body.(map[string]any)
	if body["model"] != "acme-video-1" || body["prompt"] != "a cat" || body["first_frame"] != "https://cdn.example/first.png" {
		t.Fatalf("body = %#v", body)
	}
	created, err := adapter.ParseCreate(context.Background(), []byte(`{"id":"job-9","status":"queued"}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.TaskID != "job-9" || created.Status != api.StatusPending {
		t.Fatalf("created = %+v", created)
	}
	poll, err := adapter.BuildPoll(context.Background(), api.PollContext{TaskID: "job-9"})
	if err != nil || poll.Path != "/v1/videos/job-9" {
		t.Fatalf("poll spec = %+v, err=%v", poll, err)
	}
	polled, err := adapter.ParsePoll(context.Background(), api.PollContext{TaskID: "job-9"},
		[]byte(`{"id":"job-9","status":"done","data":{"videos":["https://cdn.example/out.mp4"],"text":"ok"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if polled.Status != api.StatusSucceeded || polled.Result == nil || len(polled.Result.Videos) != 1 || polled.Result.Text != "ok" {
		t.Fatalf("polled = %+v", polled)
	}
}

func TestManifestRejectsUnsafeOrIncompleteDocuments(t *testing.T) {
	cases := []struct {
		name string
		doc  string
	}{
		{"not json", `{`},
		{"missing id", `{"id":"","version":"1","name":"x","categories":["text"],"create":{"method":"POST","path":"/x"},"poll":{"method":"GET","path":"/x"}}`},
		{"absolute create path", `{"id":"x","version":"1","name":"x","categories":["text"],"create":{"method":"POST","path":"https://evil.example/x"},"poll":{"method":"GET","path":"/x"}}`},
		{"unsupported category", `{"id":"x","version":"1","name":"x","categories":["shell"],"create":{"method":"POST","path":"/x"},"poll":{"method":"GET","path":"/x"}}`},
		{"header injection", `{"id":"x","version":"1","name":"x","categories":["text"],"create":{"method":"POST","path":"/x","headers":{"X-Test":"a\r\nb"}},"poll":{"method":"GET","path":"/x"}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := New(Deps{Data: []byte(tc.doc)}); !errors.Is(err, api.ErrInvalidManifest) {
				t.Fatalf("err = %v, want ErrInvalidManifest", err)
			}
		})
	}
}

// TestAllShippedDeclarationsBuildCreateWithoutError parses every shipped JSON
// declaration through New + Adapter and evaluates the body DSL with a generic
// request, so an unsupported operator, malformed path or invalid capability
// spec fails here instead of at assembly time.
func TestAllShippedDeclarationsBuildCreateWithoutError(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "manifests", "*.json"))
	if err != nil {
		t.Fatalf("glob declarations: %v", err)
	}
	if len(files) != 16 {
		t.Fatalf("manifest files = %d, want 16", len(files))
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", filepath.Base(file), err)
		}
		parsed, err := New(Deps{Data: raw})
		if err != nil {
			t.Fatalf("%s: New: %v", filepath.Base(file), err)
		}
		adapter, err := parsed.Adapter()
		if err != nil {
			t.Fatalf("%s: Adapter: %v", filepath.Base(file), err)
		}
		spec, err := adapter.BuildCreate(context.Background(), api.RequestContext{Request: api.GenerationRequest{
			Model:         "model-1",
			Prompt:        "a cat",
			Instructions:  "be brief",
			Images:        []api.MediaReference{{Kind: "image", URL: "https://cdn.example/ref.png", Role: "reference_image"}},
			Videos:        []api.MediaReference{{Kind: "video", URL: "https://cdn.example/ref.mp4"}},
			Audios:        []api.MediaReference{{Kind: "audio", URL: "https://cdn.example/ref.mp3"}},
			Duration:      6,
			AspectRatio:   "16:9",
			Resolution:    "720p",
			GenerateAudio: true,
			Watermark:     true,
		}})
		if err != nil {
			t.Fatalf("%s: BuildCreate: %v", filepath.Base(file), err)
		}
		if spec.Method == "" || spec.Path == "" {
			t.Fatalf("%s: empty request spec %+v", filepath.Base(file), spec)
		}
		if spec.Body != nil {
			rawBody, err := json.Marshal(spec.Body)
			if err != nil || !json.Valid(rawBody) {
				t.Fatalf("%s: body not valid JSON: %v", filepath.Base(file), err)
			}
		}
	}
}

func TestManifestCancelPathUsesTaskIdAndDoesNotLeakPlaceholders(t *testing.T) {
	m, err := New(Deps{Data: []byte(sampleManifest)})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := m.Adapter()
	cancel, err := a.BuildCancel(context.Background(), api.PollContext{TaskID: "abc/def"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cancel.Path, "abc") || strings.Contains(cancel.Path, "{{") {
		t.Fatalf("cancel path = %q", cancel.Path)
	}
}

func TestTemplateSubstitutionIsStructured(t *testing.T) {
	m, _ := New(Deps{Data: []byte(sampleManifest)})
	a, _ := m.Adapter()
	spec, err := a.BuildCreate(context.Background(), api.RequestContext{Request: api.GenerationRequest{Model: "m", Prompt: `quote " and \ slash`}})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(spec.Body)
	if !json.Valid(raw) || !strings.Contains(string(raw), `quote`) {
		t.Fatalf("body not valid JSON: %s", raw)
	}
}
