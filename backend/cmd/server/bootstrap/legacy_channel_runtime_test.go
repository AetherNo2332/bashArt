package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/plugincenter"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

type channelFixtureChannelStore struct{ repo *repository.Repository }

type channelFixtureRegistry struct{ svc *Host }

func (h channelFixtureRegistry) ProtocolRegistry() *protocol.Registry {
	if h.svc != nil {
		if h.svc.PluginApplication != nil {
			return h.svc.PluginApplication.ProtocolRegistry()
		}
		if h.svc.PluginState.Runtime() != nil {
			return h.svc.PluginState.Runtime().RegistrySnapshot()
		}
	}
	return generation.LoadOfficialFallbackRegistry()
}

var _ channeladmin.StorePort = channelFixtureChannelStore{}

type channelFixtureChannelError struct{ cause, domain error }

func (e channelFixtureChannelError) Error() string { return e.cause.Error() }

func (e channelFixtureChannelError) Unwrap() error { return e.cause }

func (e channelFixtureChannelError) Is(target error) bool { return target == e.domain }

func channelFixtureChannelStoreError(err error) error {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return channelFixtureChannelError{err, channeladmin.ErrChannelNotFound}
	case errors.Is(err, repository.ErrChannelModelPriceConflict):
		return channelFixtureChannelError{err, channeladmin.ErrPriceConflict}
	case errors.Is(err, repository.ErrChannelOrderChanged):
		return channelFixtureChannelError{err, channeladmin.ErrOrderChanged}
	default:
		return err
	}
}

func injectChannelTestRuntime(t *testing.T, svc *Host) *Host {

	t.Helper()

	if svc == nil || svc.repo == nil {
		t.Fatal("channel fixture requires repository")
	}

	injectStep16SecretTestRuntime(t, svc)
	legacy := channeladmin.New(svc.repo, channeladmin.Deps{
		EncryptSecret: svc.EncryptSettingSecret, DecryptSecret: svc.DecryptSettingSecret, RuntimePolicy: svc.Platform().RuntimePolicy,
		StorageUsage: func(userID string, now time.Time, observe bool) (*channeladmin.StorageUsage, error) {
			if svc.StorageApplication == nil {
				return nil, channeladmin.ErrRuntimeUnavailable
			}
			usage, err := svc.StorageApplication.ComputeAccountStorageStatus(userID, now, observe)
			if err != nil {
				return nil, err
			}
			return &channeladmin.StorageUsage{UsedBytes: usage.UsedBytes, TotalBytes: usage.TotalBytes, BaseBytes: usage.BaseBytes, PurchasedBytes: usage.PurchasedBytes, NextExpiresAt: usage.NextExpiresAt, OverLimit: usage.OverLimit, OverLimitSince: usage.OverLimitSince, ReadOnlyAt: usage.ReadOnlyAt, ReadOnly: usage.ReadOnly}, nil
		},
		SanitizeTaskNote: taskmod.UserFacingError,
	})

	host := channelFixtureChannelHost{svc: svc}

	runtime, err := channeladmin.NewRuntime(legacy, channeladmin.RuntimeDependencies{Store: channelFixtureChannelStore{svc.repo}, Registry: channelFixtureRegistry{svc}, Routes: channelFixtureRoutes{svc}, ModelTests: host, Catalog: host, Pricing: channelFixtureChannelPricing{}, ScreenSpec: host})

	if err != nil {
		t.Fatal(err)
	}
	svc.ChannelRuntime = runtime
	injectStep16ProviderTestExecution(t, svc)
	return svc

}

type channelFixtureRoutes struct{ svc *Host }

func (r channelFixtureRoutes) InvalidateRouteCatalog() {
	if r.svc.ModelRuntime != nil {
		r.svc.ModelRuntime.InvalidateRouteCatalog()
	}
}

type channelFixtureChannelHost struct{ svc *Host }

var _ channeladmin.ModelTestPort = channelFixtureChannelHost{}

var _ channeladmin.CatalogHTTPPort = channelFixtureChannelHost{}

