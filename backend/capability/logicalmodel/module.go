package logicalmodel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/capability/logicalmodel/attempts"
	"bashart/backend/capability/logicalmodel/capabilityguard"
	"bashart/backend/capability/logicalmodel/catalog"
	"bashart/backend/capability/logicalmodel/defaultmodels"
	"bashart/backend/capability/logicalmodel/group"
	"bashart/backend/capability/logicalmodel/reasoning"
	"bashart/backend/capability/logicalmodel/routing"
	"bashart/backend/capability/logicalmodel/simulation"
	"bashart/backend/capability/logicalmodel/window"
	"bashart/backend/foundation/tx"
)

// Module is the logicalmodel aggregate. All mutable facts live in the injected
// store; published revision rows are insert-only in that store.
type Module struct {
	store        api.Store
	audit        api.Audit
	channels     api.ChannelDirectory
	groupUsers   api.GroupUserCounter
	frontendGate api.FrontendModelsGate
	now          func() time.Time
	newID        func() (string, error)
	group        *group.T
	catalog      *catalog.T
	routing      *routing.T
	simulation   *simulation.T
	attempts     *attempts.T
	defaults     api.Defaults
}

// New is the only constructor of capability/logicalmodel.
func New(deps api.Deps) (*Module, error) {
	if deps.Store == nil || deps.Audit == nil || deps.Channels == nil || deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("logicalmodel: Store, Audit, Channels, Now and NewID are required")
	}
	groupSvc, err := group.New(group.Deps{})
	if err != nil {
		return nil, err
	}
	catalogSvc, err := catalog.New(catalog.Deps{Store: deps.Store, Now: deps.Now})
	if err != nil {
		return nil, err
	}
	attemptSvc, err := attempts.New(attempts.Deps{Store: deps.Store, Now: deps.Now})
	if err != nil {
		return nil, err
	}
	m := &Module{store: deps.Store, audit: deps.Audit, channels: deps.Channels, groupUsers: deps.GroupUsers,
		frontendGate: deps.FrontendModelsGate, now: deps.Now, newID: deps.NewID,
		group: groupSvc, catalog: catalogSvc, attempts: attemptSvc, defaults: unavailableDefaults{}}
	if deps.DefaultStore != nil && deps.ValidateModel != nil {
		defaultsSvc, err := defaultmodels.New(defaultmodels.Deps{
			Store:         deps.DefaultStore,
			ValidateModel: deps.ValidateModel,
			Audit: func(ctx context.Context, txn tx.Tx, actor, action, targetType, targetID, summary string, metadata map[string]string) error {
				return m.recordTx(ctx, txn, actor, action, targetType, targetID, summary, metadata)
			},
			Now: deps.Now,
		})
		if err != nil {
			return nil, err
		}
		m.defaults = defaultsSvc
	}
	routingSvc, err := routing.New(routing.Deps{Source: deps.Store, Channels: deps.Channels, Policy: m.Policy, Covers: capabilityguard.Covers})
	if err != nil {
		return nil, err
	}
	m.routing = routingSvc
	simulationSvc, err := simulation.New(simulation.Deps{
		Evaluate: m.routing.Evaluate,
		Select:   m.routing.Select,
		Covers:   capabilityguard.Covers,
	})
	if err != nil {
		return nil, err
	}
	m.simulation = simulationSvc
	return m, nil
}

// Defaults exposes the model-default invariant. When assembly has not supplied
// DefaultStore and ValidateModel yet, the returned surface fails closed instead
// of panicking or inventing defaults.
func (m *Module) Defaults() api.Defaults { return m.defaults }

// unavailableDefaults is the fail-closed surface used before assembly injects
// the model-default ports. It is replaced by defaultmodels.T in New.
type unavailableDefaults struct{}

var _ api.Defaults = unavailableDefaults{}

func defaultsUnavailable() error {
	return fmt.Errorf("%w: model defaults are not configured", api.ErrInvalid)
}

func (unavailableDefaults) Resolve(context.Context, string, string) (api.ModelDefaultResolve, bool, error) {
	return api.ModelDefaultResolve{}, false, defaultsUnavailable()
}

func (unavailableDefaults) Get(context.Context, string, string, string) (api.ModelDefaultRow, bool, error) {
	return api.ModelDefaultRow{}, false, defaultsUnavailable()
}

func (unavailableDefaults) List(context.Context, string, string) ([]api.ModelDefaultRow, error) {
	return nil, defaultsUnavailable()
}

func (unavailableDefaults) Set(context.Context, string, string, string, string, string, int64) (api.ModelDefaultRow, error) {
	return api.ModelDefaultRow{}, defaultsUnavailable()
}

func (m *Module) stamp() time.Time { return m.now().UTC() }

func (m *Module) record(ctx context.Context, actor, action, targetType, targetID, summary string, metadata map[string]string) error {
	if strings.TrimSpace(actor) == "" {
		return fmt.Errorf("%w: actor is required", api.ErrInvalid)
	}
	if err := m.audit.Record(ctx, actor, action, targetType, targetID, summary, metadata); err != nil {
		return fmt.Errorf("logicalmodel: audit: %w", err)
	}
	return nil
}

