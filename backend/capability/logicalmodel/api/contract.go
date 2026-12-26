// Package api is the contract of capability/logicalmodel: immutable published
// model revisions, group-scoped routing, user-group multipliers and route
// attempt durability. No price is recomputed here: this domain exposes the
// resolved facts billing/quoter and generation consume.
package api

import (
	"context"
	"time"

	"bashart/backend/foundation/tx"
)

const (
	// MaxUserGroupRatioBPS is the upper bound of a group ratio (100x).
	MaxUserGroupRatioBPS int64 = 100 * 10000
	// MaxMultiplierBPS is the upper bound of any combined multiplier.
	MaxMultiplierBPS int64 = 1 << 40
)

const (
	CurrencyCredits = "credits"
	CurrencyUSD     = "USD"
	CurrencyCNY     = "CNY"
)

// Scope kinds of a model default. Only these two levels exist; business-domain
// scopes (project/canvas/tenant) are deliberately not part of this contract.
const (
	ScopeSystem = "system"
	ScopeUser   = "user"
)

// Capability values a model default may point at. This is the single source of
// truth shared by catalog validation and the defaultmodels invariant logic.
const (
	CapabilityText  = "text"
	CapabilityImage = "image"
	CapabilityVideo = "video"
	CapabilityAudio = "audio"
)

// DispatchState is the route-attempt dispatch journal. A stale worker must
// never turn submission_unknown into a second create call.
type DispatchState string

const (
	DispatchNotSent           DispatchState = "not_sent"
	DispatchSubmissionUnknown DispatchState = "submission_unknown"
	DispatchAccepted          DispatchState = "accepted"
	DispatchRejectedNoJob     DispatchState = "rejected_no_job"
)

// LogicalModel is the public model catalog row.
type LogicalModel struct {
	ID                          string    `json:"id"`
	Code                        string    `json:"code"`
	Name                        string    `json:"name"`
	Icon                        string    `json:"icon,omitempty"`
	Description                 string    `json:"description,omitempty"`
	Capability                  string    `json:"capability"`
	Enabled                     bool      `json:"enabled"`
	SortOrder                   int       `json:"sort_order"`
	RevisionSequence            int64     `json:"revision_sequence"`
	ActiveRevisionID            string    `json:"active_revision_id"`
	SourceChannelModelID        string    `json:"source_channel_model_id,omitempty"`
	PricePolicy                 string    `json:"price_policy,omitempty"`
	BillingMode                 string    `json:"billing_mode,omitempty"`
	UnitPriceMicrocredits       int64     `json:"unit_price_microcredits"`
	InputPriceMicrocredits      int64     `json:"input_price_microcredits"`
	OutputPriceMicrocredits     int64     `json:"output_price_microcredits"`
	CachedPriceMicrocredits     int64     `json:"cached_price_microcredits"`
	CacheWritePriceMicrocredits int64     `json:"cache_write_price_microcredits"`
	LegacyModelIDsJSON          string    `json:"legacy_model_ids_json,omitempty"`
	ArchivedAt                  time.Time `json:"archived_at,omitempty"`
	CreatedAt                   time.Time `json:"created_at"`
	UpdatedAt                   time.Time `json:"updated_at"`
	// Reasoning is a read-side projection of the active revision's
	// capability_spec_json "reasoning" block. It is never persisted on the
	// model row; the public catalog handler fills it for /api/models.
	Reasoning *ReasoningCapability `json:"reasoning,omitempty"`
}

// ReasoningCapability is the protocol-neutral reasoning declaration of one
// logical-model revision (capability_spec_json.reasoning). Levels are the Pi
// canonical ThinkingLevel vocabulary; "off" means no reasoning and is never
// listed in Levels. Provider wire values (reasoning_effort etc.) are owned by
// the text protocol adapters, not by this declaration.
type ReasoningCapability struct {
	Supported bool     `json:"supported"`
	Levels    []string `json:"levels,omitempty"`
	Default   string   `json:"default,omitempty"`
}

