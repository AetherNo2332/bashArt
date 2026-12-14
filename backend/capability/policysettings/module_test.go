package policysettings

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/api/contracttest"
)

// newModule builds a Module over a fresh in-memory double. Only the double's
// Deps bundle is named here: api/deps.go ports may not be referenced outside
// module.go (guard G3), which is exactly what keeps the capability off any
// in-process state.
func newModule(t *testing.T) (*Module, *contracttest.Memory) {
	t.Helper()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return module, memory
}

func TestNew_RejectsIncompleteWiring(t *testing.T) {
	deps := contracttest.NewMemory().Deps()
	deps.Values = nil
	if _, err := New(deps); err == nil {
		t.Fatal("missing Values port accepted")
	}

	deps = contracttest.NewMemory().Deps()
	deps.Now = nil
	if _, err := New(deps); err == nil {
		t.Fatal("missing clock accepted")
	}
}

func TestNew_AcceptsTheDegradedTopology(t *testing.T) {
	memory := contracttest.NewMemory()
	module, err := New(memory.Degraded())
	if err != nil {
		t.Fatalf("degraded topology rejected: %v", err)
	}
	if module.VersionBroadcastEnabled() {
		t.Fatal("VersionBroadcastEnabled must report the missing broadcast port")
	}
	full, err := New(memory.Deps())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if !full.VersionBroadcastEnabled() {
		t.Fatal("wired broadcast port reported as disabled")
	}
}

func TestSet_StoresAndPublishesExactlyOneVersionBump(t *testing.T) {
	module, memory := newModule(t)
	ctx := context.Background()

	if err := module.Set(ctx, "admin-1", api.KeyAutoRefundEnabled, json.RawMessage(`true`)); err != nil {
		t.Fatalf("set: %v", err)
	}
	if memory.Publishes() != 1 {
		t.Fatalf("publishes = %d, want 1", memory.Publishes())
	}
	if keys := memory.VersionKeys(); keys[0] != api.VersionKey {
		t.Fatalf("published key = %q, want %q", keys[0], api.VersionKey)
	}

	if err := module.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`false`)); err != nil {
		t.Fatalf("set: %v", err)
	}
	if memory.Publishes() != 2 {
		t.Fatalf("publishes = %d, want 2", memory.Publishes())
	}

	// A rejected write must not broadcast: there is nothing for another instance
	// to pick up.
	if err := module.Set(ctx, "admin-1", "no_such_switch", json.RawMessage(`true`)); !errors.Is(err, api.ErrUnknownKey) {
		t.Fatalf("err = %v", err)
	}
	if memory.Publishes() != 2 {
		t.Fatalf("rejected write broadcast: publishes = %d", memory.Publishes())
	}
}

func TestSet_RejectsUnknownKeyWithoutStoring(t *testing.T) {
	module, memory := newModule(t)
	err := module.Set(context.Background(), "admin-1", "feature_flags_direct", json.RawMessage(`true`))
	if !errors.Is(err, api.ErrUnknownKey) {
		t.Fatalf("err = %v, want ErrUnknownKey", err)
	}
	if memory.Len() != 0 {
		t.Fatalf("rejected write stored %d rows", memory.Len())
	}
}

func TestSet_RejectsInvalidJSONWithoutStoring(t *testing.T) {
	module, memory := newModule(t)
	for _, raw := range []string{``, `   `, `null`, `{`, `0012`, `{"a":}`} {
		err := module.Set(context.Background(), "admin-1", api.KeyEmailDomainWhitelist, json.RawMessage(raw))
		if !errors.Is(err, api.ErrInvalidValue) {
			t.Fatalf("value %q: err = %v, want ErrInvalidValue", raw, err)
		}
	}
	if memory.Len() != 0 {
		t.Fatalf("rejected writes stored %d rows", memory.Len())
	}
}

func TestSet_RejectsEmptyActor(t *testing.T) {
	module, memory := newModule(t)
	if err := module.Set(context.Background(), "  ", api.KeyAllowUserS3, json.RawMessage(`true`)); !errors.Is(err, api.ErrInvalidActor) {
		t.Fatalf("err = %v, want ErrInvalidActor", err)
	}
	if memory.Len() != 0 {
		t.Fatalf("unattributed write stored %d rows", memory.Len())
	}
}

