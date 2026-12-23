// axis: policysettings.policy | root: Policy

// Package policy holds the composite runtime-policy value shapes: the feature
// availability switches, the drawing engine, the response-interception rules
// and the runtime budget policy. It is a pure value package — no IO, no port,
// no cache — so the caller decides when a fresh read happens.
package policy

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/policy/internal"
)

// Drawing engine enum values.
const (
	EngineTldraw     = "tldraw"
	EngineExcalidraw = "excalidraw"
)

// Response-interception rule bounds, carried over from the old code base so
// the admin surface cannot accept a rule set the runtime could never apply.
const (
	MaxInterceptionRules         = 100
	MaxInterceptionContainsRunes = 200
	MaxInterceptionReplaceRunes  = 500
)

// Deps is the policy composites' complete dependency statement: no store, no
// clock, no broadcast port. The rules are evaluated per call.
type Deps struct{}

// Policy owns the composite value shapes, their fail-closed validators and
// their seed defaults.
type Policy struct{}

// New freezes the (empty) dependency statement.
func New(_ Deps) (*Policy, error) { return &Policy{}, nil }

// FeatureAvailability is the set of user-facing surface switches. Every field
// is a boolean: a missing or malformed row fails closed at the typed reader.
type FeatureAvailability struct {
	WelcomeEnabled               bool `json:"welcomeEnabled"`
	ShortDramaEnabled            bool `json:"shortDramaEnabled"`
	TaskCenterEnabled            bool `json:"taskCenterEnabled"`
	CreditsEnabled               bool `json:"creditsEnabled"`
	CustomChannelsEnabled        bool `json:"customChannelsEnabled"`
	FrontendModelsEnabled        bool `json:"frontendModelsEnabled"`
	PluginCenterEnabled          bool `json:"pluginCenterEnabled"`
	SystemPluginsVisibleToUsers  bool `json:"systemPluginsVisibleToUsers"`
	InspirationSourcesVisible    bool `json:"inspirationSourcesVisible"`
	TimelineTranscriptionEnabled bool `json:"timelineTranscriptionEnabled"`
	ImageWorkbenchEnabled        bool `json:"imageWorkbenchEnabled"`
	VideoWorkbenchEnabled        bool `json:"videoWorkbenchEnabled"`
	EcommerceEnabled             bool `json:"ecommerceEnabled"`
	EcommerceVideoEnabled        bool `json:"ecommerceVideoEnabled"`
}

// PublicFeatures is the public-safe projection of FeatureAvailability: the
// availability booleans only, with no actor, no timestamp and no
// secret-bearing setting attached.
type PublicFeatures struct {
	WelcomeEnabled               bool `json:"welcomeEnabled"`
	ShortDramaEnabled            bool `json:"shortDramaEnabled"`
	TaskCenterEnabled            bool `json:"taskCenterEnabled"`
	CreditsEnabled               bool `json:"creditsEnabled"`
	CustomChannelsEnabled        bool `json:"customChannelsEnabled"`
	FrontendModelsEnabled        bool `json:"frontendModelsEnabled"`
	PluginCenterEnabled          bool `json:"pluginCenterEnabled"`
	SystemPluginsVisibleToUsers  bool `json:"systemPluginsVisibleToUsers"`
	InspirationSourcesVisible    bool `json:"inspirationSourcesVisible"`
	TimelineTranscriptionEnabled bool `json:"timelineTranscriptionEnabled"`
	ImageWorkbenchEnabled        bool `json:"imageWorkbenchEnabled"`
	VideoWorkbenchEnabled        bool `json:"videoWorkbenchEnabled"`
	EcommerceEnabled             bool `json:"ecommerceEnabled"`
	EcommerceVideoEnabled        bool `json:"ecommerceVideoEnabled"`
}

// DrawingEngine selects the default canvas editor engine. The tldraw license
// key is deliberately not part of this shape: it needs an encryption port
// that does not exist in the base yet.
type DrawingEngine struct {
	DefaultEngine string `json:"defaultEngine"`
}

// InterceptionRule is one response-text replacement: a case-insensitive
// substring match and the user-facing replacement text.
type InterceptionRule struct {
	Contains string `json:"contains"`
	Replace  string `json:"replace"`
}

