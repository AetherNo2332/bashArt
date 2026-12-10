package bootstrap

// Model fixtures use the production Runtime and repository transactions. This
// adapter is test-only: app owns no copy of the domain's route/cache state.
import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"testing"
	"time"
	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/providercatalog"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
)

type modelFixtureStore struct{ repo *repository.Repository }

var _ logicalmodel.StorePort = modelFixtureStore{}

type modelFixtureError struct{ cause, domain error }

func (e modelFixtureError) Error() string        { return e.cause.Error() }
func (e modelFixtureError) Unwrap() error        { return e.cause }
func (e modelFixtureError) Is(target error) bool { return target == e.domain }

func modelFixtureStoreError(err error) error {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return modelFixtureError{err, logicalmodel.ErrNotFound}
	case errors.Is(err, repository.ErrInsufficientCredits):
		return modelFixtureError{err, logicalmodel.ErrInsufficientCredits}
	case errors.Is(err, repository.ErrBillingChargeLimit):
		return modelFixtureError{err, logicalmodel.ErrBillingChargeLimit}
	case errors.Is(err, repository.ErrLogicalModelInUse):
		return modelFixtureError{err, logicalmodel.ErrLogicalModelInUse}
	default:
		return err
	}
}

func (s modelFixtureStore) PublicModelAvailabilityLogs(ctx context.Context, filter logicalmodel.AvailabilityFilter) ([]model.ApiCallLog, error) {
	value, err := s.repo.WithContext(ctx).PublicModelAvailabilityLogs(repository.PublicModelAvailabilityFilter{From: filter.From, To: filter.To, ChannelIDs: filter.ChannelIDs})
	return value, modelFixtureStoreError(err)
}

func (s modelFixtureStore) ReserveBillingOrder(ctx context.Context, order *model.BillingOrder) error {
	return modelFixtureStoreError(s.repo.WithContext(ctx).ReserveBillingOrder(order))
}

func (s modelFixtureStore) BillingOrder(ctx context.Context, id string) (*model.BillingOrder, error) {
	value, err := s.repo.WithContext(ctx).BillingOrder(id)
	return value, modelFixtureStoreError(err)
}

func (s modelFixtureStore) ChannelModels(ctx context.Context, channelID string, includeDisabled bool) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModels(channelID, includeDisabled)
	if err != nil {
		return nil, modelFixtureStoreError(err)
	}
	return marshalModelFixtureChannelModels(value)
}

func (s modelFixtureStore) ChannelModelByID(ctx context.Context, channelID string, id string) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModelByID(channelID, id)
	if err != nil {
		return nil, modelFixtureStoreError(err)
	}
	return marshalModelFixtureChannelModel(value)
}

func (s modelFixtureStore) ChannelModelByKey(ctx context.Context, channelID string, modelKey string) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModelByKey(channelID, modelKey)
	if err != nil {
		return nil, modelFixtureStoreError(err)
	}
	return marshalModelFixtureChannelModel(value)
}

func (s modelFixtureStore) LogicalModels(ctx context.Context, includeDisabled bool) ([]model.LogicalModel, error) {
	value, err := s.repo.WithContext(ctx).LogicalModels(includeDisabled)
	return value, modelFixtureStoreError(err)
}

func (s modelFixtureStore) LogicalModel(ctx context.Context, id string) (*model.LogicalModel, error) {
	value, err := s.repo.WithContext(ctx).LogicalModel(id)
	return value, modelFixtureStoreError(err)
}

func (s modelFixtureStore) LogicalModelRevision(ctx context.Context, id string) (*model.LogicalModelRevision, error) {
	value, err := s.repo.WithContext(ctx).LogicalModelRevision(id)
	return value, modelFixtureStoreError(err)
}

func (s modelFixtureStore) LogicalModelRoutes(ctx context.Context, revisionID string, includeDisabled bool) ([]model.LogicalModelRoute, error) {
	value, err := s.repo.WithContext(ctx).LogicalModelRoutes(revisionID, includeDisabled)
	return value, modelFixtureStoreError(err)
}

