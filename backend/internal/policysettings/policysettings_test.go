package policysettings

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type testValue struct {
	Enabled bool              `json:"enabled"`
	Mode    string            `json:"mode"`
	Labels  map[string]string `json:"labels"`
}

func testDefinition() Definition[testValue] {
	return Definition[testValue]{
		Key: "test_setting",
		Default: func() testValue {
			return testValue{Enabled: true, Mode: "default", Labels: map[string]string{"origin": "default"}}
		},
		Validate: func(_ context.Context, value testValue) error {
			if value.Mode != "default" && value.Mode != "custom" {
				return errors.New("mode must be default or custom")
			}
			return nil
		},
		AuditAction: "test_setting.update",
	}
}

func TestDecodeMissingReturnsDefault(t *testing.T) {
	value, err := testDefinition().Decode(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !value.Enabled || value.Mode != "default" || value.Labels["origin"] != "default" {
		t.Fatalf("default = %+v", value)
	}
}

func TestDecodeDefaultIsDeepCopy(t *testing.T) {
	def := testDefinition()
	first := def.Default()
	first.Labels["origin"] = "mutated"
	second := def.Default()
	if second.Labels["origin"] != "default" {
		t.Fatal("default map shared between calls")
	}
	decoded, err := def.Decode(context.Background(), []byte(`{"enabled":false}`))
	if err != nil {
		t.Fatal(err)
	}
	decoded.Labels["origin"] = "decoded"
	if def.Default().Labels["origin"] != "default" {
		t.Fatal("decode mutated the default map")
	}
}

func TestDecodeRejectsInvalidPayloads(t *testing.T) {
	for name, raw := range map[string]string{
		"empty":           "",
		"whitespace":      "   ",
		"null":            "null",
		"unknown field":   `{"enabled":true,"extra":1}`,
		"type error":      `{"enabled":"yes"}`,
		"trailing object": `{"enabled":true}{"enabled":false}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := testDefinition().Decode(context.Background(), []byte(raw))
			var invalid *ErrInvalidSetting
			if !errors.As(err, &invalid) {
				t.Fatalf("error = %v (%T)", err, err)
			}
			if strings.Contains(err.Error(), raw) && raw != "" {
				t.Fatalf("error leaked raw payload: %v", err)
			}
		})
	}
}

func TestDecodeValidationErrorIsInvalidSetting(t *testing.T) {
	_, err := testDefinition().Decode(context.Background(), []byte(`{"enabled":true,"mode":"bogus"}`))
	var invalid *ErrInvalidSetting
	if !errors.As(err, &invalid) || invalid.Key != "test_setting" {
		t.Fatalf("error = %v", err)
	}
}

func TestLoadMissingAndConfigured(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	record, err := Load(ctx, store, testDefinition())
	if err != nil {
		t.Fatal(err)
	}
	if record.Configured || record.Revision != 0 || !record.Value.Enabled {
		t.Fatalf("missing record = %+v", record)
	}
	saved, err := Save(ctx, store, testDefinition(), testValue{Enabled: false, Mode: "custom"}, 0, "admin", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !saved.Configured || saved.Revision != 1 {
		t.Fatalf("saved record = %+v", saved)
	}
	record, err = Load(ctx, store, testDefinition())
	if err != nil {
		t.Fatal(err)
	}
	if !record.Configured || record.Revision != 1 || record.Value.Enabled || record.Value.Mode != "custom" {
		t.Fatalf("loaded record = %+v", record)
	}
}

func TestSaveRejectsStaleRevision(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	if _, err := Save(ctx, store, testDefinition(), testValue{Enabled: true, Mode: "custom"}, 0, "admin", nil); err != nil {
		t.Fatal(err)
	}
	_, err := Save(ctx, store, testDefinition(), testValue{Enabled: false, Mode: "default"}, 0, "admin", nil)
	var conflict *ErrRevisionConflict
	if !errors.As(err, &conflict) || conflict.ExpectedRevision != 0 || conflict.CurrentRevision != 1 {
		t.Fatalf("error = %v", err)
	}
}

func TestSaveAuditFailureRollsBack(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	if _, err := Save(ctx, store, testDefinition(), testValue{Enabled: true, Mode: "custom"}, 0, "admin", nil); err != nil {
		t.Fatal(err)
	}
	auditErr := errors.New("audit down")
	_, err := Save(ctx, store, testDefinition(), testValue{Enabled: false, Mode: "default"}, 1, "admin", func(context.Context, []byte, []byte) error {
		return auditErr
	})
	if !errors.Is(err, auditErr) {
		t.Fatalf("error = %v", err)
	}
	record, err := Load(ctx, store, testDefinition())
	if err != nil {
		t.Fatal(err)
	}
	if !record.Value.Enabled || record.Revision != 1 {
		t.Fatalf("audit failure changed the row: %+v", record)
	}
}

func TestResetKeepsRevisionMonotonic(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	if _, err := Save(ctx, store, testDefinition(), testValue{Enabled: false, Mode: "custom"}, 0, "admin", nil); err != nil {
		t.Fatal(err)
	}
	reset, err := Reset(ctx, store, testDefinition(), 1, "admin", nil)
	if err != nil {
		t.Fatal(err)
	}
	if reset.Revision != 2 || !reset.Value.Enabled {
		t.Fatalf("reset = %+v", reset)
	}
	record, err := Load(ctx, store, testDefinition())
	if err != nil {
		t.Fatal(err)
	}
	if record.Configured || record.Revision != 2 || !record.Value.Enabled {
		t.Fatalf("loaded after reset = %+v", record)
	}
	if _, err := Save(ctx, store, testDefinition(), testValue{Enabled: true, Mode: "custom"}, 1, "admin", nil); err == nil {
		t.Fatal("stale revision after reset must conflict")
	}
}

func TestRegistryRegistrationRules(t *testing.T) {
	registry := NewRegistry()
	def := testDefinition()
	if err := RegisterTyped(registry, def); err != nil {
		t.Fatal(err)
	}
	if err := RegisterTyped(registry, def); err == nil {
		t.Fatal("duplicate key accepted")
	}
	empty := def
	empty.Key = " "
	if err := RegisterTyped(registry, empty); err == nil {
		t.Fatal("empty key accepted")
	}
	noDefault := def
	noDefault.Key = "no_default"
	noDefault.Default = nil
	if err := RegisterTyped(registry, noDefault); err == nil {
		t.Fatal("missing default accepted")
	}
	noValidate := def
	noValidate.Key = "no_validate"
	noValidate.Validate = nil
	if err := RegisterTyped(registry, noValidate); err == nil {
		t.Fatal("missing validator accepted")
	}
}

func TestRegistryDecodeAndValidateRegistered(t *testing.T) {
	ctx := context.Background()
	registry := NewRegistry()
	if err := RegisterTyped(registry, testDefinition()); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Decode(ctx, "missing", nil); err == nil {
		t.Fatal("unknown key accepted")
	}
	value, err := registry.Decode(ctx, "test_setting", []byte(`{"enabled":false,"mode":"custom"}`))
	if err != nil {
		t.Fatal(err)
	}
	typed, ok := value.(testValue)
	if !ok || typed.Enabled || typed.Mode != "custom" {
		t.Fatalf("decoded = %#v", value)
	}
	store := NewMemoryStore()
	if _, err := store.CompareAndSwap(ctx, "test_setting", Mutation{ExpectedRevision: 0, ValueJSON: []byte(`{"enabled":true,"mode":"bogus"}`)}); err != nil {
		t.Fatal(err)
	}
	if err := registry.ValidateRegistered(ctx, store); err == nil {
		t.Fatal("corrupt registered setting passed startup validation")
	}
}

func TestSaveRejectsInvalidValueBeforeStore(t *testing.T) {
	store := NewMemoryStore()
	_, err := Save(context.Background(), store, testDefinition(), testValue{Mode: "bogus"}, 0, "admin", nil)
	var invalid *ErrInvalidSetting
	if !errors.As(err, &invalid) {
		t.Fatalf("error = %v", err)
	}
	raw, revision, err := store.Load(context.Background(), "test_setting")
	if err != nil || raw != nil || revision != 0 {
		t.Fatalf("store mutated: raw=%q revision=%d err=%v", raw, revision, err)
	}
}

func TestMemoryStoreCopiesPayloads(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	payload := []byte(`{"enabled":true}`)
	if _, err := store.CompareAndSwap(ctx, "k", Mutation{ExpectedRevision: 0, ValueJSON: payload}); err != nil {
		t.Fatal(err)
	}
	payload[0] = 'x'
	raw, _, err := store.Load(ctx, "k")
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(raw) || raw[0] != '{' {
		t.Fatalf("stored payload aliased caller slice: %q", raw)
	}
}