// InterceptionSetting gates response-text interception and its ordered rules.
type InterceptionSetting struct {
	Enabled bool               `json:"enabled"`
	Rules   []InterceptionRule `json:"rules"`
}

// RuntimePolicy is the composite runtime budget. The four groups remain loose
// maps for backward compatibility and unknown-leaf preservation; storage
// capacity and upload limits (default_base_bytes, daily_upload_bytes,
// max_upload_bytes, grace_period_days, etc.) are owned by
// capability/storagequota and are intentionally not duplicated onto
// RuntimePolicyView.
type RuntimePolicy struct {
	Resource map[string]any `json:"resource"`
	Storage  map[string]any `json:"storage"`
	Task     map[string]any `json:"task"`
	Request  map[string]any `json:"request"`
}

// Runtime policy bounds and defaults (fail-closed) for non-storage operational
// limits. Storage capacity and upload limits live in capability/storagequota.
// Unknown leaves stay untouched in the loose RuntimePolicy maps.
const (
	// DefaultUpstreamRequestTimeoutSeconds bounds one outbound provider/upstream
	// request when the row is absent or corrupt.
	DefaultUpstreamRequestTimeoutSeconds = 300
	// MinUpstreamRequestTimeoutSeconds floors the configured timeout so a bad
	// value cannot turn the bound into an immediate failure.
	MinUpstreamRequestTimeoutSeconds = 10
	// MaxUpstreamRequestTimeoutSeconds caps the configured timeout so a bad value
	// cannot hang an upstream call for the whole process lifetime.
	MaxUpstreamRequestTimeoutSeconds = 600

	// DefaultRequestMaxErrorBodyKB bounds how much upstream error body is read.
	DefaultRequestMaxErrorBodyKB = 64
	MinRequestMaxErrorBodyKB     = 4
	MaxRequestMaxErrorBodyKB     = 1024

	// DefaultTaskExecutionTimeoutSeconds bounds one task execution attempt.
	DefaultTaskExecutionTimeoutSeconds = 300
	MinTaskExecutionTimeoutSeconds     = 10
	MaxTaskExecutionTimeoutSeconds     = 3600

	// DefaultTaskMaxConcurrency bounds concurrent task executions.
	DefaultTaskMaxConcurrency = 8
	MinTaskMaxConcurrency     = 1
	MaxTaskMaxConcurrency     = 999

	// DefaultAgentMaxStepsPerTurn bounds reasoning/tool iterations per agent turn.
	DefaultAgentMaxStepsPerTurn = 12
	MinAgentMaxStepsPerTurn     = 1
	MaxAgentMaxStepsPerTurn     = 100

	// DefaultAgentMaxToolCallsPerStep bounds tool calls emitted in one agent step.
	DefaultAgentMaxToolCallsPerStep = 8
	MinAgentMaxToolCallsPerStep     = 1
	MaxAgentMaxToolCallsPerStep     = 64

	// DefaultAgentMaxQueuePerSession bounds queued turns per agent session.
	DefaultAgentMaxQueuePerSession = 10
	MinAgentMaxQueuePerSession     = 1
	MaxAgentMaxQueuePerSession     = 100

	// DefaultAgentMaxQueuePerUser bounds queued turns per user across sessions.
	DefaultAgentMaxQueuePerUser = 20
	MinAgentMaxQueuePerUser     = 1
	MaxAgentMaxQueuePerUser     = 200
)

// RuntimePolicyView is the typed projection of the runtime_policy composite for
// non-storage operational limits. Storage capacity and upload limits live in
// capability/storagequota and are intentionally excluded here. A missing or
// corrupt row resolves to DefaultRuntimePolicyView rather than a zero value.
type RuntimePolicyView struct {
	UpstreamRequestTimeoutSeconds int64
	RequestMaxErrorBodyKB         int64
	TaskExecutionTimeoutSeconds   int64
	TaskMaxConcurrency            int64
	AgentMaxStepsPerTurn          int64
	AgentMaxToolCallsPerStep      int64
	AgentMaxQueuePerSession       int64
	AgentMaxQueuePerUser          int64
}

type runtimeIntSpec struct {
	group string
	key   string
	min   int64
	max   int64
	def   int64
	field func(*RuntimePolicyView) *int64
}

