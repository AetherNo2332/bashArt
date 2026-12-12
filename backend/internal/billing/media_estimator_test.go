package billing

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"
	"yingce/backend/internal/model"
	"yingce/backend/internal/transcode"
)

type mediaEstimateFixture struct {
	row      *model.Resource
	duration int64
	probeErr error
	probes   int
}

func (f *mediaEstimateFixture) ResourceForUser(string, string) (*model.Resource, error) {
	return f.row, nil
}
func (f *mediaEstimateFixture) ProbeStoredResourceMedia(context.Context, *model.Resource) (transcode.ProbeResult, error) {
	f.probes++
	return transcode.ProbeResult{DurationMs: f.duration}, f.probeErr
}
func TestMediaEstimatorMeasuresRatherThanTrustingDeclaredDuration(t *testing.T) {
	f := &mediaEstimateFixture{row: &model.Resource{Status: model.ResourceStatusReady}, duration: 1234}
	s, err := NewMediaEstimator(f, f)
	if err != nil {
		t.Fatal(err)
	}
	estimate := s.EstimateTaskBillingRaw("u", json.RawMessage(`{"referenceVideos":[{"storageKey":"resource:r","durationMs":9007199254740993}]}`), "video")
	// Token pricing may reject an excessive declaration; the independent exact
	// reference facts and backend measurement callback must remain available.
	if estimate.ReferenceVideos.RecordedMillis != 9007199254740993 || estimate.ReferenceVideos.Measure == nil {
		t.Fatalf("estimate = %+v", estimate)
	}
	measured, err := estimate.ReferenceVideos.Measure()
	if err != nil || measured != 1234 || f.probes != 1 {
		t.Fatalf("measured=%d probes=%d err=%v", measured, f.probes, err)
	}
	f.probeErr = errors.New("unreadable")
	if _, err := estimate.ReferenceVideos.Measure(); err == nil {
		t.Fatal("accepted unmeasurable reference")
	}
	f.probeErr = nil
	f.duration = math.MaxInt64
	two := s.EstimateTaskBillingRaw("u", json.RawMessage(`{"referenceVideos":[{"storageKey":"resource:r"},{"storageKey":"resource:r"}]}`), "video")
	if _, err := two.ReferenceVideos.Measure(); err == nil {
		t.Fatal("accepted overflowing reference duration sum")
	}
}
func TestMediaEstimatorRejectsTypedNilAndTrailingInput(t *testing.T) {
	var missing *mediaEstimateFixture
	if _, err := NewMediaEstimator(missing, missing); !errors.Is(err, ErrMediaEstimatorUnavailable) {
		t.Fatalf("typed nil = %v", err)
	}
	f := &mediaEstimateFixture{}
	s, err := NewMediaEstimator(f, f)
	if err != nil {
		t.Fatal(err)
	}
	if result := s.EstimateTaskBillingRaw("u", json.RawMessage(`{} {}`), "video"); result.Err == nil {
		t.Fatal("accepted trailing JSON")
	}
}
