package policysettings

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/api/contracttest"
	policypolicy "bashart/backend/capability/policysettings/policy"
)

// newModule builds a Module over a fresh in-memory double. Only the double's
// Deps bundle is named here: api/deps.go ports may not be referenced outside
// module.go (guard G3), which is exactly what keeps the capability off any
// in-process state.
func newModule(t *testing.T) (*Module, *contracttest.Memory) {
	t.Helper()
	return newModuleWithKeys(t, nil)
}

// newModuleWithKeys builds a Module over a fresh in-memory double with the
// supplied extra KeySpecs registered through Deps.Keys (the composition-root
// injection path the production catalogue uses for non-builtin switches).
func newModuleWithKeys(t *testing.T, keys []api.KeySpec) (*Module, *contracttest.Memory) {
	t.Helper()
	memory := contracttest.NewMemory()
	deps := memory.Deps()
	deps.Keys = keys
	module, err := New(deps)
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

	deps = contracttest.NewMemory().Deps()
	deps.Audit = nil
	if _, err := New(deps); err == nil {
		t.Fatal("missing audit recorder accepted: a settings write must never be silently unaudited")
	}
}

func TestNew_BuiltinCatalogueIsTheDocumentedSevenEntries(t *testing.T) {
	module, _ := newModule(t)
	exact := []string{
		api.KeyAutoRefundEnabled, api.KeyEmailDomainWhitelist, api.KeyAllowUserS3,
		api.KeySMSEmailRegistration, api.KeyWorkbenchEnabled, storageSystemKey,
	}
	for _, key := range exact {
		if _, ok := module.catalog.exact[key]; !ok {
			t.Fatalf("built-in exact key %q missing from the catalogue", key)
		}
	}
	for _, key := range []string{"storage.setting.avatar", "storage.setting.9", "storage.setting.s3-bucket_01"} {
		if _, ok := module.catalog.lookup(key); !ok {
			t.Fatalf("storage profile key %q missing from the catalogue", key)
		}
	}
	for _, key := range []string{"storage.setting.", "storage.setting.Avatar", "storage.setting.a..b", "storage.setting.a/b"} {
		if _, ok := module.catalog.lookup(key); ok {
			t.Fatalf("malformed storage key %q accepted by the catalogue", key)
		}
	}
	if len(module.catalog.prefixes) != 1 || module.catalog.prefixes[0].spec.Key != storageSettingPrefix {
		t.Fatalf("prefix families = %+v, want only the built-in storage profile family", module.catalog.prefixes)
	}
}

func TestSet_RejectsWrongType(t *testing.T) {
	module, memory := newModule(t)
	ctx := context.Background()
	cases := []struct {
		name string
		key  string
		raw  string
	}{
		{"bool gets string", api.KeyAutoRefundEnabled, `"yes"`},
		{"bool gets number", api.KeyAllowUserS3, `1`},
		{"bool gets array", api.KeySMSEmailRegistration, `[]`},
		{"bool gets object", api.KeyWorkbenchEnabled, `{}`},
		{"strings gets bare string", api.KeyEmailDomainWhitelist, `"a.example"`},
		{"strings gets number array", api.KeyEmailDomainWhitelist, `[1,2]`},
		{"strings gets blank element", api.KeyEmailDomainWhitelist, `["a.example", "   "]`},
		{"strings gets null element", api.KeyEmailDomainWhitelist, `["a.example", null]`},
		{"storage gets empty object", storageSystemKey, `{}`},
		{"storage gets blank bucket", storageSystemKey, `{"bucket":"  "}`},
		{"storage gets wrong field type", storageSystemKey, `{"bucket":1}`},
		{"storage gets unknown field", storageSystemKey, `{"bucket":"b","surprise":true}`},
		{"storage gets array", storageSystemKey, `[]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := module.Set(ctx, "admin-1", tc.key, json.RawMessage(tc.raw), 0)
			if !errors.Is(err, api.ErrInvalidValue) {
				t.Fatalf("Set(%q, %s) err = %v, want ErrInvalidValue", tc.key, tc.raw, err)
			}
		})
	}
	if memory.Len() != 0 {
		t.Fatalf("rejected writes stored %d rows", memory.Len())
	}
	if got := len(memory.Audit.Entries()); got != 0 {
		t.Fatalf("rejected writes appended %d audit rows", got)
	}
}

func TestSet_RejectsUnknownKeyWithoutStoring(t *testing.T) {
	module, memory := newModule(t)
	_, err := module.Set(context.Background(), "admin-1", "feature_flags_direct", json.RawMessage(`true`), 0)
	if !errors.Is(err, api.ErrUnknownKey) {
		t.Fatalf("err = %v, want ErrUnknownKey", err)
	}
	if memory.Len() != 0 || len(memory.Audit.Entries()) != 0 {
		t.Fatalf("rejected write stored a row or an audit entry")
	}
}

func TestSet_RejectsInvalidJSONWithoutStoring(t *testing.T) {
	module, memory := newModule(t)
	for _, raw := range []string{``, `   `, `null`, `{`, `0012`, `{"a":}`} {
		if _, err := module.Set(context.Background(), "admin-1", api.KeyEmailDomainWhitelist, json.RawMessage(raw), 0); !errors.Is(err, api.ErrInvalidValue) {
			t.Fatalf("value %q: err = %v, want ErrInvalidValue", raw, err)
		}
	}
	if memory.Len() != 0 {
		t.Fatalf("rejected writes stored %d rows", memory.Len())
	}
}

func TestSet_RejectsEmptyActor(t *testing.T) {
	module, memory := newModule(t)
	if _, err := module.Set(context.Background(), "  ", api.KeyAllowUserS3, json.RawMessage(`true`), 0); !errors.Is(err, api.ErrInvalidActor) {
		t.Fatalf("err = %v, want ErrInvalidActor", err)
	}
	if memory.Len() != 0 {
		t.Fatalf("unattributed write stored %d rows", memory.Len())
	}
}

func TestSet_RejectsNegativeExpectedRevision(t *testing.T) {
	module, memory := newModule(t)
	if _, err := module.Set(context.Background(), "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`), -1); !errors.Is(err, api.ErrInvalidValue) {
		t.Fatalf("err = %v, want ErrInvalidValue", err)
	}
	if memory.Len() != 0 {
		t.Fatalf("negative revision stored %d rows", memory.Len())
	}
}

func TestSet_RevisionIncrements(t *testing.T) {
	module, _ := newModule(t)
	ctx := context.Background()
	first, err := module.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`), 0)
	if err != nil || first.Revision != 1 {
		t.Fatalf("create: setting=%+v err=%v", first, err)
	}
	second, err := module.Set(ctx, "admin-2", api.KeyAllowUserS3, json.RawMessage(`false`), 1)
	if err != nil || second.Revision != 2 {
		t.Fatalf("update: setting=%+v err=%v", second, err)
	}
	if _, err := module.Set(ctx, "admin-3", api.KeyAllowUserS3, json.RawMessage(`true`), 1); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale update: err = %v, want ErrRevisionConflict", err)
	}
	got, ok, err := module.Get(ctx, api.KeyAllowUserS3)
	if err != nil || !ok || got.Revision != 2 || string(got.Value) != `false` {
		t.Fatalf("stored row = %+v ok=%v err=%v", got, ok, err)
	}
	if entries := memoryEntriesOf(module); entries != 2 {
		t.Fatalf("audit entries = %d, want 2 accepted writes", entries)
	}
}

// memoryEntriesOf reaches the audit recorder only through Module internals (the
// test package is policysettings); it exists so revision tests can assert the
// audit count without naming the recorder in the test's own state.
func memoryEntriesOf(m *Module) int {
	return len(m.deps.Audit.(*contracttest.AuditStub).Entries())
}

func TestGet_ReturnsRevision(t *testing.T) {
	module, _ := newModule(t)
	ctx := context.Background()
	if _, err := module.Set(ctx, "admin-1", api.KeySMSEmailRegistration, json.RawMessage(`true`), 0); err != nil {
		t.Fatalf("set: %v", err)
	}
	if _, err := module.Set(ctx, "admin-1", api.KeySMSEmailRegistration, json.RawMessage(`false`), 1); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, ok, err := module.Get(ctx, api.KeySMSEmailRegistration)
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if got.Revision != 2 || string(got.Value) != `false` {
		t.Fatalf("row = %+v, want revision 2 and value false", got)
	}
}

func TestSet_RequestIDFromInjectedNewID(t *testing.T) {
	memory := contracttest.NewMemory()
	deps := memory.Deps()
	deps.NewID = func() (string, error) { return "req-policy-1", nil }
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := module.Set(context.Background(), "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`), 0); err != nil {
		t.Fatalf("set: %v", err)
	}
	entries := memory.Audit.Entries()
	if len(entries) != 1 || entries[0].RequestID != "req-policy-1" || entries[0].TraceID != "req-policy-1" {
		t.Fatalf("audit correlation ids = %+v, want injected request id on both", entries)
	}
}

