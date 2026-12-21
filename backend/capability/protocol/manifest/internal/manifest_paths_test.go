package internal

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/protocol/api"
)

const multiCandidateManifest = `{
  "id": "multi.path", "version": "1", "name": "Multi Path", "categories": ["video"],
  "create": {"method": "POST", "path": "/x"},
  "poll": {"method": "GET", "path": "/x"},
  "response": {
    "taskIdPaths": ["missing.id", "data.id", "id"],
    "statusPaths": ["missing.status", "data.status"],
    "videosPaths": ["missing.videos", "data.video_url", "data.videos"],
    "messagePaths": ["error.message", "message"],
    "textPaths": ["missing.text", "data.text"]
  }
}`

func TestManifestUsesFirstNonEmptyCandidatePath(t *testing.T) {
	parsed, err := New(Deps{Data: []byte(multiCandidateManifest)})
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := parsed.Adapter()
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"data":{"id":"job-2","status":"succeeded","video_url":"https://cdn.example/out.mp4","text":"done"},"message":"ok"}`)
	result, err := adapter.ParseCreate(context.Background(), body)
	if err != nil {
		t.Fatal(err)
	}
	if result.TaskID != "job-2" || result.Status != api.StatusSucceeded || result.Message != "ok" {
		t.Fatalf("create result = %+v", result)
	}
	if result.Result == nil || len(result.Result.Videos) != 1 || result.Result.Videos[0].URL != "https://cdn.example/out.mp4" {
		t.Fatalf("videos = %+v", result.Result)
	}
	if result.Result.Text != "done" {
		t.Fatalf("text = %q", result.Result.Text)
	}
}

func TestManifestCandidateOrderIsDeclarationOrder(t *testing.T) {
	parsed, err := New(Deps{Data: []byte(multiCandidateManifest)})
	if err != nil {
		t.Fatal(err)
	}
	adapter, _ := parsed.Adapter()
	result, err := adapter.ParseCreate(context.Background(), []byte(`{"data":{"id":"second"},"id":"first"}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.TaskID != "second" {
		t.Fatalf("task id = %q, want earlier candidate", result.TaskID)
	}
}

func TestManifestSinglePathKeepsLegacyFirstHit(t *testing.T) {
	doc := `{"id":"single.path","version":"1","name":"Single Path","categories":["video"],` +
		`"create":{"method":"POST","path":"/x"},"poll":{"method":"GET","path":"/x"},` +
		`"response":{"taskIdPath":"id","statusPath":"status"}}`
	parsed, err := New(Deps{Data: []byte(doc)})
	if err != nil {
		t.Fatal(err)
	}
	adapter, _ := parsed.Adapter()
	result, err := adapter.ParseCreate(context.Background(), []byte(`{"id":"job-1","status":""}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.TaskID != "job-1" || result.Status != api.StatusProcessing {
		t.Fatalf("legacy result = %+v", result)
	}
}

func TestManifestRejectsUnsafeCandidatePath(t *testing.T) {
	doc := `{"id":"bad.path","version":"1","name":"Bad Path","categories":["video"],` +
		`"create":{"method":"POST","path":"/x"},"poll":{"method":"GET","path":"/x"},` +
		`"response":{"taskIdPaths":["data..id"]}}`
	if _, err := New(Deps{Data: []byte(doc)}); !errors.Is(err, api.ErrInvalidManifest) {
		t.Fatalf("err = %v, want ErrInvalidManifest", err)
	}
}
