package assembly

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	agentgatewayapi "bashart/backend/capability/agentgateway/api"
	assetsapi "bashart/backend/capability/assets/api"
	assetspolicy "bashart/backend/capability/assets/policy"
	identityapi "bashart/backend/capability/identity/api"
	identitypolicy "bashart/backend/capability/identity/policy"
	"bashart/backend/capability/policysettings"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	providerapi "bashart/backend/capability/provider/api"
	providerpolicy "bashart/backend/capability/provider/policy"
	storagequotaapi "bashart/backend/capability/storagequota/api"
	storagequotapolicy "bashart/backend/capability/storagequota/policy"
	taskapi "bashart/backend/capability/task/api"
	taskpolicy "bashart/backend/capability/task/policy"
)

// capabilityPolicySettingSpecs registers the capability-owned runtime policy
// documents in policysettings' construction-time catalogue. The keys come from
// each capability's api constants; defaults, normalization and range validation
// stay in the owning capability's policy package, so the policysettings entries
// only declare the generic JSON document shape and its owner.
func capabilityPolicySettingSpecs() []policysettingsapi.KeySpec {
	return []policysettingsapi.KeySpec{
		{Key: taskapi.KeyTaskPolicy, Kind: "json", Owner: "task"},
		{Key: identityapi.KeyIdentityPolicy, Kind: "json", Owner: "identity"},
		{Key: assetsapi.KeyAssetsPolicy, Kind: "json", Owner: "assets"},
		{Key: providerapi.KeyProviderPolicy, Kind: "json", Owner: "provider"},
		{Key: storagequotaapi.KeyStorageQuotaPolicy, Kind: "json", Owner: "storagequota"},
		{
			Key: identityapi.KeyRequireEmailOnRegister, Kind: "bool",
			Default: json.RawMessage(`false`), Owner: "identity",
		},
		{
			Key: identityapi.KeyVerificationCodeEnabled, Kind: "bool",
			Default: json.RawMessage(`false`), Owner: "identity",
		},
		{
			Key: identityapi.KeyLoginMode, Kind: "json",
			Default: json.RawMessage(`"modal"`), Owner: "identity",
			Validate: validateIdentityLoginMode,
		},
		{
			Key: identityapi.KeyAgreementTitle, Kind: "string",
			Default: json.RawMessage(`""`), Owner: "identity",
			Validate: validateIdentityAgreementTitle,
		},
		{
			Key: identityapi.KeyAgreementContent, Kind: "string",
			Default: json.RawMessage(`""`), Owner: "identity",
			Validate: validateIdentityAgreementContent,
		},
		{
			Key: identityapi.KeyLinuxDOEnabled, Kind: "bool",
			Default: json.RawMessage(`false`), Owner: "identity",
		},
		{
			Key:     agentgatewayapi.KeyAgentPolicy,
			Kind:    "json",
			Owner:   "agentgateway",
			Default: json.RawMessage(`{"max_steps_per_turn":12,"max_tool_calls_per_step":8,"max_queue_per_session":10,"max_queue_per_user":20,"max_tokens_per_step":16384,"max_cost_microcredits":50000,"context_window":131072,"max_read_calls_per_run":20}`),
			Validate: func(raw json.RawMessage) error {
				trimmed := bytes.TrimSpace(raw)
				if len(trimmed) == 0 || trimmed[0] != '{' {
					return fmt.Errorf("must be an agent policy JSON object")
				}
				var doc agentgatewayapi.AgentPolicy
				if err := json.Unmarshal(trimmed, &doc); err != nil {
					return fmt.Errorf("must be an agent policy JSON object")
				}
				checks := []struct {
					name          string
					val, min, max int64
				}{
					{"max_steps_per_turn", int64(doc.MaxStepsPerTurn), int64(agentgatewayapi.MinMaxStepsPerTurn), int64(agentgatewayapi.MaxMaxStepsPerTurn)},
					{"max_tool_calls_per_step", int64(doc.MaxToolCallsPerStep), int64(agentgatewayapi.MinMaxToolCallsPerStep), int64(agentgatewayapi.MaxMaxToolCallsPerStep)},
					{"max_queue_per_session", int64(doc.MaxQueuePerSession), int64(agentgatewayapi.MinMaxQueuePerSession), int64(agentgatewayapi.MaxMaxQueuePerSession)},
					{"max_queue_per_user", int64(doc.MaxQueuePerUser), int64(agentgatewayapi.MinMaxQueuePerUser), int64(agentgatewayapi.MaxMaxQueuePerUser)},
					{"max_tokens_per_step", int64(doc.MaxTokensPerStep), int64(agentgatewayapi.MinMaxTokensPerStep), int64(agentgatewayapi.MaxMaxTokensPerStep)},
					{"max_cost_microcredits", doc.MaxCostMicrocredits, agentgatewayapi.MinMaxCostMicrocredits, agentgatewayapi.MaxMaxCostMicrocredits},
					{"context_window", int64(doc.ContextWindow), int64(agentgatewayapi.MinContextWindow), int64(agentgatewayapi.MaxContextWindow)},
					{"max_read_calls_per_run", int64(doc.MaxReadCallsPerRun), int64(agentgatewayapi.MinMaxReadCallsPerRun), int64(agentgatewayapi.MaxMaxReadCallsPerRun)},
				}
				for _, c := range checks {
					if c.val != 0 && (c.val < c.min || c.val > c.max) {
						return fmt.Errorf("%s must be 0 (absent) or in [%d, %d]", c.name, c.min, c.max)
					}
				}
				return nil
			},
		},
	}
}