func (m *Module) recordTx(ctx context.Context, txn tx.Tx, actor, action, targetType, targetID, summary string, metadata map[string]string) error {
	if strings.TrimSpace(actor) == "" {
		return fmt.Errorf("%w: actor is required", api.ErrInvalid)
	}
	if err := m.audit.RecordTx(ctx, txn, actor, action, targetType, targetID, summary, metadata); err != nil {
		return fmt.Errorf("logicalmodel: audit: %w", err)
	}
	return nil
}

func requireActor(actor string) error {
	if strings.TrimSpace(actor) == "" {
		return fmt.Errorf("%w: actor is required", api.ErrInvalid)
	}
	return nil
}

func validCapability(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "text", "image", "video", "audio":
		return true
	default:
		return false
	}
}

func (m *Module) validateModelFields(model api.LogicalModel) error {
	model.Code = strings.TrimSpace(model.Code)
	if model.Code == "" || strings.TrimSpace(model.Name) == "" {
		return fmt.Errorf("%w: code and name are required", api.ErrInvalid)
	}
	if !validCapability(model.Capability) {
		return fmt.Errorf("%w: capability must be text, image, video or audio", api.ErrInvalid)
	}
	for _, price := range []int64{model.UnitPriceMicrocredits, model.InputTokenPriceMicrocredits, model.OutputTokenPriceMicrocredits,
		model.CachedTokenPriceMicrocredits, model.CacheWriteTokenPriceMicrocredits} {
		if price < 0 {
			return fmt.Errorf("%w: prices must be non-negative", api.ErrInvalid)
		}
	}
	return nil
}

// CreateModel inserts the public catalog row.
func (m *Module) CreateModel(ctx context.Context, actor string, model api.LogicalModel) (api.LogicalModel, error) {
	if strings.TrimSpace(actor) == "" {
		return api.LogicalModel{}, fmt.Errorf("%w: actor is required", api.ErrInvalid)
	}
	model.Code = strings.TrimSpace(model.Code)
	model.Capability = strings.ToLower(strings.TrimSpace(model.Capability))
	if err := m.validateModelFields(model); err != nil {
		return api.LogicalModel{}, err
	}
	if existing, err := m.store.ModelByCode(ctx, model.Code); err == nil && existing.ID != "" {
		return api.LogicalModel{}, fmt.Errorf("%w: model code %q already exists", api.ErrConflict, model.Code)
	} else if err != nil && !errors.Is(err, api.ErrNotFound) {
		return api.LogicalModel{}, err
	}
	if strings.TrimSpace(model.ID) == "" {
		id, err := m.newID()
		if err != nil {
			return api.LogicalModel{}, err
		}
		model.ID = id
	}
	now := m.stamp()
	model.CreatedAt, model.UpdatedAt = now, now
	model.RevisionSequence, model.ActiveRevisionID = 0, ""
	if model.LegacyModelIDs == nil {
		model.LegacyModelIDs = []string{}
	}
	if model.PricePolicy == "" {
		model.PricePolicy = "channel"
	}
	saved, err := m.store.SaveModel(ctx, model)
	if err != nil {
		return api.LogicalModel{}, err
	}
	if err := m.record(ctx, actor, "logical_model.create", "logical_model", saved.ID, "created logical model", map[string]string{"code": saved.Code}); err != nil {
		return api.LogicalModel{}, err
	}
	return saved, nil
}

// UpdateModel updates descriptive fields without touching revision pointers.
func (m *Module) UpdateModel(ctx context.Context, actor string, model api.LogicalModel) (api.LogicalModel, error) {
	if err := requireActor(actor); err != nil {
		return api.LogicalModel{}, err
	}
	if strings.TrimSpace(model.ID) == "" {
		return api.LogicalModel{}, fmt.Errorf("%w: model id is required", api.ErrInvalid)
	}
	existing, err := m.store.Model(ctx, model.ID)
	if err != nil {
		return api.LogicalModel{}, err
	}
	if !existing.ArchivedAt.IsZero() {
		return api.LogicalModel{}, fmt.Errorf("%w: archived model cannot be updated", api.ErrConflict)
	}
	model.Code = strings.TrimSpace(model.Code)
	model.Capability = strings.ToLower(strings.TrimSpace(model.Capability))
	if err := m.validateModelFields(model); err != nil {
		return api.LogicalModel{}, err
	}
	if other, err := m.store.ModelByCode(ctx, model.Code); err == nil && other.ID != model.ID {
		return api.LogicalModel{}, fmt.Errorf("%w: model code %q already exists", api.ErrConflict, model.Code)
	} else if err != nil && !errors.Is(err, api.ErrNotFound) {
		return api.LogicalModel{}, err
	}
	model.CreatedAt = existing.CreatedAt
	model.UpdatedAt = m.stamp()
	model.RevisionSequence, model.ActiveRevisionID = existing.RevisionSequence, existing.ActiveRevisionID
	if model.LegacyModelIDs == nil {
		model.LegacyModelIDs = []string{}
	}
	saved, err := m.store.SaveModel(ctx, model)
	if err != nil {
		return api.LogicalModel{}, err
	}
	if err := m.record(ctx, actor, "logical_model.update", "logical_model", saved.ID, "updated logical model", nil); err != nil {
		return api.LogicalModel{}, err
	}
	return saved, nil
}