func TestSet_UsesTheInjectedClock(t *testing.T) {
	memory := contracttest.NewMemory()
	fixed := time.Date(2026, 12, 14, 9, 30, 0, 0, time.UTC)
	memory.Now = func() time.Time { return fixed }
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := module.Set(context.Background(), "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`)); err != nil {
		t.Fatalf("set: %v", err)
	}
	setting, ok := memory.Row(api.KeyAllowUserS3)
	if !ok {
		t.Fatal("row not stored")
	}
	if !setting.CreatedAt.Equal(fixed) || !setting.UpdatedAt.Equal(fixed) {
		t.Fatalf("timestamps = %v / %v, want %v", setting.CreatedAt, setting.UpdatedAt, fixed)
	}
}

func TestSet_DegradedTopologyStoresWithoutBroadcasting(t *testing.T) {
	memory := contracttest.NewMemory()
	module, err := New(memory.Degraded())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := module.Set(context.Background(), "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`)); err != nil {
		t.Fatalf("set: %v", err)
	}
	if memory.Publishes() != 0 {
		t.Fatalf("nil Version port broadcast %d times", memory.Publishes())
	}
	if _, ok, err := module.Get(context.Background(), api.KeyAllowUserS3); err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestSet_StoreFailureIsClassified(t *testing.T) {
	module, memory := newModule(t)
	memory.FailSet = errors.New("connection reset")
	err := module.Set(context.Background(), "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`))
	if !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("err = %v, want ErrStoreUnavailable", err)
	}
	if memory.Publishes() != 0 {
		t.Fatalf("failed write broadcast: publishes = %d", memory.Publishes())
	}
}

func TestSet_BroadcastFailureIsClassifiedButRowSurvives(t *testing.T) {
	module, memory := newModule(t)
	memory.FailPublish = errors.New("kv down")
	err := module.Set(context.Background(), "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`))
	if !errors.Is(err, api.ErrVersionUnavailable) {
		t.Fatalf("err = %v, want ErrVersionUnavailable", err)
	}
	if memory.Len() != 1 {
		t.Fatalf("rows = %d: the write was committed before the broadcast failed", memory.Len())
	}
}

func TestValidate_IsAnAdditionalGate(t *testing.T) {
	memory := contracttest.NewMemory()
	memory.Validate = func(key string, raw json.RawMessage) error {
		if key == api.KeyEmailDomainWhitelist && !strings.HasPrefix(string(raw), "[") {
			return errors.New("domain whitelist must be a JSON array")
		}
		return nil
	}
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	ctx := context.Background()
	if err := module.Set(ctx, "admin-1", api.KeyEmailDomainWhitelist, json.RawMessage(`"a.example"`)); !errors.Is(err, api.ErrInvalidValue) {
		t.Fatalf("err = %v, want ErrInvalidValue", err)
	}
	if memory.Len() != 0 {
		t.Fatalf("rejected value stored %d rows", memory.Len())
	}
	if err := module.Set(ctx, "admin-1", api.KeyEmailDomainWhitelist, json.RawMessage(`["a.example"]`)); err != nil {
		t.Fatalf("set: %v", err)
	}
	// A validator never relaxes the built-in structural rule.
	if err := module.Set(ctx, "admin-1", api.KeyEmailDomainWhitelist, json.RawMessage(`[`)); !errors.Is(err, api.ErrInvalidValue) {
		t.Fatalf("broken JSON accepted through the validator: %v", err)
	}
}

func TestGetAndSnapshot_ReportAbsenceWithoutRevertingToZeroValues(t *testing.T) {
	module, _ := newModule(t)
	ctx := context.Background()

	setting, ok, err := module.Get(ctx, api.KeyAutoRefundEnabled)
	if err != nil || ok || setting.Key != "" || len(setting.Value) != 0 {
		t.Fatalf("absent row = %+v ok=%v err=%v", setting, ok, err)
	}

	snapshot, err := module.Snapshot(ctx, []string{api.KeyAutoRefundEnabled, api.KeyAllowUserS3})
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(snapshot.Values) != 0 {
		t.Fatalf("values = %v", snapshot.Values)
	}
}

func TestSnapshot_DeduplicatesKeys(t *testing.T) {
	module, memory := newModule(t)
	keys := make([]string, api.MaxSnapshotKeys+1)
	for i := range keys {
		keys[i] = api.KeyAutoRefundEnabled
	}
	if _, err := module.Snapshot(context.Background(), keys); err != nil {
		t.Fatalf("duplicate keys must collapse before the cap: %v", err)
	}
	if memory.Len() != 0 {
		t.Fatalf("snapshot wrote %d rows", memory.Len())
	}
}

func TestSnapshot_RejectsTooManyKeys(t *testing.T) {
	module, _ := newModule(t)
	keys := make([]string, api.MaxSnapshotKeys+1)
	for i := range keys {
		keys[i] = "limit_" + strings.Repeat("0", i+1)
	}
	if _, err := module.Snapshot(context.Background(), keys); !errors.Is(err, api.ErrInvalidKey) {
		t.Fatalf("err = %v, want ErrInvalidKey", err)
	}
}

func TestKeys_AreValidated(t *testing.T) {
	module, _ := newModule(t)
	ctx := context.Background()
	cases := []struct {
		name string
		key  string
		kind error
	}{
		{name: "empty read key", key: "", kind: api.ErrInvalidKey},
		{name: "blank read key", key: "   ", kind: api.ErrInvalidKey},
		{name: "embedded space", key: "auto refund", kind: api.ErrInvalidKey},
		{name: "too long", key: strings.Repeat("k", maxKeyLength+1), kind: api.ErrInvalidKey},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := module.Get(ctx, tc.key); !errors.Is(err, tc.kind) {
				t.Fatalf("Get err = %v, want %v", err, tc.kind)
			}
			if err := module.Set(ctx, "admin-1", tc.key, json.RawMessage(`true`)); !errors.Is(err, tc.kind) && !errors.Is(err, api.ErrUnknownKey) {
				t.Fatalf("Set err = %v, want %v or ErrUnknownKey", err, tc.kind)
			}
		})
	}
}