func TestSet_CreateRequiresAbsentRow(t *testing.T) {
	module, memory := newModule(t)
	ctx := context.Background()
	if _, err := module.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`), 0); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := module.Set(ctx, "admin-2", api.KeyAllowUserS3, json.RawMessage(`false`), 0); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("create on existing row: err = %v, want ErrRevisionConflict", err)
	}
	got, _ := memory.Row(api.KeyAllowUserS3)
	if string(got.Value) != `true` || got.UpdatedBy != "admin-1" || got.Revision != 1 {
		t.Fatalf("conflicting create changed the row: %+v", got)
	}
	if len(memory.Audit.Entries()) != 1 {
		t.Fatalf("audit entries = %d, want 1", len(memory.Audit.Entries()))
	}
}

func TestSet_StaleRevisionConflicts(t *testing.T) {
	module, memory := newModule(t)
	ctx := context.Background()
	if _, err := module.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`), 0); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := module.Set(ctx, "admin-2", api.KeyAllowUserS3, json.RawMessage(`false`), 1); err != nil {
		t.Fatalf("update: %v", err)
	}
	for _, stale := range []int64{1, 5} {
		if _, err := module.Set(ctx, "admin-3", api.KeyAllowUserS3, json.RawMessage(`true`), stale); !errors.Is(err, api.ErrRevisionConflict) {
			t.Fatalf("stale %d: err = %v, want ErrRevisionConflict", stale, err)
		}
	}
	if _, err := module.Set(ctx, "admin-3", api.KeyAutoRefundEnabled, json.RawMessage(`true`), 1); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("positive revision on absent row: err = %v, want ErrRevisionConflict", err)
	}
	got, _ := memory.Row(api.KeyAllowUserS3)
	if string(got.Value) != `false` || got.UpdatedBy != "admin-2" || got.Revision != 2 {
		t.Fatalf("stale write changed the row: %+v", got)
	}
	if len(memory.Audit.Entries()) != 2 {
		t.Fatalf("audit entries = %d, want 2 (only accepted writes)", len(memory.Audit.Entries()))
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
	if _, err := module.Set(context.Background(), "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`), 0); err != nil {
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

func TestSet_StoreFailureIsClassified(t *testing.T) {
	module, memory := newModule(t)
	memory.FailSet = errors.New("connection reset")
	_, err := module.Set(context.Background(), "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`), 0)
	if !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("err = %v, want ErrStoreUnavailable", err)
	}
	if memory.Len() != 0 {
		t.Fatalf("failed write stored %d rows", memory.Len())
	}
}

func TestSet_AuditFailureIsClassifiedAndRollsBack(t *testing.T) {
	module, memory := newModule(t)
	memory.Audit.FailNext = errors.New("audit down")
	if _, err := module.Set(context.Background(), "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`), 0); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("err = %v, want ErrStoreUnavailable", err)
	}
	if memory.Len() != 0 {
		t.Fatalf("audit failure left %d value rows behind", memory.Len())
	}
}

func TestSettings_CustomKeyDefinitionAccepted(t *testing.T) {
	memory := contracttest.NewMemory()
	deps := memory.Deps()
	deps.Keys = []api.KeySpec{
		{
			Key: "upload_limit", Kind: "int", Default: json.RawMessage(`1024`),
			Validate: func(raw json.RawMessage) error {
				var n int64
				if err := json.Unmarshal(raw, &n); err != nil {
					return err
				}
				if n <= 0 || n > 100000 {
					return errors.New("upload_limit must be in (0, 100000]")
				}
				return nil
			},
		},
		{Key: "workbench.concurrency", Kind: "int"},
	}
	module, err := New(deps)
	if err != nil {
		t.Fatalf("custom key definitions rejected: %v", err)
	}
	ctx := context.Background()

	// The custom validator runs on top of the built-in int rule.
	if _, err := module.Set(ctx, "admin-1", "upload_limit", json.RawMessage(`"1024"`), 0); !errors.Is(err, api.ErrInvalidValue) {
		t.Fatalf("custom int key accepted a string: %v", err)
	}
	if _, err := module.Set(ctx, "admin-1", "upload_limit", json.RawMessage(`0`), 0); !errors.Is(err, api.ErrInvalidValue) {
		t.Fatalf("custom validator accepted 0: %v", err)
	}
	if _, err := module.Set(ctx, "admin-1", "upload_limit", json.RawMessage(`64`), 0); err != nil {
		t.Fatalf("valid custom key rejected: %v", err)
	}
	limit, err := module.Limit(ctx, "upload_limit")
	if err != nil || limit != 64 {
		t.Fatalf("Limit = %d, %v", limit, err)
	}

	// SeedDefaults honours a custom default and leaves a custom key without one
	// absent.
	inserted, err := module.SeedDefaults(ctx)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if inserted != 8 {
		t.Fatalf("seeded %d rows, want the eight built-in defaults (upload_limit already exists)", inserted)
	}
	if _, ok, _ := module.Get(ctx, "workbench.concurrency"); ok {
		t.Fatal("custom key without a default was seeded")
	}
}

// TestSettings_S2CustomKeyDefinitionsAccepted: the two S2 workbench switch
// constants are not part of the built-in seven-entry catalogue; assembly
// supplies their definitions through Deps.Keys, where the built-in kind
// validators accept the documented values and refuse the rest.
func TestSettings_S2CustomKeyDefinitionsAccepted(t *testing.T) {
	ctx := context.Background()
	wantKeys := []struct {
		constant string
		value    string
	}{
		{api.KeyWorkbenchImageEnabled, "workbench.image.enabled"},
		{api.KeyWorkbenchVideoEnabled, "workbench.video.enabled"},
	}

	// The constants are the agreed names, and none of them is a built-in key:
	// the documented seven-entry catalogue and its W4 test stay untouched.
	builtin, _ := newModule(t)
	for _, tc := range wantKeys {
		if tc.constant != tc.value {
			t.Fatalf("key constant = %q, want %q", tc.constant, tc.value)
		}
		if _, err := builtin.Set(ctx, "admin-1", tc.constant, json.RawMessage(`1`), 0); !errors.Is(err, api.ErrUnknownKey) {
			t.Fatalf("S2 key %q is in the built-in catalogue: %v", tc.constant, err)
		}
	}

	memory := contracttest.NewMemory()
	deps := memory.Deps()
	deps.Keys = externallyInjectedKeySpecs()
	module, err := New(deps)
	if err != nil {
		t.Fatalf("custom S2 key definitions rejected: %v", err)
	}
	for _, tc := range wantKeys {
		if _, ok := module.catalog.exact[tc.constant]; !ok {
			t.Fatalf("custom S2 key %q missing from the merged catalogue", tc.constant)
		}
	}

	// Seeding fills the two switches (false).
	inserted, err := module.SeedDefaults(ctx)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if inserted != 10 {
		t.Fatalf("seeded %d rows, want the eight built-in defaults plus two S2 defaults", inserted)
	}
	for _, key := range []string{api.KeyWorkbenchImageEnabled, api.KeyWorkbenchVideoEnabled} {
		enabled, err := module.Feature(ctx, key)
		if err != nil || enabled {
			t.Fatalf("%s seeded = %v, %v; want false", key, enabled, err)
		}
	}

	// The public Set and typed readers accept the documented values.
	image, ok, err := module.Get(ctx, api.KeyWorkbenchImageEnabled)
	if err != nil || !ok {
		t.Fatalf("read image switch: ok=%v err=%v", ok, err)
	}
	if _, err := module.Set(ctx, "admin-1", api.KeyWorkbenchImageEnabled, json.RawMessage(`true`), image.Revision); err != nil {
		t.Fatalf("enable image generation: %v", err)
	}
	if enabled, err := module.Feature(ctx, api.KeyWorkbenchImageEnabled); err != nil || !enabled {
		t.Fatalf("image switch = %v, %v; want true", enabled, err)
	}
	video, ok, err := module.Get(ctx, api.KeyWorkbenchVideoEnabled)
	if err != nil || !ok {
		t.Fatalf("read video switch: ok=%v err=%v", ok, err)
	}
	if _, err := module.Set(ctx, "admin-1", api.KeyWorkbenchVideoEnabled, json.RawMessage(`true`), video.Revision); err != nil {
		t.Fatalf("enable video generation: %v", err)
	}
	if enabled, err := module.Feature(ctx, api.KeyWorkbenchVideoEnabled); err != nil || !enabled {
		t.Fatalf("video switch = %v, %v; want true", enabled, err)
	}
	// The built-in kind validator rejects invalid values before the revision
	// check, and nothing is stored.
	invalid := []struct {
		name  string
		key   string
		value json.RawMessage
	}{
		{"image wrong type", api.KeyWorkbenchImageEnabled, json.RawMessage(`"true"`)},
		{"video wrong type", api.KeyWorkbenchVideoEnabled, json.RawMessage(`1`)},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := module.Set(ctx, "admin-1", tc.key, tc.value, 0); !errors.Is(err, api.ErrInvalidValue) {
				t.Fatalf("want ErrInvalidValue, got %v", err)
			}
		})
	}
	if enabled, err := module.Feature(ctx, api.KeyWorkbenchImageEnabled); err != nil || !enabled {
		t.Fatalf("image switch changed by an invalid set: %v, %v", enabled, err)
	}
	if enabled, err := module.Feature(ctx, api.KeyWorkbenchVideoEnabled); err != nil || !enabled {
		t.Fatalf("video switch changed by an invalid set: %v, %v", enabled, err)
	}
}

