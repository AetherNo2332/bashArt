package main

import (
	"errors"
	"testing"
	"yingce/backend/internal/assets"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/service"
)

func TestCanvasHostMissingOwnersFailClosed(t *testing.T) {
	for _, host := range []step15CanvasHost{{}, {svc: &service.Service{}}} {
		_, err := host.OpenResourceRange("owner", nil, "")
		if !errors.Is(err, canvasapp.ErrUnavailable) {
			t.Fatalf("open: %v", err)
		}
		_, err = host.PrepareResourceDelivery("owner", nil, assets.AccessOptions{}, "")
		if !errors.Is(err, canvasapp.ErrUnavailable) {
			t.Fatalf("delivery: %v", err)
		}
		if err := host.DeleteUserAssetWithResources("owner", "asset", true); !errors.Is(err, canvasapp.ErrUnavailable) {
			t.Fatalf("delete: %v", err)
		}
		if err := host.PurgeUserAssetsWithResources("owner", []string{"asset"}); !errors.Is(err, canvasapp.ErrUnavailable) {
			t.Fatalf("purge: %v", err)
		}
		if err := host.StructuredQuota("owner", "canvas", true, 1); !errors.Is(err, canvasapp.ErrUnavailable) {
			t.Fatalf("quota: %v", err)
		}
		if err := host.StructuredReplacementQuota("owner", "canvas", 1, 1); !errors.Is(err, canvasapp.ErrUnavailable) {
			t.Fatalf("replacement: %v", err)
		}
		host.RecordActivity("owner", "canvas", 1)
	}
	called := false
	err := (step15CanvasHost{}).WithStorageLock(func() error { called = true; return nil })
	if !errors.Is(err, canvasapp.ErrUnavailable) || called {
		t.Fatalf("missing lock ran callback: %t, %v", called, err)
	}
	check, err := (step15CanvasHost{}).CanvasQuotaCheck("owner")
	if !errors.Is(err, canvasapp.ErrUnavailable) || check != nil {
		t.Fatalf("missing quota returned usable callback: %v", err)
	}
}