// ArchiveModel hides a public model while keeping old revisions pinned.
func (m *Module) ArchiveModel(ctx context.Context, actor, id string) error {
	if err := requireActor(actor); err != nil {
		return err
	}
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: model id is required", api.ErrInvalid)
	}
	if err := m.store.ArchiveModel(ctx, id, m.stamp()); err != nil {
		return err
	}
	return m.record(ctx, actor, "logical_model.archive", "logical_model", id, "archived logical model", nil)
}

// PublishRevision atomically creates the next immutable revision.
func (m *Module) PublishRevision(ctx context.Context, actor, modelID string, capabilitySpec, defaultOptions json.RawMessage) (api.Revision, error) {
	if err := requireActor(actor); err != nil {
		return api.Revision{}, err
	}
	// The reasoning declaration is part of the revision's capability promise;
	// validate its shape before the immutable row is written.
	if err := reasoning.Validate(string(capabilitySpec)); err != nil {
		return api.Revision{}, err
	}
	// The optional token-window declaration is part of the revision's
	// capability promise too; malformed/zero/negative/fractional values fail
	// closed before the immutable row is written.
	if err := window.Validate(string(capabilitySpec)); err != nil {
		return api.Revision{}, err
	}
	revision, err := m.catalog.Publish(ctx, modelID, capabilitySpec, defaultOptions, actor)
	if err != nil {
		return api.Revision{}, err
	}
	if err := m.record(ctx, actor, "logical_model.publish_revision", "logical_model", modelID, "published immutable revision", map[string]string{"revision_id": revision.ID, "version": fmt.Sprint(revision.Version)}); err != nil {
		return api.Revision{}, err
	}
	return revision, nil
}

// SaveRoute inserts or updates one configured route.
func (m *Module) SaveRoute(ctx context.Context, actor string, route api.Route) (api.Route, error) {
	if err := requireActor(actor); err != nil {
		return api.Route{}, err
	}
	if route.ChannelModelID == "" || route.LogicalModelRevisionID == "" {
		return api.Route{}, fmt.Errorf("%w: route revision and channel model are required", api.ErrInvalid)
	}
	if route.Weight <= 0 {
		return api.Route{}, fmt.Errorf("%w: route weight must be positive", api.ErrInvalid)
	}
	rev, err := m.store.Revision(ctx, route.LogicalModelRevisionID)
	if err != nil {
		return api.Route{}, err
	}
	// 发布期覆盖校验（fail-closed）：revision 承诺必须被渠道能力事实覆盖。
	// 只读不写：绝不改写 revision（INV-2），不匹配时直接返回，不落 store、不记成功审计。
	access, err := m.channels.ChannelAccess(ctx, route.ChannelModelID)
	if errors.Is(err, api.ErrNotFound) {
		// 渠道模型不存在/不可路由时保持既有语义（不在此处拒绝绑定）：
		// 该事实由路由期 Candidates 的 ErrNotFound 过滤兜底；若在这里 fail-closed，
		// 会改变未绑定渠道模型的历史绑定行为，且契约测试依赖该行为。
	} else if err != nil {
		// 非 ErrNotFound 的读失败照原样传播。
		return api.Route{}, err
	} else if !capabilityguard.Covers(string(access.CapabilityConfig), string(rev.CapabilitySpec)) {
		return api.Route{}, fmt.Errorf("%w: revision %s not covered by channel model %s",
			api.ErrCapabilityMismatch, route.LogicalModelRevisionID, route.ChannelModelID)
	}
	if strings.TrimSpace(route.ID) == "" {
		id, err := m.newID()
		if err != nil {
			return api.Route{}, err
		}
		route.ID = id
	}
	now := m.stamp()
	if route.CreatedAt.IsZero() {
		route.CreatedAt = now
	}
	route.UpdatedAt = now
	saved, err := m.store.SaveRoute(ctx, route)
	if err != nil {
		return api.Route{}, err
	}
	if err := m.record(ctx, actor, "logical_route.save", "logical_model_revision", route.LogicalModelRevisionID, "saved route", map[string]string{"route_id": saved.ID, "channel_model_id": saved.ChannelModelID}); err != nil {
		return api.Route{}, err
	}
	return saved, nil
}

// DeleteRoute removes one route configuration row.
func (m *Module) DeleteRoute(ctx context.Context, actor, id string) error {
	if err := requireActor(actor); err != nil {
		return err
	}
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: route id is required", api.ErrInvalid)
	}
	if err := m.store.DeleteRoute(ctx, id); err != nil {
		return err
	}
	return m.record(ctx, actor, "logical_route.delete", "route", id, "deleted route", nil)
}