// runtimeIntSpecs is the single source of truth shared by validation and
// decoding for the typed non-storage runtime limits.
func runtimeIntSpecs() []runtimeIntSpec {
	return []runtimeIntSpec{
		{
			group: "request",
			key:   "upstream_request_timeout_seconds",
			min:   MinUpstreamRequestTimeoutSeconds,
			max:   MaxUpstreamRequestTimeoutSeconds,
			def:   DefaultUpstreamRequestTimeoutSeconds,
			field: func(v *RuntimePolicyView) *int64 { return &v.UpstreamRequestTimeoutSeconds },
		},
		{
			group: "request",
			key:   "max_error_body_kb",
			min:   MinRequestMaxErrorBodyKB,
			max:   MaxRequestMaxErrorBodyKB,
			def:   DefaultRequestMaxErrorBodyKB,
			field: func(v *RuntimePolicyView) *int64 { return &v.RequestMaxErrorBodyKB },
		},
		{
			group: "task",
			key:   "execution_timeout_seconds",
			min:   MinTaskExecutionTimeoutSeconds,
			max:   MaxTaskExecutionTimeoutSeconds,
			def:   DefaultTaskExecutionTimeoutSeconds,
			field: func(v *RuntimePolicyView) *int64 { return &v.TaskExecutionTimeoutSeconds },
		},
		{
			group: "task",
			key:   "max_concurrency",
			min:   MinTaskMaxConcurrency,
			max:   MaxTaskMaxConcurrency,
			def:   DefaultTaskMaxConcurrency,
			field: func(v *RuntimePolicyView) *int64 { return &v.TaskMaxConcurrency },
		},
		{
			group: "task",
			key:   "agent_max_steps_per_turn",
			min:   MinAgentMaxStepsPerTurn,
			max:   MaxAgentMaxStepsPerTurn,
			def:   DefaultAgentMaxStepsPerTurn,
			field: func(v *RuntimePolicyView) *int64 { return &v.AgentMaxStepsPerTurn },
		},
		{
			group: "task",
			key:   "agent_max_tool_calls_per_step",
			min:   MinAgentMaxToolCallsPerStep,
			max:   MaxAgentMaxToolCallsPerStep,
			def:   DefaultAgentMaxToolCallsPerStep,
			field: func(v *RuntimePolicyView) *int64 { return &v.AgentMaxToolCallsPerStep },
		},
		{
			group: "task",
			key:   "agent_max_queue_per_session",
			min:   MinAgentMaxQueuePerSession,
			max:   MaxAgentMaxQueuePerSession,
			def:   DefaultAgentMaxQueuePerSession,
			field: func(v *RuntimePolicyView) *int64 { return &v.AgentMaxQueuePerSession },
		},
		{
			group: "task",
			key:   "agent_max_queue_per_user",
			min:   MinAgentMaxQueuePerUser,
			max:   MaxAgentMaxQueuePerUser,
			def:   DefaultAgentMaxQueuePerUser,
			field: func(v *RuntimePolicyView) *int64 { return &v.AgentMaxQueuePerUser },
		},
	}
}

func runtimeGroup(value RuntimePolicy, name string) map[string]any {
	switch name {
	case "resource":
		return value.Resource
	case "storage":
		return value.Storage
	case "task":
		return value.Task
	case "request":
		return value.Request
	default:
		return nil
	}
}

// Capacity policy defaults and bounds (fail-closed). They mirror the legacy
// hard-coded caliber so an unpinned deployment behaves as before.
const (
	// DefaultQuotaBaseBytes is the built-in base capacity: 20 GiB.
	DefaultQuotaBaseBytes int64 = 20 << 30
	// DefaultQuotaGracePeriodDays is the built-in over-limit grace window.
	DefaultQuotaGracePeriodDays = 7
	// DefaultQuotaDailyUploadBytes is the built-in per-account per-day upload budget.
	DefaultQuotaDailyUploadBytes int64 = 20 << 30
	// DefaultQuotaMaxUploadBytes is the built-in single-file upload ceiling (50 MiB).
	DefaultQuotaMaxUploadBytes int64 = 50 << 20
	// DefaultQuotaMaxUserBytes caps one account's effective capacity (1 PiB).
	DefaultQuotaMaxUserBytes int64 = 1 << 50
	// MaxQuotaGracePeriodDays bounds a configured grace window.
	MaxQuotaGracePeriodDays = 365
)

