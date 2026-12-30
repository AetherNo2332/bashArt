package policysettings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	auditapi "bashart/backend/capability/audit/api"
	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/policy"
	"bashart/backend/capability/policysettings/snapshot"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/outbound"
	"bashart/backend/foundation/tx"
)

// maxKeyLength mirrors what the store column can hold usefully: the type is TEXT,
// but an unbounded key is a typo that would survive forever.
const maxKeyLength = 128

// The object-storage keys. assembly/ reads both shapes through this Module
// (assembly/slice1.go: lookupFromPolicy builds "storage.setting."+id and
// systemLookup builds "storage.system"), and an operator writes them through the
// admin surface, which reaches the same Set. The catalogue accepts exactly the
// two shapes assembly can produce — and nothing looser, because that Set is
// public.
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

// Value kinds a KeySpec may declare.
const (
	kindBool    = "bool"
	kindStrings = "strings"
	kindInt     = "int"
	kindJSON    = "json"
	kindStorage = "storage"
	kindString  = "string"
)

// seedActor is recorded as updated_by on a default row: a seed is a system
// action, not an operator write, so it is never audited.
const seedActor = "system:seed"

// prefixRule is one namespaced family in the catalogue.
type prefixRule struct {
	spec    api.KeySpec
	validID func(string) bool
}

// keyCatalog is the frozen, construction-time key table. It is never mutated
// after New returns: no RegisterKey and no package-level state.
type keyCatalog struct {
	exact    map[string]api.KeySpec
	prefixes []prefixRule
	// builtin marks the keys that came from builtinKeySpecs rather than from
	// Deps.Keys. It only feeds the read-only admin catalogue projection.
	builtin map[string]bool
}

// lookup resolves one key to its definition: an exact key first, then the
// built-in prefix family.
func (c keyCatalog) lookup(key string) (api.KeySpec, bool) {
	if spec, ok := c.exact[key]; ok {
		return spec, true
	}
	for _, rule := range c.prefixes {
		if id, ok := strings.CutPrefix(key, rule.spec.Key); ok && rule.validID(id) {
			return rule.spec, true
		}
	}
	return api.KeySpec{}, false
}

// seedable returns the exact keys that carry a default, in catalogue order.
func (c keyCatalog) seedable() []api.KeySpec {
	specs := make([]api.KeySpec, 0, len(c.exact))
	for _, spec := range c.exact {
		if spec.Default != nil {
			specs = append(specs, spec)
		}
	}
	// Sort by key so a seed run has a deterministic order across builds.
	for i := 1; i < len(specs); i++ {
		for j := i; j > 0 && specs[j].Key < specs[j-1].Key; j-- {
			specs[j], specs[j-1] = specs[j-1], specs[j]
		}
	}
	return specs
}

// builtinKeySpecs is the immutable built-in catalogue: the five product
// switches, the policy composites (feature availability, drawing engine,
// response interception), the system storage bucket and the storage profile
// prefix family. Keys the composition root supplies through Deps.Keys
// (including the S2 workbench image/video switches) are not built in and become
// usable only when a Module is constructed with those specs.
func builtinKeySpecs(p *policy.Policy) []api.KeySpec {
	return []api.KeySpec{
		{Key: api.KeyAutoRefundEnabled, Kind: kindBool, Default: json.RawMessage(`false`), Owner: "billing"},
		{Key: api.KeyEmailDomainWhitelist, Kind: kindStrings, Default: json.RawMessage(`[]`), Owner: "mail"},
		{Key: api.KeyAllowUserS3, Kind: kindBool, Default: json.RawMessage(`false`), Owner: "assets"},
		{Key: api.KeySMSEmailRegistration, Kind: kindBool, Default: json.RawMessage(`false`), Owner: "identity"},
		{Key: api.KeyWorkbenchEnabled, Kind: kindBool, Default: json.RawMessage(`false`), Owner: "workbench"},
		{Key: api.KeyFeatureAvailability, Kind: kindJSON, Default: p.DefaultFeatureAvailability(), Validate: p.ValidateFeatureAvailability, Owner: "policysettings"},
		{Key: api.KeyDrawingEngine, Kind: kindJSON, Default: p.DefaultDrawingEngine(), Validate: p.ValidateDrawingEngine, Owner: "policysettings"},
		{Key: api.KeyResponseInterception, Kind: kindJSON, Default: p.DefaultInterception(), Validate: p.ValidateInterception, Owner: "policysettings"},
		{Key: api.KeyLinuxDOConfig, Kind: kindJSON, Validate: validateLinuxDOConfig, Owner: "identity"},
		{Key: api.KeySiteAppearance, Kind: kindJSON, Validate: validateAppearance, Owner: "policysettings"},
		{Key: storageSystemKey, Kind: kindStorage, Owner: "assets"},
		{Key: storageSettingPrefix, Prefix: true, Kind: kindStorage, Owner: "assets"},
	}
}