func TestNew_RejectsInvalidCustomKeyDefinitions(t *testing.T) {
	cases := []struct {
		name string
		keys []api.KeySpec
	}{
		{"empty key", []api.KeySpec{{Key: "", Kind: "bool"}}},
		{"unknown kind", []api.KeySpec{{Key: "custom_flag", Kind: "whatever"}}},
		{"missing kind", []api.KeySpec{{Key: "custom_flag"}}},
		{"overrides builtin", []api.KeySpec{{Key: api.KeyAllowUserS3, Kind: "bool"}}},
		{"inside storage prefix", []api.KeySpec{{Key: "storage.setting.avatar", Kind: "storage"}}},
		{"exact key with trailing dot", []api.KeySpec{{Key: "custom.", Kind: "bool"}}},
		{"custom prefix", []api.KeySpec{{Key: "workbench.", Prefix: true, Kind: "bool"}}},
		{"duplicate custom", []api.KeySpec{{Key: "custom_flag", Kind: "bool"}, {Key: "custom_flag", Kind: "bool"}}},
		{"default fails type", []api.KeySpec{{Key: "custom_flag", Kind: "bool", Default: json.RawMessage(`"yes"`)}}},
		{"default fails custom validator", []api.KeySpec{{Key: "custom_limit", Kind: "int", Default: json.RawMessage(`0`), Validate: func(json.RawMessage) error { return errors.New("must be positive") }}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deps := contracttest.NewMemory().Deps()
			deps.Keys = tc.keys
			if _, err := New(deps); err == nil {
				t.Fatalf("invalid custom definition accepted: %+v", tc.keys)
			}
		})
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
			if _, err := module.Set(ctx, "admin-1", tc.key, json.RawMessage(`true`), 0); !errors.Is(err, tc.kind) && !errors.Is(err, api.ErrUnknownKey) {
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
	memory.Plant(api.KeyAutoRefundEnabled, json.RawMessage(`"yes"`))
	if got, err := module.Feature(ctx, api.KeyAutoRefundEnabled); !errors.Is(err, api.ErrInvalidValue) || got {
		t.Fatalf("corrupt switch = %v, %v: want ErrInvalidValue, never false", got, err)
	}

	memory.Plant(api.KeyAutoRefundEnabled, json.RawMessage(`true`))
	if got, err := module.Feature(ctx, api.KeyAutoRefundEnabled); err != nil || !got {
		t.Fatalf("switch = %v, %v", got, err)
	}

	memory.Plant(api.KeyAutoRefundEnabled, json.RawMessage(`false`))
	if got, err := module.Feature(ctx, api.KeyAutoRefundEnabled); err != nil || got {
		t.Fatalf("switch = %v, %v", got, err)
	}
}

func TestFeatureAvailability_FailsClosedOnMissingAndCorruptRows(t *testing.T) {
	module, memory := newModule(t)
	ctx := context.Background()

	if _, err := module.FeatureAvailability(ctx); !errors.Is(err, api.ErrMissingKey) {
		t.Fatalf("unset: err = %v, want ErrMissingKey", err)
	}

	memory.Plant(api.KeyFeatureAvailability, json.RawMessage(`"yes"`))
	if _, err := module.FeatureAvailability(ctx); !errors.Is(err, api.ErrInvalidValue) {
		t.Fatalf("corrupt: err = %v, want ErrInvalidValue", err)
	}

	memory.Plant(api.KeyFeatureAvailability, json.RawMessage(`{"welcomeEnabled":true}`))
	feat, err := module.FeatureAvailability(ctx)
	if err != nil || !feat.WelcomeEnabled {
		t.Fatalf("feature = %+v, err=%v", feat, err)
	}
}

func TestWelcomeEnabled_ReadsFeatureAvailabilityAsSingleSource(t *testing.T) {
	module, memory := newModule(t)
	ctx := context.Background()

	// No feature row: fail closed to disabled, never true.
	if enabled, err := module.WelcomeEnabled(ctx); err != nil || enabled {
		t.Fatalf("unset welcome = %v, %v; want false, nil", enabled, err)
	}

	// Corrupt feature row: fail closed to disabled.
	memory.Plant(api.KeyFeatureAvailability, json.RawMessage(`"yes"`))
	if enabled, err := module.WelcomeEnabled(ctx); err != nil || enabled {
		t.Fatalf("corrupt welcome = %v, %v; want false, nil", enabled, err)
	}

	// The single source is feature_availability.welcomeEnabled: true surfaces.
	memory.Plant(api.KeyFeatureAvailability, json.RawMessage(`{"welcomeEnabled":true}`))
	if enabled, err := module.WelcomeEnabled(ctx); err != nil || !enabled {
		t.Fatalf("enabled welcome = %v, %v; want true, nil", enabled, err)
	}

	// Explicit false stays disabled.
	memory.Plant(api.KeyFeatureAvailability, json.RawMessage(`{"welcomeEnabled":false}`))
	if enabled, err := module.WelcomeEnabled(ctx); err != nil || enabled {
		t.Fatalf("disabled welcome = %v, %v; want false, nil", enabled, err)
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
	memory.Plant(api.KeyAllowUserS3, json.RawMessage(`true`))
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
	if _, err := module.Set(ctx, "admin-1", api.KeyEmailDomainWhitelist, json.RawMessage(`["a.example","b.example"]`), 0); err != nil {
		t.Fatalf("set: %v", err)
	}
	domains, err := module.List(ctx, api.KeyEmailDomainWhitelist)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(domains) != 2 || domains[0] != "a.example" || domains[1] != "b.example" {
		t.Fatalf("domains = %v", domains)
	}
	// An empty array is a configured "no restriction", distinct from missing.
	if _, err := module.Set(ctx, "admin-1", api.KeyEmailDomainWhitelist, json.RawMessage(`[]`), 1); err != nil {
		t.Fatalf("set empty list: %v", err)
	}
	domains, err = module.List(ctx, api.KeyEmailDomainWhitelist)
	if err != nil || len(domains) != 0 {
		t.Fatalf("empty list = %v, %v", domains, err)
	}
}

func TestLimit_ReadsAnIntegerLimit(t *testing.T) {
	module, memory := newModule(t)
	ctx := context.Background()

	if _, err := module.Limit(ctx, "upload_limit"); !errors.Is(err, api.ErrMissingKey) {
		t.Fatalf("err = %v, want ErrMissingKey", err)
	}
	memory.Plant("upload_limit", json.RawMessage(`1024`))
	limit, err := module.Limit(ctx, "upload_limit")
	if err != nil || limit != 1024 {
		t.Fatalf("limit = %d, %v", limit, err)
	}
	memory.Plant("upload_limit", json.RawMessage(`"1024"`))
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

	if _, err := instanceA.Set(ctx, "admin-1", api.KeyAllowUserS3, json.RawMessage(`true`), 0); err != nil {
		t.Fatalf("A set: %v", err)
	}

	setting, ok, err := instanceB.Get(ctx, api.KeyAllowUserS3)
	if err != nil || !ok {
		t.Fatalf("B get: ok=%v err=%v", ok, err)
	}
	if string(setting.Value) != `true` || setting.UpdatedBy != "admin-1" || setting.Revision != 1 {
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
	if _, err := instanceA.Set(ctx, "admin-1", api.KeyAutoRefundEnabled, json.RawMessage(`false`), 0); err != nil {
		t.Fatalf("seed: %v", err)
	}

	const (
		workers    = 8
		iterations = 25
	)
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				if _, err := instanceB.Snapshot(ctx, []string{api.KeyAutoRefundEnabled, api.KeyAllowUserS3}); err != nil {
					t.Errorf("worker %d snapshot: %v", worker, err)
					return
				}
				if _, _, err := instanceB.Get(ctx, api.KeyAutoRefundEnabled); err != nil {
					t.Errorf("worker %d get: %v", worker, err)
					return
				}
				// One CAS retry loop per iteration; a racing writer may win first.
				for {
					current, ok, err := instanceA.Get(ctx, api.KeyAutoRefundEnabled)
					if err != nil || !ok {
						t.Errorf("worker %d get for update: ok=%v err=%v", worker, ok, err)
						return
					}
					_, err = instanceA.Set(ctx, "admin-1", api.KeyAutoRefundEnabled, json.RawMessage(`true`), current.Revision)
					if errors.Is(err, api.ErrRevisionConflict) {
						continue
					}
					if err != nil {
						t.Errorf("worker %d set: %v", worker, err)
						return
					}
					break
				}
			}
		}(w)
	}
	wg.Wait()

	got, ok := memory.Row(api.KeyAutoRefundEnabled)
	if !ok || string(got.Value) != `true` {
		t.Fatalf("final row = %+v ok=%v", got, ok)
	}
	if got.Revision != 1+workers*iterations {
		t.Fatalf("final revision = %d, want %d", got.Revision, 1+workers*iterations)
	}
	if got := len(memory.Audit.Entries()); got != workers*iterations+1 {
		t.Fatalf("audit entries = %d, want %d", got, workers*iterations+1)
	}
}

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
	for _, key := range accepted {
		if _, err := module.Set(ctx, "ops-1", key, value, 0); err != nil {
			t.Fatalf("Set(%q) = %v, want it accepted", key, err)
		}
		setting, ok := memory.Row(key)
		if !ok {
			t.Fatalf("Set(%q) accepted but stored no row", key)
		}
		if string(setting.Value) != string(value) || setting.UpdatedBy != "ops-1" || setting.Revision != 1 {
			t.Fatalf("row %q = %+v", key, setting)
		}
	}

	rejected := []struct {
		name string
		key  string
		kind error
	}{
		{name: "empty id", key: storageSettingPrefix, kind: api.ErrUnknownKey},
		{name: "uppercase id", key: storageSettingPrefix + "Avatar", kind: api.ErrUnknownKey},
		{name: "dot dot id", key: storageSettingPrefix + "a..b", kind: api.ErrUnknownKey},
		{name: "id one over the cap", key: storageSettingPrefix + strings.Repeat("a", maxStorageSettingIDLength+1), kind: api.ErrUnknownKey},
		{name: "suffixed storage.system", key: storageSystemKey + ".prod", kind: api.ErrUnknownKey},
		{name: "unregistered switch", key: "feature_flags_direct", kind: api.ErrUnknownKey},
		{name: "space in id", key: storageSettingPrefix + "a b", kind: api.ErrInvalidKey},
		{name: "slash in id", key: storageSettingPrefix + "a/b", kind: api.ErrInvalidKey},
	}
	rows, audits := memory.Len(), len(memory.Audit.Entries())
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := module.Set(ctx, "ops-1", tc.key, value, 0); !errors.Is(err, tc.kind) {
				t.Fatalf("Set(%q) = %v, want %v", tc.key, err, tc.kind)
			}
			if memory.Len() != rows || len(memory.Audit.Entries()) != audits {
				t.Fatalf("rejected write changed the table: rows=%d audit=%d", memory.Len(), len(memory.Audit.Entries()))
			}
		})
	}
}