func TestFeature_FailsClosedOnMissingAndCorruptRows(t *testing.T) {
	module, memory := newModule(t)
	ctx := context.Background()

	if got, err := module.Feature(ctx, api.KeyAutoRefundEnabled); !errors.Is(err, api.ErrMissingKey) || got {
		t.Fatalf("unset switch = %v, %v: want ErrMissingKey, never false", got, err)
	}

	// A row written by something else (or a legacy tool) must not read as a zero.
	memory.Seed(api.KeyAutoRefundEnabled, json.RawMessage(`"yes"`))
	if got, err := module.Feature(ctx, api.KeyAutoRefundEnabled); !errors.Is(err, api.ErrInvalidValue) || got {
		t.Fatalf("corrupt switch = %v, %v: want ErrInvalidValue, never false", got, err)
	}

	memory.Seed(api.KeyAutoRefundEnabled, json.RawMessage(`true`))
	if got, err := module.Feature(ctx, api.KeyAutoRefundEnabled); err != nil || !got {
		t.Fatalf("switch = %v, %v", got, err)
	}

	memory.Seed(api.KeyAutoRefundEnabled, json.RawMessage(`false`))
	if got, err := module.Feature(ctx, api.KeyAutoRefundEnabled); err != nil || got {
		t.Fatalf("switch = %v, %v", got, err)
	}
}

func TestFeature_ReadsTheTableEveryCall(t *testing.T) {
	module, memory := newModule(t)
	ctx := context.Background()

	if _, err := module.Feature(ctx, api.KeyAllowUserS3); !errors.Is(err, api.ErrMissingKey) {
		t.Fatalf("err = %v", err)
	}
	// A write that this Module never performed must be visible on the next call:
	// the Module holds no snapshot, so there is nothing to invalidate.
	memory.Seed(api.KeyAllowUserS3, json.RawMessage(`true`))
	if got, err := module.Feature(ctx, api.KeyAllowUserS3); err != nil || !got {
		t.Fatalf("switch = %v, %v", got, err)
	}
}