// ModelWindow is the protocol-neutral context/output token window declared by
// one logical-model revision (capability_spec_json root keys context_window
// and max_output_tokens). Zero values mean the field is not declared; the
// revision parser accepts only positive integers for declared fields.
type ModelWindow struct {
	ContextWindow   int `json:"context_window,omitempty"`
	MaxOutputTokens int `json:"max_output_tokens,omitempty"`
}

// ModelDefault is one system/user default pointer to a logical model. It holds
// only the stable logical model ID; no display string, channel key or snapshot.
type ModelDefault struct {
	Scope      string
	ScopeID    string
	Capability string
	ModelID    string
	Revision   int64
	UpdatedBy  string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Revision is an immutable published model version.
type Revision struct {
	ID                 string    `json:"id"`
	LogicalModelID     string    `json:"logical_model_id"`
	Version            int64     `json:"version"`
	CapabilitySpecJSON string    `json:"capability_spec_json"`
	DefaultOptionsJSON string    `json:"default_options_json"`
	CreatedBy          string    `json:"created_by"`
	CreatedAt          time.Time `json:"created_at"`
}

// Route binds one revision to one channel model.
type Route struct {
	ID                     string    `json:"id"`
	LogicalModelRevisionID string    `json:"logical_model_revision_id"`
	ChannelModelID         string    `json:"channel_model_id"`
	Enabled                bool      `json:"enabled"`
	Priority               int       `json:"priority"`
	Weight                 int       `json:"weight"`
	CreatedAt              time.Time `json:"created_at"`
	UpdatedAt              time.Time `json:"updated_at"`
}

// PriceSKU is one published price selector inside a revision.
type PriceSKU struct {
	ID                           string    `json:"id"`
	LogicalModelRevisionID       string    `json:"logical_model_revision_id"`
	Code                         string    `json:"code"`
	Name                         string    `json:"name"`
	SelectorKey                  string    `json:"selector_key"`
	SelectorJSON                 string    `json:"selector_json"`
	BillingMode                  string    `json:"billing_mode"`
	UnitPriceMicrocredits        int64     `json:"unit_price_microcredits"`
	InputTokenPriceMicrocredits  int64     `json:"input_token_price_microcredits"`
	OutputTokenPriceMicrocredits int64     `json:"output_token_price_microcredits"`
	CachedTokenPriceMicrocredits int64     `json:"cached_token_price_microcredits"`
	Priority                     int       `json:"priority"`
	Enabled                      bool      `json:"enabled"`
	Version                      int64     `json:"version"`
	CreatedAt                    time.Time `json:"created_at"`
	UpdatedAt                    time.Time `json:"updated_at"`
}

// RouteAttempt is one durable dispatch journal entry. A task locks its
// LogicalModelRevisionID so later publications cannot change its snapshot.
type RouteAttempt struct {
	ID                     string        `json:"id"`
	TaskID                 string        `json:"task_id"`
	RouteRun               int           `json:"route_run"`
	AttemptNumber          int           `json:"attempt_number"`
	LogicalModelID         string        `json:"logical_model_id"`
	LogicalModelRevisionID string        `json:"logical_model_revision_id"`
	RouteID                string        `json:"route_id"`
	ChannelModelID         string        `json:"channel_model_id"`
	ChannelID              string        `json:"channel_id"`
	Status                 string        `json:"status"`
	DispatchState          DispatchState `json:"dispatch_state"`
	ProviderRequestID      string        `json:"provider_request_id"`
	FailureCode            string        `json:"failure_code"`
	FailureMessage         string        `json:"failure_message"`
	StartedAt              time.Time     `json:"started_at"`
	CompletedAt            time.Time     `json:"completed_at,omitempty"`
}

// RouteCandidate is an enabled route with its channel access facts.
type RouteCandidate struct {
	Route               Route        `json:"route"`
	LogicalModel        LogicalModel `json:"logical_model"`
	Revision            Revision     `json:"revision"`
	ChannelModelID      string       `json:"channel_model_id"`
	ChannelID           string       `json:"channel_id"`
	ChannelEnabled      bool         `json:"channel_enabled"`
	ChannelModelEnabled bool         `json:"channel_model_enabled"`
	CapabilitySpecJSON  string       `json:"capability_spec_json"`
}

// ChannelAccess is the channel-side access fact of one channel model used by
// route resolution. It is a read-only snapshot owned by the logicalmodel
// contract. CapabilityConfigJSON is a capability fact snapshot copied verbatim
// from the channel model (the sole source of capability facts); it lets release
// and routing time checks compare the revision's promised capability spec
// against what the channel can actually do. ChannelAccess still carries no
// channel configuration, credentials, or scope rules, and is never writable.
type ChannelAccess struct {
	ChannelID            string `json:"channel_id"`
	ChannelEnabled       bool   `json:"channel_enabled"`
	ChannelModelEnabled  bool   `json:"channel_model_enabled"`
	CapabilityConfigJSON string `json:"capability_config_json,omitempty"`
}

// ResolvedRoute is the complete route snapshot a task locks.
type ResolvedRoute struct {
	LogicalModel       LogicalModel `json:"logical_model"`
	Revision           Revision     `json:"revision"`
	Route              Route        `json:"route"`
	ChannelModelID     string       `json:"channel_model_id"`
	ChannelID          string       `json:"channel_id"`
	CapabilitySpecJSON string       `json:"capability_spec_json"`
}

// GroupOverride is one model-specific ratio/currency override.
type GroupOverride struct {
	ModelKey         string `json:"modelKey"`
	RatioBasisPoints int64  `json:"ratioBasisPoints,omitempty"`
	PointsPerUSD     int64  `json:"pointsPerUsdMicrocredits,omitempty"`
	PointsPerCNY     int64  `json:"pointsPerCnyMicrocredits,omitempty"`
}

// UserGroup is an access/pricing group. Code "default" cannot be deleted.
type UserGroup struct {
	ID                 string    `json:"id"`
	Code               string    `json:"code"`
	Name               string    `json:"name"`
	Description        string    `json:"description,omitempty"`
	BadgeLabel         string    `json:"badge_label,omitempty"`
	BadgeStyle         string    `json:"badge_style,omitempty"`
	SortOrder          int       `json:"sort_order"`
	RatioBasisPoints   int64     `json:"ratio_basis_points"`
	PointsPerUSD       int64     `json:"points_per_usd"`
	PointsPerCNY       int64     `json:"points_per_cny"`
	AllChannels        bool      `json:"all_channels"`
	ModelOverridesJSON string    `json:"model_overrides_json,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// GroupPolicy is the storage-free projection routing reads.
type GroupPolicy struct {
	GroupCode        string          `json:"group_code"`
	AllChannels      bool            `json:"all_channels"`
	ChannelIDs       []string        `json:"channel_ids,omitempty"`
	RatioBasisPoints int64           `json:"ratio_basis_points"`
	PointsPerUSD     int64           `json:"points_per_usd"`
	PointsPerCNY     int64           `json:"points_per_cny"`
	Overrides        []GroupOverride `json:"overrides,omitempty"`
}

// AdminModelView is the narrow read projection the admin model directory
// lists. It omits archived rows and raw internal revision payloads.
type AdminModelView struct {
	ID                   string    `json:"id"`
	Code                 string    `json:"code"`
	Name                 string    `json:"name"`
	Capability           string    `json:"capability"`
	Enabled              bool      `json:"enabled"`
	RevisionSequence     int64     `json:"revision_sequence"`
	ActiveRevisionID     string    `json:"active_revision_id,omitempty"`
	SourceChannelModelID string    `json:"source_channel_model_id,omitempty"`
	PricePolicy          string    `json:"price_policy,omitempty"`
	BillingMode          string    `json:"billing_mode,omitempty"`
	UpdatedAt            time.Time `json:"updated_at"`
}

// Directory is the read-side catalog.
type Directory interface {
	Model(ctx context.Context, id string) (LogicalModel, error)
	ModelByCode(ctx context.Context, code string) (LogicalModel, error)
	Models(ctx context.Context, includeArchived bool) ([]LogicalModel, error)
	AdminModels(ctx context.Context) ([]AdminModelView, error)
	Revision(ctx context.Context, id string) (Revision, error)
	Routes(ctx context.Context, revisionID string) ([]Route, error)
	PriceSKUs(ctx context.Context, revisionID string) ([]PriceSKU, error)
}

// Admin owns immutable revisions and routing configuration writes.
type Admin interface {
	CreateModel(ctx context.Context, actor string, model LogicalModel) (LogicalModel, error)
	UpdateModel(ctx context.Context, actor string, model LogicalModel) (LogicalModel, error)
	ArchiveModel(ctx context.Context, actor, id string) error
	PublishRevision(ctx context.Context, actor, modelID, capabilitySpecJSON, defaultOptionsJSON string) (Revision, error)
	SaveRoute(ctx context.Context, actor string, route Route) (Route, error)
	DeleteRoute(ctx context.Context, actor, id string) error
	SavePriceSKU(ctx context.Context, actor string, sku PriceSKU) (PriceSKU, error)
	DeletePriceSKU(ctx context.Context, actor, id string) error
}

// Router resolves a group-scoped, weighted candidate from a published revision.
type Router interface {
	Candidates(ctx context.Context, modelID, groupCode string) ([]RouteCandidate, error)
	Select(ctx context.Context, modelID, groupCode string, seed int64) (RouteCandidate, error)
	Resolve(ctx context.Context, modelID, groupCode string, seed int64) (ResolvedRoute, error)
}

// Groups owns group CRUD, visibility policy and multiplier/currency rules.
type Groups interface {
	Create(ctx context.Context, actor string, group UserGroup) (UserGroup, error)
	Update(ctx context.Context, actor string, group UserGroup) (UserGroup, error)
	Delete(ctx context.Context, actor, id string) error
	Group(ctx context.Context, code string) (UserGroup, error)
	List(ctx context.Context) ([]UserGroup, error)
	Policy(ctx context.Context, code string) (GroupPolicy, error)
	EffectiveMultiplier(ctx context.Context, code, modelKey string) (int64, error)
	ConvertPrice(ctx context.Context, code string, priceMicrocredits int64, currency, modelKey string) (int64, error)
	UpdateChannels(ctx context.Context, actor, groupID string, channelIDs []string) (UserGroup, error)
	GroupChannels(ctx context.Context, groupID string) ([]string, error)
}

// Attempts owns the dispatch journal and the stale-worker uncertainty guard.
type Attempts interface {
	Start(ctx context.Context, attempt RouteAttempt) (RouteAttempt, error)
	Advance(ctx context.Context, id string, state DispatchState, providerRequestID, code, message string) (RouteAttempt, error)
	Recover(ctx context.Context, taskID string, routeRun, attempts int) (RouteAttempt, bool, error)
}

// Defaults owns the system/user default model pointers. Resolve applies the
// user -> system -> unset priority; Set is a revision-CAS write that validates
// the model before it lands.
type Defaults interface {
	Resolve(ctx context.Context, capability, userID string) (ModelDefault, bool, error)
	Get(ctx context.Context, scope, scopeID, capability string) (ModelDefault, bool, error)
	List(ctx context.Context, scope, scopeID string) ([]ModelDefault, error)
	Set(ctx context.Context, actor, scope, scopeID, capability, modelID string, expectedRevision int64) (ModelDefault, error)
}

// Audit is the narrow audit sink adapted by assembly to audit.Recorder.
// RecordTx runs inside the caller's database transaction so value writes and
// audit entries commit or roll back atomically (and avoid SQLite self-locks).
type Audit interface {
	Record(ctx context.Context, actor, action, targetType, targetID, summary string, metadata map[string]string) error
	RecordTx(ctx context.Context, txn tx.Tx, actor, action, targetType, targetID, summary string, metadata map[string]string) error
}
