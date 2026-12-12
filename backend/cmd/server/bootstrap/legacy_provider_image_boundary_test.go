package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"yingce/backend/internal/model"
)

func TestOpenAIImageRejectsInvalidSizeBeforeSubmission(t *testing.T) {
	for _, size := range []string{"banana", "7:0", "0x1024", "-1x1024", "4097x1024", "1024x5000"} {
		t.Run(size, func(t *testing.T) {
			_, err := runImageTask(context.Background(), legacyFixtureCanvasGenerationInput{Mode: "image", Config: legacyFixtureProviderConfig{InterfaceType: "openai-image", BaseURL: "https://api.ddcat.pronhubcn.com/v1", Size: size}})
			if err == nil || !strings.Contains(err.Error(), "尺寸") {
				t.Fatalf("expected local size rejection: %v", err)
			}
		})
	}
	for _, size := range []string{"", "auto", "1:1", "16:9", "1024x1024", "4096x4096"} {
		if err := validateOpenAIImageInput(legacyFixtureCanvasGenerationInput{Config: legacyFixtureProviderConfig{Size: size}}); err != nil {
			t.Fatalf("valid size %q: %v", size, err)
		}
	}
}

func TestOpenAIImageRejectsMaskWithoutSourceBeforePlugin(t *testing.T) {
	_, err := runImageTask(context.Background(), legacyFixtureCanvasGenerationInput{Mode: "image", Config: legacyFixtureProviderConfig{InterfaceType: "openai-image"}, Mask: &providerMedia{ID: "mask"}})
	if err == nil || !strings.Contains(err.Error(), "源图片") {
		t.Fatalf("expected missing source rejection: %v", err)
	}
}

func TestProviderConnectionErrorPreservesCause(t *testing.T) {
	for _, cause := range []error{io.EOF, io.ErrUnexpectedEOF} {
		err := providerConnectionError(cause)
		if !errors.Is(err, cause) || !strings.Contains(err.Error(), "扣费记录") {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if providerConnectionError(context.Canceled) != context.Canceled {
		t.Fatal("cancellation must remain unchanged")
	}
}

func TestImageSubmissionEOFIsNotAutomaticallyReplayed(t *testing.T) {
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "true")
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		conn.Close()
	}))
	defer server.Close()
	err := legacyFixturePostJSON(context.Background(), legacyFixtureProviderConfig{BaseURL: server.URL}, "/v1/images/generations", map[string]string{"prompt": "cup"}, &map[string]interface{}{})
	if err == nil || !strings.Contains(err.Error(), "连接提前关闭") || calls != 1 {
		t.Fatalf("calls=%d error=%v", calls, err)
	}
}

func TestLegacyImageURLWorkerCheckpointRecoversWithoutResubmission(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	svc, db := newMediaRecoveryTestService(t)
	picture := mediaTestPNG(t)
	const resultPath = "/private-result?token=legacy-image-signature"
	var downloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.RequestURI() != resultPath {
			t.Errorf("unexpected media request: %s %s", r.Method, r.URL.RequestURI())
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		if downloads.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(picture)
	}))
	defer server.Close()
	config := legacyFixtureProviderConfig{BaseURL: server.URL}
	task := seedMediaTask(t, db, config)
	ctx := withProviderAnalytics(context.Background(), svc, *task)
	resultURL := server.URL + resultPath
	result, err := imageDataURLs(ctx, config, legacyFixtureImageResponse{Data: []map[string]interface{}{{"url": resultURL}}})
	var delivery *mediaRecoveryError
	if result != nil || !errors.As(err, &delivery) || !delivery.Retryable() {
		t.Fatalf("expected retryable media delivery failure, got %v, %v", result, err)
	}
	saved, err := svc.repo.Task(task.ID)
	if err != nil || saved.MediaRecoveryJSON == "" || strings.Contains(saved.MediaRecoveryJSON, resultPath) || saved.ResultJSON != "" {
		t.Fatalf("expected encrypted checkpoint and no task result, err=%v", err)
	}
	result, err = svc.resumeTaskMedia(context.Background(), saved)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.finishTaskMediaRecovery(saved, result, nil); err != nil {
		t.Fatal(err)
	}
	completed, err := svc.repo.Task(task.ID)
	if err != nil || completed.Status != model.TaskStatusSucceeded || downloads.Load() != 2 {
		t.Fatalf("expected success after two downloads, downloads=%d err=%v", downloads.Load(), err)
	}
	if !strings.Contains(completed.ResultJSON, "/api/resources/") || strings.Contains(completed.ResultJSON, resultPath) {
		t.Fatal("persisted result must only reference a server resource")
	}
}

func TestGeminiImageFileDataDownloadsURLWithoutReturningIt(t *testing.T) {
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	picture := mediaTestPNG(t)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "" || r.URL.RawQuery != "token=gemini-image-signature" {
			t.Error("CDN download must preserve the signed query and omit the provider key")
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(picture)
	}))
	defer cdn.Close()
	remote := cdn.URL + "/generated.png?token=gemini-image-signature"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "fixture-key" {
			t.Error("Gemini request missed the provider key")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{
			"content": map[string]any{"parts": []any{map[string]any{"fileData": map[string]string{"fileUri": remote}}}},
		}}})
	}))
	defer provider.Close()
	result, err := runGeminiImageTask(context.Background(), legacyFixtureCanvasGenerationInput{
		Prompt: "generate an image",
		Config: legacyFixtureProviderConfig{BaseURL: provider.URL, APIKey: "fixture-key", APIFormat: "gemini", Model: "gemini-test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	images, _ := result["images"].([]map[string]string)
	if len(images) != 1 || images[0]["dataUrl"] != dataURL("image/png", picture) {
		t.Fatal("Gemini fileData output must contain downloaded image bytes")
	}
}