// SavePriceSKU persists one price selector for a revision.
func (m *Module) SavePriceSKU(ctx context.Context, actor string, sku api.PriceSKU) (api.PriceSKU, error) {
	if err := requireActor(actor); err != nil {
		return api.PriceSKU{}, err
	}
	if sku.LogicalModelRevisionID == "" || strings.TrimSpace(sku.Code) == "" {
		return api.PriceSKU{}, fmt.Errorf("%w: SKU revision and code are required", api.ErrInvalid)
	}
	if _, err := m.store.Revision(ctx, sku.LogicalModelRevisionID); err != nil {
		return api.PriceSKU{}, err
	}
	for _, price := range []int64{sku.UnitPriceMicrocredits, sku.InputTokenPriceMicrocredits, sku.OutputTokenPriceMicrocredits, sku.CachedTokenPriceMicrocredits} {
		if price < 0 {
			return api.PriceSKU{}, fmt.Errorf("%w: SKU prices must be non-negative", api.ErrInvalid)
		}
	}
	if strings.TrimSpace(sku.ID) == "" {
		id, err := m.newID()
		if err != nil {
			return api.PriceSKU{}, err
		}
		sku.ID = id
	}
	if sku.Selector == nil {
		sku.Selector = json.RawMessage("{}")
	}
	now := m.stamp()
	sku.CreatedAt, sku.UpdatedAt = now, now
	saved, err := m.store.SavePriceSKU(ctx, sku)
	if err != nil {
		return api.PriceSKU{}, err
	}
	if err := m.record(ctx, actor, "logical_model.save_price_sku", "logical_model_revision", sku.LogicalModelRevisionID, "saved price SKU", map[string]string{"sku_id": saved.ID, "code": saved.Code}); err != nil {
		return api.PriceSKU{}, err
	}
	return saved, nil
}

// DeletePriceSKU soft-deletes one SKU.
func (m *Module) DeletePriceSKU(ctx context.Context, actor, id string) error {
	if err := requireActor(actor); err != nil {
		return err
	}
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: SKU id is required", api.ErrInvalid)
	}
	if err := m.store.DeletePriceSKU(ctx, id, m.stamp()); err != nil {
		return err
	}
	return m.record(ctx, actor, "logical_model.delete_price_sku", "price_sku", id, "deleted price SKU", nil)
}

// Model returns a model by id.
func (m *Module) Model(ctx context.Context, id string) (api.LogicalModel, error) {
	return m.store.Model(ctx, id)
}

// ModelByCode resolves the public code and legacy model ids.
func (m *Module) ModelByCode(ctx context.Context, code string) (api.LogicalModel, error) {
	return m.catalog.Resolve(ctx, code)
}

// Models lists active (or all) logical models.
func (m *Module) Models(ctx context.Context, includeArchived bool) ([]api.LogicalModel, error) {
	return m.store.Models(ctx, includeArchived)
}

// ModelNamesByIDs resolves catalog code/name facts for a batch of model keys
// (H-CHANNEL-16 / P8). It reuses the catalog batch read; there is no second
// model list or name cache. Missing ids are absent from the projection and no
// name is fabricated; prices are never projected here.
func (m *Module) ModelNamesByIDs(ctx context.Context, ids []string) ([]api.ModelNameProjection, error) {
	models, err := m.store.ModelsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]api.ModelNameProjection, 0, len(models))
	for _, model := range models {
		out = append(out, api.ModelNameProjection{ID: model.ID, Code: model.Code, Name: model.Name})
	}
	return out, nil
}

// FrontendModels projects the catalog models eligible for the frontend model
// switch (H-CHANNEL-19 / A7). The catalog is the single source: enabled models
// whose active revision row is present. Archived/disabled/revision-less models
// and channel/upstream models are excluded; the revision batch read and a
// missing active revision row fail closed rather than being projected as
// usable.
func (m *Module) FrontendModels(ctx context.Context) ([]api.FrontendModelSummary, error) {
	models, err := m.store.Models(ctx, false)
	if err != nil {
		return nil, err
	}
	revisionIDs := make([]string, 0, len(models))
	for _, model := range models {
		if model.Enabled && model.ActiveRevisionID != "" {
			revisionIDs = append(revisionIDs, model.ActiveRevisionID)
		}
	}
	revisions, err := m.store.RevisionsByIDs(ctx, revisionIDs)
	if err != nil {
		return nil, err
	}
	out := make([]api.FrontendModelSummary, 0, len(models))
	for _, model := range models {
		if !model.Enabled || model.ActiveRevisionID == "" {
			continue
		}
		if _, ok := revisions[model.ActiveRevisionID]; !ok {
			return nil, fmt.Errorf("%w: active revision %s of model %s", api.ErrNotFound, model.ActiveRevisionID, model.ID)
		}
		out = append(out, api.FrontendModelSummary{
			ID: model.ID, Code: model.Code, Name: model.Name,
			Capability: model.Capability, SortOrder: model.SortOrder,
		})
	}
	return out, nil
}

