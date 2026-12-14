package policysettings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/snapshot"
	"bashart/backend/foundation/errclass"
)

// maxKeyLength mirrors what the store column can hold usefully: the type is TEXT,
// but an unbounded key is a typo that would survive forever.
const maxKeyLength = 128

// The object-storage keys. assembly/ reads both shapes through this Module
// (assembly/slice1.go: lookupFromPolicy builds "storage.setting."+id and
// systemLookup builds "storage.system"), and an operator writes them through the
// admin surface, which reaches the same Set. The write catalogue must therefore
// accept exactly the two shapes assembly can produce — and nothing looser, because
// that Set is public.
const (
	// storageSystemKey is the exact key of the system-level storage bucket: the
	// last level of the three-level fallback.
	storageSystemKey = "storage.system"
	// storageSettingPrefix prefixes one storage profile id.
	storageSettingPrefix = "storage.setting."
	// maxStorageSettingIDLength bounds the id after the prefix. It is shorter than
	// maxKeyLength on purpose: a profile id is a handle, not a free-form name.
	maxStorageSettingIDLength = 64
)

// Module is the dynamic strategy and limit centre. Its only field is the
// injected dependency statement: no cached snapshot, no "loaded" flag and no
// in-process switch table, so two Modules over one table are interchangeable and
// a write in one instance is visible to the next read of the other.
type Module struct {
	deps api.Deps
}

// New is the only constructor of the capability.
//
// When api.Deps.Version is nil the module still works: writes land in the shared
// table, but no version bump is broadcast and Module.VersionBroadcastEnabled
// reports false. That degradation is explicit and testable rather than silent —
// the capability refuses to pretend it notified anybody.
func New(deps api.Deps) (*Module, error) {
	if deps.Values == nil {
		return nil, errclass.NewError(errclass.ClassInternal, "policysettings.wiring", "api.Deps.Values is required")
	}
	if deps.Now == nil {
		return nil, errclass.NewError(errclass.ClassInternal, "policysettings.wiring", "api.Deps.Now is required")
	}
	return &Module{deps: deps}, nil
}

// Get reads one setting exactly as stored.
func (m *Module) Get(ctx context.Context, key string) (api.Setting, bool, error) {
	normalised, err := normaliseReadKey(key)
	if err != nil {
		return api.Setting{}, false, err
	}
	setting, ok, err := m.deps.Values.Get(ctx, normalised)
	if err != nil {
		return api.Setting{}, false, storeError(err)
	}
	return setting, ok, nil
}

