package manifest

import (
	"context"
	"encoding/json"
	"errors"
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
