package bootstrap

import (
	"errors"
	"sync"
	"testing"
	"yingce/backend/internal/assets"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/repository"
)

func TestCanvasHostMissingOwnersFailClosed(t *testing.T) {
	for _, host := range []canvasHost{{}, {repo: &repository.Repository{}}} {
		if _, err := host.EncryptSecret("value"); !errors.Is(err, secret.ErrUnavailable) {
			t.Fatalf("encrypt: %v", err)
		}
		if _, err := host.DecryptSecret("value"); !errors.Is(err, secret.ErrUnavailable) {
			t.Fatalf("decrypt: %v", err)
		}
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
	err := (canvasHost{}).WithStorageLock(func() error { called = true; return nil })
	if !errors.Is(err, canvasapp.ErrUnavailable) || called {
		t.Fatalf("missing lock ran callback: %t, %v", called, err)
	}
	check, err := (canvasHost{}).CanvasQuotaCheck("owner")
	if !errors.Is(err, canvasapp.ErrUnavailable) || check != nil {
		t.Fatalf("missing quota returned usable callback: %v", err)
	}
}

func TestCanvasHostQuotaPolicyPropagatesAndStaysTxScoped(t *testing.T) {
	policyErr := errors.New("policy unavailable")
	if _, err := (canvasHost{quotaPolicy: func() (canvasQuotaValidators, error) {
		return canvasQuotaValidators{}, policyErr
	}}).CanvasQuotaCheck("owner"); !errors.Is(err, policyErr) {
		t.Fatalf("policy error: %v", err)
	}
	check, err := (canvasHost{quotaPolicy: func() (canvasQuotaValidators, error) {
		return canvasQuotaValidators{Structured: func(repository.UserStorageUsage, string, bool, int64) error { return nil }}, nil
	}}).CanvasQuotaCheck("owner")
	if err != nil || check == nil {
		t.Fatalf("usable quota check: %v", err)
	}
	if err := check(nil, true, 1); !errors.Is(err, canvasapp.ErrUnavailable) {
		t.Fatalf("quota check without tx repository: %v", err)
	}
}

func TestCanvasHostStorageLockUsesInjectedLocker(t *testing.T) {
	locker := &sync.Mutex{}
	host := canvasHost{storageLocker: locker}
	err := host.WithStorageLock(func() error {
		if locker.TryLock() {
			locker.Unlock()
			t.Fatal("storage lock not held during callback")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("storage lock: %v", err)
	}
	if !locker.TryLock() {
		t.Fatal("storage lock not released after callback")
	}
	locker.Unlock()
}
