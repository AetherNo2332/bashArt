package appearance

import (
	"errors"
	"testing"
)

type nilAppearanceStore struct{ Store }
type nilAppearanceAdmin struct{ AdminPort }

func TestRuntimeTypedNilFailClosed(t *testing.T) {
	var store *nilAppearanceStore
	var admin *nilAppearanceAdmin
	if _, err := New(Dependencies{Store: store}); !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatalf("New typed nil = %v", err)
	}
	if _, err := NewDrawing(store, admin); !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatalf("NewDrawing typed nil = %v", err)
	}
	var runtime *Service
	if _, err := runtime.Appearance(); !errors.Is(err, ErrRuntimeUnavailable) {
		t.Fatalf("Appearance nil = %v", err)
	}
	refs := runtime.ResourceReferenceGroups([]string{"protected"})
	if len(refs) != 1 || refs[0].ResourceID != "protected" || len(refs[0].References) != 1 || refs[0].References[0].Title != "外观配置无法读取" {
		t.Fatalf("deletion must fail closed: %+v", refs)
	}
}