// buildCatalog merges the built-in definitions with the caller's extra keys and
// validates every entry once, at construction.
func buildCatalog(custom []api.KeySpec, p *policy.Policy) (keyCatalog, error) {
	catalog := keyCatalog{exact: map[string]api.KeySpec{}, builtin: map[string]bool{}}
	for _, spec := range builtinKeySpecs(p) {
		if err := validateSpecShape(spec, true); err != nil {
			return keyCatalog{}, fmt.Errorf("policysettings: built-in key %q: %w", spec.Key, err)
		}
		catalog.builtin[spec.Key] = true
		if spec.Prefix {
			catalog.prefixes = append(catalog.prefixes, prefixRule{spec: spec, validID: isStorageSettingID})
			continue
		}
		if err := validateDefault(spec); err != nil {
			return keyCatalog{}, fmt.Errorf("policysettings: built-in key %q: %w", spec.Key, err)
		}
		catalog.exact[spec.Key] = spec
	}
	for _, spec := range custom {
		spec.Key = strings.TrimSpace(spec.Key)
		if spec.Prefix {
			return keyCatalog{}, fmt.Errorf("policysettings: custom key %q: prefix families are built-in only", spec.Key)
		}
		if err := validateSpecShape(spec, false); err != nil {
			return keyCatalog{}, fmt.Errorf("policysettings: custom key %q: %w", spec.Key, err)
		}
		if _, exists := catalog.exact[spec.Key]; exists {
			return keyCatalog{}, fmt.Errorf("policysettings: custom key %q would override a built-in key", spec.Key)
		}
		if _, ok := catalog.lookup(spec.Key); ok {
			return keyCatalog{}, fmt.Errorf("policysettings: custom key %q falls inside a built-in prefix family", spec.Key)
		}
		if err := validateDefault(spec); err != nil {
			return keyCatalog{}, fmt.Errorf("policysettings: custom key %q: %w", spec.Key, err)
		}
		catalog.exact[spec.Key] = spec
	}
	return catalog, nil
}

// validateSpecShape checks the declaration itself: key shape, known kind and
// (for custom keys) that the prefix flag is false.
func validateSpecShape(spec api.KeySpec, builtin bool) error {
	if spec.Key == "" {
		return fmt.Errorf("%w: key is empty", api.ErrInvalidKey)
	}
	if len(spec.Key) > maxKeyLength {
		return fmt.Errorf("%w: key is longer than %d characters", api.ErrInvalidKey, maxKeyLength)
	}
	for i := 0; i < len(spec.Key); i++ {
		if !isKeyByte(spec.Key[i]) {
			return fmt.Errorf("%w: %q contains an illegal character", api.ErrInvalidKey, spec.Key)
		}
	}
	if spec.Prefix {
		if !builtin || !strings.HasSuffix(spec.Key, ".") {
			return fmt.Errorf("%w: a prefix family key must be a built-in namespace ending in '.'", api.ErrInvalidKey)
		}
	} else if strings.HasSuffix(spec.Key, ".") {
		return fmt.Errorf("%w: only a prefix family key may end in '.'", api.ErrInvalidKey)
	}
	if !isKnownKind(spec.Kind) {
		return fmt.Errorf("%w: kind %q is not one of bool, strings, int, json, storage", api.ErrInvalidValue, spec.Kind)
	}
	return nil
}

func validateDefault(spec api.KeySpec) error {
	if spec.Default == nil {
		return nil
	}
	if _, err := normaliseValue(spec, spec.Default); err != nil {
		return fmt.Errorf("default rejected: %w", err)
	}
	return nil
}

func isKnownKind(kind string) bool {
	switch kind {
	case kindBool, kindStrings, kindInt, kindJSON, kindStorage, kindString:
		return true
	}
	return false
}

// Module is the dynamic strategy and limit centre. Its state is the injected
// dependency statement plus the catalogue frozen at construction: no cached
// snapshot, no "loaded" flag and no in-process switch table, so two Modules
// over one table are interchangeable.
type Module struct {
	deps    api.Deps
	catalog keyCatalog
	policy  *policy.Policy
}

// New is the only constructor of the capability.
//
// The persistent port, the clock and the audit recorder are required: a write
// that cannot be attributed must fail closed at wiring time. The key catalogue
// (built-in + deps.Keys) is validated and frozen here; there is no runtime
// registration.
func New(deps api.Deps) (*Module, error) {
	if deps.Values == nil {
		return nil, errclass.NewError(errclass.ClassInternal, "policysettings.wiring", "api.Deps.Values is required")
	}
	if deps.Now == nil {
		return nil, errclass.NewError(errclass.ClassInternal, "policysettings.wiring", "api.Deps.Now is required")
	}
	if deps.Audit == nil {
		return nil, errclass.NewError(errclass.ClassInternal, "policysettings.wiring", "api.Deps.Audit is required")
	}
	policyFacade, err := policy.New(policy.Deps{})
	if err != nil {
		return nil, errclass.Wrap(errclass.ClassInternal, "policysettings.wiring", "policy composites wiring failed", err)
	}
	catalog, err := buildCatalog(deps.Keys, policyFacade)
	if err != nil {
		return nil, errclass.Wrap(errclass.ClassInternal, "policysettings.wiring", "invalid key catalogue", err)
	}
	return &Module{deps: deps, catalog: catalog, policy: policyFacade}, nil
}

