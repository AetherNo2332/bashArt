package application

import (
	"errors"
	"testing"
	"yingce/backend/internal/ecommercecatalog"
)

type missingStore struct{ Store }

func TestRuntimeRejectsNilAndTypedNilStore(t *testing.T) {
	var typedNil *missingStore
	for _, store := range []Store{nil, typedNil} {
		runtime, err := New(Dependencies{Store: store})
		if runtime != nil || !errors.Is(err, ErrUnavailable) {
			t.Fatalf("New(%T)=%v,%v", store, runtime, err)
		}
	}
}
func TestNilRuntimeRejectsReadWriteAndValidation(t *testing.T) {
	var runtime *Runtime
	if _, err := runtime.CreateEcommerceProject("owner"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("create=%v", err)
	}
	if _, err := runtime.EcommerceProject("owner", "project"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("read=%v", err)
	}
	if err := runtime.ValidateEcommerceReferenceDraft("owner", &ecommercecatalog.Draft{}, false); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("validate=%v", err)
	}
	if _, _, err := runtime.ManagedSkillBlock(ecommercecatalog.Draft{}, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("skills=%v", err)
	}
}
