package provider

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestVisionImageMimeType(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{"image/png", true},
		{" IMAGE/JPEG ", true},
		{"image/svg+xml", true},
		{"video/mp4", false},
		{"application/pdf", false},
		{"", false},
	} {
		if got := IsVisionImageMimeType(tc.value); got != tc.want {
			t.Errorf("IsVisionImageMimeType(%q) = %v, want %v", tc.value, got, tc.want)
		}
	}
}

func TestVisionImageSizeBoundaries(t *testing.T) {
	const hardCap = 32 << 20
	for _, tc := range []struct {
		name  string
		size  int64
		limit int64
		fail  bool
	}{
		{"negative", -1, 30 << 20, true},
		{"zero", 0, 30 << 20, false},
		{"at-hard-cap", hardCap, 30 << 20, false},
		{"beyond-hard-cap", hardCap + 1, 30 << 20, true},
		{"small-model-limit-not-capped", hardCap + 1, 1 << 20, false},
		{"unlimited-model-not-capped", hardCap + 1, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateVisionImageSize(tc.size, tc.limit)
			if (err != nil) != tc.fail {
				t.Fatalf("ValidateVisionImageSize(%d, %d) = %v, want fail=%v", tc.size, tc.limit, err, tc.fail)
			}
			if tc.fail && !strings.Contains(err.Error(), "图片") {
				t.Fatalf("error must stay user-facing: %v", err)
			}
		})
	}
}

func TestVisionImageCostThresholds(t *testing.T) {
	const mb = 1 << 20
	for _, tc := range []struct {
		name  string
		stats VisionImageStats
		want  int
	}{
		{"tiny", VisionImageStats{Bytes: 100, Width: 512, Height: 512}, 1},
		{"bytes-tier-2", VisionImageStats{Bytes: 4*mb + 1, Width: 512, Height: 512}, 2},
		{"bytes-tier-4", VisionImageStats{Bytes: 16*mb + 1, Width: 512, Height: 512}, 4},
		{"bytes-tier-6", VisionImageStats{Bytes: 32*mb + 1, Width: 512, Height: 512}, 6},
		{"megapixels-tier-2", VisionImageStats{Bytes: 1, Width: 3000, Height: 3000}, 2},
		{"megapixels-tier-4", VisionImageStats{Bytes: 1, Width: 5000, Height: 5000}, 4},
		{"megapixels-tier-6", VisionImageStats{Bytes: 1, Width: 7000, Height: 7000}, 6},
		{"missing-pixels", VisionImageStats{Bytes: 1}, 1},
	} {
		if got := VisionImageCost(tc.stats); got != tc.want {
			t.Errorf("%s: VisionImageCost(%+v) = %d, want %d", tc.name, tc.stats, got, tc.want)
		}
	}
}

func TestPlanVisionBatchesHonorsBudgetsAndDedupes(t *testing.T) {
	small := VisionImageStats{Bytes: 1, Width: 512, Height: 512}
	large := VisionImageStats{Bytes: 40 << 20}
	items := []VisionBatchItem{
		{NodeID: "a", SHA256: "1", Stats: small},
		{NodeID: "a", SHA256: "1", Stats: small},
		{NodeID: "b", SHA256: "2", Stats: large},
		{NodeID: "c", SHA256: "3", Stats: small},
	}
	batches := PlanVisionBatches(items, VisionBatchBudget{MaxImages: 4, MaxCost: 7})
	if len(batches) != 2 {
		t.Fatalf("want 2 batches (dedupe + cost split), got %d: %+v", len(batches), batches)
	}
	if len(batches[0]) != 2 || batches[0][0].NodeID != "a" || batches[0][1].NodeID != "b" {
		t.Fatalf("first batch = %+v", batches[0])
	}
	if len(batches[1]) != 1 || batches[1][0].NodeID != "c" {
		t.Fatalf("second batch = %+v", batches[1])
	}
	limited := PlanVisionBatches(items, VisionBatchBudget{MaxImages: 1, MaxCost: 100})
	if len(limited) != 3 {
		t.Fatalf("MaxImages=1 must split per image, got %d", len(limited))
	}
	defaults := PlanVisionBatches(items, VisionBatchBudget{})
	if len(defaults) == 0 {
		t.Fatal("default budget dropped every item")
	}
}

func TestVisionInspectionBudgetClamps(t *testing.T) {
	for _, tc := range []struct {
		nodes, want int
	}{
		{-3, VisionMinInspectionCallsPerRun},
		{0, VisionMinInspectionCallsPerRun},
		{5, VisionMinInspectionCallsPerRun},
		{35, 35 + VisionInspectionRetryAllowance},
		{120, VisionMaxInspectionCallsPerRun},
	} {
		if got := VisionInspectionBudget(tc.nodes); got != tc.want {
			t.Errorf("VisionInspectionBudget(%d) = %d, want %d", tc.nodes, got, tc.want)
		}
	}
}

func TestVisionInspectionCacheKeyScopesRevision(t *testing.T) {
	key := VisionInspectionCacheKey("node-1", "resource:r1", 7)
	if key != "node-1:7:resource:r1" {
		t.Fatalf("cache key = %q", key)
	}
	if VisionInspectionCacheKey("node-1", "resource:r1", 8) == key {
		t.Fatal("revision change must change the cache key")
	}
}

func TestVisionObservationSignature(t *testing.T) {
	if VisionObservationSignature("  ", 1, 1) != "" {
		t.Fatal("blank storage key must not sign")
	}
	base := VisionObservationSignature("resource:r1", 1920, 1080)
	if base != VisionObservationSignature("resource:r1", 1920, 1080) {
		t.Fatal("signature must be stable")
	}
	if base == VisionObservationSignature("resource:r2", 1920, 1080) {
		t.Fatal("different resource must change the signature")
	}
	if base == VisionObservationSignature("resource:r1", 1280, 720) {
		t.Fatal("different dimensions must change the signature")
	}
	if strings.Contains(base, "resource:") {
		t.Fatalf("signature leaks the resource key: %q", base)
	}
}

func TestVisionImageCaption(t *testing.T) {
	if VisionImageCaption(0) != VisionImageCaptionHead {
		t.Fatal("first image must carry the full caption")
	}
	if got := VisionImageCaption(2); !strings.Contains(got, "第 3 张") {
		t.Fatalf("caption = %q", got)
	}
}

func TestClassifyVisionBatchError(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want VisionBatchErrorClass
	}{
		{"nil", nil, VisionBatchPermanent},
		{"capacity", errors.New("upstream: too_many_images"), VisionBatchCapacity},
		{"wrapped", fmt.Errorf("request failed: %w", errors.New("context length exceeded")), VisionBatchCapacity},
		{"timeout", errors.New("request timed out"), VisionBatchCapacity},
		{"chinese", errors.New("图片数量超出上下文"), VisionBatchCapacity},
		{"permanent", errors.New("403 forbidden"), VisionBatchPermanent},
	} {
		if got := ClassifyVisionBatchError(tc.err); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