// TestSeedDefaults_SeedsOnlyCatalogDefaults covers the in-memory contract of the
// seed: five rows, lead-ruled values, storage.* absent and no audit entry.
func TestSeedDefaults_SeedsOnlyCatalogDefaults(t *testing.T) {
	module, memory := newModule(t)
	inserted, err := module.SeedDefaults(context.Background())
	if err != nil {
		t.Fatalf("seed defaults: %v", err)
	}
	if inserted != 8 {
		t.Fatalf("inserted = %d, want 8", inserted)
	}
	for key, want := range map[string]string{
		api.KeyAutoRefundEnabled:    `false`,
		api.KeyEmailDomainWhitelist: `[]`,
		api.KeyAllowUserS3:          `false`,
		api.KeySMSEmailRegistration:  `false`,
		api.KeyWorkbenchEnabled:     `false`,
	} {
		got, ok := memory.Row(key)
		if !ok {
			t.Fatalf("seeded key %q absent", key)
		}
		if string(got.Value) != want || got.UpdatedBy != "system:seed" || got.Revision != 1 {
			t.Fatalf("seeded row %q = %+v, want %s at revision 1", key, got, want)
		}
	}
	// The composite policy rows carry a seed default too: feature availability,
	// drawing engine and response interception.
	for _, key := range []string{
		api.KeyFeatureAvailability, api.KeyDrawingEngine,
		api.KeyResponseInterception,
	} {
		got, ok := memory.Row(key)
		if !ok {
			t.Fatalf("seeded new key %q absent", key)
		}
		if got.Revision != 1 || got.UpdatedBy != "system:seed" {
			t.Fatalf("seeded row %q = %+v", key, got)
		}
	}
	if _, ok := memory.Row(storageSystemKey); ok {
		t.Fatal("storage.system must not be seeded")
	}
	if len(memory.Audit.Entries()) != 0 {
		t.Fatalf("seed wrote %d audit rows, want 0", len(memory.Audit.Entries()))
	}
}

