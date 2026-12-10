package videoprocessing

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

type processingFixture struct {
	selected ProcessingModel
	resource *model.Resource
	settled  int64
}

func (f *processingFixture) ProcessingModel(string, string) (ProcessingModel, error) {
	return f.selected, nil
}
func (f *processingFixture) ResourceForUser(string, string) (*model.Resource, error) {
	return f.resource, nil
}
func (f *processingFixture) BillingOrder(string) (*model.BillingOrder, error) {
	return &model.BillingOrder{Capability: "video", BillingMode: "per_second"}, nil
}
func (f *processingFixture) SettleBillingWithAudioDuration(_, _ string, ms int64) error {
	f.settled = ms
	return nil
}
func processingRuntime(t *testing.T, f *processingFixture) *Service {
	t.Helper()
	s, err := New(Dependencies{Models: f, Resources: f, Billing: f, Decrypt: func(raw string) (string, error) { return raw, nil }})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPrepareRawPreservesNumbersAndClearsClientMarker(t *testing.T) {
	s := processingRuntime(t, &processingFixture{})
	result, err := s.PrepareRaw("u", json.RawMessage(`{"mode":"image","metadata":{"videoProcessing":true,"n":9007199254740993,"empty":null},"config":null}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.Handled || !strings.Contains(string(result.Input), "9007199254740993") || !strings.Contains(string(result.Input), `"empty":null`) || strings.Contains(string(result.Input), "videoProcessing") {
		t.Fatalf("result = %+v, input = %s", result, result.Input)
	}
	if _, err := s.PrepareRaw("u", json.RawMessage(`{} {}`)); err == nil {
		t.Fatal("accepted trailing JSON")
	}
}

func TestPrepareRawUsesTrustedResourceAndProviderOptions(t *testing.T) {
	f := &processingFixture{selected: ProcessingModel{ProtocolID: "processing", Name: " 增强 ", Processing: true, Video: &generation.VideoCapabilityConfig{DefaultOperation: "enhance", Processing: &generation.VideoProcessingConfig{FPSPolicy: generation.VideoProcessingFPSUserSelect, FPSOptions: []int{60}}}}, resource: &model.Resource{Status: model.ResourceStatusReady, MimeType: "video/mp4", DurationMs: 5001, Width: 1920, Height: 1080}}
	s := processingRuntime(t, f)
	result, err := s.PrepareRaw("u", json.RawMessage(`{"mode":" video ","config":{"channelId":"c","model":"m","vquality":"1080p","size":"bad","videoWatermark":true},"capabilityOptions":{"videoGenerateAudio":true},"referenceVideos":[{"storageKey":"resource:r","durationMs":1,"width":1}],"metadata":{"providerOptions":{"processing":{"fps":60,"bitrate":8000,"untrusted":"x"},"foreign":{"key":1}},"number":9007199254740993}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !result.Handled || result.Prompt != "增强（1080p）" {
		t.Fatalf("result = %+v", result)
	}
	var value struct {
		Config struct {
			VideoSeconds string `json:"videoSeconds"`
			FPSBand      string `json:"fpsBand"`
		} `json:"config"`
		References []struct {
			DurationMs int64 `json:"durationMs"`
			Width      int   `json:"width"`
		} `json:"referenceVideos"`
	}
	if err := json.Unmarshal(result.Input, &value); err != nil {
		t.Fatal(err)
	}
	if value.Config.VideoSeconds != "6" || value.Config.FPSBand != "le60" || len(value.References) != 1 || value.References[0].DurationMs != 5001 || value.References[0].Width != 1920 {
		t.Fatalf("input = %s", result.Input)
	}
	for _, removed := range []string{"foreign", "untrusted", "videoWatermark", "videoGenerateAudio", `"size"`} {
		if strings.Contains(string(result.Input), removed) {
			t.Fatalf("retained %s: %s", removed, result.Input)
		}
	}
	if !strings.Contains(string(result.Input), "9007199254740993") {
		t.Fatalf("lost integer precision: %s", result.Input)
	}
}

func TestDurationAndSettlementRetainReviewSemantics(t *testing.T) {
	f := &processingFixture{resource: &model.Resource{DurationMs: 5001}}
	s := processingRuntime(t, f)
	task := model.Task{Type: "canvas_video", BillingOrderID: "order", InputJSON: `{"metadata":{"videoProcessing":true}}`, ResultJSON: `{"usage":{"outputDurationSeconds":1.0001}}`}
	handled, err := s.SettleVideoProcessingBilling(task, "request")
	if err != nil || !handled || f.settled != 1001 {
		t.Fatalf("handled=%v settled=%d err=%v", handled, f.settled, err)
	}
	task.ResultJSON = `{}`
	f.settled = 0
	if handled, err := s.SettleVideoProcessingBilling(task, "request"); !handled || err == nil || f.settled != 0 {
		t.Fatalf("missing duration: handled=%v settled=%d err=%v", handled, f.settled, err)
	}
}

func TestTypedNilDependenciesFailClosed(t *testing.T) {
	var missing *processingFixture
	_, err := New(Dependencies{Models: missing, Resources: missing, Billing: missing, Decrypt: func(raw string) (string, error) { return raw, nil }})
	if !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatalf("New typed nil = %v", err)
	}
	var unavailable *Service
	if _, err := unavailable.PrepareRaw("u", json.RawMessage(`{}`)); !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatalf("PrepareRaw nil = %v", err)
	}
}
