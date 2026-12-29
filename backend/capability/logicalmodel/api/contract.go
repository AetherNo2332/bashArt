// Package api is the contract of capability/logicalmodel: immutable published
// model revisions, group-scoped routing, user-group multipliers and route
// attempt durability. No price is recomputed here: this domain exposes the
// resolved facts billing/quoter and generation consume.
package api

import (
	"context"
	"encoding/json"
	"time"

	"bashart/backend/foundation/httpx"
	"bashart/backend/foundation/tx"
)

const (
	// MaxUserGroupRatioBPS is the upper bound of a group ratio (100x).
	MaxUserGroupRatioBPS int64 = 100 * 10000
	// MaxMultiplierBPS is the upper bound of any combined multiplier.
	MaxMultiplierBPS int64 = 1 << 40
)

// Machine-readable route evaluation reasons. Routing is the single source of
// both pool membership and these diagnostics (routing.Evaluate).
const (
	RouteReasonRouteDisabled        = "route_disabled"
	RouteReasonWeightInvalid        = "route_weight_invalid"
	RouteReasonChannelModelMissing  = "channel_model_unavailable"
	RouteReasonChannelDisabled      = "channel_disabled"
	RouteReasonChannelModelDisabled = "channel_model_disabled"
	RouteReasonGroupChannelDenied   = "group_channel_denied"
	RouteReasonCapabilityConflict   = "capability_spec_source_conflict"
	RouteReasonIntentNotCovered     = "intent_not_covered"
)

