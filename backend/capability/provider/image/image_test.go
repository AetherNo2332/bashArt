package image

import (
	"context"
	"errors"
	"testing"

	api "bashart/backend/capability/protocol/api"
	perr "bashart/backend/capability/provider/api"
)

func TestImageAdaptersBuildAndParse(t *testing.T) {
	cases := []struct {
		kind, path, body, wantURL string
	}{
		{"openai", "/v1/images/generations", `{"data":[{"url":"https://cdn.example/o.png"}]}`, "https://cdn.example/o.png"},
		{"grok", "/v1/images/generations", `{"data":[{"b64_json":"YWJj"}]}`, "data:image/png;base64,YWJj"},
		{"ark", "/api/v3/images/generations", `{"data":[{"url":"https://cdn.example/a.png"}]}`, "https://cdn.example/a.png"},
		{"jimeng", "/api/v3/images/generations", `{"data":[{"url":"https://cdn.example/j.png"}]}`, "https://cdn.example/j.png"},
		{"gemini", "/v1beta/models/m1:generateContent", `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"YWJj"}}]}}]}`, "data:image/png;base64,YWJj"},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			a, err := New(Deps{Kind: tc.kind})
			if err != nil {
				t.Fatal(err)
			}
			spec, err := a.BuildCreate(context.Background(), api.RequestContext{Request: api.GenerationRequest{
				Model: "m1", Prompt: "a cat", Capability: "image",
				Images: []api.MediaReference{{Kind: "image", URL: "https://cdn.example/ref.png"}},
			}})
			if err != nil {
				t.Fatal(err)
			}
			if spec.Method != "POST" || spec.Path != tc.path {
				t.Fatalf("spec = %+v", spec)
			}
			got, err := a.ParseCreate(context.Background(), []byte(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != "succeeded" || got.Result == nil || len(got.Result.Images) != 1 ||
				(got.Result.Images[0].URL != tc.wantURL && got.Result.Images[0].DataURL != tc.wantURL) {
				t.Fatalf("parse = %+v", got)
			}
		})
	}
}

func TestImageAdaptersAsyncPollAndRejectUnknown(t *testing.T) {
	if _, err := New(Deps{Kind: "unknown"}); !errors.Is(err, perr.ErrUnsupportedKind) {
		t.Fatalf("unknown = %v", err)
	}
	a, _ := New(Deps{Kind: "ark"})
	created, err := a.ParseCreate(context.Background(), []byte(`{"id":"task-9","status":"queued"}`))
	if err != nil || created.Status != "pending" || created.TaskID != "task-9" {
		t.Fatalf("queued create = %+v err=%v", created, err)
	}
	poll, err := a.BuildPoll(context.Background(), api.PollContext{TaskID: "task-9"})
	if err != nil || poll.Method != "GET" || poll.Path != "/api/v3/images/generations/task-9" {
		t.Fatalf("poll = %+v err=%v", poll, err)
	}
	if _, err := a.ParseCreate(context.Background(), []byte(`{`)); !errors.Is(err, perr.ErrInvalidResponse) {
		t.Fatalf("malformed = %v", err)
	}
}