// FrontendModelsEnabled reports the site-level switch gating the public
// /api/models catalog. A nil injected port fails closed (false, nil); a
// non-nil port delegates, and any read error propagates unchanged. The
// qualified model set itself is still FrontendModels; this method only
// resolves the on/off switch.
func (m *Module) FrontendModelsEnabled(ctx context.Context) (bool, error) {
	if m.frontendGate == nil {
		return false, nil
	}
	return m.frontendGate.FrontendModelsEnabled(ctx)
}

// AdminModels projects active models into the narrow admin directory view.
// It does not change model catalog ownership or expose archived rows. Route
// availability and capability-source error classifications are derived from
// the same routing evaluation used by Candidates and Simulate. Active
// revisions are read in one batch; a pinned active revision whose row is
// missing is a read failure, not an empty spec.
func (m *Module) AdminModels(ctx context.Context) ([]api.AdminModelView, error) {
	models, err := m.store.Models(ctx, false)
	if err != nil {
		return nil, err
	}
	revisionIDs := make([]string, 0, len(models))
	for _, model := range models {
		if model.ActiveRevisionID != "" {
			revisionIDs = append(revisionIDs, model.ActiveRevisionID)
		}
	}
	revisions, err := m.store.RevisionsByIDs(ctx, revisionIDs)
	if err != nil {
		return nil, err
	}
	out := make([]api.AdminModelView, 0, len(models))
	for _, model := range models {
		view := api.AdminModelView{
			ID: model.ID, Code: model.Code, Name: model.Name, Icon: model.Icon,
			Description: model.Description, Capability: model.Capability, Enabled: model.Enabled,
			SortOrder: model.SortOrder, RevisionSequence: model.RevisionSequence,
			ActiveRevisionID: model.ActiveRevisionID, SourceChannelModelID: model.SourceChannelModelID,
			PricePolicy: model.PricePolicy, BillingMode: model.BillingMode,
			UnitPriceMicrocredits: model.UnitPriceMicrocredits, UpdatedAt: model.UpdatedAt,
		}
		if model.ActiveRevisionID != "" {
			revision, ok := revisions[model.ActiveRevisionID]
			if !ok {
				return nil, fmt.Errorf("%w: active revision %s of model %s", api.ErrNotFound, model.ActiveRevisionID, model.ID)
			}
			view.CapabilitySpec = revision.CapabilitySpec
		}
		out = append(out, m.simulation.Project(ctx, model, view))
	}
	return out, nil
}

// AdminModelDetail returns one model's editor prefill payload (raw model,
// active revision, price SKUs) together with the route availability
// projection. Availability, conflict and reason facts come from the same
// simulation.Project pass as AdminModels; there is no second availability
// rule on the detail surface. Revision and SKU read failures are propagated as
// explicit errors; only a model with no active revision keeps the empty
// revision/SKU state.
func (m *Module) AdminModelDetail(ctx context.Context, id string) (api.AdminModelDetail, error) {
	model, err := m.store.Model(ctx, id)
	if err != nil {
		return api.AdminModelDetail{}, err
	}
	detail := api.AdminModelDetail{
		Model:     model,
		PriceSKUs: []api.PriceSKU{},
		Routes:    []api.AdminRouteView{},
	}
	if model.ActiveRevisionID != "" {
		revision, err := m.store.Revision(ctx, model.ActiveRevisionID)
		if err != nil {
			return api.AdminModelDetail{}, err
		}
		detail.Revision = &revision
		skus, err := m.store.PriceSKUs(ctx, revision.ID)
		if err != nil {
			return api.AdminModelDetail{}, err
		}
		if skus != nil {
			detail.PriceSKUs = skus
		}
	}
	view := api.AdminModelView{
		ID: model.ID, Code: model.Code, Name: model.Name, Icon: model.Icon,
		Description: model.Description, Capability: model.Capability, Enabled: model.Enabled,
		SortOrder: model.SortOrder, RevisionSequence: model.RevisionSequence,
		ActiveRevisionID: model.ActiveRevisionID, SourceChannelModelID: model.SourceChannelModelID,
		PricePolicy: model.PricePolicy, BillingMode: model.BillingMode,
		UnitPriceMicrocredits: model.UnitPriceMicrocredits, UpdatedAt: model.UpdatedAt,
	}
	projected := m.simulation.Project(ctx, model, view)
	detail.RouteAvailable = projected.RouteAvailable
	detail.RouteError = projected.RouteError
	detail.CapabilitySourceError = projected.CapabilitySourceError
	if projected.Routes != nil {
		detail.Routes = projected.Routes
	}
	return detail, nil
}

// Revision returns one revision snapshot.
func (m *Module) Revision(ctx context.Context, id string) (api.Revision, error) {
	return m.store.Revision(ctx, id)
}

// Routes lists routes of one revision.
func (m *Module) Routes(ctx context.Context, revisionID string) ([]api.Route, error) {
	return m.store.Routes(ctx, revisionID)
}

// PriceSKUs lists live SKUs of one revision.
func (m *Module) PriceSKUs(ctx context.Context, revisionID string) ([]api.PriceSKU, error) {
	return m.store.PriceSKUs(ctx, revisionID)
}