// KeyCatalog projects the frozen key catalogue onto read-only descriptors in
// key order: every exact key and every built-in prefix family, with the built-in
// flag derived from construction. It never reads a stored row, so no policy
// value (and no credential) can leave through this axis; the only default it
// reports is the KeySpec seed default itself.
func (m *Module) KeyCatalog() []api.KeyDescriptor {
	out := make([]api.KeyDescriptor, 0, len(m.catalog.exact)+len(m.catalog.prefixes))
	for _, spec := range m.catalog.exact {
		out = append(out, keyDescriptorOf(spec, m.catalog.builtin[spec.Key]))
	}
	for _, rule := range m.catalog.prefixes {
		out = append(out, keyDescriptorOf(rule.spec, m.catalog.builtin[rule.spec.Key]))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// keyDescriptorOf projects one catalogue entry onto its wire descriptor. The
// validator function is deliberately dropped: it is not serialisable metadata.
func keyDescriptorOf(spec api.KeySpec, builtin bool) api.KeyDescriptor {
	descriptor := api.KeyDescriptor{
		Key:     spec.Key,
		Kind:    spec.Kind,
		Prefix:  spec.Prefix,
		Builtin: builtin,
		Owner:   spec.Owner,
	}
	if spec.Default != nil {
		descriptor.Default = append(json.RawMessage(nil), spec.Default...)
	}
	return descriptor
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

// Set validates, stores and audits one dynamic switch.
//
// The order is deliberate: actor, key, value and revision are validated before
// the store is called (a rejected write leaves no row and no audit row). The
// store performs the revision CAS and appends the audit entry through the
// same transaction callback, so a failed audit rolls the value write back.
func (m *Module) Set(ctx context.Context, actorID, key string, rawJSON json.RawMessage, expectedRevision int64) (api.Setting, error) {
	actor, err := normaliseActor(actorID)
	if err != nil {
		return api.Setting{}, err
	}
	settingKey, err := normaliseReadKey(key)
	if err != nil {
		return api.Setting{}, err
	}
	spec, ok := m.catalog.lookup(settingKey)
	if !ok {
		return api.Setting{}, fmt.Errorf("%w: %q is not a registered dynamic switch", api.ErrUnknownKey, settingKey)
	}
	value, err := normaliseValue(spec, rawJSON)
	if err != nil {
		return api.Setting{}, err
	}
	if settingKey == api.KeyLinuxDOConfig {
		enabled := m.linuxDOEnabled(ctx)
		if err := validateLinuxDOConfigURLs(value, enabled); err != nil {
			return api.Setting{}, err
		}
		value, err = m.keepStoredLinuxDOSecret(ctx, value)
		if err != nil {
			return api.Setting{}, err
		}
	}
	if expectedRevision < 0 {
		return api.Setting{}, fmt.Errorf("%w: expected_revision must be >= 0", api.ErrInvalidValue)
	}
	now := m.deps.Now().UTC()
	nextRevision := expectedRevision + 1
	requestID := ""
	if m.deps.NewID != nil {
		requestID, err = m.deps.NewID()
		if err != nil {
			return api.Setting{}, err
		}
	}
	setting := api.Setting{
		Key:       settingKey,
		Value:     value,
		UpdatedBy: actor,
		CreatedAt: now,
		UpdatedAt: now,
		Revision:  nextRevision,
	}
	then := func(txn tx.Tx) error {
		return m.deps.Audit.AppendTx(ctx, txn, auditapi.Entry{
			ActorUserID: actor,
			Action:      "policysettings.set",
			TargetType:  "system_setting",
			TargetID:    settingKey,
			Summary:     fmt.Sprintf("set %s revision %d", settingKey, nextRevision),
			RequestID:   requestID,
			TraceID:     requestID,
			Metadata: map[string]string{
				"key":      settingKey,
				"revision": strconv.FormatInt(nextRevision, 10),
			},
		})
	}
	stored, err := m.deps.Values.Set(ctx, setting, expectedRevision, then)
	if err != nil {
		if errors.Is(err, api.ErrRevisionConflict) {
			return api.Setting{}, err
		}
		return api.Setting{}, storeError(err)
	}
	return stored, nil
}

// ResetAppearance deletes the site_appearance row, restoring the fail-closed
// empty appearance projection. It never writes a default copy: a missing or
// bad row already reads as the empty appearance through PublicAppearance. The
// deletion and its audit entry commit or roll back together; a missing row is
// ErrMissingKey.
func (m *Module) ResetAppearance(ctx context.Context, actorID string) error {
	actor, err := normaliseActor(actorID)
	if err != nil {
		return err
	}
	if m.deps.Reset == nil {
		return fmt.Errorf("%w: reset persistence port is not configured", api.ErrStoreUnavailable)
	}
	requestID := ""
	if m.deps.NewID != nil {
		requestID, err = m.deps.NewID()
		if err != nil {
			return fmt.Errorf("%w: mint audit correlation id: %v", api.ErrStoreUnavailable, err)
		}
	}
	then := func(txn tx.Tx) error {
		return m.deps.Audit.AppendTx(ctx, txn, auditapi.Entry{
			ActorUserID: actor,
			Action:      "policysettings.reset",
			TargetType:  "system_setting",
			TargetID:    api.KeySiteAppearance,
			Summary:     "reset appearance to default",
			RequestID:   requestID,
			TraceID:     requestID,
			Metadata: map[string]string{
				"key": api.KeySiteAppearance,
			},
		})
	}
	if err := m.deps.Reset.Delete(ctx, api.KeySiteAppearance, then); err != nil {
		if errors.Is(err, api.ErrMissingKey) {
			return err
		}
		return storeError(err)
	}
	return nil
}

// SeedDefaults inserts one row for every catalogue key that declares a default,
// creating only keys that are absent: an administrator's value is never
// overwritten and a second run inserts nothing. Seeding is a system action, so
// it is not audited.
func (m *Module) SeedDefaults(ctx context.Context) (int, error) {
	now := m.deps.Now().UTC()
	inserted := 0
	for _, spec := range m.catalog.seedable() {
		ok, err := m.deps.Values.Seed(ctx, api.Setting{
			Key:       spec.Key,
			Value:     append(json.RawMessage(nil), spec.Default...),
			UpdatedBy: seedActor,
			CreatedAt: now,
			UpdatedAt: now,
			Revision:  1,
		})
		if err != nil {
			return inserted, storeError(err)
		}
		if ok {
			inserted++
		}
	}
	return inserted, nil
}

// Snapshot reads several keys in one round trip.
func (m *Module) Snapshot(ctx context.Context, keys []string) (api.PolicysettingsSnapshot, error) {
	normalised, err := normaliseSnapshotKeys(keys)
	if err != nil {
		return api.PolicysettingsSnapshot{}, err
	}
	if len(normalised) == 0 {
		return api.PolicysettingsSnapshot{Values: map[string]json.RawMessage{}}, nil
	}
	rows, err := m.deps.Values.Snapshot(ctx, normalised)
	if err != nil {
		return api.PolicysettingsSnapshot{}, storeError(err)
	}
	values := make(map[string]json.RawMessage, len(rows))
	for key, row := range rows {
		values[key] = row.Value
	}
	return api.PolicysettingsSnapshot{Values: values}, nil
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

// FeatureAvailability reads the composite surface switches. A missing row
// fails closed (ErrMissingKey), and a corrupt row fails closed as
// ErrInvalidValue — never a zero "all disabled" struct.
func (m *Module) FeatureAvailability(ctx context.Context) (policy.FeatureAvailability, error) {
	setting, ok, err := m.deps.Values.Get(ctx, api.KeyFeatureAvailability)
	if err != nil {
		return policy.FeatureAvailability{}, storeError(err)
	}
	if !ok {
		return policy.FeatureAvailability{}, fmt.Errorf("%w: %s has no row", api.ErrMissingKey, api.KeyFeatureAvailability)
	}
	return m.policy.DecodeFeatureAvailability(setting.Value)
}

// DrawingEngine reads the default canvas editor engine. A missing or malformed
// row fails closed to the open-source excalidraw default; a store failure still
// surfaces so the caller never reads a silently guessed engine.
func (m *Module) DrawingEngine(ctx context.Context) (string, error) {
	setting, ok, err := m.deps.Values.Get(ctx, api.KeyDrawingEngine)
	if err != nil {
		return "", storeError(err)
	}
	if !ok {
		return policy.EngineExcalidraw, nil
	}
	value, err := m.policy.DecodeDrawingEngine(setting.Value)
	if err != nil {
		return policy.EngineExcalidraw, nil
	}
	return value.DefaultEngine, nil
}

// Interception reads the response-text replacement rules. A missing or
// malformed row fails closed to a disabled switch with an empty rule list, so
// no upstream text is ever rewritten by a half-decoded configuration; a store
// failure still surfaces.
func (m *Module) Interception(ctx context.Context) (policy.InterceptionSetting, error) {
	disabled := policy.InterceptionSetting{Enabled: false, Rules: []policy.InterceptionRule{}}
	setting, ok, err := m.deps.Values.Get(ctx, api.KeyResponseInterception)
	if err != nil {
		return disabled, storeError(err)
	}
	if !ok {
		return disabled, nil
	}
	value, err := m.policy.DecodeInterception(setting.Value)
	if err != nil {
		return disabled, nil
	}
	return value, nil
}

// PublicAppearance projects the site_appearance package onto the public-safe
// DTO. A missing row is an empty appearance, not a failure; a malformed row is
// ErrInvalidValue so a second instance never serves a half-decoded brand.
func (m *Module) PublicAppearance(ctx context.Context) (api.PublicAppearance, error) {
	setting, ok, err := m.deps.Values.Get(ctx, api.KeySiteAppearance)
	if err != nil {
		return api.PublicAppearance{}, storeError(err)
	}
	if !ok {
		return api.PublicAppearance{}, nil
	}
	var value api.PublicAppearance
	if err := json.Unmarshal(setting.Value, &value); err != nil {
		return api.PublicAppearance{}, fmt.Errorf("%w: appearance is not a valid object", api.ErrInvalidValue)
	}
	return value, nil
}

// WelcomeEnabled reads the welcome-page gate. The single source of truth is
// `feature_availability.welcomeEnabled`; there is no separate welcome.enabled
// key (pre-launch, no legacy compatibility layer). A missing or malformed
// feature row fails closed (disabled) instead of reading as true; a store
// failure still surfaces.
func (m *Module) WelcomeEnabled(ctx context.Context) (bool, error) {
	availability, err := m.FeatureAvailability(ctx)
	if errors.Is(err, api.ErrMissingKey) || errors.Is(err, api.ErrInvalidValue) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return availability.WelcomeEnabled, nil
}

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

// isStorageSettingID accepts the storage-profile suffix: non-empty, at most
// maxStorageSettingIDLength characters drawn from [a-z0-9_-].
func isStorageSettingID(id string) bool {
	if len(id) == 0 || len(id) > maxStorageSettingIDLength {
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

// normaliseValue applies the structural rule (non-empty, valid, non-null JSON),
// the key's built-in kind validator and any extra Validate gate the KeySpec
// declared. All three run: a custom validator never relaxes the column's shape.
func normaliseValue(spec api.KeySpec, raw json.RawMessage) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	key := spec.Key
	switch {
	case len(trimmed) == 0:
		return nil, fmt.Errorf("%w: %s has an empty value", api.ErrInvalidValue, key)
	case string(trimmed) == "null":
		return nil, fmt.Errorf("%w: %s is JSON null", api.ErrInvalidValue, key)
	case !json.Valid(trimmed):
		return nil, fmt.Errorf("%w: %s is not valid JSON", api.ErrInvalidValue, key)
	}
	if err := validateKind(spec.Kind, trimmed); err != nil {
		return nil, fmt.Errorf("%w: %s %v", api.ErrInvalidValue, key, err)
	}
	if spec.Validate != nil {
		if err := spec.Validate(trimmed); err != nil {
			return nil, fmt.Errorf("%w: %s rejected by validator: %v", api.ErrInvalidValue, key, err)
		}
	}
	return trimmed, nil
}

// validateKind enforces the value shape/domain declared by KeySpec.Kind.
func validateKind(kind string, raw json.RawMessage) error {
	switch kind {
	case kindBool:
		var v bool
		if err := json.Unmarshal(raw, &v); err != nil {
			return errors.New("must be a JSON boolean")
		}
		return nil
	case kindStrings:
		var values []string
		if err := json.Unmarshal(raw, &values); err != nil {
			return errors.New("must be a JSON array of strings")
		}
		for i, v := range values {
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("must not contain an empty string (element %d)", i)
			}
		}
		return nil
	case kindInt:
		var v int64
		if err := json.Unmarshal(raw, &v); err != nil {
			return errors.New("must be a JSON integer")
		}
		return nil
	case kindJSON:
		return nil
	case kindStorage:
		return validateStorage(raw)
	case kindString:
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return errors.New("must be a JSON string")
		}
		return nil
	default:
		return fmt.Errorf("has unknown kind %q", kind)
	}
}

// validateStorage accepts the platform storage configuration shape: the legacy
// {bucket, endpoint, cdn_base_url} object and the extended driver/credential
// shape decoded into api.PlatformStorageConfig. Unknown fields are refused
// rather than silently dropped, and a secret field may only reach the table as
// an enc:v1: sealed token; plaintext secrets are sealed by the typed Save axis
// through the injected codec, never written raw here.
func validateStorage(raw json.RawMessage) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var value api.PlatformStorageConfig
	if err := dec.Decode(&value); err != nil {
		return fmt.Errorf("must be a storage object: %v", err)
	}
	if strings.TrimSpace(value.Bucket) == "" {
		return errors.New("bucket is required")
	}
	if err := rejectPlaintextSecrets(value); err != nil {
		return err
	}
	return nil
}

// linuxDOConfigValue is the decoded Linux.do connection row. The client secret
// is read to decide "configured" but never projected back onto the public snapshot.
type linuxDOConfigValue struct {
	ClientAuthMethod string `json:"client_auth_method"`
	ClientID         string `json:"client_id"`
	ClientSecret     string `json:"client_secret"`
	AuthorizationURL string `json:"authorization_url"`
	TokenURL         string `json:"token_url"`
	UserInfoURL      string `json:"user_info_url"`
	RedirectURL      string `json:"redirect_url"`
	Scopes           string `json:"scopes"`
	SubjectField     string `json:"subject_field"`
	UsernameField    string `json:"username_field"`
	DisplayNameField string `json:"display_name_field"`
	EmailField       string `json:"email_field"`
	AvatarField      string `json:"avatar_field"`
}

// validateLinuxDOConfig gates the Linux.do connection shape: an unknown field
// is refused, and client_auth_method is one of the two methods the identity
// token exchange implements. The four upstream URLs are required only when
// the federated-login switch is enabled; a disabled integration may save a
// partial object (S3).
func validateLinuxDOConfig(raw json.RawMessage) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var value linuxDOConfigValue
	if err := dec.Decode(&value); err != nil {
		return fmt.Errorf("must be a Linux.do connection object: %v", err)
	}
	// client_auth_method is optional (empty means client_secret_post); when set
	// it must be one of the two methods the identity token exchange implements.
	switch strings.TrimSpace(value.ClientAuthMethod) {
	case "", "client_secret_post", "client_secret_basic":
	default:
		return fmt.Errorf("client_auth_method must be client_secret_post or client_secret_basic")
	}
	return nil
}

// validateLinuxDOConfigURLs enforces the four non-empty upstream URLs only
// when the Linux.do federated login is enabled. With the switch off a partial
// object saves; the runtime reader still fails closed on a half-configured
// enabled connection.
func validateLinuxDOConfigURLs(raw json.RawMessage, enabled bool) error {
	if !enabled {
		return nil
	}
	var value linuxDOConfigValue
	if err := json.Unmarshal(raw, &value); err != nil {
		return fmt.Errorf("%w: linuxdo_oauth must be a JSON object", api.ErrInvalidValue)
	}
	for field, name := range map[string]string{
		"authorization_url": value.AuthorizationURL,
		"token_url":         value.TokenURL,
		"user_info_url":     value.UserInfoURL,
		"redirect_url":      value.RedirectURL,
	} {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("%w: %s is required when linuxdo_enabled is true", api.ErrInvalidValue, field)
		}
	}
	return nil
}