// DefaultRuntimePolicyView returns the fail-closed runtime budget used when the
// row is absent or malformed.
func DefaultRuntimePolicyView() RuntimePolicyView {
	var view RuntimePolicyView
	for _, spec := range runtimeIntSpecs() {
		*spec.field(&view) = spec.def
	}
	return view
}

// UpstreamRequestTimeout translates the configured request bound to a duration.
func (v RuntimePolicyView) UpstreamRequestTimeout() time.Duration {
	seconds := clampInt64(
		v.UpstreamRequestTimeoutSeconds,
		MinUpstreamRequestTimeoutSeconds,
		MaxUpstreamRequestTimeoutSeconds,
	)
	return time.Duration(seconds) * time.Second
}

// TaskExecutionTimeout translates the configured task execution bound to a duration.
func (v RuntimePolicyView) TaskExecutionTimeout() time.Duration {
	seconds := clampInt64(
		v.TaskExecutionTimeoutSeconds,
		MinTaskExecutionTimeoutSeconds,
		MaxTaskExecutionTimeoutSeconds,
	)
	return time.Duration(seconds) * time.Second
}

func clampInt64(value, minVal, maxVal int64) int64 {
	if value < minVal {
		return minVal
	}
	if value > maxVal {
		return maxVal
	}
	return value
}

func clampFloat64ToInt64(value float64, minVal, maxVal int64) int64 {
	if math.IsNaN(value) || value <= float64(minVal) {
		return minVal
	}
	if value >= float64(maxVal) {
		return maxVal
	}
	return int64(value)
}

// DefaultFeatureAvailability seeds the surface switches. Frontend models and
// the two workbenches stay closed until an operator opens them; the rest keep
// the old deployment baseline.
func (p *Policy) DefaultFeatureAvailability() json.RawMessage {
	value := FeatureAvailability{
		WelcomeEnabled:               true,
		ShortDramaEnabled:            true,
		TaskCenterEnabled:            true,
		CreditsEnabled:               true,
		CustomChannelsEnabled:        true,
		FrontendModelsEnabled:        false,
		PluginCenterEnabled:          true,
		SystemPluginsVisibleToUsers:  true,
		InspirationSourcesVisible:    true,
		TimelineTranscriptionEnabled: true,
		ImageWorkbenchEnabled:        false,
		VideoWorkbenchEnabled:        false,
		EcommerceEnabled:             false,
		EcommerceVideoEnabled:        false,
	}
	return mustMarshal(value)
}

// DefaultDrawingEngine seeds the open-source editor as the default.
func (p *Policy) DefaultDrawingEngine() json.RawMessage {
	return mustMarshal(DrawingEngine{DefaultEngine: EngineExcalidraw})
}

// DefaultInterception seeds a disabled interception switch with an empty rule
// list.
func (p *Policy) DefaultInterception() json.RawMessage {
	return mustMarshal(InterceptionSetting{Enabled: false, Rules: []InterceptionRule{}})
}

// DefaultRuntimePolicy seeds the four runtime budget groups as empty objects.
// The validator requires every group to be present, so an unseeded row would
// leave the administrator form with nothing it could save; the empty groups are
// a valid starting point that every typed consumer reads through its own
// fail-closed default until an operator fills a limit in.
func (p *Policy) DefaultRuntimePolicy() json.RawMessage {
	return mustMarshal(RuntimePolicy{
		Resource: map[string]any{},
		Storage:  map[string]any{},
		Task:     map[string]any{},
		Request:  map[string]any{},
	})
}

// ValidateFeatureAvailability decodes and checks the switches: every field a
// boolean, no unknown field, no secret-bearing member.
func (p *Policy) ValidateFeatureAvailability(raw json.RawMessage) error {
	_, err := internal.DecodeStrict[FeatureAvailability](raw)
	return err
}

// ValidateDrawingEngine checks the engine enum.
func (p *Policy) ValidateDrawingEngine(raw json.RawMessage) error {
	value, err := internal.DecodeStrict[DrawingEngine](raw)
	if err != nil {
		return err
	}
	switch value.DefaultEngine {
	case EngineTldraw, EngineExcalidraw:
		return nil
	default:
		return fmt.Errorf("%w: defaultEngine must be %q or %q", api.ErrInvalidValue, EngineTldraw, EngineExcalidraw)
	}
}

