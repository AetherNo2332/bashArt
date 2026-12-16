package audio

import (
	"context"
	"errors"
	"testing"

	api "bashart/backend/capability/protocol/api"
	perr "bashart/backend/capability/provider/api"
)

func TestAudioAdapters(t *testing.T) {
	cases := []struct {
		kind, path, body, wantURL string
	}{
		{"openai", "/v1/audio/speech", "raw-mp3", ""},
		{"doubao-tts", "/api/v1/tts", `{"data":"YWJj"}`, "data:audio/mpeg;base64,YWJj"},
		{"async", "/v1/audio/generations", `{"task_id":"audio-1","status":"queued"}`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			a, err := New(Deps{Kind: tc.kind})
			if err != nil {
				t.Fatal(err)
			}
			spec, err := a.BuildCreate(context.Background(), api.RequestContext{Request: api.GenerationRequest{
				Model: "tts-1", Prompt: "hello", Capability: "audio", Extra: map[string]any{"voice": "nova"},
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
			if got.TaskID != "" {
				if got.TaskID != "audio-1" || got.Status != "pending" {
					t.Fatalf("async create = %+v", got)
				}
				poll, err := a.BuildPoll(context.Background(), api.PollContext{TaskID: got.TaskID})
				if err != nil || poll.Path != "/v1/audio/generations/audio-1" {
					t.Fatalf("audio poll = %+v err=%v", poll, err)
				}
				return
			}
			if got.Status != "succeeded" || got.Result == nil || len(got.Result.Audios) != 1 {
				t.Fatalf("parse = %+v", got)
			}
			ref := got.Result.Audios[0]
			if tc.wantURL != "" && ref.DataURL != tc.wantURL {
				t.Fatalf("audio ref = %+v", ref)
			}
			if tc.wantURL == "" && ref.DataURL == "" {
				t.Fatalf("binary audio was not encoded: %+v", ref)
			}
		})
	}
}

func TestAudioAdaptersRejectUnknownAndMalformed(t *testing.T) {
	if _, err := New(Deps{Kind: "legacy"}); !errors.Is(err, perr.ErrUnsupportedKind) {
		t.Fatalf("unknown = %v", err)
	}
	a, _ := New(Deps{Kind: "openai"})
	if _, err := a.ParseCreate(context.Background(), []byte(`{"error":"bad"}`)); err == nil {
		t.Fatal("error-only body reported success")
	}
	if _, err := a.BuildPoll(context.Background(), api.PollContext{TaskID: "x"}); !errors.Is(err, perr.ErrInvalidRequest) {
		t.Fatalf("sync audio poll = %v", err)
	}
}