// identity login mode closed vocabulary. The owning identity api should own the
// constants once a consumer references them; until then this adapter keeps the
// two values the identity token exchange implements.
const (
	identityLoginModeModal = "modal"
	identityLoginModePage  = "page"
)

// validateIdentityLoginMode accepts the two supported login entry modes.
func validateIdentityLoginMode(raw json.RawMessage) error {
	var mode string
	if err := json.Unmarshal(raw, &mode); err != nil {
		return fmt.Errorf("%w: login mode must be a JSON string", policysettingsapi.ErrInvalidValue)
	}
	switch mode {
	case identityLoginModeModal, identityLoginModePage:
		return nil
	default:
		return fmt.Errorf("%w: login mode must be %q or %q", policysettingsapi.ErrInvalidValue, identityLoginModeModal, identityLoginModePage)
	}
}

// validateIdentityAgreementTitle / validateIdentityAgreementContent delegate the
// rune bounds to the identity/api pure validator (single source of the agreement
// limits); the identity ErrInvalid is classified into the policysettings invalid
// sentinel.
func validateIdentityAgreementTitle(raw json.RawMessage) error {
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return fmt.Errorf("%w: agreement title must be a JSON string", policysettingsapi.ErrInvalidValue)
	}
	if err := (identityapi.AgreementLimits{}).Validate(value, ""); err != nil {
		return fmt.Errorf("%w: %v", policysettingsapi.ErrInvalidValue, err)
	}
	return nil
}

func validateIdentityAgreementContent(raw json.RawMessage) error {
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return fmt.Errorf("%w: agreement content must be a JSON string", policysettingsapi.ErrInvalidValue)
	}
	if err := (identityapi.AgreementLimits{}).Validate("", value); err != nil {
		return fmt.Errorf("%w: %v", policysettingsapi.ErrInvalidValue, err)
	}
	return nil
}

// policyDocumentSettings is the narrow policysettings surface the policy
// document adapters need: one raw read and one revision-guarded write. The
// policysettings module satisfies it verbatim.
type policyDocumentSettings interface {
	Get(ctx context.Context, key string) (policysettingsapi.Setting, bool, error)
	Set(ctx context.Context, actorID, key string, rawJSON json.RawMessage, expectedRevision int64) (policysettingsapi.Setting, error)
}

var _ policyDocumentSettings = (*policysettings.Module)(nil)

// loadPolicyDocument reads one raw policy row and decodes it onto the
// capability-owned DTO. An absent row is the capability's default state at
// revision 0; the capability's policy facade fills its built-in defaults.
func loadPolicyDocument[T any](ctx context.Context, settings policyDocumentSettings, key string) (T, int64, error) {
	var doc T
	setting, ok, err := settings.Get(ctx, key)
	if err != nil {
		return doc, 0, err
	}
	if !ok {
		return doc, 0, nil
	}
	if err := json.Unmarshal(setting.Value, &doc); err != nil {
		return doc, 0, fmt.Errorf("assembly.policy %s: decode: %w", key, err)
	}
	return doc, setting.Revision, nil
}