// linuxDOEnabled reads the federated-login switch fail-closed: a missing or
// malformed row counts as disabled, so a partial connection may be saved.
func (m *Module) linuxDOEnabled(ctx context.Context) bool {
	enabled, err := m.Feature(ctx, identityapi.KeyLinuxDOEnabled)
	return err == nil && enabled
}

// keepStoredLinuxDOSecret backs the "never echoed, blank keeps it" contract of
// the administrator form. The admin read axis projects the connection only as
// has_client_secret, so an ordinary save arrives without client_secret (or with
// an empty one): in that case the secret already stored is carried over instead
// of being erased. A submitted non-empty secret replaces the stored one.
//
// The merge happens before the revision CAS. Reading first is safe: the store
// rejects the write as ErrRevisionConflict when the row moved between the read
// and the write, so a concurrent secret change is never silently overwritten.
// A store failure surfaces as ErrStoreUnavailable rather than dropping the
// secret to keep the write going.
func (m *Module) keepStoredLinuxDOSecret(ctx context.Context, submitted json.RawMessage) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(submitted, &fields); err != nil {
		return nil, fmt.Errorf("%w: %s must be a JSON object", api.ErrInvalidValue, api.KeyLinuxDOConfig)
	}
	if requested, ok := fields["client_secret"]; ok {
		var secret string
		if err := json.Unmarshal(requested, &secret); err == nil && strings.TrimSpace(secret) != "" {
			// An explicit non-empty secret replaces the stored one.
			return submitted, nil
		}
	}
	existing, ok, err := m.deps.Values.Get(ctx, api.KeyLinuxDOConfig)
	if err != nil {
		return nil, storeError(err)
	}
	if !ok {
		return submitted, nil
	}
	var stored map[string]json.RawMessage
	if err := json.Unmarshal(existing.Value, &stored); err != nil {
		// A corrupt row cannot lend a secret; the submitted value still passes
		// its own validation and can repair the row under the same CAS.
		return submitted, nil
	}
	secret, ok := stored["client_secret"]
	if !ok {
		return submitted, nil
	}
	var secretText string
	if err := json.Unmarshal(secret, &secretText); err != nil || strings.TrimSpace(secretText) == "" {
		return submitted, nil
	}
	fields["client_secret"] = secret
	merged, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("%w: %s could not be merged", api.ErrInvalidValue, api.KeyLinuxDOConfig)
	}
	return merged, nil
}

