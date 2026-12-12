package transcode

import (
	"context"
	"errors"
	"testing"
)

type stubDimensionStore struct {
	called   bool
	ref      ResourceRef
	dim      Dimensions
	replaced bool
	err      error
}

func (s *stubDimensionStore) UpdateUnknownDimensions(_ context.Context, ref ResourceRef, dimensions Dimensions) (bool, error) {
	s.called = true
	s.ref = ref
	s.dim = dimensions
	return s.replaced, s.err
}

func TestRepairDimensionsExistingDimensions(t *testing.T) {
	store := &stubDimensionStore{}
	result, err := RepairDimensions(context.Background(), DimensionTarget{
		Ref:      ResourceRef{UserID: "u1", ResourceID: "r1"},
		Ready:    true,
		MimeType: "video/mp4",
		Current:  Dimensions{Width: 768, Height: 1344},
	}, func(context.Context, ResourceRef) (ProbeResult, error) {
		t.Fatal("probe must not run when dimensions are known")
		return ProbeResult{}, nil
	}, store)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Valid() || result.Probed || result.Stored || result.Dimensions != (Dimensions{Width: 768, Height: 1344}) {
		t.Fatalf("result = %+v", result)
	}
	if store.called {
		t.Fatal("store must not be called")
	}
}

func TestRepairDimensionsSkipsInvalidTargets(t *testing.T) {
	cases := []DimensionTarget{
		{Ready: false, MimeType: "video/mp4"},
		{Ready: true, MimeType: "text/plain"},
		{Ready: true, MimeType: "application/octet-stream"},
	}
	for _, target := range cases {
		store := &stubDimensionStore{}
		result, err := RepairDimensions(context.Background(), target, func(context.Context, ResourceRef) (ProbeResult, error) {
			t.Fatal("probe must not run for invalid target")
			return ProbeResult{}, nil
		}, store)
		if err != nil || result.Valid() || store.called {
			t.Fatalf("target %+v -> result=%+v err=%v called=%v", target, result, err, store.called)
		}
	}
}

func TestRepairDimensionsProbeFailuresKeepUnknown(t *testing.T) {
	target := DimensionTarget{Ready: true, MimeType: "video/mp4"}
	for name, prober := range map[string]DimensionProber{
		"error": func(context.Context, ResourceRef) (ProbeResult, error) {
			return ProbeResult{}, errors.New("ffprobe failed")
		},
		"zero": func(context.Context, ResourceRef) (ProbeResult, error) {
			return ProbeResult{}, nil
		},
		"oversized": func(context.Context, ResourceRef) (ProbeResult, error) {
			return ProbeResult{Width: MaxDimension + 1, Height: 100}, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			store := &stubDimensionStore{}
			result, err := RepairDimensions(context.Background(), target, prober, store)
			if err != nil || result.Valid() || store.called {
				t.Fatalf("result=%+v err=%v called=%v", result, err, store.called)
			}
		})
	}
}

func TestRepairDimensionsWritesProbeResult(t *testing.T) {
	store := &stubDimensionStore{replaced: true}
	target := DimensionTarget{
		Ref:      ResourceRef{UserID: "u1", ResourceID: "r1"},
		Ready:    true,
		MimeType: "image/png",
	}
	result, err := RepairDimensions(context.Background(), target, func(_ context.Context, ref ResourceRef) (ProbeResult, error) {
		if ref != target.Ref {
			t.Fatalf("ref = %+v", ref)
		}
		return ProbeResult{Width: 1080, Height: 1920}, nil
	}, store)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Valid() || !result.Probed || !result.Stored || result.Dimensions != (Dimensions{Width: 1080, Height: 1920}) {
		t.Fatalf("result = %+v", result)
	}
	if !store.called || store.ref != target.Ref || store.dim != result.Dimensions {
		t.Fatalf("store = %+v", store)
	}
}

func TestRepairDimensionsStoreError(t *testing.T) {
	want := errors.New("db down")
	store := &stubDimensionStore{err: want}
	_, err := RepairDimensions(context.Background(), DimensionTarget{Ready: true, MimeType: "video/mp4"},
		func(context.Context, ResourceRef) (ProbeResult, error) {
			return ProbeResult{Width: 10, Height: 20}, nil
		}, store)
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

func TestRepairDimensionsMissingPortsAreNoOps(t *testing.T) {
	target := DimensionTarget{Ready: true, MimeType: "video/mp4"}
	if result, err := RepairDimensions(context.Background(), target, nil, &stubDimensionStore{}); err != nil || result.Valid() {
		t.Fatalf("nil prober: %+v %v", result, err)
	}
	if result, err := RepairDimensions(context.Background(), target, func(context.Context, ResourceRef) (ProbeResult, error) {
		return ProbeResult{Width: 10, Height: 20}, nil
	}, nil); err != nil || result.Valid() {
		t.Fatalf("nil store: %+v %v", result, err)
	}
}
