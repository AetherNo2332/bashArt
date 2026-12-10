package platform

import (
	"errors"
	"testing"

	"yingce/backend/internal/kernel"
)

func TestFeatureRegistryIsConsistent(t *testing.T) {
	if err := validateFeatureRegistry(); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, descriptor := range FeatureDescriptors() {
		if seen[descriptor.Key] {
			t.Fatalf("duplicate descriptor %q", descriptor.Key)
		}
		seen[descriptor.Key] = true
		switch descriptor.Kind {
		case FeatureCapability:
			if descriptor.Enforcement != EnforcementServerGuard || descriptor.GuardKey == "" {
				t.Fatalf("capability %q lacks a server guard", descriptor.Key)
			}
		case FeatureVisibility:
			if descriptor.Enforcement == EnforcementServerGuard {
				t.Fatalf("visibility %q uses server_guard", descriptor.Key)
			}
			if descriptor.Enforcement == EnforcementServerTrim && descriptor.Consumer == "" {
				t.Fatalf("visibility %q lacks a trim consumer", descriptor.Key)
			}
		default:
			t.Fatalf("descriptor %q has unknown kind %q", descriptor.Key, descriptor.Kind)
		}
	}
}

func TestFeatureDefaultsMatchAvailability(t *testing.T) {
	defaults := DefaultFeatureAvailability()
	for _, definition := range featureRegistry {
		if got, want := definition.get(defaults), definition.Default; got != want {
			t.Fatalf("feature %q default = %v, want %v", definition.Key, got, want)
		}
	}
}

func TestUnknownFeatureReturnsTypedReason(t *testing.T) {
	_, err := (&Service{}).FeatureEnabled("NotAFeature")
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || string(appErr.Reason) != "feature_unknown" {
		t.Fatalf("error = %v", err)
	}
	if !errors.Is(err, ErrUnknownFeature) {
		t.Fatalf("cause chain missing ErrUnknownFeature: %v", err)
	}
	if appErr.Details["feature"] != "NotAFeature" {
		t.Fatalf("details = %#v", appErr.Details)
	}
}

func TestFeatureCatalogCarriesSemantics(t *testing.T) {
	value := DefaultFeatureAvailability()
	value.ShortDramaEnabled = false
	catalog := featureCatalog(value, 7)
	if len(catalog) != len(FeatureDescriptors()) {
		t.Fatalf("catalog length = %d", len(catalog))
	}
	var shortDrama *FeatureCatalogEntry
	for i := range catalog {
		if catalog[i].Key == FeatureShortDrama {
			shortDrama = &catalog[i]
		}
		if catalog[i].Revision != 7 {
			t.Fatalf("entry %q revision = %d", catalog[i].Key, catalog[i].Revision)
		}
	}
	if shortDrama == nil || shortDrama.Enabled || shortDrama.Kind != FeatureCapability || shortDrama.Enforcement != EnforcementServerGuard {
		t.Fatalf("shortDrama entry = %#v", shortDrama)
	}
}