func (s modelFixtureStore) LogicalModelRoute(ctx context.Context, id string) (*model.LogicalModelRoute, error) {
	value, err := s.repo.WithContext(ctx).LogicalModelRoute(id)
	return value, modelFixtureStoreError(err)
}

func (s modelFixtureStore) ChannelModelsByIDs(ctx context.Context, ids []string) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModelsByIDs(ids)
	if err != nil {
		return nil, modelFixtureStoreError(err)
	}
	return marshalModelFixtureChannelModels(value)
}

func (s modelFixtureStore) SystemChannelsByIDs(ctx context.Context, ids []string, includeDisabled bool) ([]model.ModelChannel, error) {
	value, err := s.repo.WithContext(ctx).SystemChannelsByIDs(ids, includeDisabled)
	return value, modelFixtureStoreError(err)
}

func (s modelFixtureStore) ChannelModel(ctx context.Context, id string) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModel(id)
	if err != nil {
		return nil, modelFixtureStoreError(err)
	}
	return marshalModelFixtureChannelModel(value)
}

func (s modelFixtureStore) LogicalModelGraphs(ctx context.Context, items []model.LogicalModel, includeDisabled bool) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).LogicalModelGraphs(items, includeDisabled)
	if err != nil {
		return nil, modelFixtureStoreError(err)
	}
	return marshalModelFixtureGraphs(value)
}

func (s modelFixtureStore) CreateRouteAttempt(ctx context.Context, item *model.RouteAttempt) error {
	return modelFixtureStoreError(s.repo.WithContext(ctx).CreateRouteAttempt(item))
}

func (s modelFixtureStore) SaveRouteAttempt(ctx context.Context, item *model.RouteAttempt) error {
	return modelFixtureStoreError(s.repo.WithContext(ctx).SaveRouteAttempt(item))
}

func (s modelFixtureStore) MarkRouteAttemptDispatching(ctx context.Context, id string) error {
	return modelFixtureStoreError(s.repo.WithContext(ctx).MarkRouteAttemptDispatching(id))
}

func (s modelFixtureStore) RouteAttempts(ctx context.Context, taskID string, routeRun int) ([]model.RouteAttempt, error) {
	value, err := s.repo.WithContext(ctx).RouteAttempts(taskID, routeRun)
	return value, modelFixtureStoreError(err)
}

func (s modelFixtureStore) SwitchTaskLogicalRoute(ctx context.Context, taskID string, expectedRouteID string, routeID string, inputJSON string, billingOrderID string, channelID string, channelModelID string, replacement *model.BillingOrder, cost model.BillingCostSnapshot) error {
	return modelFixtureStoreError(s.repo.WithContext(ctx).SwitchTaskLogicalRoute(taskID, expectedRouteID, routeID, inputJSON, billingOrderID, channelID, channelModelID, replacement, cost))
}

func (s modelFixtureStore) SaveLogicalModelBundle(ctx context.Context, item *model.LogicalModel, revision *model.LogicalModelRevision, routes []model.LogicalModelRoute, creating bool) error {
	return modelFixtureStoreError(s.repo.WithContext(ctx).SaveLogicalModelBundle(item, revision, routes, creating))
}

func (s modelFixtureStore) ArchiveLogicalModel(ctx context.Context, id string, audit *model.AdminAuditEvent, now time.Time) error {
	return modelFixtureStoreError(s.repo.WithContext(ctx).ArchiveLogicalModel(id, audit, now))
}

func (s modelFixtureStore) NextPrefixedID(ctx context.Context, prefix string) (string, error) {
	value, err := s.repo.WithContext(ctx).NextPrefixedID(prefix)
	return value, modelFixtureStoreError(err)
}

func (s modelFixtureStore) SystemChannels(ctx context.Context, includeDisabled bool) ([]model.ModelChannel, error) {
	value, err := s.repo.WithContext(ctx).SystemChannels(includeDisabled)
	return value, modelFixtureStoreError(err)
}

func (s modelFixtureStore) SystemChannel(ctx context.Context, id string) (*model.ModelChannel, error) {
	value, err := s.repo.WithContext(ctx).SystemChannel(id)
	return value, modelFixtureStoreError(err)
}

