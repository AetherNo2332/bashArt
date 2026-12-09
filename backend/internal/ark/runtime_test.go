package ark

import (
	"errors"
	"testing"

	"yingce/backend/internal/generation"
)

type nilRuntimeStore struct{ Store }

func TestCheckedRuntimeRejectsMissingDependencies(t *testing.T) {
	var typedNil *nilRuntimeStore
	for _, store := range []Store{nil, typedNil, &nilRuntimeStore{}} {
		if runtime, err := NewChecked(store, &Host{}); runtime != nil || !errors.Is(err, ErrUnavailable) {
			t.Fatalf("NewChecked(%T) = %v, %v; want unavailable", store, runtime, err)
		}
	}
	var runtime *Service
	if err := runtime.Ready(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil Ready = %v", err)
	}
}

func TestNilRuntimeReferenceValidationPreservesUnrelatedGeneration(t *testing.T) {
	var runtime *Service
	if err := runtime.ValidateArkPortraitReferences("user", &generation.Input{}); err != nil {
		t.Fatalf("no Ark reference = %v", err)
	}
	for _, runtime := range []*Service{nil, New(nil, nil)} {
		err := runtime.ValidateArkPortraitReferences("user", &generation.Input{ReferenceImages: []generation.Media{{URL: "asset://owned"}}})
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("Ark reference with missing store = %v", err)
		}
	}
}