func TestSeedDefaults_IsIdempotentAndDoesNotOverwrite(t *testing.T) {
	module, memory := newModule(t)
	ctx := context.Background()
	if _, err := module.SeedDefaults(ctx); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := module.Set(ctx, "admin-1", api.KeyAutoRefundEnabled, json.RawMessage(`true`), 1); err != nil {
		t.Fatalf("admin set: %v", err)
	}
	inserted, err := module.SeedDefaults(ctx)
	if err != nil {
		t.Fatalf("second seed: %v", err)
	}
	if inserted != 0 {
		t.Fatalf("second seed inserted %d rows, want 0", inserted)
	}
	got, _ := memory.Row(api.KeyAutoRefundEnabled)
	if string(got.Value) != `true` || got.Revision != 2 || got.UpdatedBy != "admin-1" {
		t.Fatalf("seed overwrote the admin value: %+v", got)
	}
}

func TestDrawingEngine_FailsClosedOnMissingAndCorruptRows(t *testing.T) {
	module, memory := newModule(t)
	ctx := context.Background()

	got, err := module.DrawingEngine(ctx)
	if err != nil || got != policypolicy.EngineExcalidraw {
		t.Fatalf("missing row = %q, %v", got, err)
	}

	memory.Plant(api.KeyDrawingEngine, json.RawMessage(`"yes"`))
	got, err = module.DrawingEngine(ctx)
	if err != nil || got != policypolicy.EngineExcalidraw {
		t.Fatalf("corrupt row = %q, %v", got, err)
	}

	memory.Plant(api.KeyDrawingEngine, json.RawMessage(`{"defaultEngine":"tldraw"}`))
	got, err = module.DrawingEngine(ctx)
	if err != nil || got != policypolicy.EngineTldraw {
		t.Fatalf("configured row = %q, %v", got, err)
	}

	memory.FailGet = errors.New("store unavailable")
	if _, err := module.DrawingEngine(ctx); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("store failure = %v, want ErrStoreUnavailable", err)
	}
}

func TestInterception_FailsClosedOnMissingAndCorruptRows(t *testing.T) {
	module, memory := newModule(t)
	ctx := context.Background()

	setting, err := module.Interception(ctx)
	if err != nil || setting.Enabled || len(setting.Rules) != 0 {
		t.Fatalf("missing row = %+v, %v", setting, err)
	}

	memory.Plant(api.KeyResponseInterception, json.RawMessage(`"yes"`))
	setting, err = module.Interception(ctx)
	if err != nil || setting.Enabled || len(setting.Rules) != 0 {
		t.Fatalf("corrupt row = %+v, %v", setting, err)
	}

	memory.Plant(api.KeyResponseInterception, json.RawMessage(`{"enabled":true,"rules":[{"contains":"timeout","replace":"busy"}]}`))
	setting, err = module.Interception(ctx)
	if err != nil || !setting.Enabled || len(setting.Rules) != 1 || setting.Rules[0].Contains != "timeout" {
		t.Fatalf("configured row = %+v, %v", setting, err)
	}

	memory.FailGet = errors.New("store unavailable")
	if _, err := module.Interception(ctx); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("store failure = %v, want ErrStoreUnavailable", err)
	}
}

// linuxdoConfigJSON is the minimal valid Linux.do connection the validator
// accepts; tests append a client_secret (or omit one) to exercise the
// "never echoed, blank keeps it" contract.
const linuxdoConfigJSON = `"client_auth_method":"client_secret_post","client_id":"cid-1",` +
	`"authorization_url":"https://connect.linux.do/oauth2/authorize",` +
	`"token_url":"https://connect.linux.do/oauth2/token",` +
	`"user_info_url":"https://connect.linux.do/api/user",` +
	`"redirect_url":"https://app.example.com/identity/oauth/linuxdo/callback","scopes":"read"`

func linuxdoSecretOf(t *testing.T, memory *contracttest.Memory) string {
	t.Helper()
	setting, ok := memory.Row(api.KeyLinuxDOConfig)
	if !ok {
		t.Fatal("linuxdo_oauth row is absent")
	}
	var stored map[string]any
	if err := json.Unmarshal(setting.Value, &stored); err != nil {
		t.Fatalf("stored linuxdo_oauth is not an object: %v", err)
	}
	secret, _ := stored["client_secret"].(string)
	return secret
}