func (s modelFixtureStore) AdminSystemChannel(ctx context.Context, id string) (*model.ModelChannel, error) {
	value, err := s.repo.WithContext(ctx).AdminSystemChannel(id)
	return value, modelFixtureStoreError(err)
}

func (s modelFixtureStore) UpdateTaskProviderState(ctx context.Context, id string, providerRequestID string, pollStage string, nextPollAt *time.Time) error {
	return modelFixtureStoreError(s.repo.WithContext(ctx).UpdateTaskProviderState(id, providerRequestID, pollStage, nextPollAt))
}

type modelFixtureChannelModelWire struct {
	Record         model.ChannelModel
	CapabilityJSON string
	Deleted        bool
	DeletedAt      time.Time
	Tiers          []modelFixturePriceTierWire
}

type modelFixturePriceTierWire struct {
	Record       model.ChannelModelPriceTier
	SelectorJSON string
	Cost         model.CreditCostPricing
	Deleted      bool
	DeletedAt    time.Time
}

type modelFixtureGraphWire struct {
	Revision      *model.LogicalModelRevision
	RevisionState *modelFixtureRevisionWire
	Routes        []model.LogicalModelRoute
	Models        []modelFixtureChannelModelWire
}

func modelFixtureChannelWire(r model.ChannelModel) modelFixtureChannelModelWire {
	w := modelFixtureChannelModelWire{Record: r, CapabilityJSON: r.CapabilityConfigJSON, Deleted: r.DeletedAt.Valid, DeletedAt: r.DeletedAt.Time}
	for _, t := range r.PriceTiers {
		w.Tiers = append(w.Tiers, modelFixturePriceTierWire{Record: t, SelectorJSON: t.SelectorJSON, Cost: t.CostPricing, Deleted: t.DeletedAt.Valid, DeletedAt: t.DeletedAt.Time})
	}
	return w
}

func marshalModelFixtureChannelModel(r *model.ChannelModel) (json.RawMessage, error) {
	if r == nil {
		return json.RawMessage("null"), nil
	}
	return json.Marshal(modelFixtureChannelWire(*r))
}

func marshalModelFixtureChannelModels(rows []model.ChannelModel) (json.RawMessage, error) {
	wire := make([]modelFixtureChannelModelWire, 0, len(rows))
	for _, r := range rows {
		wire = append(wire, modelFixtureChannelWire(r))
	}
	return json.Marshal(wire)
}

func marshalModelFixtureGraphs(rows map[string]*repository.LogicalModelGraph) (json.RawMessage, error) {
	wire := make(map[string]*modelFixtureGraphWire, len(rows))
	for id, g := range rows {
		if g == nil {
			continue
		}
		w := &modelFixtureGraphWire{Revision: g.Revision, Routes: g.Routes}
		if g.Revision != nil {
			w.RevisionState = &modelFixtureRevisionWire{*g.Revision, g.Revision.CapabilitySpecJSON, g.Revision.DefaultOptionsJSON}
		}
		for _, r := range g.ChannelModels {
			w.Models = append(w.Models, modelFixtureChannelWire(r))
		}
		wire[id] = w
	}
	return json.Marshal(wire)
}

type modelFixtureRevisionWire struct {
	Record                                 model.LogicalModelRevision
	CapabilitySpecJSON, DefaultOptionsJSON string
}