// savePolicyDocument encodes the capability-owned DTO and forwards the CAS
// write. The returned revision comes from policysettings.
func savePolicyDocument[T any](ctx context.Context, settings policyDocumentSettings, key, actorID string, doc T, expectedRevision int64) (int64, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return 0, fmt.Errorf("assembly.policy %s: encode: %w", key, err)
	}
	stored, err := settings.Set(ctx, actorID, key, raw, expectedRevision)
	if err != nil {
		return 0, err
	}
	return stored.Revision, nil
}

// policyDocumentStore is the single generic adapter over one raw policysettings
// policy document. It holds only the per-document binding (key + built-in
// default); decode, encode, CAS and revision forwarding stay in
// loadPolicyDocument / savePolicyDocument. The capability-specific named types
// below bind this generic core to each capability's PolicyStore port.
type policyDocumentStore[T any] struct {
	policy        policyDocumentSettings
	key           string
	defaultPolicy func() T
}

// Load reads the persisted policy document and its revision.
func (s policyDocumentStore[T]) Load(ctx context.Context) (T, int64, error) {
	return loadPolicyDocument[T](ctx, s.policy, s.key)
}

// Save forwards one normalized policy document under CAS.
func (s policyDocumentStore[T]) Save(ctx context.Context, actorID string, doc T, expectedRevision int64) (int64, error) {
	return savePolicyDocument(ctx, s.policy, s.key, actorID, doc, expectedRevision)
}

// Reset persists the capability's built-in default policy under CAS.
func (s policyDocumentStore[T]) Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return savePolicyDocument(ctx, s.policy, s.key, actorID, s.defaultPolicy(), expectedRevision)
}

// taskPolicyStore binds the generic policyDocumentStore to the task capability's
// PolicyStore port. Wiring sites keep the `&taskPolicyStore{policy: ...}`
// composite literal; the key and built-in default are capability-owned and bound
// here at the adapter edge.
type taskPolicyStore struct {
	policy policyDocumentSettings
}

var _ taskapi.PolicyStore = (*taskPolicyStore)(nil)

func (s *taskPolicyStore) core() policyDocumentStore[taskapi.TaskPolicy] {
	return policyDocumentStore[taskapi.TaskPolicy]{
		policy: s.policy, key: taskapi.KeyTaskPolicy, defaultPolicy: taskpolicy.DefaultPolicy,
	}
}

// Load reads the persisted task policy document and its revision.
func (s *taskPolicyStore) Load(ctx context.Context) (taskapi.TaskPolicy, int64, error) {
	return s.core().Load(ctx)
}

// Save forwards one normalized task policy document under CAS.
func (s *taskPolicyStore) Save(ctx context.Context, actorID string, policy taskapi.TaskPolicy, expectedRevision int64) (int64, error) {
	return s.core().Save(ctx, actorID, policy, expectedRevision)
}

// Reset persists the task capability's built-in default policy under CAS.
func (s *taskPolicyStore) Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return s.core().Reset(ctx, actorID, expectedRevision)
}

// identityPolicyStore binds the generic policyDocumentStore to the identity
// capability's PolicyStore port.
type identityPolicyStore struct {
	policy policyDocumentSettings
}

var _ identityapi.PolicyStore = (*identityPolicyStore)(nil)

func (s *identityPolicyStore) core() policyDocumentStore[identityapi.IdentityPolicy] {
	return policyDocumentStore[identityapi.IdentityPolicy]{
		policy: s.policy, key: identityapi.KeyIdentityPolicy, defaultPolicy: identitypolicy.DefaultPolicy,
	}
}

// Load reads the persisted identity policy document and its revision.
func (s *identityPolicyStore) Load(ctx context.Context) (identityapi.IdentityPolicy, int64, error) {
	return s.core().Load(ctx)
}