// Set validates, stores and broadcasts one dynamic switch.
//
// The order is deliberate: the value is validated before the port sees it (a
// rejected write leaves no row), and the version bump happens exactly once after
// the row is committed (a failed write broadcasts nothing).
func (m *Module) Set(ctx context.Context, actorID, key string, rawJSON json.RawMessage) error {
	actor, err := normaliseActor(actorID)
	if err != nil {
		return err
	}
	settingKey, err := normaliseWriteKey(key)
	if err != nil {
		return err
	}
	value, err := normaliseValue(settingKey, rawJSON, m.deps.Validate)
	if err != nil {
		return err
	}
	now := m.deps.Now().UTC()
	setting := api.Setting{
		Key:       settingKey,
		Value:     value,
		UpdatedBy: actor,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := m.deps.Values.Set(ctx, setting); err != nil {
		return storeError(err)
	}
	if m.deps.Version == nil {
		return nil
	}
	if err := m.deps.Version.Publish(ctx, api.VersionKey); err != nil {
		return versionError(err)
	}
	return nil
}

// Snapshot reads several keys in one round trip.
func (m *Module) Snapshot(ctx context.Context, keys []string) (api.Snapshot, error) {
	normalised, err := normaliseSnapshotKeys(keys)
	if err != nil {
		return api.Snapshot{}, err
	}
	if len(normalised) == 0 {
		return api.Snapshot{Values: map[string]json.RawMessage{}}, nil
	}
	rows, err := m.deps.Values.Snapshot(ctx, normalised)
	if err != nil {
		return api.Snapshot{}, storeError(err)
	}
	values := make(map[string]json.RawMessage, len(rows))
	for key, row := range rows {
		values[key] = row.Value
	}
	return api.Snapshot{Values: values}, nil
}

// Feature reads one dynamic boolean switch. Parsing goes through the snapshot
// subpackage, so an unset or malformed switch fails closed (ErrMissingKey /
// ErrInvalidValue) instead of quietly reading as false.
func (m *Module) Feature(ctx context.Context, key string) (bool, error) {
	raw, err := m.rawValues(ctx, key)
	if err != nil {
		return false, err
	}
	snap, err := snapshot.New(snapshot.Deps{Raw: raw})
	if err != nil {
		return false, err
	}
	return snap.Bool(key)
}

// List reads one dynamic string list (for example the email domain whitelist)
// with the same fail-closed rule as Feature.
func (m *Module) List(ctx context.Context, key string) ([]string, error) {
	raw, err := m.rawValues(ctx, key)
	if err != nil {
		return nil, err
	}
	snap, err := snapshot.New(snapshot.Deps{Raw: raw})
	if err != nil {
		return nil, err
	}
	return snap.Strings(key)
}

// Limit reads one dynamic integer limit with the same fail-closed rule as
// Feature: an unset limit is an error, never 0 (which would silently allow
// everything or nothing depending on the caller).
func (m *Module) Limit(ctx context.Context, key string) (int64, error) {
	raw, err := m.rawValues(ctx, key)
	if err != nil {
		return 0, err
	}
	snap, err := snapshot.New(snapshot.Deps{Raw: raw})
	if err != nil {
		return 0, err
	}
	return snap.Int64(key)
}

// VersionBroadcastEnabled reports whether Set publishes a version bump. It is
// the explicit record of the degraded topology: an assembly that forgot the KV
// port can be observed instead of guessed.
func (m *Module) VersionBroadcastEnabled() bool { return m.deps.Version != nil }

// rawValues reads one key and shapes it as the snapshot input. A missing row
// yields an empty map, which the typed readers turn into ErrMissingKey.
func (m *Module) rawValues(ctx context.Context, key string) (map[string]json.RawMessage, error) {
	normalised, err := normaliseReadKey(key)
	if err != nil {
		return nil, err
	}
	setting, ok, err := m.deps.Values.Get(ctx, normalised)
	if err != nil {
		return nil, storeError(err)
	}
	if !ok {
		return nil, nil
	}
	return map[string]json.RawMessage{normalised: setting.Value}, nil
}

// normaliseReadKey accepts any identifier-shaped key: a read of a key nobody
// wrote is an absence, not a policy violation.
func normaliseReadKey(key string) (string, error) {
	trimmed := strings.TrimSpace(key)
	switch {
	case trimmed == "":
		return "", fmt.Errorf("%w: key is empty", api.ErrInvalidKey)
	case len(trimmed) > maxKeyLength:
		return "", fmt.Errorf("%w: key is longer than %d characters", api.ErrInvalidKey, maxKeyLength)
	}
	for i := 0; i < len(trimmed); i++ {
		if !isKeyByte(trimmed[i]) {
			return "", fmt.Errorf("%w: %q contains an illegal character", api.ErrInvalidKey, trimmed)
		}
	}
	return trimmed, nil
}

// normaliseWriteKey adds the catalogue check: a write must name a switch this
// capability owns, so a typo cannot create a row nothing ever reads.
func normaliseWriteKey(key string) (string, error) {
	trimmed, err := normaliseReadKey(key)
	if err != nil {
		return "", err
	}
	if !isKnownKey(trimmed) {
		return "", fmt.Errorf("%w: %q is not a registered dynamic switch", api.ErrUnknownKey, trimmed)
	}
	return trimmed, nil
}

// isKnownKey is the catalogue of dynamic switches this capability owns. Two
// shapes are accepted, and both are load-bearing for assembly/:
//
//   - the exact product switches consumers reference by constant, plus
//     storage.system, the system-level bucket of the object-storage fallback;
//   - storage.setting.<id>, one storage profile, where the id is non-empty, at
//     most maxStorageSettingIDLength characters and drawn from [a-z0-9_-].
//
// Everything else fails closed as api.ErrUnknownKey: a write must not be able to
// create a row nothing ever reads, and the admin surface must not be able to
// smuggle a key outside the namespace assembly looks in.
func isKnownKey(key string) bool {
	switch key {
	case api.KeyAutoRefundEnabled, api.KeyEmailDomainWhitelist,
		api.KeyAllowUserS3, api.KeySMSEmailRegistration, api.KeyWorkbenchEnabled, storageSystemKey:
		return true
	}
	return isStorageSettingKey(key)
}

// isStorageSettingKey accepts the storage-profile prefix followed by one id.
func isStorageSettingKey(key string) bool {
	id, ok := strings.CutPrefix(key, storageSettingPrefix)
	if !ok || len(id) == 0 || len(id) > maxStorageSettingIDLength {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '_', c == '-':
			continue
		default:
			// Uppercase, a dot (so "storage.setting.a..b" and a dotted suffix both
			// stay out), a slash or a space is a different key shape, not an id.
			return false
		}
	}
	return true
}