// ValidateInterception checks the switch, the rule count and every rule's
// non-empty text within its rune bound.
func (p *Policy) ValidateInterception(raw json.RawMessage) error {
	value, err := internal.DecodeStrict[InterceptionSetting](raw)
	if err != nil {
		return err
	}
	if len(value.Rules) > MaxInterceptionRules {
		return fmt.Errorf("%w: at most %d interception rules", api.ErrInvalidValue, MaxInterceptionRules)
	}
	for index, rule := range value.Rules {
		contains := strings.TrimSpace(rule.Contains)
		replace := strings.TrimSpace(rule.Replace)
		if contains == "" {
			return fmt.Errorf("%w: rule %d match text is required", api.ErrInvalidValue, index+1)
		}
		if internal.RuneLength(contains) > MaxInterceptionContainsRunes {
			return fmt.Errorf("%w: rule %d match text exceeds %d runes", api.ErrInvalidValue, index+1, MaxInterceptionContainsRunes)
		}
		if replace == "" {
			return fmt.Errorf("%w: rule %d replacement text is required", api.ErrInvalidValue, index+1)
		}
		if internal.RuneLength(replace) > MaxInterceptionReplaceRunes {
			return fmt.Errorf("%w: rule %d replacement text exceeds %d runes", api.ErrInvalidValue, index+1, MaxInterceptionReplaceRunes)
		}
	}
	return nil
}

// ValidateRuntimePolicy checks the four budget groups are present objects,
// validates every known typed leaf is an integer within its safe bounds, and
// rejects negative numeric values on unknown leaves (keeping them allowed).
func (p *Policy) ValidateRuntimePolicy(raw json.RawMessage) error {
	value, err := internal.DecodeStrict[RuntimePolicy](raw)
	if err != nil {
		return err
	}
	for _, name := range []string{"resource", "storage", "task", "request"} {
		if runtimeGroup(value, name) == nil {
			return fmt.Errorf("%w: runtime_policy.%s group is required", api.ErrInvalidValue, name)
		}
	}
	for _, spec := range runtimeIntSpecs() {
		leaf, exists := runtimeGroup(value, spec.group)[spec.key]
		if !exists {
			continue
		}
		number, ok := leaf.(float64)
		if !ok || math.IsNaN(number) || math.IsInf(number, 0) || math.Trunc(number) != number ||
			number < float64(spec.min) || number > float64(spec.max) {
			return fmt.Errorf(
				"%w: runtime_policy.%s.%s must be an integer in [%d, %d]",
				api.ErrInvalidValue, spec.group, spec.key, spec.min, spec.max,
			)
		}
	}
	for _, name := range []string{"resource", "storage", "task", "request"} {
		for key, leaf := range runtimeGroup(value, name) {
			if number, ok := leaf.(float64); ok && number < 0 {
				return fmt.Errorf("%w: runtime_policy.%s.%s must be non-negative", api.ErrInvalidValue, name, key)
			}
		}
	}
	return nil
}

// DecodeFeatureAvailability parses one row into the typed switches. A missing
// row is reported by the caller; a corrupt row fails closed here.
func (p *Policy) DecodeFeatureAvailability(raw json.RawMessage) (FeatureAvailability, error) {
	return internal.DecodeStrict[FeatureAvailability](raw)
}

// DecodeDrawingEngine parses one row into the engine enum.
func (p *Policy) DecodeDrawingEngine(raw json.RawMessage) (DrawingEngine, error) {
	return internal.DecodeStrict[DrawingEngine](raw)
}

// DecodeInterception parses one row into the interception setting.
func (p *Policy) DecodeInterception(raw json.RawMessage) (InterceptionSetting, error) {
	return internal.DecodeStrict[InterceptionSetting](raw)
}

// DecodeRuntimePolicy parses one row into the typed runtime view. Unknown leaves
// stay in the loose RuntimePolicy maps and are not mirrored onto the typed
// surface; a non-positive or out-of-bound numeric leaf is clamped to the safe
// bounds rather than failing the whole read.
func (p *Policy) DecodeRuntimePolicy(raw json.RawMessage) (RuntimePolicyView, error) {
	loose, err := internal.DecodeStrict[RuntimePolicy](raw)
	if err != nil {
		return RuntimePolicyView{}, err
	}
	view := DefaultRuntimePolicyView()
	for _, spec := range runtimeIntSpecs() {
		if number, ok := runtimeGroup(loose, spec.group)[spec.key].(float64); ok {
			*spec.field(&view) = clampFloat64ToInt64(number, spec.min, spec.max)
		}
	}
	return view, nil
}

