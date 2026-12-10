package bootstrap

import (
	"errors"
	"testing"

	"yingce/backend/internal/storage"
)

// The storage application is installed after the settings runtime is built.
// Resolve it at each call so construction order does not freeze a nil owner.
func TestStep14SettingsLocationsResolveStorageAtCall(t *testing.T) {
	calls := 0
	var installed *storage.Application
	locations := step14SettingsLocations{storage: func() *storage.Application {
		calls++
		return installed
	}}
	if calls != 0 {
		t.Fatalf("storage resolved during construction: %d", calls)
	}
	if _, err := locations.RequireTestedS3Location("user", "owner", storage.Settings{}); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatalf("unavailable storage accepted: %v", err)
	}
	if calls != 1 {
		t.Fatalf("storage resolver calls = %d, want 1", calls)
	}
	if _, err := locations.LocationPublicInfo("user", "owner", "location"); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatalf("unavailable location accepted: %v", err)
	}
	if calls != 2 {
		t.Fatalf("storage resolver calls = %d, want 2", calls)
	}
	installed = &storage.Application{}
	if got := locations.app(); got != installed {
		t.Fatalf("late storage installation not observed: got=%p want=%p", got, installed)
	}
}