func (h channelFixtureChannelHost) RunAdminModelTest(ctx context.Context, req channeladmin.ModelTestRequest) error {
	if h.svc == nil {
		return channeladmin.ErrRuntimeUnavailable
	}
	return step16TestRunAdminModelTest(h.svc, ctx, req)
}

func (h channelFixtureChannelHost) FetchChannelCatalog(ctx context.Context, req channeladmin.CatalogHTTPRequest) ([]byte, error) {
	if h.svc == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(u.Path, "/models") {
		return nil, errors.New("仅允许获取模型目录")
	}
	return h.svc.GenerationEngine().ExecuteProtocolRequest(ctx, generation.Config{BaseURL: u.Scheme + "://" + u.Host, Headers: req.Headers}, protocol.RequestSpec{Method: http.MethodGet, Path: u.RequestURI(), OriginPath: true})
}

type channelFixtureChannelSnapshot struct {
	Record            model.ModelChannel
	APIKey            string
	SecretKey         string
	HeadersJSON       string
	RetiredModelsJSON string
	PublicAlias       string
	DeletedAt         time.Time
	Deleted           bool
}

type channelFixtureModelSnapshot struct {
	Record         model.ChannelModel
	CapabilityJSON string
	DeletedAt      time.Time
	Deleted        bool
	Tiers          []channelFixtureTierSnapshot
}

type channelFixtureTierSnapshot struct {
	Record       model.ChannelModelPriceTier
	SelectorJSON string
	Cost         model.CreditCostPricing
	DeletedAt    time.Time
	Deleted      bool
}

func channelFixtureDecodeChannelSnapshot(raw json.RawMessage, target any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(target); err != nil {
		return err
	}
	var rest json.RawMessage
	if err := d.Decode(&rest); err != io.EOF {
		if err != nil {
			return err
		}
		return errors.New("渠道快照包含多余 JSON")
	}
	return nil
}

func channelFixtureSnapshotChannel(r model.ModelChannel) channelFixtureChannelSnapshot {
	return channelFixtureChannelSnapshot{Record: r, APIKey: r.APIKey, SecretKey: r.SecretKey, HeadersJSON: r.HeadersJSON, RetiredModelsJSON: r.RetiredModelsJSON, PublicAlias: r.PublicAlias, DeletedAt: r.DeletedAt.Time, Deleted: r.DeletedAt.Valid}
}

func (w channelFixtureChannelSnapshot) record() model.ModelChannel {
	r := w.Record
	r.APIKey = w.APIKey
	r.SecretKey = w.SecretKey
	r.HeadersJSON = w.HeadersJSON
	r.RetiredModelsJSON = w.RetiredModelsJSON
	r.PublicAlias = w.PublicAlias
	r.DeletedAt.Time = w.DeletedAt
	r.DeletedAt.Valid = w.Deleted
	return r
}

func channelFixtureSnapshotModel(r model.ChannelModel) channelFixtureModelSnapshot {
	w := channelFixtureModelSnapshot{Record: r, CapabilityJSON: r.CapabilityConfigJSON, DeletedAt: r.DeletedAt.Time, Deleted: r.DeletedAt.Valid}
	if r.PriceTiers != nil {
		w.Tiers = make([]channelFixtureTierSnapshot, 0, len(r.PriceTiers))
	}
	for _, t := range r.PriceTiers {
		w.Tiers = append(w.Tiers, channelFixtureTierSnapshot{Record: t, SelectorJSON: t.SelectorJSON, Cost: t.CostPricing, DeletedAt: t.DeletedAt.Time, Deleted: t.DeletedAt.Valid})
	}
	return w
}

func (w channelFixtureModelSnapshot) record() model.ChannelModel {
	r := w.Record
	r.CapabilityConfigJSON = w.CapabilityJSON
	r.DeletedAt.Time = w.DeletedAt
	r.DeletedAt.Valid = w.Deleted
	r.PriceTiers = nil
	if w.Tiers != nil {
		r.PriceTiers = make([]model.ChannelModelPriceTier, 0, len(w.Tiers))
	}
	for _, w := range w.Tiers {
		t := w.Record
		t.SelectorJSON = w.SelectorJSON
		t.CostPricing = w.Cost
		t.DeletedAt.Time = w.DeletedAt
		t.DeletedAt.Valid = w.Deleted
		r.PriceTiers = append(r.PriceTiers, t)
	}
	return r
}

