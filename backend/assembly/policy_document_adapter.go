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

// taskPolicyStore adapts the raw task.policy document in policysettings to the
// task capability's PolicyStore port. It is a thin JSON mapping plus forwarding:
// defaults, normalization and validation stay in capability/task/policy.
type taskPolicyStore struct {
	policy policyDocumentSettings
}

var _ taskapi.PolicyStore = (*taskPolicyStore)(nil)

// Load reads the persisted task policy document and its revision.
func (s *taskPolicyStore) Load(ctx context.Context) (taskapi.TaskPolicy, int64, error) {
	return loadPolicyDocument[taskapi.TaskPolicy](ctx, s.policy, taskapi.KeyTaskPolicy)
}

// Save forwards one normalized task policy document under CAS.
func (s *taskPolicyStore) Save(ctx context.Context, actorID string, policy taskapi.TaskPolicy, expectedRevision int64) (int64, error) {
	return savePolicyDocument(ctx, s.policy, taskapi.KeyTaskPolicy, actorID, policy, expectedRevision)
}

// Reset persists the task capability's built-in default policy under CAS.
func (s *taskPolicyStore) Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return savePolicyDocument(ctx, s.policy, taskapi.KeyTaskPolicy, actorID, taskpolicy.DefaultPolicy(), expectedRevision)
}

// identityPolicyStore adapts the raw identity.policy document in policysettings
// to the identity capability's PolicyStore port. It is a thin JSON mapping plus
// forwarding: defaults, normalization and validation stay in
// capability/identity/policy.
type identityPolicyStore struct {
	policy policyDocumentSettings
}

var _ identityapi.PolicyStore = (*identityPolicyStore)(nil)

// Load reads the persisted identity policy document and its revision.
func (s *identityPolicyStore) Load(ctx context.Context) (identityapi.IdentityPolicy, int64, error) {
	return loadPolicyDocument[identityapi.IdentityPolicy](ctx, s.policy, identityapi.KeyIdentityPolicy)
}

// Save forwards one normalized identity policy document under CAS.
func (s *identityPolicyStore) Save(ctx context.Context, actorID string, policy identityapi.IdentityPolicy, expectedRevision int64) (int64, error) {
	return savePolicyDocument(ctx, s.policy, identityapi.KeyIdentityPolicy, actorID, policy, expectedRevision)
}

// Reset persists the identity capability's built-in default policy under CAS.
func (s *identityPolicyStore) Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return savePolicyDocument(ctx, s.policy, identityapi.KeyIdentityPolicy, actorID, identitypolicy.DefaultPolicy(), expectedRevision)
}

// assetsPolicyStore adapts the raw assets.policy document in policysettings to
// the assets capability's PolicyStore port. It is a thin JSON mapping plus
// forwarding: defaults, normalization and validation stay in
// capability/assets/policy.
type assetsPolicyStore struct {
	policy policyDocumentSettings
}

var _ assetsapi.PolicyStore = (*assetsPolicyStore)(nil)

// Load reads the persisted assets policy document and its revision.
func (s *assetsPolicyStore) Load(ctx context.Context) (assetsapi.AssetsPolicy, int64, error) {
	return loadPolicyDocument[assetsapi.AssetsPolicy](ctx, s.policy, assetsapi.KeyAssetsPolicy)
}

// Save forwards one normalized assets policy document under CAS.
func (s *assetsPolicyStore) Save(ctx context.Context, actorID string, policy assetsapi.AssetsPolicy, expectedRevision int64) (int64, error) {
	return savePolicyDocument(ctx, s.policy, assetsapi.KeyAssetsPolicy, actorID, policy, expectedRevision)
}

// Reset persists the assets capability's built-in default policy under CAS.
func (s *assetsPolicyStore) Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return savePolicyDocument(ctx, s.policy, assetsapi.KeyAssetsPolicy, actorID, assetspolicy.DefaultPolicy(), expectedRevision)
}

// providerPolicyStore adapts the raw provider.policy document in policysettings
// to the provider capability's PolicyStore port. It is a thin JSON mapping plus
// forwarding: defaults, normalization and validation stay in
// capability/provider/policy.
type providerPolicyStore struct {
	policy policyDocumentSettings
}

var _ providerapi.PolicyStore = (*providerPolicyStore)(nil)

// Load reads the persisted provider policy document and its revision.
func (s *providerPolicyStore) Load(ctx context.Context) (providerapi.ProviderPolicy, int64, error) {
	return loadPolicyDocument[providerapi.ProviderPolicy](ctx, s.policy, providerapi.KeyProviderPolicy)
}

// Save forwards one normalized provider policy document under CAS.
func (s *providerPolicyStore) Save(ctx context.Context, actorID string, policy providerapi.ProviderPolicy, expectedRevision int64) (int64, error) {
	return savePolicyDocument(ctx, s.policy, providerapi.KeyProviderPolicy, actorID, policy, expectedRevision)
}

// Reset persists the provider capability's built-in default policy under CAS.
func (s *providerPolicyStore) Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return savePolicyDocument(ctx, s.policy, providerapi.KeyProviderPolicy, actorID, providerpolicy.DefaultPolicy(), expectedRevision)
}

// storageQuotaPolicyStore adapts the raw storage.quota_policy document in
// policysettings to the storagequota capability's PolicyStore port. It is a
// thin JSON mapping plus forwarding: defaults, normalization and validation
// stay in capability/storagequota/policy, so policysettings carries no
// same-shaped quota DTO.
type storageQuotaPolicyStore struct {
	policy policyDocumentSettings
}

var _ storagequotaapi.PolicyStore = (*storageQuotaPolicyStore)(nil)

// Load reads the persisted capacity policy document and its revision.
func (s *storageQuotaPolicyStore) Load(ctx context.Context) (storagequotaapi.StorageQuotaPolicy, int64, error) {
	return loadPolicyDocument[storagequotaapi.StorageQuotaPolicy](ctx, s.policy, storagequotaapi.KeyStorageQuotaPolicy)
}

// Save forwards one normalized capacity policy document under CAS.
func (s *storageQuotaPolicyStore) Save(ctx context.Context, actorID string, policy storagequotaapi.StorageQuotaPolicy, expectedRevision int64) (int64, error) {
	return savePolicyDocument(ctx, s.policy, storagequotaapi.KeyStorageQuotaPolicy, actorID, policy, expectedRevision)
}

// Reset persists the storagequota capability's built-in default policy under CAS.
func (s *storageQuotaPolicyStore) Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return savePolicyDocument(ctx, s.policy, storagequotaapi.KeyStorageQuotaPolicy, actorID, storagequotapolicy.DefaultPolicy(), expectedRevision)
}