// Candidates returns group-visible candidates in priority order.
func (m *Module) Candidates(ctx context.Context, modelID, groupCode string) ([]api.RouteCandidate, error) {
	return m.routing.Candidates(ctx, modelID, groupCode)
}

// Evaluate returns every configured route with its routing facts and exclusion
// reasons, from the same pass that produces Candidates.
func (m *Module) Evaluate(ctx context.Context, modelID, groupCode string) ([]api.RouteEvaluation, error) {
	return m.routing.Evaluate(ctx, modelID, groupCode)
}

// Simulate is the admin read-only route-simulation operation. It validates the
// intent before any lookup, checks model existence, reuses the routing and
// capability-coverage rules, and records the logical_model.simulate audit.
func (m *Module) Simulate(ctx context.Context, actor, modelID string, intent api.SimulationIntent) (api.SimulationResult, error) {
	if err := requireActor(actor); err != nil {
		return api.SimulationResult{}, err
	}
	intent, err := m.simulation.Validate(intent)
	if err != nil {
		return api.SimulationResult{}, err
	}
	if m.channels == nil {
		return api.SimulationResult{}, api.ErrChannelDirectoryUnavailable
	}
	model, err := m.store.Model(ctx, modelID)
	if err != nil {
		return api.SimulationResult{}, err
	}
	if !model.ArchivedAt.IsZero() {
		return api.SimulationResult{}, api.ErrNotFound
	}
	revision := api.Revision{}
	if model.ActiveRevisionID != "" {
		revision, err = m.store.Revision(ctx, model.ActiveRevisionID)
		if err != nil {
			return api.SimulationResult{}, err
		}
	}
	result, err := m.simulation.Simulate(ctx, model, revision, intent)
	if err != nil {
		return api.SimulationResult{}, err
	}
	if err := m.record(ctx, actor, "logical_model.simulate", "logical_model", modelID,
		"simulated logical model route", map[string]string{"capability": intent.Capability, "operation": intent.Operation}); err != nil {
		return api.SimulationResult{}, err
	}
	return result, nil
}

// Select chooses a weighted candidate inside the top priority.
func (m *Module) Select(ctx context.Context, modelID, groupCode string, seed int64) (api.RouteCandidate, error) {
	candidates, err := m.routing.Candidates(ctx, modelID, groupCode)
	if err != nil {
		return api.RouteCandidate{}, err
	}
	return m.routing.Select(candidates, seed)
}

// Resolve returns the complete pinned route snapshot.
func (m *Module) Resolve(ctx context.Context, modelID, groupCode string, seed int64) (api.ResolvedRoute, error) {
	return m.routing.Resolve(ctx, modelID, groupCode, seed)
}

// Create adds a validated user group. The persisted row is returned through the
// same read projection as Group/List/UpdateChannels: ChannelIDs/IsDefault/
// OverrideCount/UserCount are computed facts, never a zeroed write payload. A
// missing identity count port or a count read failure fails closed through the
// same ErrGroupUserCounterUnavailable semantics as the read paths.
func (m *Module) Create(ctx context.Context, actor string, g api.UserGroup) (api.UserGroup, error) {
	if err := requireActor(actor); err != nil {
		return api.UserGroup{}, err
	}
	g.Code = strings.TrimSpace(g.Code)
	if g.Code == "" {
		return api.UserGroup{}, fmt.Errorf("%w: group code is required", api.ErrInvalid)
	}
	if _, err := m.store.Group(ctx, g.Code); err == nil {
		return api.UserGroup{}, fmt.Errorf("%w: group code %q already exists", api.ErrConflict, g.Code)
	} else if !errors.Is(err, api.ErrGroupNotFound) {
		return api.UserGroup{}, err
	}
	if err := m.validateGroup(&g); err != nil {
		return api.UserGroup{}, err
	}
	if strings.TrimSpace(g.ID) == "" {
		id, err := m.newID()
		if err != nil {
			return api.UserGroup{}, err
		}
		g.ID = id
	}
	now := m.stamp()
	g.CreatedAt, g.UpdatedAt = now, now
	saved, err := m.store.SaveGroup(ctx, g)
	if err != nil {
		return api.UserGroup{}, err
	}
	if err := m.record(ctx, actor, "user_group.create", "user_group", saved.ID, "created user group", map[string]string{"code": saved.Code}); err != nil {
		return api.UserGroup{}, err
	}
	return m.projectGroup(ctx, saved)
}

func (m *Module) validateGroup(g *api.UserGroup) error {
	if strings.TrimSpace(g.Name) == "" {
		return fmt.Errorf("%w: group name is required", api.ErrInvalid)
	}
	if g.ModelOverrides == nil {
		g.ModelOverrides = []api.GroupOverride{}
	}
	// BadgeStyle vocabulary: empty normalizes to BadgeStyleNone (migration
	// 00016 column DEFAULT 'none'); any value outside the three-word list
	// fails closed as ErrInvalid instead of being persisted or coerced.
	g.BadgeStyle = strings.TrimSpace(g.BadgeStyle)
	if g.BadgeStyle == "" {
		g.BadgeStyle = api.BadgeStyleNone
	}
	switch g.BadgeStyle {
	case api.BadgeStyleNone, api.BadgeStyleVIP, api.BadgeStyleSVIP:
	default:
		return fmt.Errorf("%w: badge_style %q is not one of %s/%s/%s",
			api.ErrInvalid, g.BadgeStyle, api.BadgeStyleNone, api.BadgeStyleVIP, api.BadgeStyleSVIP)
	}
	if _, err := m.group.Validate(*g); err != nil {
		return err
	}
	return nil
}