func channelFixtureEncodeChannelModels(rows []model.ChannelModel) (json.RawMessage, error) {
	var wire []channelFixtureModelSnapshot
	if rows != nil {
		wire = make([]channelFixtureModelSnapshot, 0, len(rows))
	}
	for _, r := range rows {
		wire = append(wire, channelFixtureSnapshotModel(r))
	}
	return json.Marshal(wire)
}

func channelFixtureDecodeChannelModels(raw json.RawMessage) ([]model.ChannelModel, error) {
	var wire []channelFixtureModelSnapshot
	if err := channelFixtureDecodeChannelSnapshot(raw, &wire); err != nil {
		return nil, err
	}
	var rows []model.ChannelModel
	if wire != nil {
		rows = make([]model.ChannelModel, 0, len(wire))
	}
	for _, w := range wire {
		rows = append(rows, w.record())
	}
	return rows, nil
}

func channelFixtureEncodeChannels(rows []model.ModelChannel) (json.RawMessage, error) {
	var wire []channelFixtureChannelSnapshot
	if rows != nil {
		wire = make([]channelFixtureChannelSnapshot, 0, len(rows))
	}
	for _, r := range rows {
		wire = append(wire, channelFixtureSnapshotChannel(r))
	}
	return json.Marshal(wire)
}

func (s channelFixtureChannelStore) NextPrefixedID(prefix string) (string, error) {
	return s.repo.NextPrefixedID(prefix)
}

func (s channelFixtureChannelStore) ChannelModels(id string, all bool) (json.RawMessage, error) {
	rows, err := s.repo.ChannelModels(id, all)
	if err != nil {
		return nil, channelFixtureChannelStoreError(err)
	}
	return channelFixtureEncodeChannelModels(rows)
}

func (s channelFixtureChannelStore) ChannelModelsByIDs(ids []string) (json.RawMessage, error) {
	rows, err := s.repo.ChannelModelsByIDs(ids)
	if err != nil {
		return nil, channelFixtureChannelStoreError(err)
	}
	return channelFixtureEncodeChannelModels(rows)
}

func (s channelFixtureChannelStore) SystemChannels(all bool) (json.RawMessage, error) {
	rows, err := s.repo.SystemChannels(all)
	if err != nil {
		return nil, channelFixtureChannelStoreError(err)
	}
	return channelFixtureEncodeChannels(rows)
}

func (s channelFixtureChannelStore) SystemChannelsByIDs(ids []string, all bool) (json.RawMessage, error) {
	rows, err := s.repo.SystemChannelsByIDs(ids, all)
	if err != nil {
		return nil, channelFixtureChannelStoreError(err)
	}
	return channelFixtureEncodeChannels(rows)
}

func (s channelFixtureChannelStore) AdminSystemChannel(id string) (json.RawMessage, error) {
	row, err := s.repo.AdminSystemChannel(id)
	if err != nil {
		return nil, channelFixtureChannelStoreError(err)
	}
	if row == nil {
		return nil, channeladmin.ErrChannelNotFound
	}
	return json.Marshal(channelFixtureSnapshotChannel(*row))
}

func (s channelFixtureChannelStore) UpdateChannelModelSalePrices(raw json.RawMessage) error {
	rows, err := channelFixtureDecodeChannelModels(raw)
	if err != nil {
		return err
	}
	return channelFixtureChannelStoreError(s.repo.UpdateChannelModelSalePrices(rows))
}

func (s channelFixtureChannelStore) UpdateChannelModelProtocols(raw json.RawMessage) error {
	rows, err := channelFixtureDecodeChannelModels(raw)
	if err != nil {
		return err
	}
	return channelFixtureChannelStoreError(s.repo.UpdateChannelModelProtocols(rows))
}

