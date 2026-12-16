package video

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	api "bashart/backend/capability/protocol/api"
	perr "bashart/backend/capability/provider/api"
)

func TestVideoAdaptersBuildRoleAwareCreateAndParsePoll(t *testing.T) {
	cases := []struct{ kind, path, create, poll, wantURL string }{
		{"ark", "/api/v3/contents/generations/tasks", `{"id":"task-1","status":"queued"}`, `{"id":"task-1","status":"completed","content":{"video_url":"https://cdn.example/ark.mp4"}}`, "https://cdn.example/ark.mp4"},
		{"veo", "/v1beta/models/m1:predictLongRunning", `{"name":"operations/abc","done":false}`, `{"name":"operations/abc","done":true,"response":{"videos":[{"uri":"https://cdn.example/veo.mp4"}]}}`, "https://cdn.example/veo.mp4"},
		{"minimax", "/v1/video_generation", `{"task_id":"task-2","status":"queued"}`, `{"task_id":"task-2","status":"Success","video_url":"https://cdn.example/mini.mp4"}`, "https://cdn.example/mini.mp4"},
		{"newapi", "/v1/video/generations", `{"id":"task-3","status":"pending"}`, `{"id":"task-3","status":"completed","video_url":"https://cdn.example/new.mp4"}`, "https://cdn.example/new.mp4"},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			a, err := New(Deps{Kind: tc.kind})
			if err != nil {
				t.Fatal(err)
			}
			spec, err := a.BuildCreate(context.Background(), api.RequestContext{Request: api.GenerationRequest{Model: "m1", Prompt: "walk",
				Capability: "video", Images: []api.MediaReference{{Kind: "image", Role: "first_frame", URL: "https://cdn.example/first.png"}, {Kind: "image", Role: "last_frame", URL: "https://cdn.example/last.png"}},
				Videos: []api.MediaReference{{Kind: "video", Role: "reference", URL: "https://cdn.example/ref.mp4"}}}})
			if err != nil {
				t.Fatal(err)
			}
			if spec.Method != "POST" || spec.Path != tc.path {
				t.Fatalf("spec = %+v", spec)
			}
			raw, _ := jsonMarshal(spec.Body)
			for _, want := range []string{"https://cdn.example/first.png", "https://cdn.example/last.png"} {
				if !contains(string(raw), want) {
					t.Fatalf("body missing frame %s: %s", want, raw)
				}
			}
			created, err := a.ParseCreate(context.Background(), []byte(tc.create))
			if err != nil || created.TaskID == "" || created.Status != "pending" {
				t.Fatalf("created = %+v err=%v", created, err)
			}
			poll, err := a.BuildPoll(context.Background(), api.PollContext{TaskID: created.TaskID})
			if err != nil || poll.Method != "GET" || poll.Path == "" {
				t.Fatalf("poll = %+v err=%v", poll, err)
			}
			done, err := a.ParsePoll(context.Background(), api.PollContext{}, []byte(tc.poll))
			if err != nil || done.Status != "succeeded" || done.Result == nil || len(done.Result.Videos) == 0 || done.Result.Videos[0].URL != tc.wantURL {
				t.Fatalf("done = %+v err=%v", done, err)
			}
		})
	}
}

func TestVideoAdaptersRejectUnknownAndEmptyTaskID(t *testing.T) {
	if _, err := New(Deps{Kind: "legacy"}); !errors.Is(err, perr.ErrUnsupportedKind) {
		t.Fatalf("unknown kind = %v", err)
	}
	a, _ := New(Deps{Kind: "ark"})
	if _, err := a.BuildPoll(context.Background(), api.PollContext{}); !errors.Is(err, perr.ErrInvalidRequest) {
		t.Fatalf("missing task id = %v", err)
	}
}

func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }

func contains(s, sub string) bool { return strings.Contains(s, sub) }