// Save forwards one normalized identity policy document under CAS.
func (s *identityPolicyStore) Save(ctx context.Context, actorID string, policy identityapi.IdentityPolicy, expectedRevision int64) (int64, error) {
	return s.core().Save(ctx, actorID, policy, expectedRevision)
}

// Reset persists the identity capability's built-in default policy under CAS.
func (s *identityPolicyStore) Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return s.core().Reset(ctx, actorID, expectedRevision)
}

// assetsPolicyStore binds the generic policyDocumentStore to the assets
// capability's PolicyStore port.
type assetsPolicyStore struct {
	policy policyDocumentSettings
}

var _ assetsapi.PolicyStore = (*assetsPolicyStore)(nil)

func (s *assetsPolicyStore) core() policyDocumentStore[assetsapi.AssetsPolicy] {
	return policyDocumentStore[assetsapi.AssetsPolicy]{
		policy: s.policy, key: assetsapi.KeyAssetsPolicy, defaultPolicy: assetspolicy.DefaultPolicy,
	}
}

// Load reads the persisted assets policy document and its revision.
func (s *assetsPolicyStore) Load(ctx context.Context) (assetsapi.AssetsPolicy, int64, error) {
	return s.core().Load(ctx)
}

// Save forwards one normalized assets policy document under CAS.
func (s *assetsPolicyStore) Save(ctx context.Context, actorID string, policy assetsapi.AssetsPolicy, expectedRevision int64) (int64, error) {
	return s.core().Save(ctx, actorID, policy, expectedRevision)
}

// Reset persists the assets capability's built-in default policy under CAS.
func (s *assetsPolicyStore) Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return s.core().Reset(ctx, actorID, expectedRevision)
}

// providerPolicyStore binds the generic policyDocumentStore to the provider
// capability's PolicyStore port.
type providerPolicyStore struct {
	policy policyDocumentSettings
}

var _ providerapi.PolicyStore = (*providerPolicyStore)(nil)

func (s *providerPolicyStore) core() policyDocumentStore[providerapi.ProviderPolicy] {
	return policyDocumentStore[providerapi.ProviderPolicy]{
		policy: s.policy, key: providerapi.KeyProviderPolicy, defaultPolicy: providerpolicy.DefaultPolicy,
	}
}

// Load reads the persisted provider policy document and its revision.
func (s *providerPolicyStore) Load(ctx context.Context) (providerapi.ProviderPolicy, int64, error) {
	return s.core().Load(ctx)
}

// Save forwards one normalized provider policy document under CAS.
func (s *providerPolicyStore) Save(ctx context.Context, actorID string, policy providerapi.ProviderPolicy, expectedRevision int64) (int64, error) {
	return s.core().Save(ctx, actorID, policy, expectedRevision)
}

// Reset persists the provider capability's built-in default policy under CAS.
func (s *providerPolicyStore) Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return s.core().Reset(ctx, actorID, expectedRevision)
}

// storageQuotaPolicyStore binds the generic policyDocumentStore to the
// storagequota capability's PolicyStore port.
type storageQuotaPolicyStore struct {
	policy policyDocumentSettings
}

var _ storagequotaapi.PolicyStore = (*storageQuotaPolicyStore)(nil)

func (s *storageQuotaPolicyStore) core() policyDocumentStore[storagequotaapi.StorageQuotaPolicy] {
	return policyDocumentStore[storagequotaapi.StorageQuotaPolicy]{
		policy: s.policy, key: storagequotaapi.KeyStorageQuotaPolicy, defaultPolicy: storagequotapolicy.DefaultPolicy,
	}
}

// Load reads the persisted capacity policy document and its revision.
func (s *storageQuotaPolicyStore) Load(ctx context.Context) (storagequotaapi.StorageQuotaPolicy, int64, error) {
	return s.core().Load(ctx)
}

// Save forwards one normalized capacity policy document under CAS.
func (s *storageQuotaPolicyStore) Save(ctx context.Context, actorID string, policy storagequotaapi.StorageQuotaPolicy, expectedRevision int64) (int64, error) {
	return s.core().Save(ctx, actorID, policy, expectedRevision)
}

// Reset persists the storagequota capability's built-in default policy under CAS.
func (s *storageQuotaPolicyStore) Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return s.core().Reset(ctx, actorID, expectedRevision)
}