func (s channelFixtureChannelStore) CreateMissingChannelModels(raw json.RawMessage) (int64, error) {
	rows, err := channelFixtureDecodeChannelModels(raw)
	if err != nil {
		return 0, err
	}
	n, err := s.repo.CreateMissingChannelModels(rows)
	return n, channelFixtureChannelStoreError(err)
}

func (s channelFixtureChannelStore) SyncChannelModelNames(id string, now time.Time) error {
	return channelFixtureChannelStoreError(s.repo.SyncChannelModelNames(id, now))
}

func (s channelFixtureChannelStore) SaveChannelOrder(id string, ids, expected []string) error {
	return channelFixtureChannelStoreError(s.repo.SaveChannelOrder(id, ids, expected))
}

func (s channelFixtureChannelStore) AppendChannelAudit(record channeladmin.AuditRecord) error {
	event, err := channeladmin.NewAdminAuditEvent(&model.User{ID: record.ActorID}, record.Action, record.TargetType, record.TargetID, record.Summary, record.Metadata)
	if err != nil {
		return err
	}
	return s.repo.AppendAdminAudit(event)
}

type channelFixtureChannelPricing struct{}

var _ channeladmin.PricingValidationPort = channelFixtureChannelPricing{}

func (channelFixtureChannelPricing) ValidateCreditCostPricing(capability, mode string, cost model.CreditCostPricing) error {
	return billing.ValidateCreditCostPricing(capability, mode, cost)
}

func (channelFixtureChannelPricing) ValidateTokenPrices(capability string, input, output, cached, write int64) error {
	return billing.ValidateTokenPrices(capability, input, output, cached, write)
}

func (channelFixtureChannelPricing) ValidateImagePriceSelector(schema json.RawMessage, raw json.RawMessage) (json.RawMessage, error) {
	var parameters []protocol.ImageParameter
	if err := channelFixtureDecodeChannelSnapshot(schema, &parameters); err != nil {
		return nil, err
	}
	var selector map[string]string
	if err := channelFixtureDecodeChannelSnapshot(raw, &selector); err != nil {
		return nil, err
	}
	if err := logicalmodel.ValidateImageParameterPriceSelector(parameters, selector); err != nil {
		return nil, err
	}
	return json.Marshal(selector)
}

var _ channeladmin.ScreenSpecPort = channelFixtureChannelHost{}

func (h channelFixtureChannelHost) NormalizeVideoScreenSpec(raw json.RawMessage, modelKey string) (json.RawMessage, error) {

	var profile *generation.VideoCapabilityConfig
	if err := channelFixtureDecodeChannelSnapshot(raw, &profile); err != nil {
		return nil, err
	}

	dir, err := plugincenter.OfficialPluginPackageDir()
	if err != nil {
		return nil, kernel.BadAuthRequest("无法读取 AutoDL 工作流规格")
	}

	pkg, err := plugincenter.InspectOfficialPluginPackage(filepath.Join(dir, "autodl-comfyui.yingce-plugin"))
	if err != nil {
		return nil, kernel.BadAuthRequest("无法读取 AutoDL 工作流规格")
	}

	result, err := generation.NormalizeAutoDLVideoScreenSpec(profile, modelKey, pkg.Info.Manifest.Contributes.Workflows)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)

}

// Test bridges use the same persistence wire and exported runtime operations as cmd.

func channelPublicForTest(t *testing.T, channel model.ModelChannel, admin bool, models []model.ChannelModel) channeladmin.PublicChannel {

	t.Helper()
	svc, _ := newChannelModelTestService(t)

	raw, err := channeladmin.EncodeCatalogModels(models)
	if err != nil {
		t.Fatal(err)
	}

	projected, err := svc.ChannelRuntime.PublicChannel(channel, admin, raw)
	if err != nil {
		t.Fatal(err)
	}

	raw, err = json.Marshal(projected)
	if err != nil {
		t.Fatal(err)
	}

	var result channeladmin.PublicChannel
	if err := logicalmodel.DecodeStateJSON(raw, &result); err != nil {
		t.Fatal(err)
	}
	return result

}