// maxAppearanceTextLength bounds one free-form appearance string field.
const maxAppearanceTextLength = 500

// Appearance update announcement ceilings, aligned with the observable release
// notes capability carried by the site appearance axis.
const (
	maxAppearanceUpdatesReleases     = 30
	maxAppearanceUpdateBlocks        = 50
	maxAppearanceUpdateIDLength     = 80
	maxAppearanceUpdateVersionLength = 40
	maxAppearanceUpdateTitleLength   = 100
	maxAppearanceUpdateCaptionLength = 200
	maxAppearanceUpdateTextLength    = 10000
	maxAppearanceUpdateMediaLength   = maxAppearanceTextLength
	maxAppearanceUpdateTotalBytes    = 200_000
)

// Appearance update block closed vocabularies. They are validator-internal: the
// DTO fields stay plain strings on the wire; the vocab is not re-exported from
// api/ (G5-PS-API-FREEZE).
const (
	updateBlockTypeText   = "text"
	updateBlockTypeImage  = "image"
	updateBlockTypeVideo  = "video"
	updateBlockLayoutFull = "full"
	updateBlockLayoutHalf = "half"
)

// validateAppearance gates the site_appearance JSON shape: an object whose
// known string fields fit the length ceiling; booleans stay booleans. Unknown
// fields are refused so an appearance write cannot silently drop a typo.
func validateAppearance(raw json.RawMessage) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var value api.PublicAppearance
	if err := dec.Decode(&value); err != nil {
		return fmt.Errorf("must be an appearance object: %v", err)
	}
	for _, text := range []string{
		value.BrandName, value.LoginTitle, value.LoginDescription,
		value.LogoLight, value.LogoDark, value.LoginVideo, value.LoginPoster,
		value.SeoTitle, value.SeoDescription, value.SeoKeywords, value.FooterCopyright,
		value.IcpNumber, value.PurchaseLink,
	} {
		if len(text) > maxAppearanceTextLength {
			return fmt.Errorf("text fields are at most %d characters", maxAppearanceTextLength)
		}
	}
	// purchaseLink is an outbound wallet entry: it must be an https URL (A3).
	if strings.TrimSpace(value.PurchaseLink) != "" {
		if _, err := outbound.CheckURL(strings.TrimSpace(value.PurchaseLink), outbound.Policy{AllowPrivate: true}); err != nil {
			return fmt.Errorf("%w: purchase_link must be an https URL", api.ErrInvalidValue)
		}
	}
	return validateAppearanceUpdates(value.Updates)
}