func TestList_ReadsTheDomainWhitelist(t *testing.T) {
	module, _ := newModule(t)
	ctx := context.Background()

	if _, err := module.List(ctx, api.KeyEmailDomainWhitelist); !errors.Is(err, api.ErrMissingKey) {
		t.Fatalf("err = %v, want ErrMissingKey", err)
	}
	if err := module.Set(ctx, "admin-1", api.KeyEmailDomainWhitelist, json.RawMessage(`["a.example","b.example"]`)); err != nil {
		t.Fatalf("set: %v", err)
	}
	domains, err := module.List(ctx, api.KeyEmailDomainWhitelist)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(domains) != 2 || domains[0] != "a.example" || domains[1] != "b.example" {
		t.Fatalf("domains = %v", domains)
	}
}

func TestLimit_ReadsAnIntegerLimit(t *testing.T) {
	module, memory := newModule(t)
	ctx := context.Background()

	if _, err := module.Limit(ctx, "upload_limit"); !errors.Is(err, api.ErrMissingKey) {
		t.Fatalf("err = %v, want ErrMissingKey", err)
	}
	memory.Seed("upload_limit", json.RawMessage(`1024`))
	limit, err := module.Limit(ctx, "upload_limit")
	if err != nil || limit != 1024 {
		t.Fatalf("limit = %d, %v", limit, err)
	}
	memory.Seed("upload_limit", json.RawMessage(`"1024"`))
	if _, err := module.Limit(ctx, "upload_limit"); !errors.Is(err, api.ErrInvalidValue) {
		t.Fatalf("err = %v, want ErrInvalidValue", err)
	}
}