func channelTierSelectorForTest(t *testing.T, capability string, req channeladmin.ChannelModelPriceTierRequest) (map[string]string, string, int, error) {

	t.Helper()
	svc, _ := newChannelModelTestService(t)
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, "", 0, err
	}

	raw, err = svc.ChannelRuntime.NormalizeTierSelectorRaw(capability, raw)
	if err != nil {
		return nil, "", 0, err
	}

	var result struct {
		Selector     map[string]string
		Resolution   string
		VideoSeconds int
	}

	if err := logicalmodel.DecodeStateJSON(raw, &result); err != nil {
		return nil, "", 0, err
	}
	return result.Selector, result.Resolution, result.VideoSeconds, nil

}

func channelTierPricingForTest(t *testing.T, capability string, protocolID model.ChannelInterfaceType, mode string, req channeladmin.ChannelModelPriceTierRequest) error {

	t.Helper()
	svc, _ := newChannelModelTestService(t)
	req.BillingMode = mode

	raw, err := json.Marshal(channeladmin.ChannelModelRequest{PriceTiers: []channeladmin.ChannelModelPriceTierRequest{req}})
	if err != nil {
		return err
	}

	_, err = svc.ChannelRuntime.NormalizeChannelModelPriceTiersRaw(raw, capability, protocolID, "fixture-model")
	return err

}

func channelTierPricesForTest(t *testing.T, tier *model.ChannelModelPriceTier, capability string, protocolID model.ChannelInterfaceType, prices map[string]*int64) error {

	t.Helper()
	svc, db := newChannelModelTestService(t)
	actor := &model.User{ID: "fixture-admin", Role: model.UserRoleAdmin}

	channel := model.ModelChannel{ID: "fixture-channel", Scope: model.ChannelScopeSystem, UserID: actor.ID, Enabled: true}

	if err := db.Create(&channel).Error; err != nil {
		return err
	}

	item := model.ChannelModel{ID: "fixture-model", ChannelID: channel.ID, ModelKey: "fixture", Capability: capability, Protocol: protocolID, Enabled: true, PriceVersion: 1}

	if err := db.Create(&item).Error; err != nil {
		return err
	}

	stored := *tier
	stored.ChannelModelID = item.ID
	stored.Enabled = true
	stored.PriceVersion = 1

	if err := db.Create(&stored).Error; err != nil {
		return err
	}

	_, err := svc.ChannelRuntime.RepriceAdminChannelModels(actor, channel.ID, []channeladmin.ChannelModelRepriceRequest{{ModelID: item.ID, PriceVersion: 1, PriceTiers: []channeladmin.ChannelModelTierRepriceRequest{{ID: stored.ID, PriceVersion: 1, Prices: prices}}}})

	if err != nil {
		return err
	}
	saved, err := svc.repo.ChannelModelByID(channel.ID, item.ID)
	if err != nil {
		return err
	}
	*tier = saved.PriceTiers[0]
	return nil

}

func channelCapabilityForTest(t *testing.T, item *model.ChannelModel, registry *protocol.Registry) (*generation.ModelCapabilityConfig, error) {

	t.Helper()
	svc, _ := newChannelModelTestService(t)
	raw := json.RawMessage("null")
	if item != nil {
		rows, err := channeladmin.EncodeCatalogModels([]model.ChannelModel{*item})
		if err != nil {
			return nil, err
		}
		var snapshots []json.RawMessage
		if err := json.Unmarshal(rows, &snapshots); err != nil {
			return nil, err
		}
		if len(snapshots) != 1 {
			return nil, channeladmin.ErrRuntimeUnavailable
		}
		raw = snapshots[0]
	}
	raw, err := svc.ChannelRuntime.NormalizedChannelModelCapabilityRaw(raw, registry)
	if err != nil {
		return nil, err
	}

	var result *generation.ModelCapabilityConfig
	if err := logicalmodel.DecodeStateJSON(raw, &result); err != nil {
		return nil, err
	}
	return result, nil

}