// validateAppearanceUpdates gates the release-notes sub-structure: release and
// block ids are unique, versions are unique, block types and layouts stay in
// their closed vocabularies, and every block carries the fields its type
// requires. The check fails closed on duplicates, unknown types and over-limit
// content; it never trims or rewrites the submitted value.
func validateAppearanceUpdates(u api.AppearanceUpdateAnnouncement) error {
	if len(u.Releases) > maxAppearanceUpdatesReleases {
		return fmt.Errorf("updates: at most %d releases", maxAppearanceUpdatesReleases)
	}
	currentVersion := strings.TrimSpace(u.CurrentVersion)
	if len(currentVersion) > maxAppearanceUpdateVersionLength {
		return fmt.Errorf("updates: current_version is at most %d characters", maxAppearanceUpdateVersionLength)
	}
	releaseIDs := map[string]bool{}
	versions := map[string]bool{}
	blockIDs := map[string]bool{}
	totalBytes := 0
	currentFound := false
	for ri := range u.Releases {
		r := u.Releases[ri]
		id := strings.TrimSpace(r.ID)
		if id == "" || len(id) > maxAppearanceUpdateIDLength {
			return fmt.Errorf("updates: release id is 1 to %d characters (release %d)", maxAppearanceUpdateIDLength, ri)
		}
		if releaseIDs[id] {
			return fmt.Errorf("updates: release id %q is duplicated", id)
		}
		releaseIDs[id] = true

		version := strings.TrimSpace(r.Version)
		if version == "" || len(version) > maxAppearanceUpdateVersionLength {
			return fmt.Errorf("updates: release version is 1 to %d characters (release %d)", maxAppearanceUpdateVersionLength, ri)
		}
		if versions[version] {
			return fmt.Errorf("updates: release version %q is duplicated", version)
		}
		versions[version] = true
		if version == currentVersion {
			currentFound = true
		}
		if len(strings.TrimSpace(r.Title)) > maxAppearanceUpdateTitleLength {
			return fmt.Errorf("updates: release title is at most %d characters (release %d)", maxAppearanceUpdateTitleLength, ri)
		}
		if date := strings.TrimSpace(r.Date); date != "" {
			if _, err := time.Parse("2006-01-02", date); err != nil {
				return fmt.Errorf("updates: release date must be YYYY-MM-DD (release %d)", ri)
			}
		}
		if len(r.Blocks) == 0 || len(r.Blocks) > maxAppearanceUpdateBlocks {
			return fmt.Errorf("updates: release %d has 1 to %d blocks", ri, maxAppearanceUpdateBlocks)
		}
		for bi := range r.Blocks {
			b := r.Blocks[bi]
			blockID := strings.TrimSpace(b.ID)
			if blockID == "" || len(blockID) > maxAppearanceUpdateIDLength {
				return fmt.Errorf("updates: block id is 1 to %d characters (release %d, block %d)", maxAppearanceUpdateIDLength, ri, bi)
			}
			if blockIDs[blockID] {
				return fmt.Errorf("updates: block id %q is duplicated", blockID)
			}
			blockIDs[blockID] = true

			switch b.Type {
			case updateBlockTypeText:
				if strings.TrimSpace(b.Text) == "" {
					return fmt.Errorf("updates: text block requires a body (release %d, block %d)", ri, bi)
				}
				if strings.TrimSpace(b.MediaURL) != "" {
					return fmt.Errorf("updates: text block must not carry a media URL (release %d, block %d)", ri, bi)
				}
			case updateBlockTypeImage, updateBlockTypeVideo:
				if strings.TrimSpace(b.MediaURL) == "" {
					return fmt.Errorf("updates: %s block requires a media URL (release %d, block %d)", b.Type, ri, bi)
				}
				if strings.TrimSpace(b.Text) != "" {
					return fmt.Errorf("updates: %s block must not carry a body (release %d, block %d)", b.Type, ri, bi)
				}
			default:
				return fmt.Errorf("updates: block type must be text, image or video (release %d, block %d)", ri, bi)
			}
			if layout := strings.TrimSpace(b.Layout); layout != "" &&
				layout != updateBlockLayoutFull && layout != updateBlockLayoutHalf {
				return fmt.Errorf("updates: block layout must be full or half (release %d, block %d)", ri, bi)
			}
			if len(b.Text) > maxAppearanceUpdateTextLength {
				return fmt.Errorf("updates: block body is at most %d characters (release %d, block %d)", maxAppearanceUpdateTextLength, ri, bi)
			}
			if len(b.Caption) > maxAppearanceUpdateCaptionLength {
				return fmt.Errorf("updates: block caption is at most %d characters (release %d, block %d)", maxAppearanceUpdateCaptionLength, ri, bi)
			}
			if len(b.MediaURL) > maxAppearanceUpdateMediaLength {
				return fmt.Errorf("updates: block media URL is at most %d characters (release %d, block %d)", maxAppearanceUpdateMediaLength, ri, bi)
			}
			totalBytes += len(b.Text) + len(b.Caption)
		}
	}
	if u.Enabled {
		if len(u.Releases) == 0 {
			return fmt.Errorf("updates: an enabled announcement requires at least one release")
		}
		if currentVersion == "" || !currentFound {
			return fmt.Errorf("updates: current_version must match one of the listed releases")
		}
	}
	if totalBytes > maxAppearanceUpdateTotalBytes {
		return fmt.Errorf("updates: total announcement content is at most %d bytes", maxAppearanceUpdateTotalBytes)
	}
	return nil
}