func injectModelTestRuntime(t *testing.T, svc *Host) *Host {
	t.Helper()
	if svc == nil || svc.repo == nil {
		t.Fatal("model fixture requires repository")
	}
	injectStep15MediaTestRuntime(t, svc)
	injectGroupTestRuntime(t, svc)
	if svc.ChannelRuntime == nil {
		injectChannelTestRuntime(t, svc)
	}
	if svc.ModelRuntime != nil {
		return svc
	}
	deps := logicalmodel.RuntimeDependencies{
		Store: modelFixtureStore{svc.repo}, VersionCache: platform.NewBoundedReadCache[string, int64](1, 1024, 1, 250*time.Millisecond),
		UserAccess: svc.ModelUserAccess, SystemAccess: svc.ModelSystemAccess, CreditPolicy: svc.CreditPolicy, FeatureEnabled: svc.Platform().FeatureEnabled,
		NormalizeCapability: func(capability, protocolID, modelName string, raw json.RawMessage) (json.RawMessage, error) {
			return svc.ChannelRuntime.NormalizeCapabilityRaw(capability, protocolID, modelName, raw)
		},
		TextWire: func(capability string, id model.ChannelInterfaceType) string {
			if capability != "text" {
				return ""
			}
			adapter, ok := (channelFixtureRegistry{svc}).ProtocolRegistry().Resolve(string(id))
			if !ok {
				return ""
			}
			return adapter.Metadata().TextWire
		},
		ValidateThinking: ValidateThinkingLevelRequest, ValidateWorkflow: ValidateWorkflowProviderConfigRaw,
		ProtectTaskSecrets: svc.ProtectTaskSecretsRaw, DecryptTaskInputJSON: svc.DecryptTaskInputJSON, EstimateTaskBilling: svc.EstimateTaskBillingRaw,
		RequireAdmin: svc.RequireAdmin, AppendAudit: svc.AppendAdminAuditRaw, NewAudit: svc.NewAdminAuditRaw,
		CreateDirectAttempt: func(t *model.Task) (*model.RouteAttempt, error) {
			return svc.CreateDirectTaskAttempt(t)
		}, FailureFacts: func(err error) logicalmodel.FailureFacts {
			code, _ := platform.ChannelSlotFailureDetails(err)
			return taskapp.RouteFailureFactsWithAdmission(err, taskapp.RouteAdmissionFailure{Code: code})
		},
	}
	runtime, err := logicalmodel.NewRuntime(deps)
	if err != nil {
		t.Fatal(err)
	}
	svc.ModelRuntime = runtime
	svc.ModelRuntimeForStore = func(tx *repository.Repository) (*logicalmodel.Runtime, error) {
		next := deps
		next.Store = modelFixtureStore{tx}
		next.CreditPolicy = func() (billing.CreditPolicy, error) { return billing.LoadCreditPolicy(tx) }
		next.Coordinator = nil
		next.FeatureEnabled = platform.New(tx, nil, nil).FeatureEnabled
		next.VersionCache = platform.NewBoundedReadCache[string, int64](1, 1024, 1, 250*time.Millisecond)
		var scoped *logicalmodel.Runtime
		project := func(snapshot *modelaccess.GroupAccess) *logicalmodel.Access {
			access := &logicalmodel.Access{UserID: snapshot.UserID(), AllowsChannel: snapshot.AllowsChannel, Pricing: snapshot.Pricing}
			access.ResolveSelection = func(raw json.RawMessage, kind, op string) (json.RawMessage, error) {
				selection, err := taskapp.NewSystemSelection(step16TimelineTaskStore{Repository: tx}, scoped.NormalizedChannelModelCapabilityRaw)
				if err != nil {
					return nil, err
				}
				return selection.ResolveRaw(access, raw, kind, op)
			}
			return access
		}
		store := groupFixtureStore{tx}
		next.UserAccess = func(user string) (*logicalmodel.Access, error) {
			snapshot, err := modelaccess.UserAccessFromStore(store, user)
			if err != nil {
				return nil, err
			}
			return project(snapshot), nil
		}
		next.SystemAccess = func() (*logicalmodel.Access, error) {
			snapshot, err := modelaccess.SystemAccessFromStore(store)
			if err != nil {
				return nil, err
			}
			return project(snapshot), nil
		}
		next.CreateDirectAttempt = func(t *model.Task) (*model.RouteAttempt, error) {
			return taskapp.CreateDirectAttempt(step16TimelineTaskStore{Repository: tx}, t)
		}
		scoped, err = logicalmodel.NewRuntime(next)
		return scoped, err
	}
	return svc
}