// DefaultStorageQuotaPolicy returns the built-in fail-safe capacity policy used
// when the row is absent or the load fails.
func DefaultStorageQuotaPolicy() api.StorageQuotaPolicy {
	return api.StorageQuotaPolicy{
		DefaultBaseBytes: DefaultQuotaBaseBytes,
		GracePeriodDays:  DefaultQuotaGracePeriodDays,
		DailyUploadBytes: DefaultQuotaDailyUploadBytes,
		MaxUploadBytes:   DefaultQuotaMaxUploadBytes,
		MaxUserBytes:     DefaultQuotaMaxUserBytes,
		Plans:            []api.QuotaPlanCapacity{},
		Overrides:        []api.QuotaUserOverride{},
	}
}

// NormalizeQuotaPolicy fills zero/negative numeric leaves from the built-in
// defaults and ensures slice leaves are non-nil. Read-side normalization is
// forgiving; persistence validation runs in ValidateQuotaPolicy.
func NormalizeQuotaPolicy(policy api.StorageQuotaPolicy) api.StorageQuotaPolicy {
	out := policy
	if out.DefaultBaseBytes <= 0 {
		out.DefaultBaseBytes = DefaultQuotaBaseBytes
	}
	if out.DailyUploadBytes <= 0 {
		out.DailyUploadBytes = DefaultQuotaDailyUploadBytes
	}
	if out.MaxUploadBytes <= 0 {
		out.MaxUploadBytes = DefaultQuotaMaxUploadBytes
	}
	if out.MaxUserBytes <= 0 {
		out.MaxUserBytes = DefaultQuotaMaxUserBytes
	}
	if out.GracePeriodDays <= 0 {
		out.GracePeriodDays = DefaultQuotaGracePeriodDays
	}
	if out.Plans == nil {
		out.Plans = []api.QuotaPlanCapacity{}
	}
	if out.Overrides == nil {
		out.Overrides = []api.QuotaUserOverride{}
	}
	return out
}

// ValidateQuotaPolicy checks ranges, identifiers and uniqueness before a policy
// is persisted. Every failure wraps api.ErrInvalidValue so the transport maps
// it to 400; the message carries the offending field.
func ValidateQuotaPolicy(policy api.StorageQuotaPolicy) error {
	if policy.DefaultBaseBytes < 0 {
		return fmt.Errorf("%w: default_base_bytes must be non-negative", api.ErrInvalidValue)
	}
	if policy.DailyUploadBytes < 0 {
		return fmt.Errorf("%w: daily_upload_bytes must be non-negative", api.ErrInvalidValue)
	}
	if policy.MaxUploadBytes < 0 {
		return fmt.Errorf("%w: max_upload_bytes must be non-negative", api.ErrInvalidValue)
	}
	if policy.MaxUserBytes < 0 {
		return fmt.Errorf("%w: max_user_bytes must be non-negative", api.ErrInvalidValue)
	}
	if policy.GracePeriodDays < 0 || policy.GracePeriodDays > MaxQuotaGracePeriodDays {
		return fmt.Errorf("%w: grace_period_days must be in [0, %d]", api.ErrInvalidValue, MaxQuotaGracePeriodDays)
	}
	if policy.MaxUploadBytes > policy.MaxUserBytes {
		return fmt.Errorf("%w: max_upload_bytes cannot exceed max_user_bytes", api.ErrInvalidValue)
	}

	seenPlans := make(map[string]struct{}, len(policy.Plans))
	for i, plan := range policy.Plans {
		if plan.PlanCode == "" {
			return fmt.Errorf("%w: plans[%d].plan_code is required", api.ErrInvalidValue, i)
		}
		if _, dup := seenPlans[plan.PlanCode]; dup {
			return fmt.Errorf("%w: plan_code %q is duplicated", api.ErrInvalidValue, plan.PlanCode)
		}
		seenPlans[plan.PlanCode] = struct{}{}
		if plan.BaseBytes < 0 {
			return fmt.Errorf("%w: plans[%d].base_bytes must be non-negative", api.ErrInvalidValue, i)
		}
	}

	seenUsers := make(map[string]struct{}, len(policy.Overrides))
	for i, override := range policy.Overrides {
		if override.UserID == "" {
			return fmt.Errorf("%w: overrides[%d].user_id is required", api.ErrInvalidValue, i)
		}
		if _, dup := seenUsers[override.UserID]; dup {
			return fmt.Errorf("%w: user_id %q is duplicated", api.ErrInvalidValue, override.UserID)
		}
		seenUsers[override.UserID] = struct{}{}
		if override.BaseBytes != nil && *override.BaseBytes < 0 {
			return fmt.Errorf("%w: overrides[%d].base_bytes must be non-negative", api.ErrInvalidValue, i)
		}
		if override.MaxBytes != nil && *override.MaxBytes < 0 {
			return fmt.Errorf("%w: overrides[%d].max_bytes must be non-negative", api.ErrInvalidValue, i)
		}
		if override.BaseBytes != nil && override.MaxBytes != nil && *override.MaxBytes < *override.BaseBytes {
			return fmt.Errorf("%w: overrides[%d].max_bytes cannot be below base_bytes", api.ErrInvalidValue, i)
		}
	}
	return nil
}