// LinuxDOConfig reads the administrator-safe Linux.do projection. The client
// secret is never projected: only HasClientSecret reports whether one is set.
func (m *Module) LinuxDOConfig(ctx context.Context) (api.LinuxDOConfig, error) {
	connection, err := m.LinuxDOConnection(ctx)
	if err != nil {
		return api.LinuxDOConfig{}, err
	}
	return connection.LinuxDOConfig, nil
}

// LinuxDOConnection reads the runtime Linux.do connection including the stored
// client secret. It exists separately from the administrator-safe projection so
// the composition root can hand the secret to the identity runtime for token
// endpoint client authentication without the admin read axis ever echoing it.
// A missing row is ErrMissingKey, a malformed row ErrInvalidValue and a store
// failure ErrStoreUnavailable; it never falls back to a partial connection.
func (m *Module) LinuxDOConnection(ctx context.Context) (api.LinuxDOConnection, error) {
	setting, ok, err := m.deps.Values.Get(ctx, api.KeyLinuxDOConfig)
	if err != nil {
		return api.LinuxDOConnection{}, storeError(err)
	}
	if !ok {
		return api.LinuxDOConnection{}, fmt.Errorf("%w: %s has no row", api.ErrMissingKey, api.KeyLinuxDOConfig)
	}
	var value linuxDOConfigValue
	if err := json.Unmarshal(setting.Value, &value); err != nil {
		return api.LinuxDOConnection{}, fmt.Errorf("%w: %s is not a Linux.do connection object", api.ErrInvalidValue, api.KeyLinuxDOConfig)
	}
	return api.LinuxDOConnection{
		LinuxDOConfig: api.LinuxDOConfig{
			ClientAuthMethod: value.ClientAuthMethod,
			ClientID:         value.ClientID,
			HasClientSecret:  strings.TrimSpace(value.ClientSecret) != "",
			AuthorizationURL: value.AuthorizationURL,
			TokenURL:         value.TokenURL,
			UserInfoURL:      value.UserInfoURL,
			RedirectURL:      value.RedirectURL,
			Scopes:           value.Scopes,
			SubjectField:     value.SubjectField,
			UsernameField:    value.UsernameField,
			DisplayNameField: value.DisplayNameField,
			EmailField:       value.EmailField,
			AvatarField:      value.AvatarField,
		},
		ClientSecret: value.ClientSecret,
	}, nil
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