// TestSet_LinuxDOConfigKeepsStoredSecretWhenOmitted covers A4: an update that
// carries no client_secret (or an empty one) must keep the stored secret, a
// non-empty submitted secret replaces it, and neither the audit row nor the
// admin-safe projection carries the secret.
func TestSet_LinuxDOConfigKeepsStoredSecretWhenOmitted(t *testing.T) {
	module, memory := newModule(t)
	ctx := context.Background()

	created, err := module.Set(ctx, "admin-1", api.KeyLinuxDOConfig,
		json.RawMessage(`{`+linuxdoConfigJSON+`,"client_secret":"stored-secret"}`), 0)
	if err != nil || created.Revision != 1 {
		t.Fatalf("create linuxdo config = (%+v, %v), want revision 1", created, err)
	}
	if got := linuxdoSecretOf(t, memory); got != "stored-secret" {
		t.Fatalf("created secret = %q, want stored-secret", got)
	}

	projected, err := module.LinuxDOConfig(ctx)
	if err != nil {
		t.Fatalf("project linuxdo config: %v", err)
	}
	if !projected.HasClientSecret || projected.ClientID != "cid-1" || projected.ClientAuthMethod != "client_secret_post" {
		t.Fatalf("admin-safe projection = %+v", projected)
	}
	projectedJSON, err := json.Marshal(projected)
	if err != nil {
		t.Fatalf("marshal projection: %v", err)
	}
	if strings.Contains(string(projectedJSON), "stored-secret") {
		t.Fatalf("admin-safe projection leaked the secret: %s", projectedJSON)
	}

	// Saving the form back without the secret field keeps the stored value and
	// applies the other edited fields under the revision CAS.
	omitted, err := module.Set(ctx, "admin-2", api.KeyLinuxDOConfig,
		json.RawMessage(`{`+linuxdoConfigJSON+`,"client_id":"cid-2"}`), created.Revision)
	if err != nil || omitted.Revision != 2 {
		t.Fatalf("update without secret = (%+v, %v), want revision 2", omitted, err)
	}
	if got := linuxdoSecretOf(t, memory); got != "stored-secret" {
		t.Fatalf("secret after update without client_secret = %q, want stored-secret", got)
	}

	// An explicit empty (or whitespace-only) value means "keep the stored one".
	for i, rawSecret := range []string{`""`, `"   "`} {
		previous, _ := memory.Row(api.KeyLinuxDOConfig)
		updated, err := module.Set(ctx, "admin-2", api.KeyLinuxDOConfig,
			json.RawMessage(`{`+linuxdoConfigJSON+`,"client_secret":`+rawSecret+`}`), previous.Revision)
		if err != nil {
			t.Fatalf("empty secret variant %d: %v", i, err)
		}
		if got := linuxdoSecretOf(t, memory); got != "stored-secret" {
			t.Fatalf("empty secret variant %d replaced the stored secret with %q", i, got)
		}
		if updated.Revision != previous.Revision+1 {
			t.Fatalf("empty secret variant %d revision = %d, want %d", i, updated.Revision, previous.Revision+1)
		}
	}

	// A non-empty submitted secret replaces the stored one.
	replaced, err := module.Set(ctx, "admin-2", api.KeyLinuxDOConfig,
		json.RawMessage(`{`+linuxdoConfigJSON+`,"client_secret":"new-secret"}`), 4)
	if err != nil || replaced.Revision != 5 {
		t.Fatalf("replace secret = (%+v, %v), want revision 5", replaced, err)
	}
	if got := linuxdoSecretOf(t, memory); got != "new-secret" {
		t.Fatalf("replaced secret = %q, want new-secret", got)
	}
	if projected, err = module.LinuxDOConfig(ctx); err != nil || !projected.HasClientSecret {
		t.Fatalf("projection after replace = (%+v, %v), want HasClientSecret=true", projected, err)
	}

	// The audit trail records key and revision only, never the secret value.
	for _, entry := range memory.Audit.Entries() {
		encoded, _ := json.Marshal(entry)
		if strings.Contains(string(encoded), "stored-secret") || strings.Contains(string(encoded), "new-secret") {
			t.Fatalf("audit entry leaked the client secret: %s", encoded)
		}
	}
}

// TestSet_LinuxDOConfigSecretRulesFailClosed covers the two failure paths of
// the secret-preserving write: a stale revision never overwrites a stored
// secret, an invalid payload never reaches the table, and a store read failure
// while preserving the secret is reported instead of dropping it.
func TestSet_LinuxDOConfigSecretRulesFailClosed(t *testing.T) {
	// The federated-login switch is an identity-owned row injected through
	// Deps.Keys at the composition root; the test mirrors that injection here.
	module, memory := newModuleWithKeys(t, []api.KeySpec{
		{Key: identityapi.KeyLinuxDOEnabled, Kind: kindBool, Default: json.RawMessage(`false`)},
	})
	ctx := context.Background()

	// A row created without a secret is valid until an operator fills one in.
	created, err := module.Set(ctx, "admin-1", api.KeyLinuxDOConfig, json.RawMessage(`{`+linuxdoConfigJSON+`}`), 0)
	if err != nil || created.Revision != 1 {
		t.Fatalf("create without secret = (%+v, %v)", created, err)
	}
	if projected, err := module.LinuxDOConfig(ctx); err != nil || projected.HasClientSecret {
		t.Fatalf("projection without secret = (%+v, %v), want HasClientSecret=false", projected, err)
	}

	withSecret, err := module.Set(ctx, "admin-1", api.KeyLinuxDOConfig,
		json.RawMessage(`{`+linuxdoConfigJSON+`,"client_secret":"stored-secret"}`), 1)
	if err != nil || withSecret.Revision != 2 {
		t.Fatalf("add secret = (%+v, %v), want revision 2", withSecret, err)
	}

	// A stale write (even one carrying a fresh secret) is a conflict and leaves
	// the stored secret untouched.
	if _, err := module.Set(ctx, "admin-2", api.KeyLinuxDOConfig,
		json.RawMessage(`{`+linuxdoConfigJSON+`,"client_secret":"stale-secret"}`), 1); !errors.Is(err, api.ErrRevisionConflict) {
		t.Fatalf("stale write err = %v, want ErrRevisionConflict", err)
	}
	if got := linuxdoSecretOf(t, memory); got != "stored-secret" {
		t.Fatalf("stale write changed the secret to %q", got)
	}

	// With the federated-login switch off, a partial object may save (S3).
	partial, err := module.Set(ctx, "admin-2", api.KeyLinuxDOConfig,
		json.RawMessage(`{"client_secret":"new-secret"}`), 2)
	if err != nil {
		t.Fatalf("disabled partial config err = %v, want nil", err)
	}
	if got := linuxdoSecretOf(t, memory); got != "new-secret" {
		t.Fatalf("disabled partial write replaced the secret with %q", got)
	}

	// With the switch on, the four URLs are required before the stored secret
	// is read or merged.
	if _, err := module.Set(ctx, "admin-1", identityapi.KeyLinuxDOEnabled, json.RawMessage(`true`), 0); err != nil {
		t.Fatalf("enable linuxdo: %v", err)
	}
	if _, err := module.Set(ctx, "admin-2", api.KeyLinuxDOConfig,
		json.RawMessage(`{"client_secret":"new-secret"}`), partial.Revision); !errors.Is(err, api.ErrInvalidValue) {
		t.Fatalf("enabled partial config err = %v, want ErrInvalidValue", err)
	}
	if got := linuxdoSecretOf(t, memory); got != "new-secret" {
		t.Fatalf("enabled invalid write changed the secret to %q", got)
	}

	// A store failure while reading the stored secret must surface instead of
	// writing the row without its secret.
	memory.FailGet = errors.New("store unavailable")
	if _, err := module.Set(ctx, "admin-2", api.KeyLinuxDOConfig, json.RawMessage(`{`+linuxdoConfigJSON+`}`), partial.Revision); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("store failure err = %v, want ErrStoreUnavailable", err)
	}
	memory.FailGet = nil
	if got := linuxdoSecretOf(t, memory); got != "new-secret" {
		t.Fatalf("failed write changed the secret to %q", got)
	}
	if setting, ok := memory.Row(api.KeyLinuxDOConfig); !ok || setting.Revision != partial.Revision {
		t.Fatalf("failed write changed the row: %+v (ok=%v)", setting, ok)
	}
}