// TestTwoModulesShareOnlyThePort is the no-in-process-state proof: B is built
// before A writes, and B still reads A's write immediately.
func TestTwoModulesShareOnlyThePort(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	instanceA, err := New(memory.Deps())
	if err != nil {
		t.Fatalf("new A: %v", err)
	}
	instanceB, err := New(memory.Deps())
	if err != nil {
		t.Fatalf("new B: %v", err)
	}

	if err := instanceA.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`)); err != nil {
		t.Fatalf("A set: %v", err)
	}

	setting, ok, err := instanceB.Get(ctx, api.KeyAllowUserS3)
	if err != nil || !ok {
		t.Fatalf("B get: ok=%v err=%v", ok, err)
	}
	if string(setting.Value) != `true` || setting.UpdatedBy != "admin-1" {
		t.Fatalf("B row = %+v", setting)
	}

	snapshot, err := instanceB.Snapshot(ctx, []string{api.KeyAllowUserS3})
	if err != nil {
		t.Fatalf("B snapshot: %v", err)
	}
	if string(snapshot.Values[api.KeyAllowUserS3]) != `true` {
		t.Fatalf("B snapshot = %v", snapshot.Values)
	}

	enabled, err := instanceB.Feature(ctx, api.KeyAllowUserS3)
	if err != nil || !enabled {
		t.Fatalf("B feature = %v, %v", enabled, err)
	}
}

func TestSetAndGet_AreSafeForConcurrentCallers(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	instanceA, err := New(memory.Deps())
	if err != nil {
		t.Fatalf("new A: %v", err)
	}
	instanceB, err := New(memory.Deps())
	if err != nil {
		t.Fatalf("new B: %v", err)
	}

	const (
		workers    = 8
		iterations = 50
	)
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				if err := instanceA.Set(ctx, "admin-1", api.KeyAutoRefundEnabled, json.RawMessage(`true`)); err != nil {
					t.Errorf("worker %d set: %v", worker, err)
					return
				}
				if _, ok, err := instanceB.Get(ctx, api.KeyAutoRefundEnabled); err != nil {
					t.Errorf("worker %d get: %v", worker, err)
					return
				} else if !ok {
					t.Errorf("worker %d: write not visible", worker)
					return
				}
				if _, err := instanceB.Feature(ctx, api.KeyAllowUserS3); err != nil && !errors.Is(err, api.ErrMissingKey) {
					t.Errorf("worker %d feature: %v", worker, err)
					return
				}
				if _, err := instanceA.Snapshot(ctx, []string{api.KeyAutoRefundEnabled, api.KeyAllowUserS3}); err != nil {
					t.Errorf("worker %d snapshot: %v", worker, err)
					return
				}
			}
		}(w)
	}
	wg.Wait()

	if got := memory.Publishes(); got != workers*iterations {
		t.Fatalf("publishes = %d, want %d", got, workers*iterations)
	}
}

// TestIsKnownKey_CatalogueAndStorageShapes pins the write catalogue against the
// keys assembly/slice1.go actually uses. The storage shapes were missing in the
// first round: the three-level object-storage fallback writes storage.system and
// storage.setting.<id> through the very same Set, so refusing them made its
// reads permanently empty.
func TestIsKnownKey_CatalogueAndStorageShapes(t *testing.T) {
	atCap := storageSettingPrefix + strings.Repeat("a", maxStorageSettingIDLength)
	cases := []struct {
		name string
		key  string
		want bool
	}{
		// Legal exact keys: the four product switches plus storage.system.
		{name: "product auto refund", key: api.KeyAutoRefundEnabled, want: true},
		{name: "product email domain whitelist", key: api.KeyEmailDomainWhitelist, want: true},
		{name: "product allow user s3", key: api.KeyAllowUserS3, want: true},
		{name: "product sms email registration", key: api.KeySMSEmailRegistration, want: true},
		{name: "storage system", key: storageSystemKey, want: true},

		// Legal prefix keys: one id drawn from [a-z0-9_-].
		{name: "storage setting plain id", key: storageSettingPrefix + "avatar", want: true},
		{name: "storage setting digit id", key: storageSettingPrefix + "9", want: true},
		{name: "storage setting hyphen and underscore", key: storageSettingPrefix + "s3-bucket_01", want: true},
		{name: "storage setting id at the cap", key: atCap, want: true},

		// Refused: the id after the prefix is empty, malformed or unbounded.
		{name: "storage setting empty id", key: storageSettingPrefix, want: false},
		{name: "storage setting id one over the cap", key: storageSettingPrefix + strings.Repeat("a", maxStorageSettingIDLength+1), want: false},
		{name: "storage setting uppercase id", key: storageSettingPrefix + "Avatar", want: false},
		{name: "storage setting dot dot id", key: storageSettingPrefix + "a..b", want: false},
		{name: "storage setting dotted suffix", key: storageSettingPrefix + "a.b", want: false},
		{name: "storage setting space in id", key: storageSettingPrefix + "a b", want: false},
		{name: "storage setting slash in id", key: storageSettingPrefix + "a/b", want: false},
		{name: "storage setting colon in id", key: storageSettingPrefix + "a:b", want: false},

		// Refused: near misses of the exact keys.
		{name: "storage system with suffix", key: storageSystemKey + ".prod", want: false},
		{name: "storage settings plural", key: "storage.settings", want: false},
		{name: "uppercase exact key", key: "Storage.System", want: false},
		{name: "unregistered product switch", key: "feature_flags_direct", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isKnownKey(tc.key); got != tc.want {
				t.Fatalf("isKnownKey(%q) = %v, want %v", tc.key, got, tc.want)
			}
		})
	}
}

// TestSet_AcceptsStorageKeysAndRejectsMalformedOnesWithoutStoring proves the
// catalogue through the public write: an accepted storage key lands a row and one
// version bump, a refused one touches neither.
func TestSet_AcceptsStorageKeysAndRejectsMalformedOnesWithoutStoring(t *testing.T) {
	module, memory := newModule(t)
	ctx := context.Background()
	value := json.RawMessage(`{"bucket":"bashart","endpoint":"https://objects.example"}`)

	accepted := []string{
		storageSystemKey,
		storageSettingPrefix + "avatar",
		storageSettingPrefix + "avatar-prod",
		storageSettingPrefix + "s3_bucket_01",
		storageSettingPrefix + "9",
		storageSettingPrefix + strings.Repeat("x", maxStorageSettingIDLength),
	}
	for i, key := range accepted {
		if err := module.Set(ctx, "ops-1", key, value); err != nil {
			t.Fatalf("Set(%q) = %v, want it accepted", key, err)
		}
		setting, ok := memory.Row(key)
		if !ok {
			t.Fatalf("Set(%q) accepted but stored no row", key)
		}
		if string(setting.Value) != string(value) || setting.UpdatedBy != "ops-1" {
			t.Fatalf("row %q = %+v", key, setting)
		}
		if got := memory.Publishes(); got != i+1 {
			t.Fatalf("publishes after Set(%q) = %d, want %d", key, got, i+1)
		}
	}

	rejected := []struct {
		name string
		key  string
		kind error
	}{
		// The catalogue refuses these: the read-key shape is legal, the key is not.
		{name: "empty id", key: storageSettingPrefix, kind: api.ErrUnknownKey},
		{name: "uppercase id", key: storageSettingPrefix + "Avatar", kind: api.ErrUnknownKey},
		{name: "dot dot id", key: storageSettingPrefix + "a..b", kind: api.ErrUnknownKey},
		{name: "id one over the cap", key: storageSettingPrefix + strings.Repeat("a", maxStorageSettingIDLength+1), kind: api.ErrUnknownKey},
		{name: "suffixed storage.system", key: storageSystemKey + ".prod", kind: api.ErrUnknownKey},
		{name: "unregistered switch", key: "feature_flags_direct", kind: api.ErrUnknownKey},
		// The read-key shape refuses these before the catalogue is consulted.
		{name: "space in id", key: storageSettingPrefix + "a b", kind: api.ErrInvalidKey},
		{name: "slash in id", key: storageSettingPrefix + "a/b", kind: api.ErrInvalidKey},
	}
	rows, publishes := memory.Len(), memory.Publishes()
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			err := module.Set(ctx, "ops-1", tc.key, value)
			if !errors.Is(err, tc.kind) {
				t.Fatalf("Set(%q) = %v, want %v", tc.key, err, tc.kind)
			}
			if memory.Len() != rows || memory.Publishes() != publishes {
				t.Fatalf("rejected write changed the table: rows=%d publishes=%d", memory.Len(), memory.Publishes())
			}
		})
	}
}

// TestGetAndSnapshot_ReadTheStorageKeysAssemblyLooksUp mirrors the two lookups of
// assembly/slice1.go: lookupFromPolicy builds "storage.setting."+id and
// systemLookup asks for the exact key "storage.system". A key Set accepts must be
// readable on the same path, otherwise the fallback silently reads nothing.
func TestGetAndSnapshot_ReadTheStorageKeysAssemblyLooksUp(t *testing.T) {
	module, _ := newModule(t)
	ctx := context.Background()
	system := json.RawMessage(`{"bucket":"sys","endpoint":"https://objects.example","cdn_base_url":"https://cdn.example"}`)
	profile := json.RawMessage(`{"bucket":"avatar","endpoint":"","cdn_base_url":""}`)
	if err := module.Set(ctx, "ops-1", storageSystemKey, system); err != nil {
		t.Fatalf("set system bucket: %v", err)
	}
	if err := module.Set(ctx, "ops-1", storageSettingPrefix+"avatar", profile); err != nil {
		t.Fatalf("set profile bucket: %v", err)
	}

	setting, ok, err := module.Get(ctx, storageSystemKey)
	if err != nil || !ok {
		t.Fatalf("Get(%q): ok=%v err=%v", storageSystemKey, ok, err)
	}
	if string(setting.Value) != string(system) || setting.UpdatedBy != "ops-1" {
		t.Fatalf("system row = %+v", setting)
	}
	setting, ok, err = module.Get(ctx, storageSettingPrefix+"avatar")
	if err != nil || !ok {
		t.Fatalf("Get(profile): ok=%v err=%v", ok, err)
	}
	if string(setting.Value) != string(profile) {
		t.Fatalf("profile row = %+v", setting)
	}

	snapshot, err := module.Snapshot(ctx, []string{storageSystemKey, storageSettingPrefix + "avatar", storageSettingPrefix + "missing"})
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(snapshot.Values) != 2 {
		t.Fatalf("values = %v, want the two configured storage keys", snapshot.Values)
	}
	if _, ok := snapshot.Values[storageSettingPrefix+"missing"]; ok {
		t.Fatalf("absent profile present in snapshot: %v", snapshot.Values)
	}
}