// Update changes an existing group while protecting the default code. The
// persisted row is returned through the same read projection as Group/List/
// UpdateChannels; see Create for the fail-closed count-port semantics.
func (m *Module) Update(ctx context.Context, actor string, g api.UserGroup) (api.UserGroup, error) {
	if err := requireActor(actor); err != nil {
		return api.UserGroup{}, err
	}
	existing, err := m.store.GroupByID(ctx, g.ID)
	if err != nil {
		return api.UserGroup{}, err
	}
	// 分组 code 是路由策略 / 用户组绑定的稳定键，创建后不可改。
	// 任何与现有 code 不同的输入（含留空）都拒绝，不做静默回写或改名。
	g.Code = strings.TrimSpace(g.Code)
	if g.Code != existing.Code {
		return api.UserGroup{}, fmt.Errorf("%w: group code cannot be changed after creation", api.ErrInvalid)
	}
	if err := m.validateGroup(&g); err != nil {
		return api.UserGroup{}, err
	}
	g.Code = existing.Code
	g.CreatedAt = existing.CreatedAt
	g.UpdatedAt = m.stamp()
	if g.ModelOverrides == nil {
		g.ModelOverrides = []api.GroupOverride{}
	}
	saved, err := m.store.SaveGroup(ctx, g)
	if err != nil {
		return api.UserGroup{}, err
	}
	if err := m.record(ctx, actor, "user_group.update", "user_group", saved.ID, "updated user group", nil); err != nil {
		return api.UserGroup{}, err
	}
	return m.projectGroup(ctx, saved)
}

// Delete removes a group unless it is the protected default group or still
// holds accounts. The account count comes from the injected identity port; a
// missing port or a read failure fails closed and never deletes the group.
func (m *Module) Delete(ctx context.Context, actor, id string) error {
	if err := requireActor(actor); err != nil {
		return err
	}
	existing, err := m.store.GroupByID(ctx, id)
	if err != nil {
		return err
	}
	if existing.Code == "default" {
		return api.ErrDefaultGroupProtected
	}
	if m.groupUsers == nil {
		return api.ErrGroupUserCounterUnavailable
	}
	count, err := m.groupUsers.CountUsersByGroupCode(ctx, existing.Code)
	if err != nil {
		return fmt.Errorf("logicalmodel: count users in group %q: %w", existing.Code, err)
	}
	if count > 0 {
		return fmt.Errorf("%w: group %q still holds %d account(s)", api.ErrGroupInUse, existing.Code, count)
	}
	if err := m.store.DeleteGroup(ctx, id); err != nil {
		return err
	}
	return m.record(ctx, actor, "user_group.delete", "user_group", id, "deleted user group", nil)
}

// Group returns one group by code, projected with the read-time facts.
func (m *Module) Group(ctx context.Context, code string) (api.UserGroup, error) {
	if code == "" {
		code = "default"
	}
	g, err := m.store.Group(ctx, code)
	if err != nil {
		return api.UserGroup{}, err
	}
	return m.projectGroup(ctx, g)
}

// List returns all groups, each projected with the read-time facts.
func (m *Module) List(ctx context.Context) ([]api.UserGroup, error) {
	groups, err := m.store.Groups(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.UserGroup, 0, len(groups))
	for _, g := range groups {
		projected, err := m.projectGroup(ctx, g)
		if err != nil {
			return nil, err
		}
		out = append(out, projected)
	}
	return out, nil
}

// projectGroup assembles the admin read projection for one stored group. The
// four added fields are computed values; no new column is persisted. Channel
// grants follow the Policy read path: explicit grants are listed only when the
// group is not all-channels, and the store already returns them sorted and
// deduplicated. OverrideCount reuses the group.Validate parse, so the override
// JSON is parsed here through the single existing parser instead of a second
// hand-rolled decode. UserCount reads the injected identity port; a missing
// port or a read failure fails closed (same occupancy semantics as Delete)
// instead of reporting a zero count or swallowing the error. Group, List and
// UpdateChannels share this projection; Create and Update return through it too,
// so a write response carries the same facts as the matching read response.
func (m *Module) projectGroup(ctx context.Context, g api.UserGroup) (api.UserGroup, error) {
	overrides, err := m.group.Validate(g)
	if err != nil {
		return api.UserGroup{}, err
	}
	projected := g
	if !g.AllChannels {
		channels, err := m.store.GroupChannels(ctx, g.ID)
		if err != nil {
			return api.UserGroup{}, err
		}
		projected.ChannelIDs = channels
	}
	projected.IsDefault = g.Code == "default"
	projected.OverrideCount = len(overrides)
	if m.groupUsers == nil {
		return api.UserGroup{}, api.ErrGroupUserCounterUnavailable
	}
	userCount, err := m.groupUsers.CountUsersByGroupCode(ctx, g.Code)
	if err != nil {
		return api.UserGroup{}, fmt.Errorf("logicalmodel: count users in group %q: %w", g.Code, err)
	}
	projected.UserCount = userCount
	return projected, nil
}