// seedModelRouteFixture writes actual catalog graphs. Inputs are temporary host
// projections, not mutable Runtime state; the next read loads through StorePort.
func seedModelRouteFixture(t *testing.T, svc *Host, db *gorm.DB, items map[string]cachedLogicalModel) {
	t.Helper()
	if err := db.AutoMigrate(&model.LogicalModel{}, &model.LogicalModelRevision{}, &model.LogicalModelRoute{}, &model.ModelChannel{}, &model.ChannelModel{}, &model.ChannelModelPriceTier{}); err != nil {
		t.Fatal(err)
	}
	for id, cached := range items {
		if cached.ProductSpec.Capability == "" && len(cached.Routes) > 0 {
			cached.ProductSpec = cached.Routes[0].CapabilitySpec
		}
		if cached.ProductSpec.Version == 0 {
			cached.ProductSpec.Version = 1
		}
		item := cached.Model
		item.ID = id
		item.Enabled = true
		if item.Code == "" {
			item.Code = id
		}
		if item.Capability == "" {
			item.Capability = cached.ProductSpec.Capability
		}
		if item.PricePolicy == "" {
			item.PricePolicy = "unified"
		}
		if item.BillingMode == "" {
			item.BillingMode = "fixed_request"
		}
		revision := cached.Revision
		if revision.ID == "" {
			revision.ID = id + "-revision"
		}
		revision.LogicalModelID = id
		revision.Version = 1
		spec, err := json.Marshal(cached.ProductSpec)
		if err != nil {
			t.Fatal(err)
		}
		defaults, err := json.Marshal(cached.Defaults)
		if err != nil {
			t.Fatal(err)
		}
		if cached.Defaults == nil {
			defaults = []byte("{}")
		}
		revision.CapabilitySpecJSON = string(spec)
		revision.DefaultOptionsJSON = string(defaults)
		item.ActiveRevisionID = revision.ID
		if err := db.Save(&item).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Save(&revision).Error; err != nil {
			t.Fatal(err)
		}
		for index, route := range cached.Routes {
			cm := route.ChannelModel
			if cm.ID == "" {
				cm.ID = id + "-channel-model-" + string(rune('a'+index))
			}
			if cm.ChannelID == "" {
				cm.ChannelID = id + "-channel"
			}
			if cm.ModelKey == "" {
				cm.ModelKey = cm.ID
			}
			cm.Enabled = true
			if cm.Capability == "" {
				cm.Capability = route.CapabilitySpec.Capability
			}
			if cm.Protocol == "" {
				cm.Protocol = model.ChannelInterfaceChatCompletion
				if cm.Capability == "image" {
					cm.Protocol = model.ChannelInterfaceOpenAIImage
				}
			}
			if cm.CapabilityConfigJSON == "" {
				profile := DefaultModelCapabilityConfigForModel(string(cm.Protocol), cm.ModelKey)
				cm.CapabilityConfigJSON = mustEncodeModelCapabilityConfig(t, profile)
			}
			channel := model.ModelChannel{ID: cm.ChannelID, Scope: model.ChannelScopeSystem, Enabled: true}
			if err := db.Where("id = ?", channel.ID).FirstOrCreate(&channel).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Omit("PriceTiers").Save(&cm).Error; err != nil {
				t.Fatal(err)
			}
			for _, tier := range cm.PriceTiers {
				tier.ChannelModelID = cm.ID
				if err := db.Save(&tier).Error; err != nil {
					t.Fatal(err)
				}
			}
			r := route.Route
			if r.ID == "" {
				r.ID = cm.ID + "-route"
				r.Enabled = true
				r.Weight = 1
			}
			r.LogicalModelRevisionID = revision.ID
			r.ChannelModelID = cm.ID
			if err := db.Save(&r).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	injectModelTestRuntime(t, svc).ModelRuntime.InvalidateRouteCatalog()
}

func modelHostForTest(t *testing.T, svc *Host) *Host {
	t.Helper()
	if svc == nil || svc.repo == nil {
		svc, _ = newChannelModelTestService(t)
	}
	return injectModelTestRuntime(t, svc)
}
func modelSanitizeForTest(t *testing.T, svc *Host, cm *model.ChannelModel) (providercatalog.PublicChannelModel, error) {
	t.Helper()
	svc = modelHostForTest(t, svc)
	raw, err := marshalModelFixtureChannelModel(cm)
	if err != nil {
		return providercatalog.PublicChannelModel{}, err
	}
	raw, err = svc.ModelRuntime.SanitizeChannelModelStateRaw(raw)
	if err != nil {
		return providercatalog.PublicChannelModel{}, err
	}
	catalog, err := decodeModelHostCatalog(raw)
	if err != nil {
		return providercatalog.PublicChannelModel{}, err
	}
	return catalog.Channels[0].Models[0], nil
}
func modelMatchesForTest(t *testing.T, svc *Host, cm *model.ChannelModel, intent *logicalmodel.Intent) (bool, error) {
	t.Helper()
	svc = modelHostForTest(t, svc)
	raw, err := marshalModelFixtureChannelModel(cm)
	if err != nil {
		return false, err
	}
	iraw, err := json.Marshal(intent)
	if err != nil {
		return false, err
	}
	return svc.ModelRuntime.ChannelModelMatchesIntentRaw(raw, iraw)
}
func modelBundleForTest(t *testing.T, svc *Host, actor *model.User, id string, req logicalmodel.LogicalModelRequest) (*model.LogicalModel, *model.LogicalModelRevision, []model.LogicalModelRoute, bool, error) {
	t.Helper()
	svc = modelHostForTest(t, svc)
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, nil, nil, false, err
	}
	raw, err = svc.ModelRuntime.PrepareLogicalModelBundleStateRaw(actor.ID, id, raw)
	if err != nil {
		return nil, nil, nil, false, err
	}
	var wire struct {
		Item     modelHostLogicalWire
		Revision modelHostRevisionWire
		Routes   []model.LogicalModelRoute
		Creating bool
	}
	if err := decodeModelHostJSON(raw, &wire); err != nil {
		return nil, nil, nil, false, err
	}
	restored := modelHostRoutedFromWire(modelHostRoutedWire{Logical: wire.Item, Revision: wire.Revision})
	return &restored.LogicalModel, &restored.Revision, wire.Routes, wire.Creating, nil
}

func modelBillingTierForTest(t *testing.T, svc *Host, cm model.ChannelModel, tierID, capability string, intent logicalmodel.Intent) (*model.ChannelModelPriceTier, error) {
	t.Helper()
	svc = modelHostForTest(t, svc)
	raw, err := marshalModelFixtureChannelModel(&cm)
	if err != nil {
		return nil, err
	}
	iraw, err := json.Marshal(intent)
	if err != nil {
		return nil, err
	}
	raw, err = svc.ModelRuntime.ChannelModelPriceTierForBillingRaw(raw, tierID, capability, iraw)
	if err != nil {
		return nil, err
	}
	var w *modelHostTierWire
	if err := decodeModelHostJSON(raw, &w); err != nil {
		return nil, err
	}
	if w == nil {
		return nil, nil
	}
	v := modelHostTierFromWire(*w)
	return &v, nil
}

func modelSpecForTest(cm model.ChannelModel, registries ...*protocol.Registry) (generation.CapabilitySpec, error) {
	return logicalmodel.ChannelModelCapabilitySpec(cm, func(a, b, c string, v *generation.ModelCapabilityConfig) (*generation.ModelCapabilityConfig, error) {
		return NormalizeModelCapabilityConfigForModel(a, b, c, v, registries...)
	})
}
func modelPresetsForTest(spec generation.CapabilitySpec, routes []generation.CapabilitySpec) generation.CapabilitySpec {
	return logicalmodel.CapabilitySpecWithRoutePresets(spec, routes, logicalmodel.EffectiveImageParameterSpec)
}

func modelQuoteEstimateForTest(e tokenBillingEstimate) logicalmodel.QuoteEstimate {
	v := tokenEstimateToBilling(e)
	return logicalmodel.QuoteEstimate{InputTokens: v.InputTokens, OutputTokens: v.OutputTokens, Video: v.Video, ReferenceVideos: v.ReferenceVideos, Err: v.Err}
}
func modelQuoteFromOrderForTest(id string, o *model.BillingOrder, e tokenBillingEstimate) *logicalmodel.LogicalModelQuote {
	return logicalmodel.QuoteFromOrder(id, o, modelQuoteEstimateForTest(e))
}
func modelQuoteReferenceForTest(o *model.BillingOrder, e tokenBillingEstimate) *logicalmodel.QuoteReferenceVideo {
	return logicalmodel.BuildQuoteReferenceVideo(o, modelQuoteEstimateForTest(e))
}
