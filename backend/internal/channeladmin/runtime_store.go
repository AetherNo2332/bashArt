package channeladmin

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"time"
	"yingce/backend/internal/model"
)

type runtimeStore struct{ port StorePort }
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

func decodeSnapshot(raw json.RawMessage, target any) error {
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

// DecodeSnapshot decodes one JSON value and rejects trailing data. Adapters
// outside the capability use it so the wire stays owned here.
func DecodeSnapshot(raw json.RawMessage, target any) error {
	return decodeSnapshot(raw, target)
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
func decodeModels(raw json.RawMessage, err error) ([]model.ChannelModel, error) {
	if err != nil {
		return nil, err
	}
	var wire []modelSnapshot
	if err := decodeSnapshot(raw, &wire); err != nil {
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
func decodeChannels(raw json.RawMessage, err error) ([]model.ModelChannel, error) {
	if err != nil {
		return nil, err
	}
	var wire []channelSnapshot
	if err := decodeSnapshot(raw, &wire); err != nil {
		return nil, err
	}
	var rows []model.ModelChannel
	if wire != nil {
		rows = make([]model.ModelChannel, 0, len(wire))
	}
	for _, w := range wire {
		rows = append(rows, w.record())
	}
	return rows, nil
}
func encodeModels(rows []model.ChannelModel) (json.RawMessage, error) {
	var wire []modelSnapshot
	if rows != nil {
		wire = make([]modelSnapshot, 0, len(rows))
	}
	for _, r := range rows {
		wire = append(wire, snapshotModel(r))
	}
	return json.Marshal(wire)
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

// DecodeChannelModels restores the rows produced by EncodeCatalogModels.
func DecodeChannelModels(raw json.RawMessage) ([]model.ChannelModel, error) {
	return decodeModels(raw, nil)
}

// EncodeCatalogModel serializes one catalog model row for the drama capability
// projection.
func EncodeCatalogModel(row model.ChannelModel) (json.RawMessage, error) {
	return json.Marshal(snapshotModel(row))
}

// EncodeChannelStates serializes channel rows with hidden credentials and
// soft-delete fields for the channel runtime store port.
func EncodeChannelStates(rows []model.ModelChannel) (json.RawMessage, error) {
	return encodeChannels(rows)
}

// EncodeChannelState serializes one channel row for AdminSystemChannel.
func EncodeChannelState(row model.ModelChannel) (json.RawMessage, error) {
	return json.Marshal(snapshotChannel(row))
}
func (s *runtimeStore) NextPrefixedID(prefix string) (string, error) {
	return s.port.NextPrefixedID(prefix)
}
func (s *runtimeStore) ChannelModels(id string, all bool) ([]model.ChannelModel, error) {
	return decodeModels(s.port.ChannelModels(id, all))
}
func (s *runtimeStore) ChannelModelsByIDs(ids []string) ([]model.ChannelModel, error) {
	return decodeModels(s.port.ChannelModelsByIDs(ids))
}
func (s *runtimeStore) SystemChannels(all bool) ([]model.ModelChannel, error) {
	return decodeChannels(s.port.SystemChannels(all))
}
func (s *runtimeStore) SystemChannelsByIDs(ids []string, all bool) ([]model.ModelChannel, error) {
	return decodeChannels(s.port.SystemChannelsByIDs(ids, all))
}
func (s *runtimeStore) AdminSystemChannel(id string) (*model.ModelChannel, error) {
	raw, err := s.port.AdminSystemChannel(id)
	if err != nil {
		return nil, err
	}
	var w *channelSnapshot
	if err := decodeSnapshot(raw, &w); err != nil {
		return nil, err
	}
	if w == nil {
		return nil, ErrChannelNotFound
	}
	r := w.record()
	return &r, nil
}
func (s *runtimeStore) UpdateChannelModelSalePrices(rows []model.ChannelModel) error {
	raw, err := encodeModels(rows)
	if err != nil {
		return err
	}
	return s.port.UpdateChannelModelSalePrices(raw)
}
func (s *runtimeStore) UpdateChannelModelProtocols(rows []model.ChannelModel) error {
	raw, err := encodeModels(rows)
	if err != nil {
		return err
	}
	return s.port.UpdateChannelModelProtocols(raw)
}
func (s *runtimeStore) CreateMissingChannelModels(rows []model.ChannelModel) (int64, error) {
	raw, err := encodeModels(rows)
	if err != nil {
		return 0, err
	}
	return s.port.CreateMissingChannelModels(raw)
}
func (s *runtimeStore) SyncChannelModelNames(id string, now time.Time) error {
	return s.port.SyncChannelModelNames(id, now)
}
func (s *runtimeStore) SaveChannelOrder(id string, ids, expected []string) error {
	return s.port.SaveChannelOrder(id, ids, expected)
}