// groupByCode reads the stored group row without the admin read projection.
// Code "" normalizes to "default", matching Policy.
func (m *Module) groupByCode(ctx context.Context, code string) (api.UserGroup, error) {
	if code == "" {
		code = "default"
	}
	return m.store.Group(ctx, code)
}

// Policy projects one group into the storage-free routing policy.
func (m *Module) Policy(ctx context.Context, code string) (api.GroupPolicy, error) {
	if code == "" {
		code = "default"
	}
	g, err := m.store.Group(ctx, code)
	if err != nil {
		if errors.Is(err, api.ErrGroupNotFound) {
			return api.GroupPolicy{}, api.ErrGroupNotFound
		}
		return api.GroupPolicy{}, err
	}
	overrides, err := m.group.Validate(g)
	if err != nil {
		return api.GroupPolicy{}, err
	}
	policy := api.GroupPolicy{GroupCode: g.Code, AllChannels: g.AllChannels, RatioBasisPoints: g.RatioBasisPoints,
		PointsPerUSD: g.PointsPerUSD, PointsPerCNY: g.PointsPerCNY, Overrides: overrides}
	if !g.AllChannels {
		channels, err := m.store.GroupChannels(ctx, g.ID)
		if err != nil {
			return api.GroupPolicy{}, err
		}
		policy.ChannelIDs = channels
	}
	return policy, nil
}

// EffectiveMultiplier returns the combined group/model multiplier.
func (m *Module) EffectiveMultiplier(ctx context.Context, code, modelKey string) (int64, error) {
	g, err := m.groupByCode(ctx, code)
	if err != nil {
		return 0, err
	}
	return m.group.Multiplier(g, modelKey)
}

// ConvertPrice applies the group multiplier and currency rate.
func (m *Module) ConvertPrice(ctx context.Context, code string, priceMicrocredits int64, currency, modelKey string) (int64, error) {
	g, err := m.groupByCode(ctx, code)
	if err != nil {
		return 0, err
	}
	return m.group.ConvertPrice(g, priceMicrocredits, currency, modelKey)
}

// UpdateChannels replaces a group's explicit channel grants.
func (m *Module) UpdateChannels(ctx context.Context, actor, groupID string, channelIDs []string) (api.UserGroup, error) {
	if err := requireActor(actor); err != nil {
		return api.UserGroup{}, err
	}
	group, err := m.store.GroupByID(ctx, groupID)
	if err != nil {
		return api.UserGroup{}, err
	}
	if err := m.store.ReplaceGroupChannels(ctx, groupID, channelIDs, m.stamp()); err != nil {
		return api.UserGroup{}, err
	}
	if err := m.record(ctx, actor, "user_group.update_channels", "user_group", groupID, "replaced explicit channel grants", map[string]string{"channels": fmt.Sprint(len(channelIDs))}); err != nil {
		return api.UserGroup{}, err
	}
	// Return the persisted group re-projected from the read-time facts instead
	// of the pre-update snapshot: ChannelIDs/IsDefault/OverrideCount/UserCount
	// are read projections, never a stale row.
	return m.projectGroup(ctx, group)
}

// GroupChannels lists the explicit channel grants recorded for one group.
func (m *Module) GroupChannels(ctx context.Context, groupID string) ([]string, error) {
	if strings.TrimSpace(groupID) == "" {
		return nil, fmt.Errorf("%w: group id is required", api.ErrInvalid)
	}
	if _, err := m.store.GroupByID(ctx, groupID); err != nil {
		return nil, err
	}
	return m.store.GroupChannels(ctx, groupID)
}

// Start idempotently creates one dispatch journal entry.
func (m *Module) Start(ctx context.Context, attempt api.RouteAttempt) (api.RouteAttempt, error) {
	return m.attempts.Start(ctx, attempt)
}

// Advance applies the guarded dispatch state transition.
func (m *Module) Advance(ctx context.Context, id string, state api.DispatchState, providerRequestID, code, message string) (api.RouteAttempt, error) {
	return m.attempts.Advance(ctx, id, state, providerRequestID, code, message)
}

// Recover returns the latest attempt and the skip-create decision.
func (m *Module) Recover(ctx context.Context, taskID string, routeRun, attempts int) (api.RouteAttempt, bool, error) {
	return m.attempts.Recover(ctx, taskID, routeRun, attempts)
}

var (
	_ api.Directory          = (*Module)(nil)
	_ api.Admin              = (*Module)(nil)
	_ api.Router             = (*Module)(nil)
	_ api.Groups             = (*Module)(nil)
	_ api.Attempts           = (*Module)(nil)
	_ api.Simulator          = (*Module)(nil)
	_ api.FrontendModelsGate = (*Module)(nil)
)
