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
)

type channelStore struct{ repo *repository.Repository }

var _ channeladmin.StorePort = channelStore{}

type channelError struct{ cause, domain error }

func (e channelError) Error() string        { return e.cause.Error() }
func (e channelError) Unwrap() error        { return e.cause }
func (e channelError) Is(target error) bool { return target == e.domain }
func channelStoreError(err error) error {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return channelError{err, channeladmin.ErrChannelNotFound}
	case errors.Is(err, repository.ErrChannelModelPriceConflict):
		return channelError{err, channeladmin.ErrPriceConflict}
	case errors.Is(err, repository.ErrChannelOrderChanged):
		return channelError{err, channeladmin.ErrOrderChanged}
	default:
		return err
	}
}

// channelPorts carries callbacks only: the generation engine is resolved
// when a catalog fetch runs, not when the channel runtime is assembled.
type channelPorts struct {
	RunModelTest func(context.Context, channeladmin.ModelTestRequest) error
	FetchCatalog func(context.Context, channeladmin.CatalogHTTPRequest) ([]byte, error)
}

func newChannelRuntime(repo *repository.Repository, registry protocol.ProtocolRegistryPort, routes channeladmin.RouteCatalogInvalidator, legacyDeps channeladmin.Deps, ports channelPorts) (*channeladmin.Runtime, error) {
	if repo == nil || registry == nil || routes == nil || ports.RunModelTest == nil || ports.FetchCatalog == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	legacy := channeladmin.New(repo, legacyDeps)
	host := channelHost{ports: ports}
	return channeladmin.NewRuntime(legacy, channeladmin.RuntimeDependencies{Store: channelStore{repo}, Registry: registry, Routes: routes, ModelTests: host, Catalog: host, Pricing: channelPricing{}, ScreenSpec: host})
}

type channelHost struct{ ports channelPorts }

var _ channeladmin.ModelTestPort = channelHost{}
var _ channeladmin.CatalogHTTPPort = channelHost{}

func (h channelHost) RunAdminModelTest(ctx context.Context, req channeladmin.ModelTestRequest) error {
	if h.ports.RunModelTest == nil {
		return channeladmin.ErrRuntimeUnavailable
	}
	return h.ports.RunModelTest(ctx, req)
}
func (h channelHost) FetchChannelCatalog(ctx context.Context, req channeladmin.CatalogHTTPRequest) ([]byte, error) {
	if h.ports.FetchCatalog == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	return h.ports.FetchCatalog(ctx, req)
}

func fetchChannelCatalog(engine *generation.Engine, ctx context.Context, req channeladmin.CatalogHTTPRequest) ([]byte, error) {
	if engine == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(u.Path, "/models") {
		return nil, errors.New("仅允许获取模型目录")
	}
	return engine.ExecuteProtocolRequest(ctx, generation.Config{BaseURL: u.Scheme + "://" + u.Host, Headers: req.Headers}, protocol.RequestSpec{Method: http.MethodGet, Path: u.RequestURI(), OriginPath: true})
}

type channelSnapshot struct {
	Record            model.ModelChannel
	APIKey            string
	SecretKey         string
	HeadersJSON       string
	RetiredModelsJSON string
	PublicAlias       string
	DeletedAt         time.Time
	Deleted           bool
}
type modelSnapshot struct {
	Record         model.ChannelModel
	CapabilityJSON string
	DeletedAt      time.Time
	Deleted        bool
	Tiers          []tierSnapshot
}
type tierSnapshot struct {
	Record       model.ChannelModelPriceTier
	SelectorJSON string
	Cost         model.CreditCostPricing
	DeletedAt    time.Time
	Deleted      bool
}