// Machine-readable availability / configuration error classifications used by
// the admin model projection and by route simulation.
const (
	AvailabilityNoRoute            = "no_available_route"
	AvailabilityCapabilityConflict = "capability_spec_source_conflict"
	AvailabilityNoRevision         = "no_published_revision"
	AvailabilityModelDisabled      = "model_disabled"
	AvailabilityChannelReadFailed  = "channel_read_failed"
	AvailabilityGroupUnavailable   = "group_policy_unavailable"
	AvailabilityIntentUnsupported  = "intent_not_supported"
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
	InputTokenPriceMicrocredits  int64     `json:"input_token_price_microcredits"`
	OutputTokenPriceMicrocredits int64     `json:"output_token_price_microcredits"`
	CachedTokenPriceMicrocredits int64     `json:"cached_token_price_microcredits"`
	CacheWriteTokenPriceMicrocredits int64  `json:"cache_write_token_price_microcredits"`
	LegacyModelIDs              []string  `json:"legacy_model_ids,omitempty"`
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

// ModelNameProjection is the read-time name snapshot an order or API log
// projects from the catalog (H-CHANNEL-16 / P8). It carries only the stable
// catalog facts id/code/name; no price fact rides along. Order/api-log rows
// persist the model key alone and resolve this projection at read time: no
// redundant name column is stored, the current price is never re-looked up
// here, and a missing model id is never projected as a fabricated name.
type ModelNameProjection struct {
	ID   string `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

// ModelDefault is one system/user default pointer to a logical model. It holds
// only the stable logical model ID; no display string, channel key or snapshot.
// This is the internal seam row: it never rides the wire. Surface consumers see
// ModelDefaultRow / ModelDefaultResolve instead.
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

// ModelDefaultRow is the stored model-default row projected onto the wire.
// It carries the CAS watermark Revision; no audit actor or timestamp rides along.
type ModelDefaultRow struct {
	ModelID    string `json:"model_id"`
	Scope      string `json:"scope"`
	ScopeID    string `json:"scope_id"`
	Capability string `json:"capability"`
	Revision   int64  `json:"revision"`
}

// ModelDefaultResolve is the resolved system/user default pointer. Found is
// false when no default is set; Revision rides only when found and is the CAS
// watermark a client can use for the next write.
type ModelDefaultResolve struct {
	ModelID  string `json:"model_id"`
	Scope    string `json:"scope"`
	Found    bool   `json:"found"`
	Revision int64  `json:"revision,omitempty"`
}

// Revision is an immutable published model version.
type Revision struct {
	ID           string          `json:"id"`
	LogicalModelID string        `json:"logical_model_id"`
	Version      int64           `json:"version"`
	CapabilitySpec json.RawMessage `json:"capability_spec"`
	DefaultOptions json.RawMessage `json:"default_options"`
	CreatedBy    string          `json:"created_by"`
	CreatedAt    time.Time       `json:"created_at"`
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
	SelectorKey                  string          `json:"selector_key"`
	Selector                     json.RawMessage `json:"selector"`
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
// CapabilityConfig is the read-only channel capability fact snapshot; it
// carries no channel configuration or credentials.
type RouteCandidate struct {
	Route                Route          `json:"route"`
	LogicalModel         LogicalModel   `json:"logical_model"`
	Revision             Revision       `json:"revision"`
	ChannelModelID       string         `json:"channel_model_id"`
	ChannelID            string         `json:"channel_id"`
	ChannelEnabled       bool           `json:"channel_enabled"`
	ChannelModelEnabled  bool           `json:"channel_model_enabled"`
	CapabilitySpec       json.RawMessage `json:"capability_spec"`
	CapabilityConfig     json.RawMessage `json:"capability_config,omitempty"`
}

// RouteEvaluation is one configured route's routing facts together with the
// reason codes that keep it out of the permitted pool. Candidates derives from
// Evaluate, so routing has exactly one implementation.
type RouteEvaluation struct {
	Candidate RouteCandidate `json:"candidate"`
	InPool    bool           `json:"in_pool"`
	Reasons   []string       `json:"reasons,omitempty"`
}

// ChannelAccess is the channel-side access fact of one channel model used by
// route resolution. It is a read-only snapshot owned by the logicalmodel
// contract. CapabilityConfig is a capability fact snapshot copied verbatim
// from the channel model (the sole source of capability facts); it lets release
// and routing time checks compare the revision's promised capability spec
// against what the channel can actually do. ChannelAccess still carries no
// channel configuration, credentials, or scope rules, and is never writable.
type ChannelAccess struct {
	ChannelID           string          `json:"channel_id"`
	ChannelEnabled      bool            `json:"channel_enabled"`
	ChannelModelEnabled bool            `json:"channel_model_enabled"`
	CapabilityConfig    json.RawMessage `json:"capability_config,omitempty"`
}

// ResolvedRoute is the complete route snapshot a task locks.
type ResolvedRoute struct {
	LogicalModel       LogicalModel   `json:"logical_model"`
	Revision           Revision       `json:"revision"`
	Route              Route          `json:"route"`
	ChannelModelID     string         `json:"channel_model_id"`
	ChannelID          string         `json:"channel_id"`
	CapabilitySpec     json.RawMessage `json:"capability_spec"`
}

// GroupOverride is one model-specific ratio/currency override. It rides inside
// UserGroup.ModelOverrides as one entry of a GroupOverride[].
//
// Wire contract (U11 / H-CHANNEL-13) — single source of truth:
//
//   - The only accepted and emitted JSON keys are the snake_case names below.
//     The legacy camelCase keys (modelKey, ratioBasisPoints,
//     pointsPerUsdMicrocredits, pointsPerCnyMicrocredits) are not accepted:
//     a camelCase key fails closed as an invalid input instead of being
//     silently dropped onto a zero/default override.
//   - An empty override set serializes as "[]". The model_overrides column
//     holds a GroupOverride[]; an empty or whitespace-only input normalizes to
//     [] through the existing group write-path normalization — never to null,
//     "{}" or an omitted array.
type GroupOverride struct {
	ModelKey         string `json:"model_key"`
	RatioBasisPoints int64  `json:"ratio_basis_points,omitempty"`
	PointsPerUSD     int64  `json:"points_per_usd_microcredits,omitempty"`
	PointsPerCNY     int64  `json:"points_per_cny_microcredits,omitempty"`
}

// BadgeStyle* are the accepted badge-style vocabulary for
// UserGroup.BadgeStyle. This block is the single source of truth for the
// badge-style list; the frontend derives its select options from these
// constants instead of keeping a second string list.
//
// Empty-value semantics: an empty BadgeStyle normalizes to BadgeStyleNone on
// write, matching migration 00016's column DEFAULT 'none'. Any other value
// outside this list fails closed as ErrInvalid: it is neither persisted nor
// silently coerced to a default style.
const (
	BadgeStyleNone = "none"
	BadgeStyleVIP  = "vip"
	BadgeStyleSVIP = "svip"
)

// UserGroup is an access/pricing group. Code "default" cannot be deleted.
//
// ChannelIDs, IsDefault, OverrideCount and UserCount are read-time projection
// facts, not persisted columns; Group/List compute them when the row is read.
//
// Channel visibility (H-CHANNEL-14 / U12): when AllChannels is false the group
// sees only the channels granted through UpdateChannels. The write path does
// not require at least one granted channel at create/update time; an
// AllChannels=false group with no granted channels has no usable model. The
// frontend surfaces the "group will have no available models" hint; the
// backend never silently flips AllChannels to true to rescue an empty grant
// set.
//
// Currency (U9): PointsPerUSD and PointsPerCNY are both carried side by side.
// The legacy either/or derivation (pick USD when PointsPerUSD > 0, else CNY)
// is not reproduced here; the caller renders whichever rate is configured.
//
// Units (U10): the backend keeps the raw stored units unchanged — ratio in
// basis points (10000 = 100%), currency rates in microcredits (1e6). Decimal
// formatting and any microcredit-to-display conversion live in the form /
// adapter display layer; the backend does not convert.
type UserGroup struct {
	ID                 string    `json:"id"`
	Code               string    `json:"code"`
	Name               string    `json:"name"`
	Description        string    `json:"description,omitempty"`
	BadgeLabel         string    `json:"badge_label,omitempty"`
	BadgeStyle         string    `json:"badge_style,omitempty"` // one of BadgeStyleNone / BadgeStyleVIP / BadgeStyleSVIP; empty normalizes to BadgeStyleNone
	SortOrder          int       `json:"sort_order"`
	RatioBasisPoints   int64     `json:"ratio_basis_points"`
	PointsPerUSD       int64     `json:"points_per_usd"`
	PointsPerCNY       int64     `json:"points_per_cny"`
	AllChannels        bool            `json:"all_channels"` // false: only explicitly granted channels are visible
	ModelOverrides    []GroupOverride `json:"model_overrides,omitempty"`
	ChannelIDs         []string  `json:"channel_ids,omitempty"`
	IsDefault          bool      `json:"is_default"`
	OverrideCount      int       `json:"override_count"`
	UserCount          int       `json:"user_count"`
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

// AdminRouteView is the per-route availability fact carried by AdminModelView.
// It contains channel-side capability facts only: no keys or credentials.
type AdminRouteView struct {
	RouteID             string `json:"route_id"`
	ChannelModelID      string `json:"channel_model_id"`
	ChannelID           string `json:"channel_id"`
	Enabled             bool   `json:"enabled"`
	Priority            int    `json:"priority"`
	Weight              int    `json:"weight"`
	ChannelEnabled      bool   `json:"channel_enabled"`
	ChannelModelEnabled bool   `json:"channel_model_enabled"`
	CapabilityConflict  bool   `json:"capability_conflict"`
	Reason              string `json:"reason,omitempty"`
}

// AdminModelDetail is the admin editor detail payload. The raw model, active
// revision and price SKUs ride along for form prefill; availability facts are
// projected by the same simulation.Project pass that feeds AdminModelView, so
// the detail surface never carries a second availability/conflict/reason rule.
// Revision is nil when the model has no active revision; revision and SKU read
// failures are propagated as explicit errors instead of being silently dropped
// to empty collections.
type AdminModelDetail struct {
	Model                 LogicalModel     `json:"model"`
	Revision              *Revision        `json:"revision,omitempty"`
	PriceSKUs             []PriceSKU       `json:"price_skus"`
	RouteAvailable        bool             `json:"route_available"`
	RouteError            string           `json:"route_error,omitempty"`
	CapabilitySourceError string           `json:"capability_source_error,omitempty"`
	Routes                []AdminRouteView `json:"routes"`
}

// AdminModelView is the narrow read projection the admin model directory
// lists. It omits archived rows. The active revision's capability spec rides
// along on this projection, so the admin list never re-reads detail rows or
// keeps a second capability-spec cache.
type AdminModelView struct {
	ID                    string           `json:"id"`
	Code                  string           `json:"code"`
	Name                  string           `json:"name"`
	Icon                  string           `json:"icon,omitempty"`
	Description           string           `json:"description,omitempty"`
	Capability            string           `json:"capability"`
	Enabled               bool             `json:"enabled"`
	SortOrder             int              `json:"sort_order"`
	RevisionSequence      int64            `json:"revision_sequence"`
	ActiveRevisionID      string           `json:"active_revision_id,omitempty"`
	SourceChannelModelID  string           `json:"source_channel_model_id,omitempty"`
	PricePolicy           string           `json:"price_policy,omitempty"`
	BillingMode           string           `json:"billing_mode,omitempty"`
	UnitPriceMicrocredits int64            `json:"unit_price_microcredits"`
	CapabilitySpec        json.RawMessage `json:"capability_spec,omitempty"`
	UpdatedAt             time.Time        `json:"updated_at"`
	RouteAvailable        bool             `json:"route_available"`
	RouteError            string           `json:"route_error,omitempty"`
	CapabilitySourceError string           `json:"capability_source_error,omitempty"`
	Routes                []AdminRouteView `json:"routes,omitempty"`
}

// FrontendModelSummary is the narrow catalog projection backing the
// frontendModelsEnabled switch (H-CHANNEL-19 / A7). The logicalmodel catalog
// is the single source of truth for "this model is a frontend model": a row
// qualifies only when Enabled == true and its ActiveRevisionID points at an
// existing revision row. Archived rows, disabled models, models without an
// active revision, and models whose active revision row is missing do not
// qualify. Channel / upstream models are not consulted and do not participate
// in this switch; no second model list or enabled-source may be kept outside
// this contract.
type FrontendModelSummary struct {
	ID         string `json:"id"`
	Code       string `json:"code"`
	Name       string `json:"name"`
	Capability string `json:"capability"`
	SortOrder  int    `json:"sort_order"`
}

// SimulationIntent is an admin route-simulation request. Capability is one of
// CapabilityText/Image/Video/Audio, operation is non-empty, and input is an
// optional object of non-negative reference-input counts.
type SimulationIntent struct {
	Capability string         `json:"capability"`
	Operation  string         `json:"operation"`
	Input      map[string]int `json:"input,omitempty"`
}

// SimulationCandidate is the diagnostic view of one configured route. It
// carries channel model capability facts and priority/weight only; channel
// keys, credentials and configuration are never part of this DTO.
type SimulationCandidate struct {
	RouteID              string          `json:"route_id"`
	ChannelModelID       string          `json:"channel_model_id"`
	ChannelID            string          `json:"channel_id"`
	Enabled              bool            `json:"enabled"`
	Priority             int             `json:"priority"`
	Weight               int             `json:"weight"`
	ChannelEnabled       bool            `json:"channel_enabled"`
	ChannelModelEnabled  bool            `json:"channel_model_enabled"`
	CapabilityConfig     json.RawMessage `json:"capability_config,omitempty"`
	CapabilitySpec       json.RawMessage `json:"capability_spec,omitempty"`
	InPool               bool            `json:"in_pool"`
	Matched              bool            `json:"matched"`
	Selected             bool            `json:"selected"`
	Reasons              []string        `json:"reasons,omitempty"`
}

// SimulationResult is the read-only diagnostic outcome of one simulated
// intent. ErrorCategory is empty when at least one route can serve the intent.
type SimulationResult struct {
	ModelID             string                `json:"model_id"`
	Capability          string                `json:"capability"`
	Operation           string                `json:"operation"`
	ProductMatch        bool                  `json:"product_match"`
	ProductMatchReasons []string              `json:"product_match_reasons,omitempty"`
	SelectedRouteID     string                `json:"selected_route_id,omitempty"`
	Candidates          []SimulationCandidate `json:"candidates"`
	ErrorCategory       string                `json:"error_category,omitempty"`
}

// ActionStatusResult is the shared success receipt for a write that returns
// only an action status. The shape lives in foundation/httpx; this alias keeps
// the capability receipt name on the wire. Empty-body 200 paths are unchanged.
type ActionStatusResult = httpx.StatusResult

// FrontendModelDetail is the public model detail payload: the catalog row plus
// the active revision and its routes when readable. Price SKUs never ride the
// public wire; the admin editor detail (AdminModelDetail) is a separate payload.
type FrontendModelDetail struct {
	Model    LogicalModel `json:"model"`
	Revision *Revision    `json:"revision,omitempty"`
	Routes   []Route      `json:"routes,omitempty"`
}

// RevisionPublishInput is the publish-revision write body. capability_spec and
// default_options are raw JSON; an empty capability spec is rejected by
// catalog validation, empty options normalize to "{}" on the publish path.
type RevisionPublishInput struct {
	CapabilitySpec json.RawMessage `json:"capability_spec"`
	DefaultOptions json.RawMessage `json:"default_options"`
}

// GroupChannelGrantInput replaces a group's explicit channel grants. An empty
// grant set clears the recorded channels.
type GroupChannelGrantInput struct {
	ChannelIDs []string `json:"channel_ids"`
}

// GroupChannelGrantResult lists the explicit channel grants recorded for one
// group; an empty grant set serializes as [] rather than null.
type GroupChannelGrantResult struct {
	ChannelIDs []string `json:"channel_ids"`
}

// UserModelDefaultInput is the signed-in user's model-default write body. The
// scope is always forced to "user" by the surface; a client-supplied scope is
// not accepted.
type UserModelDefaultInput struct {
	Capability       string `json:"capability"`
	ModelID          string `json:"model_id"`
	ExpectedRevision int64  `json:"expected_revision"`
}

// AdminModelDefaultInput is the system/admin model-default write body.
type AdminModelDefaultInput struct {
	Scope            string `json:"scope"`
	ScopeID          string `json:"scope_id"`
	Capability       string `json:"capability"`
	ModelID          string `json:"model_id"`
	ExpectedRevision int64  `json:"expected_revision"`
}

// Simulator is the admin read-only route simulation port. It reuses the
// routing pool and capability specification checks; it never dispatches.
type Simulator interface {
	Simulate(ctx context.Context, actor, modelID string, intent SimulationIntent) (SimulationResult, error)
}

// FrontendModelsGate is the narrow port through which the public /api/models
// read surface observes the site-level frontendModelsEnabled switch. The
// switch itself lives in policysettings; logicalmodel reads no setting table
// and imports no policysettings contract. Assembly supplies the adapter. A
// nil port fails closed: the public catalog reads as disabled instead of
// being widened to the full model list.
type FrontendModelsGate interface {
	FrontendModelsEnabled(ctx context.Context) (bool, error)
}

// Directory is the read-side catalog.
type Directory interface {
	Model(ctx context.Context, id string) (LogicalModel, error)
	ModelByCode(ctx context.Context, code string) (LogicalModel, error)
	Models(ctx context.Context, includeArchived bool) ([]LogicalModel, error)
	// ModelNamesByIDs resolves the catalog code/name facts for a batch of model
	// ids (H-CHANNEL-16 / P8). Every matching row is returned, including archived
	// rows, mirroring the point read Model: a historical order or log still shows
	// the model name resolved at read time. An id with no matching row is simply
	// absent from the result; no name is fabricated for a missing id, and no
	// price fact rides along. Result order is not guaranteed; consumers key on ID.
	ModelNamesByIDs(ctx context.Context, ids []string) ([]ModelNameProjection, error)
	AdminModels(ctx context.Context) ([]AdminModelView, error)
	AdminModelDetail(ctx context.Context, id string) (AdminModelDetail, error)
	// FrontendModels returns the catalog models eligible for the frontend model
	// switch (H-CHANNEL-19 / A7; see FrontendModelSummary for the single-source
	// filter). It reads only the logicalmodel catalog; channel/upstream tables
	// are never consulted. A models or revision read failure propagates
	// explicitly; an active revision whose row is missing fails closed instead
	// of being projected as usable.
	FrontendModels(ctx context.Context) ([]FrontendModelSummary, error)
	Revision(ctx context.Context, id string) (Revision, error)
	Routes(ctx context.Context, revisionID string) ([]Route, error)
	PriceSKUs(ctx context.Context, revisionID string) ([]PriceSKU, error)
}

// Admin owns immutable revisions and routing configuration writes.
type Admin interface {
	CreateModel(ctx context.Context, actor string, model LogicalModel) (LogicalModel, error)
	UpdateModel(ctx context.Context, actor string, model LogicalModel) (LogicalModel, error)
	ArchiveModel(ctx context.Context, actor, id string) error
	PublishRevision(ctx context.Context, actor, modelID string, capabilitySpec, defaultOptions json.RawMessage) (Revision, error)
	SaveRoute(ctx context.Context, actor string, route Route) (Route, error)
	DeleteRoute(ctx context.Context, actor, id string) error
	SavePriceSKU(ctx context.Context, actor string, sku PriceSKU) (PriceSKU, error)
	DeletePriceSKU(ctx context.Context, actor, id string) error
}

// Router resolves a group-scoped, weighted candidate from a published revision.
// Evaluate is the diagnostic counterpart of Candidates: both derive from the
// same single routing pass over all configured routes.
type Router interface {
	Candidates(ctx context.Context, modelID, groupCode string) ([]RouteCandidate, error)
	Evaluate(ctx context.Context, modelID, groupCode string) ([]RouteEvaluation, error)
	Select(ctx context.Context, modelID, groupCode string, seed int64) (RouteCandidate, error)
	Resolve(ctx context.Context, modelID, groupCode string, seed int64) (ResolvedRoute, error)
}

// Groups owns group CRUD, the read projection and channel grants on the admin
// surface. Policy and multiplier/currency rules live on the internal GroupRules
// seam: they are consumed by routing and assembly preflight, never by the HTTP
// surface, so the GroupPolicy projection does not ride the generated wire.
type Groups interface {
	Create(ctx context.Context, actor string, group UserGroup) (UserGroup, error)
	Update(ctx context.Context, actor string, group UserGroup) (UserGroup, error)
	Delete(ctx context.Context, actor, id string) error
	Group(ctx context.Context, code string) (UserGroup, error)
	List(ctx context.Context) ([]UserGroup, error)
	UpdateChannels(ctx context.Context, actor, groupID string, channelIDs []string) (UserGroup, error)
	GroupChannels(ctx context.Context, groupID string) ([]string, error)
}

// GroupRules is the internal seam for group policy, multiplier and currency
// rules. It is not a surface contract: assembly and routing call it directly,
// and its GroupPolicy projection is excluded from the generated wire DTO set.
type GroupRules interface {
	Policy(ctx context.Context, code string) (GroupPolicy, error)
	EffectiveMultiplier(ctx context.Context, code, modelKey string) (int64, error)
	ConvertPrice(ctx context.Context, code string, priceMicrocredits int64, currency, modelKey string) (int64, error)
}

// Attempts owns the dispatch journal and the stale-worker uncertainty guard.
type Attempts interface {
	Start(ctx context.Context, attempt RouteAttempt) (RouteAttempt, error)
	Advance(ctx context.Context, id string, state DispatchState, providerRequestID, code, message string) (RouteAttempt, error)
	Recover(ctx context.Context, taskID string, routeRun, attempts int) (RouteAttempt, bool, error)
}

// Defaults owns the system/user default model pointers. Resolve applies the
// user -> system -> unset priority; Set is a revision-CAS write that validates
// the model before it lands. The wire DTOs ModelDefaultRow / ModelDefaultResolve
// are projected at the api boundary; the internal seam row stays in store.
type Defaults interface {
	Resolve(ctx context.Context, capability, userID string) (ModelDefaultResolve, bool, error)
	Get(ctx context.Context, scope, scopeID, capability string) (ModelDefaultRow, bool, error)
	List(ctx context.Context, scope, scopeID string) ([]ModelDefaultRow, error)
	Set(ctx context.Context, actor, scope, scopeID, capability, modelID string, expectedRevision int64) (ModelDefaultRow, error)
}

// Audit is the narrow audit sink adapted by assembly to audit.Recorder.
// RecordTx runs inside the caller's database transaction so value writes and
// audit entries commit or roll back atomically (and avoid SQLite self-locks).
type Audit interface {
	Record(ctx context.Context, actor, action, targetType, targetID, summary string, metadata map[string]string) error
	RecordTx(ctx context.Context, txn tx.Tx, actor, action, targetType, targetID, summary string, metadata map[string]string) error
}