// normaliseActor refuses an unattributed governance write: updated_by is the only
// provenance an operator has six months later.
func normaliseActor(actorID string) (string, error) {
	trimmed := strings.TrimSpace(actorID)
	if trimmed == "" {
		return "", fmt.Errorf("%w: actor_id is required", api.ErrInvalidActor)
	}
	if len(trimmed) > maxKeyLength {
		return "", fmt.Errorf("%w: actor_id is longer than %d characters", api.ErrInvalidActor, maxKeyLength)
	}
	return trimmed, nil
}

// normaliseValue applies the built-in structural rule (non-empty, valid, non-null
// JSON) and then the optional injected validator. Both gates run: the column is
// value_json, so a non-JSON row would break every reader.
func normaliseValue(key string, raw json.RawMessage, validate func(string, json.RawMessage) error) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	switch {
	case len(trimmed) == 0:
		return nil, fmt.Errorf("%w: %s has an empty value", api.ErrInvalidValue, key)
	case string(trimmed) == "null":
		return nil, fmt.Errorf("%w: %s is JSON null", api.ErrInvalidValue, key)
	case !json.Valid(trimmed):
		return nil, fmt.Errorf("%w: %s is not valid JSON", api.ErrInvalidValue, key)
	}
	if validate != nil {
		if err := validate(key, trimmed); err != nil {
			return nil, fmt.Errorf("%w: %s rejected by validator: %v", api.ErrInvalidValue, key, err)
		}
	}
	return trimmed, nil
}

// normaliseSnapshotKeys trims, de-duplicates and caps the key list.
func normaliseSnapshotKeys(keys []string) ([]string, error) {
	seen := make(map[string]bool, len(keys))
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		trimmed, err := normaliseReadKey(key)
		if err != nil {
			return nil, err
		}
		if seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	if len(out) > api.MaxSnapshotKeys {
		return nil, fmt.Errorf("%w: at most %d keys per snapshot", api.ErrInvalidKey, api.MaxSnapshotKeys)
	}
	return out, nil
}

// isKeyByte keeps keys identifier-shaped: letters, digits and _ - . :
func isKeyByte(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	case c == '_', c == '-', c == '.', c == ':':
		return true
	}
	return false
}

// storeError classifies a persistence failure so callers never need the driver's
// error strings.
func storeError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrStoreUnavailable) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}

// versionError classifies a failed broadcast. The row is already committed, so
// the error says the notification was lost, not that the write was.
func versionError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrVersionUnavailable) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrVersionUnavailable, err)
}
