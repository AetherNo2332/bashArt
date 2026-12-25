package assembly

// The storage driver tuning is projected from the assets.policy document at
// build time. These tests pin the projection: the installed document wins, an
// absent row degrades to the capability's built-in defaults, and a nil policy
// never invents a non-zero ceiling.

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	assetsapi "bashart/backend/capability/assets/api"
	policysettingsapi "bashart/backend/capability/policysettings/api"
)

// tuningPolicySettings is the narrow read-only policysettings seam.
type tuningPolicySettings struct {
	setting policysettingsapi.Setting
	found   bool
}

func (s tuningPolicySettings) Get(context.Context, string) (policysettingsapi.Setting, bool, error) {
	return s.setting, s.found, nil
}

func (s tuningPolicySettings) Set(context.Context, string, string, json.RawMessage, int64) (policysettingsapi.Setting, error) {
	panic("tuning projection is read-only")
}

func TestResolveStorageTuning(t *testing.T) {
	raw := json.RawMessage(`{"transfer_timeout_seconds":30,"access_url_ttl_seconds":3600,` +
		`"provider_access_url_ttl_seconds":3600,"non_seekable_buffer_mb":32,"error_body_kb":8}`)
	got := resolveStorageTuning(tuningPolicySettings{
		setting: policysettingsapi.Setting{Key: assetsapi.KeyAssetsPolicy, Value: raw, Revision: 1},
		found:   true,
	})
	if got.TransferTimeout != 30*time.Second {
		t.Fatalf("TransferTimeout = %v, want 30s", got.TransferTimeout)
	}
	if got.MaxErrorBodyBytes != 8<<10 {
		t.Fatalf("MaxErrorBodyBytes = %d, want %d", got.MaxErrorBodyBytes, 8<<10)
	}
	if got.MaxBufferedUploadBytes != 32<<20 {
		t.Fatalf("MaxBufferedUploadBytes = %d, want %d", got.MaxBufferedUploadBytes, 32<<20)
	}
}

func TestResolveStorageTuningFallsBackToDefaults(t *testing.T) {
	// An absent row is the capability's default state, not a zero ceiling.
	got := resolveStorageTuning(tuningPolicySettings{})
	if got.TransferTimeout != time.Duration(assetsapi.DefaultTransferTimeoutSeconds)*time.Second {
		t.Fatalf("TransferTimeout = %v, want the default", got.TransferTimeout)
	}
	if got.MaxErrorBodyBytes != int64(assetsapi.DefaultErrorBodyKB)<<10 {
		t.Fatalf("MaxErrorBodyBytes = %d, want the default", got.MaxErrorBodyBytes)
	}
	if got.MaxBufferedUploadBytes != int64(assetsapi.DefaultNonSeekableBufferMB)<<20 {
		t.Fatalf("MaxBufferedUploadBytes = %d, want the default", got.MaxBufferedUploadBytes)
	}

	// A nil policy module keeps the infra defaults (zero tuning).
	if got := resolveStorageTuning(nil); got != (StorageTuning{}) {
		t.Fatalf("nil policy tuning = %+v, want the zero value", got)
	}
}