func decodeChannelSnapshot(raw json.RawMessage, target any) error {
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
func snapshotChannel(r model.ModelChannel) channelSnapshot {
	return channelSnapshot{Record: r, APIKey: r.APIKey, SecretKey: r.SecretKey, HeadersJSON: r.HeadersJSON, RetiredModelsJSON: r.RetiredModelsJSON, PublicAlias: r.PublicAlias, DeletedAt: r.DeletedAt.Time, Deleted: r.DeletedAt.Valid}
}
func (w channelSnapshot) record() model.ModelChannel {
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
func snapshotModel(r model.ChannelModel) modelSnapshot {
	w := modelSnapshot{Record: r, CapabilityJSON: r.CapabilityConfigJSON, DeletedAt: r.DeletedAt.Time, Deleted: r.DeletedAt.Valid}
	if r.PriceTiers != nil {
		w.Tiers = make([]tierSnapshot, 0, len(r.PriceTiers))
	}
	for _, t := range r.PriceTiers {
		w.Tiers = append(w.Tiers, tierSnapshot{Record: t, SelectorJSON: t.SelectorJSON, Cost: t.CostPricing, DeletedAt: t.DeletedAt.Time, Deleted: t.DeletedAt.Valid})
	}
	return w
}
func (w modelSnapshot) record() model.ChannelModel {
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

func encodeChannelModels(rows []model.ChannelModel) (json.RawMessage, error) {
	var wire []modelSnapshot
	if rows != nil {
		wire = make([]modelSnapshot, 0, len(rows))
	}
	for _, r := range rows {
		wire = append(wire, snapshotModel(r))
	}
	return json.Marshal(wire)
}
func decodeChannelModels(raw json.RawMessage) ([]model.ChannelModel, error) {
	var wire []modelSnapshot
	if err := decodeChannelSnapshot(raw, &wire); err != nil {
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
func encodeChannels(rows []model.ModelChannel) (json.RawMessage, error) {
	var wire []channelSnapshot
	if rows != nil {
		wire = make([]channelSnapshot, 0, len(rows))
	}
	for _, r := range rows {
		wire = append(wire, snapshotChannel(r))
	}
	return json.Marshal(wire)
}
func (s channelStore) NextPrefixedID(prefix string) (string, error) {
	return s.repo.NextPrefixedID(prefix)
}
func (s channelStore) ChannelModels(id string, all bool) (json.RawMessage, error) {
	rows, err := s.repo.ChannelModels(id, all)
	if err != nil {
		return nil, channelStoreError(err)
	}
	return encodeChannelModels(rows)
}
func (s channelStore) ChannelModelsByIDs(ids []string) (json.RawMessage, error) {
	rows, err := s.repo.ChannelModelsByIDs(ids)
	if err != nil {
		return nil, channelStoreError(err)
	}
	return encodeChannelModels(rows)
}
func (s channelStore) SystemChannels(all bool) (json.RawMessage, error) {
	rows, err := s.repo.SystemChannels(all)
	if err != nil {
		return nil, channelStoreError(err)
	}
	return encodeChannels(rows)
}
func (s channelStore) SystemChannelsByIDs(ids []string, all bool) (json.RawMessage, error) {
	rows, err := s.repo.SystemChannelsByIDs(ids, all)
	if err != nil {
		return nil, channelStoreError(err)
	}
	return encodeChannels(rows)
}
func (s channelStore) AdminSystemChannel(id string) (json.RawMessage, error) {
	row, err := s.repo.AdminSystemChannel(id)
	if err != nil {
		return nil, channelStoreError(err)
	}
	if row == nil {
		return nil, channeladmin.ErrChannelNotFound
	}
	return json.Marshal(snapshotChannel(*row))
}
func (s channelStore) UpdateChannelModelSalePrices(raw json.RawMessage) error {
	rows, err := decodeChannelModels(raw)
	if err != nil {
		return err
	}
	return channelStoreError(s.repo.UpdateChannelModelSalePrices(rows))
}
func (s channelStore) UpdateChannelModelProtocols(raw json.RawMessage) error {
	rows, err := decodeChannelModels(raw)
	if err != nil {
		return err
	}
	return channelStoreError(s.repo.UpdateChannelModelProtocols(rows))
}
func (s channelStore) CreateMissingChannelModels(raw json.RawMessage) (int64, error) {
	rows, err := decodeChannelModels(raw)
	if err != nil {
		return 0, err
	}
	n, err := s.repo.CreateMissingChannelModels(rows)
	return n, channelStoreError(err)
}
func (s channelStore) SyncChannelModelNames(id string, now time.Time) error {
	return channelStoreError(s.repo.SyncChannelModelNames(id, now))
}
func (s channelStore) SaveChannelOrder(id string, ids, expected []string) error {
	return channelStoreError(s.repo.SaveChannelOrder(id, ids, expected))
}
func (s channelStore) AppendChannelAudit(record channeladmin.AuditRecord) error {
	event, err := channeladmin.NewAdminAuditEvent(&model.User{ID: record.ActorID}, record.Action, record.TargetType, record.TargetID, record.Summary, record.Metadata)
	if err != nil {
		return err
	}
	return s.repo.AppendAdminAudit(event)
}

type channelPricing struct{}

var _ channeladmin.PricingValidationPort = channelPricing{}

func (channelPricing) ValidateCreditCostPricing(capability, mode string, cost model.CreditCostPricing) error {
	return billing.ValidateCreditCostPricing(capability, mode, cost)
}
func (channelPricing) ValidateTokenPrices(capability string, input, output, cached, write int64) error {
	return billing.ValidateTokenPrices(capability, input, output, cached, write)
}

func (channelPricing) ValidateImagePriceSelector(schema json.RawMessage, raw json.RawMessage) (json.RawMessage, error) {
	var parameters []protocol.ImageParameter
	if err := decodeChannelSnapshot(schema, &parameters); err != nil {
		return nil, err
	}
	var selector map[string]string
	if err := decodeChannelSnapshot(raw, &selector); err != nil {
		return nil, err
	}
	if err := logicalmodel.ValidateImageParameterPriceSelector(parameters, selector); err != nil {
		return nil, err
	}
	return json.Marshal(selector)
}

var _ channeladmin.ScreenSpecPort = channelHost{}

func (h channelHost) NormalizeVideoScreenSpec(raw json.RawMessage, modelKey string) (json.RawMessage, error) {
	return normalizeChannelVideoScreenSpec(raw, modelKey)
}

func normalizeChannelVideoScreenSpec(raw json.RawMessage, modelKey string) (json.RawMessage, error) {
	var profile *generation.VideoCapabilityConfig
	if err := decodeChannelSnapshot(raw, &profile); err != nil {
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
