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

type step14ChannelStore struct{ repo *repository.Repository }

var _ channeladmin.StorePort = step14ChannelStore{}

type step14ChannelError struct{ cause, domain error }

func (e step14ChannelError) Error() string        { return e.cause.Error() }
func (e step14ChannelError) Unwrap() error        { return e.cause }
func (e step14ChannelError) Is(target error) bool { return target == e.domain }
func step14ChannelStoreError(err error) error {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return step14ChannelError{err, channeladmin.ErrChannelNotFound}
	case errors.Is(err, repository.ErrChannelModelPriceConflict):
		return step14ChannelError{err, channeladmin.ErrPriceConflict}
	case errors.Is(err, repository.ErrChannelOrderChanged):
		return step14ChannelError{err, channeladmin.ErrOrderChanged}
	default:
		return err
	}
}

// step14ChannelPorts carries callbacks only: the generation engine is resolved
// when a catalog fetch runs, not when the channel runtime is assembled.
type step14ChannelPorts struct {
	RunModelTest func(context.Context, channeladmin.ModelTestRequest) error
	FetchCatalog func(context.Context, channeladmin.CatalogHTTPRequest) ([]byte, error)
}

func newStep14ChannelRuntime(repo *repository.Repository, registry protocol.ProtocolRegistryPort, routes channeladmin.RouteCatalogInvalidator, legacyDeps channeladmin.Deps, ports step14ChannelPorts) (*channeladmin.Runtime, error) {
	if repo == nil || registry == nil || routes == nil || ports.RunModelTest == nil || ports.FetchCatalog == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	legacy := channeladmin.New(repo, legacyDeps)
	host := step14ChannelHost{ports: ports}
	return channeladmin.NewRuntime(legacy, channeladmin.RuntimeDependencies{Store: step14ChannelStore{repo}, Registry: registry, Routes: routes, ModelTests: host, Catalog: host, Pricing: step14ChannelPricing{}, ScreenSpec: host})
}

type step14ChannelHost struct{ ports step14ChannelPorts }

var _ channeladmin.ModelTestPort = step14ChannelHost{}
var _ channeladmin.CatalogHTTPPort = step14ChannelHost{}

func (h step14ChannelHost) RunAdminModelTest(ctx context.Context, req channeladmin.ModelTestRequest) error {
	if h.ports.RunModelTest == nil {
		return channeladmin.ErrRuntimeUnavailable
	}
	return h.ports.RunModelTest(ctx, req)
}
func (h step14ChannelHost) FetchChannelCatalog(ctx context.Context, req channeladmin.CatalogHTTPRequest) ([]byte, error) {
	if h.ports.FetchCatalog == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	return h.ports.FetchCatalog(ctx, req)
}