// DecodeQuotaPolicy parses one row into the typed policy document, refusing
// unknown fields. A corrupt row fails closed as ErrInvalidValue.
func DecodeQuotaPolicy(raw json.RawMessage) (api.StorageQuotaPolicy, error) {
	return internal.DecodeStrict[api.StorageQuotaPolicy](raw)
}

// ValidateQuotaPolicyRaw decodes and checks one raw policy row, matching the
// KeySpec.Validate gate shape used by the built-in catalogue.
func (p *Policy) ValidateQuotaPolicyRaw(raw json.RawMessage) error {
	policy, err := DecodeQuotaPolicy(raw)
	if err != nil {
		return err
	}
	return ValidateQuotaPolicy(policy)
}

// Project maps the persisted switches onto the public-safe wire view.
func (p *Policy) Project(value FeatureAvailability) PublicFeatures {
	return PublicFeatures{
		WelcomeEnabled:               value.WelcomeEnabled,
		ShortDramaEnabled:            value.ShortDramaEnabled,
		TaskCenterEnabled:            value.TaskCenterEnabled,
		CreditsEnabled:               value.CreditsEnabled,
		CustomChannelsEnabled:        value.CustomChannelsEnabled,
		FrontendModelsEnabled:        value.FrontendModelsEnabled,
		PluginCenterEnabled:          value.PluginCenterEnabled,
		SystemPluginsVisibleToUsers:  value.SystemPluginsVisibleToUsers,
		InspirationSourcesVisible:    value.InspirationSourcesVisible,
		TimelineTranscriptionEnabled: value.TimelineTranscriptionEnabled,
		ImageWorkbenchEnabled:        value.ImageWorkbenchEnabled,
		VideoWorkbenchEnabled:        value.VideoWorkbenchEnabled,
		EcommerceEnabled:             value.EcommerceEnabled,
		EcommerceVideoEnabled:        value.EcommerceVideoEnabled,
	}
}

// mustMarshal encodes a seed default. The shapes are structs the package owns,
// so a marshal failure is an internal bug, not a caller error.
func mustMarshal(value any) json.RawMessage {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return encoded
}

// ApplyInterception runs the ordered replacement rules over one user-visible
// text. The switch disabled, an empty rule list, an empty text, or no match
// returns raw unchanged. Rules are evaluated in stored order; the first rule
// whose match text is a case-insensitive substring wins and its whole
// replacement text is returned (the matched substring is not spliced back).
// The pure function never touches an upstream body, a call log or an audit
// record: the caller applies it only to the user-visible projection.
func ApplyInterception(setting InterceptionSetting, raw string) string {
	if !setting.Enabled || len(setting.Rules) == 0 || raw == "" {
		return raw
	}
	haystack := strings.ToLower(raw)
	for _, rule := range setting.Rules {
		contains := strings.TrimSpace(rule.Contains)
		if contains == "" {
			continue
		}
		if strings.Contains(haystack, strings.ToLower(contains)) {
			return rule.Replace
		}
	}
	return raw
}