// TestLinuxDOConnection_RuntimeViewCarriesSecretAndFailsClosed covers the
// runtime reader identity consumes to build the Linux.do provider: it carries
// the stored secret (never via JSON) and the mapped fields, while missing,
// corrupt and unavailable rows fail closed with the classified sentinels.
func TestLinuxDOConnection_RuntimeViewCarriesSecretAndFailsClosed(t *testing.T) {
	module, memory := newModule(t)
	ctx := context.Background()

	if _, err := module.LinuxDOConnection(ctx); !errors.Is(err, api.ErrMissingKey) {
		t.Fatalf("missing row err = %v, want ErrMissingKey", err)
	}

	memory.Plant(api.KeyLinuxDOConfig, json.RawMessage(`{`+linuxdoConfigJSON+`,"client_secret":"stored-secret"}`))
	connection, err := module.LinuxDOConnection(ctx)
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if connection.ClientSecret != "stored-secret" || !connection.HasClientSecret ||
		connection.ClientID != "cid-1" || connection.ClientAuthMethod != "client_secret_post" ||
		connection.TokenURL != "https://connect.linux.do/oauth2/token" || connection.Scopes != "read" {
		t.Fatalf("connection = %+v", connection)
	}
	encoded, err := json.Marshal(connection)
	if err != nil {
		t.Fatalf("marshal connection: %v", err)
	}
	if strings.Contains(string(encoded), "stored-secret") {
		t.Fatalf("runtime connection JSON leaked the client secret: %s", encoded)
	}

	memory.Plant(api.KeyLinuxDOConfig, json.RawMessage(`"not-an-object"`))
	if _, err := module.LinuxDOConnection(ctx); !errors.Is(err, api.ErrInvalidValue) {
		t.Fatalf("corrupt row err = %v, want ErrInvalidValue", err)
	}

	memory.FailGet = errors.New("store unavailable")
	if _, err := module.LinuxDOConnection(ctx); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("store failure err = %v, want ErrStoreUnavailable", err)
	}
}

// TestSet_LinuxDOConfigRejectsUnknownClientAuthMethod pins the save-time half of
// the client_auth_method contract: the two methods the token exchange
// implements are accepted, any other value is refused before it reaches the
// table (the identity runtime also validates provider rows fail-closed).
func TestSet_LinuxDOConfigRejectsUnknownClientAuthMethod(t *testing.T) {
	ctx := context.Background()
	withMethod := func(method string) json.RawMessage {
		return json.RawMessage(`{` + strings.Replace(linuxdoConfigJSON,
			`"client_auth_method":"client_secret_post"`, `"client_auth_method":"`+method+`"`, 1) + `}`)
	}
	for _, method := range []string{"client_secret_post", "client_secret_basic"} {
		module, _ := newModule(t)
		if _, err := module.Set(ctx, "admin-1", api.KeyLinuxDOConfig, withMethod(method), 0); err != nil {
			t.Fatalf("method %q rejected: %v", method, err)
		}
	}
	module, memory := newModule(t)
	if _, err := module.Set(ctx, "admin-1", api.KeyLinuxDOConfig, withMethod("private_key_jwt"), 0); !errors.Is(err, api.ErrInvalidValue) {
		t.Fatalf("unknown method err = %v, want ErrInvalidValue", err)
	}
	if _, ok := memory.Row(api.KeyLinuxDOConfig); ok {
		t.Fatal("rejected client_auth_method reached the table")
	}
}

// TestKeyCatalog_DerivesFromFrozenCatalogueWithoutReadingRows: the read-only
// catalogue is a pure projection of the construction-time key catalogue. It
// lists built-in and Deps.Keys-injected keys with their metadata and still
// succeeds when the store is unavailable, proving it never calls Values.Get.
func TestKeyCatalog_DerivesFromFrozenCatalogueWithoutReadingRows(t *testing.T) {
	memory := contracttest.NewMemory()
	deps := memory.Deps()
	deps.Keys = []api.KeySpec{
		{Key: "custom.flag", Kind: "bool", Default: json.RawMessage(`true`), Owner: "task"},
	}
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	memory.FailGet = errors.New("store must not be read by the catalogue")
	descriptors := module.KeyCatalog()
	byKey := make(map[string]api.KeyDescriptor, len(descriptors))
	for _, descriptor := range descriptors {
		if _, dup := byKey[descriptor.Key]; dup {
			t.Fatalf("key %q listed more than once", descriptor.Key)
		}
		byKey[descriptor.Key] = descriptor
	}
	if descriptor, ok := byKey[api.KeyAutoRefundEnabled]; !ok || !descriptor.Builtin || descriptor.Kind != "bool" || descriptor.Owner != "billing" || string(descriptor.Default) != `false` {
		t.Fatalf("built-in descriptor = %+v (ok=%v)", descriptor, ok)
	}
	if descriptor, ok := byKey["storage.setting."]; !ok || !descriptor.Builtin || !descriptor.Prefix || descriptor.Kind != "storage" || descriptor.Default != nil {
		t.Fatalf("prefix descriptor = %+v (ok=%v)", descriptor, ok)
	}
	if descriptor, ok := byKey["custom.flag"]; !ok || descriptor.Builtin || descriptor.Owner != "task" || string(descriptor.Default) != `true` {
		t.Fatalf("injected descriptor = %+v (ok=%v)", descriptor, ok)
	}
	for i := 1; i < len(descriptors); i++ {
		if descriptors[i-1].Key > descriptors[i].Key {
			t.Fatalf("descriptors are not sorted by key: %q before %q", descriptors[i-1].Key, descriptors[i].Key)
		}
	}
}

// newResetModule builds a module wired to the in-memory double for the reset
// axis: the Memory implements the RowRemover port alongside Values.
func newResetModule(t *testing.T) (*Module, *contracttest.Memory) {
	t.Helper()
	memory := contracttest.NewMemory()
	deps := memory.Deps()
	deps.Reset = memory
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return module, memory
}

func TestResetAppearance_DeletesRowAndAudits(t *testing.T) {
	ctx := context.Background()
	module, memory := newResetModule(t)
	memory.Plant(api.KeySiteAppearance, json.RawMessage(`{"brand_name":"Acme"}`))

	if err := module.ResetAppearance(ctx, "admin-1"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if _, ok := memory.Row(api.KeySiteAppearance); ok {
		t.Fatal("appearance row still present after reset")
	}
	app, err := module.PublicAppearance(ctx)
	if err != nil {
		t.Fatalf("read after reset: %v", err)
	}
	if app.BrandName != "" {
		t.Fatalf("appearance projection is not the empty default: %+v", app)
	}
	audited := false
	for _, entry := range memory.Audit.Entries() {
		if entry.Action == "policysettings.reset" && entry.TargetID == api.KeySiteAppearance && entry.ActorUserID == "admin-1" {
			audited = true
		}
	}
	if !audited {
		t.Fatal("reset did not record a policysettings.reset audit entry")
	}
}

func TestResetAppearance_MissingRowNotFound(t *testing.T) {
	ctx := context.Background()
	module, _ := newResetModule(t)
	if err := module.ResetAppearance(ctx, "admin-1"); !errors.Is(err, api.ErrMissingKey) {
		t.Fatalf("reset missing row err = %v, want ErrMissingKey", err)
	}
}

func TestAppearance_PurchaseLinkHTTPSOnly(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name    string
		link    string
		wantErr bool
	}{
		{"https accepted", "https://shop.example.com/wallet", false},
		{"http rejected", "http://shop.example.com/wallet", true},
		{"empty accepted", "", false},
		{"not a URL rejected", "shop.example.com", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			module, _ := newModule(t)
			raw := json.RawMessage(`{"purchase_link":` + jsonString(tc.link) + `}`)
			_, err := module.Set(ctx, "admin-1", api.KeySiteAppearance, raw, 0)
			if tc.wantErr && !errors.Is(err, api.ErrInvalidValue) {
				t.Fatalf("err = %v, want ErrInvalidValue", err)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
		})
	}
}