func step14FetchChannelCatalog(engine *generation.Engine, ctx context.Context, req channeladmin.CatalogHTTPRequest) ([]byte, error) {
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

type step14ChannelSnapshot struct {
	Record            model.ModelChannel
	APIKey            string
	SecretKey         string
	HeadersJSON       string
	RetiredModelsJSON string
	PublicAlias       string
	DeletedAt         time.Time
	Deleted           bool
}
type step14ModelSnapshot struct {
	Record         model.ChannelModel
	CapabilityJSON string
	DeletedAt      time.Time
	Deleted        bool
	Tiers          []step14TierSnapshot
}
type step14TierSnapshot struct {
	Record       model.ChannelModelPriceTier
	SelectorJSON string
	Cost         model.CreditCostPricing
	DeletedAt    time.Time
	Deleted      bool
}

func step14DecodeChannelSnapshot(raw json.RawMessage, target any) error {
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
func step14SnapshotChannel(r model.ModelChannel) step14ChannelSnapshot {
	return step14ChannelSnapshot{Record: r, APIKey: r.APIKey, SecretKey: r.SecretKey, HeadersJSON: r.HeadersJSON, RetiredModelsJSON: r.RetiredModelsJSON, PublicAlias: r.PublicAlias, DeletedAt: r.DeletedAt.Time, Deleted: r.DeletedAt.Valid}
}
func (w step14ChannelSnapshot) record() model.ModelChannel {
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
func step14SnapshotModel(r model.ChannelModel) step14ModelSnapshot {
	w := step14ModelSnapshot{Record: r, CapabilityJSON: r.CapabilityConfigJSON, DeletedAt: r.DeletedAt.Time, Deleted: r.DeletedAt.Valid}
	if r.PriceTiers != nil {
		w.Tiers = make([]step14TierSnapshot, 0, len(r.PriceTiers))
	}
	for _, t := range r.PriceTiers {
		w.Tiers = append(w.Tiers, step14TierSnapshot{Record: t, SelectorJSON: t.SelectorJSON, Cost: t.CostPricing, DeletedAt: t.DeletedAt.Time, Deleted: t.DeletedAt.Valid})
	}
	return w
}
func (w step14ModelSnapshot) record() model.ChannelModel {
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

func step14EncodeChannelModels(rows []model.ChannelModel) (json.RawMessage, error) {
	var wire []step14ModelSnapshot
	if rows != nil {
		wire = make([]step14ModelSnapshot, 0, len(rows))
	}
	for _, r := range rows {
		wire = append(wire, step14SnapshotModel(r))
	}
	return json.Marshal(wire)
}
func step14DecodeChannelModels(raw json.RawMessage) ([]model.ChannelModel, error) {
	var wire []step14ModelSnapshot
	if err := step14DecodeChannelSnapshot(raw, &wire); err != nil {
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
func step14EncodeChannels(rows []model.ModelChannel) (json.RawMessage, error) {
	var wire []step14ChannelSnapshot
	if rows != nil {
		wire = make([]step14ChannelSnapshot, 0, len(rows))
	}
	for _, r := range rows {
		wire = append(wire, step14SnapshotChannel(r))
	}
	return json.Marshal(wire)
}
func (s step14ChannelStore) NextPrefixedID(prefix string) (string, error) {
	return s.repo.NextPrefixedID(prefix)
}
func (s step14ChannelStore) ChannelModels(id string, all bool) (json.RawMessage, error) {
	rows, err := s.repo.ChannelModels(id, all)
	if err != nil {
		return nil, step14ChannelStoreError(err)
	}
	return step14EncodeChannelModels(rows)
}
func (s step14ChannelStore) ChannelModelsByIDs(ids []string) (json.RawMessage, error) {
	rows, err := s.repo.ChannelModelsByIDs(ids)
	if err != nil {
		return nil, step14ChannelStoreError(err)
	}
	return step14EncodeChannelModels(rows)
}
func (s step14ChannelStore) SystemChannels(all bool) (json.RawMessage, error) {
	rows, err := s.repo.SystemChannels(all)
	if err != nil {
		return nil, step14ChannelStoreError(err)
	}
	return step14EncodeChannels(rows)
}
func (s step14ChannelStore) SystemChannelsByIDs(ids []string, all bool) (json.RawMessage, error) {
	rows, err := s.repo.SystemChannelsByIDs(ids, all)
	if err != nil {
		return nil, step14ChannelStoreError(err)
	}
	return step14EncodeChannels(rows)
}
func (s step14ChannelStore) AdminSystemChannel(id string) (json.RawMessage, error) {
	row, err := s.repo.AdminSystemChannel(id)
	if err != nil {
		return nil, step14ChannelStoreError(err)
	}
	if row == nil {
		return nil, channeladmin.ErrChannelNotFound
	}
	return json.Marshal(step14SnapshotChannel(*row))
}
func (s step14ChannelStore) UpdateChannelModelSalePrices(raw json.RawMessage) error {
	rows, err := step14DecodeChannelModels(raw)
	if err != nil {
		return err
	}
	return step14ChannelStoreError(s.repo.UpdateChannelModelSalePrices(rows))
}
func (s step14ChannelStore) UpdateChannelModelProtocols(raw json.RawMessage) error {
	rows, err := step14DecodeChannelModels(raw)
	if err != nil {
		return err
	}
	return step14ChannelStoreError(s.repo.UpdateChannelModelProtocols(rows))
}
func (s step14ChannelStore) CreateMissingChannelModels(raw json.RawMessage) (int64, error) {
	rows, err := step14DecodeChannelModels(raw)
	if err != nil {
		return 0, err
	}
	n, err := s.repo.CreateMissingChannelModels(rows)
	return n, step14ChannelStoreError(err)
}
func (s step14ChannelStore) SyncChannelModelNames(id string, now time.Time) error {
	return step14ChannelStoreError(s.repo.SyncChannelModelNames(id, now))
}
func (s step14ChannelStore) SaveChannelOrder(id string, ids, expected []string) error {
	return step14ChannelStoreError(s.repo.SaveChannelOrder(id, ids, expected))
}
func (s step14ChannelStore) AppendChannelAudit(record channeladmin.AuditRecord) error {
	event, err := channeladmin.NewAdminAuditEvent(&model.User{ID: record.ActorID}, record.Action, record.TargetType, record.TargetID, record.Summary, record.Metadata)
	if err != nil {
		return err
	}
	return s.repo.AppendAdminAudit(event)
}

type step14ChannelPricing struct{}

var _ channeladmin.PricingValidationPort = step14ChannelPricing{}

func (step14ChannelPricing) ValidateCreditCostPricing(capability, mode string, cost model.CreditCostPricing) error {
	return billing.ValidateCreditCostPricing(capability, mode, cost)
}
func (step14ChannelPricing) ValidateTokenPrices(capability string, input, output, cached, write int64) error {
	return billing.ValidateTokenPrices(capability, input, output, cached, write)
}

func (step14ChannelPricing) ValidateImagePriceSelector(schema json.RawMessage, raw json.RawMessage) (json.RawMessage, error) {
	var parameters []protocol.ImageParameter
	if err := step14DecodeChannelSnapshot(schema, &parameters); err != nil {
		return nil, err
	}
	var selector map[string]string
	if err := step14DecodeChannelSnapshot(raw, &selector); err != nil {
		return nil, err
	}
	if err := logicalmodel.ValidateImageParameterPriceSelector(parameters, selector); err != nil {
		return nil, err
	}
	return json.Marshal(selector)
}

var _ channeladmin.ScreenSpecPort = step14ChannelHost{}

func (h step14ChannelHost) NormalizeVideoScreenSpec(raw json.RawMessage, modelKey string) (json.RawMessage, error) {
	return step14NormalizeVideoScreenSpec(raw, modelKey)
}

func step14NormalizeVideoScreenSpec(raw json.RawMessage, modelKey string) (json.RawMessage, error) {
	var profile *generation.VideoCapabilityConfig
	if err := step14DecodeChannelSnapshot(raw, &profile); err != nil {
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