func jsonString(value string) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

func TestAppearanceUpdates_Validate(t *testing.T) {
	ctx := context.Background()

	validUpdates := `{
		"updates": {
			"enabled": true,
			"current_version": "1.2.0",
			"releases": [
				{
					"id": "r1",
					"version": "1.2.0",
					"title": "新版本",
					"date": "2026-12-28",
					"blocks": [
						{"id": "b1", "type": "text", "text": "更新说明", "layout": "full"},
						{"id": "b2", "type": "image", "media_url": "https://example.com/a.png", "caption": "截图"}
					]
				}
			]
		}
	}`

	cases := []struct {
		name    string
		raw     string
		wantErr bool
	}{
		{"valid enabled announcement", validUpdates, false},
		{"disabled announcement may be empty", `{"updates":{"enabled":false,"current_version":"","releases":[]}}`, false},
		{"enabled without releases rejected", `{"updates":{"enabled":true,"current_version":"1.2.0","releases":[]}}`, true},
		{"enabled current_version must match a release", `{"updates":{"enabled":true,"current_version":"1.3.0","releases":[{"id":"r1","version":"1.2.0","blocks":[{"id":"b1","type":"text","text":"x"}]}]}}`, true},
		{"duplicate release id rejected", `{"updates":{"releases":[{"id":"r1","version":"1.2.0","blocks":[{"id":"b1","type":"text","text":"x"}]},{"id":"r1","version":"1.3.0","blocks":[{"id":"b2","type":"text","text":"y"}]}]}}`, true},
		{"duplicate version rejected", `{"updates":{"releases":[{"id":"r1","version":"1.2.0","blocks":[{"id":"b1","type":"text","text":"x"}]},{"id":"r2","version":"1.2.0","blocks":[{"id":"b2","type":"text","text":"y"}]}]}}`, true},
		{"duplicate block id rejected", `{"updates":{"releases":[{"id":"r1","version":"1.2.0","blocks":[{"id":"b1","type":"text","text":"x"},{"id":"b1","type":"text","text":"y"}]}]}}`, true},
		{"bad release date rejected", `{"updates":{"releases":[{"id":"r1","version":"1.2.0","date":"2026/12/28","blocks":[{"id":"b1","type":"text","text":"x"}]}]}}`, true},
		{"unknown block type rejected", `{"updates":{"releases":[{"id":"r1","version":"1.2.0","blocks":[{"id":"b1","type":"audio","text":"x"}]}]}}`, true},
		{"unknown layout rejected", `{"updates":{"releases":[{"id":"r1","version":"1.2.0","blocks":[{"id":"b1","type":"text","text":"x","layout":"column"}]}]}}`, true},
		{"text block without body rejected", `{"updates":{"releases":[{"id":"r1","version":"1.2.0","blocks":[{"id":"b1","type":"text","media_url":"https://example.com/a.png"}]}]}}`, true},
		{"image block without media URL rejected", `{"updates":{"releases":[{"id":"r1","version":"1.2.0","blocks":[{"id":"b1","type":"image","text":"x"}]}]}}`, true},
		{"text block carrying media URL rejected", `{"updates":{"releases":[{"id":"r1","version":"1.2.0","blocks":[{"id":"b1","type":"text","text":"x","media_url":"https://example.com/a.png"}]}]}}`, true},
		{"unknown update field rejected", `{"updates":{"read_marks":true}}`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			module, _ := newModule(t)
			_, err := module.Set(ctx, "admin-1", api.KeySiteAppearance, json.RawMessage(tc.raw), 0)
			if tc.wantErr {
				if !errors.Is(err, api.ErrInvalidValue) {
					t.Fatalf("err = %v, want ErrInvalidValue", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
		})
	}
}

func TestAppearanceUpdates_ProjectedOnPublicRead(t *testing.T) {
	ctx := context.Background()
	module, memory := newModule(t)
	memory.Plant(api.KeySiteAppearance, json.RawMessage(`{
		"brand_name":"Demo",
		"updates": {
			"enabled": true,
			"current_version": "1.2.0",
			"releases": [
				{
					"id": "r1",
					"version": "1.2.0",
					"title": "新版本",
					"date": "2026-12-28",
					"blocks": [
						{"id": "b1", "type": "text", "text": "更新说明", "layout": "full"},
						{"id": "b2", "type": "video", "media_url": "https://example.com/a.mp4", "caption": "演示"}
					]
				}
			]
		}
	}`))

	app, err := module.PublicAppearance(ctx)
	if err != nil {
		t.Fatalf("public appearance: %v", err)
	}
	if !app.Updates.Enabled || app.Updates.CurrentVersion != "1.2.0" {
		t.Fatalf("updates projection = %+v", app.Updates)
	}
	if got := len(app.Updates.Releases); got != 1 {
		t.Fatalf("releases = %d, want 1", got)
	}
	release := app.Updates.Releases[0]
	if release.Version != "1.2.0" || release.Title != "新版本" || release.Date != "2026-12-28" {
		t.Fatalf("release projection = %+v", release)
	}
	if len(release.Blocks) != 2 {
		t.Fatalf("blocks = %d, want 2", len(release.Blocks))
	}
	block := release.Blocks[1]
	if block.Type != "video" || block.MediaURL != "https://example.com/a.mp4" || block.Caption != "演示" {
		t.Fatalf("media block projection = %+v", block)
	}
}

// TestStorageEnumMirrorsInfraLiterals pins the policysettings/api enum lists to
// the literal switches in cmd/server/infra. The infra package cannot be imported
// from a capability (G2), so the mirrored literals below carry the infra source
// sites as comments; an infra-side rename must update both sides.
func TestStorageEnumMirrorsInfraLiterals(t *testing.T) {
	// infra source sites:
	//   driver whitelist: cmd/server/infra/config.go:547 (switch cases)
	//   cdn_auth_mode:    cmd/server/infra/delivery.go:16 (public), cmd/server/infra/qiniu.go:42 (qiniu)
	//   s3_preset:        cmd/server/infra/s3.go:33-37 (registry keys)
	infraDrivers := []string{"local", "s3", "aliyun", "tencent", "volcengine", "qiniu"}
	apiDrivers := []string{
		api.DriverLocal, api.DriverS3, api.DriverAliyun,
		api.DriverTencent, api.DriverQiniu, api.DriverVolcengine,
	}
	if !sameSet(infraDrivers, apiDrivers) {
		t.Fatalf("driver enum drifted: api=%v infra-literal=%v", apiDrivers, infraDrivers)
	}

	infraCDNAuth := []string{"public", "qiniu"}
	apiCDNAuth := []string{api.CDNAuthPublic, api.CDNAuthQiniu}
	if !sameSet(infraCDNAuth, apiCDNAuth) {
		t.Fatalf("cdn_auth_mode enum drifted: api=%v infra-literal=%v", apiCDNAuth, infraCDNAuth)
	}

	infraPresets := []string{"aws", "r2", "b2", "rustfs", "custom"}
	apiPresets := []string{
		api.PresetAWS, api.PresetR2, api.PresetB2, api.PresetRustFS, api.PresetCustom,
	}
	if !sameSet(infraPresets, apiPresets) {
		t.Fatalf("s3_preset enum drifted: api=%v infra-literal=%v", apiPresets, infraPresets)
	}
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[string]int, len(a))
	for _, v := range a {
		seen[v]++
	}
	for _, v := range b {
		seen[v]--
		if seen[v] < 0 {
			return false
		}
	}
	return true
}
