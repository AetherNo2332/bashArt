package logicalmodel

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"time"
	"yingce/backend/internal/model"
)

type channelModelWire struct {
	Record         model.ChannelModel
	CapabilityJSON string
	Deleted        bool
	DeletedAt      time.Time
	Tiers          []priceTierWire
}

type priceTierWire struct {
	Record       model.ChannelModelPriceTier
	SelectorJSON string
	Cost         model.CreditCostPricing
	Deleted      bool
	DeletedAt    time.Time
}

type graphWire struct {
	Revision      *model.LogicalModelRevision
	RevisionState *revisionWire
	Routes        []model.LogicalModelRoute
	Models        []channelModelWire
}

func decodeRuntimeJSON(raw []byte, target any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return errors.New("model runtime JSON has trailing data")
	}
	return nil
}

func channelModelFromWire(w channelModelWire) model.ChannelModel {
	r := w.Record
	r.CapabilityConfigJSON = w.CapabilityJSON
	r.DeletedAt.Valid = w.Deleted
	r.DeletedAt.Time = w.DeletedAt
	r.PriceTiers = make([]model.ChannelModelPriceTier, len(w.Tiers))
	for i, t := range w.Tiers {
		r.PriceTiers[i] = t.Record
		r.PriceTiers[i].SelectorJSON = t.SelectorJSON
		r.PriceTiers[i].CostPricing = t.Cost
		r.PriceTiers[i].DeletedAt.Valid = t.Deleted
		r.PriceTiers[i].DeletedAt.Time = t.DeletedAt
	}
	return r
}

func decodeChannelModel(raw json.RawMessage) (*model.ChannelModel, error) {
	var w *channelModelWire
	if err := decodeRuntimeJSON(raw, &w); err != nil {
		return nil, err
	}
	if w == nil {
		return nil, nil
	}
	r := channelModelFromWire(*w)
	return &r, nil
}

func decodeChannelModels(raw json.RawMessage) ([]model.ChannelModel, error) {
	var wire []channelModelWire
	if err := decodeRuntimeJSON(raw, &wire); err != nil {
		return nil, err
	}
	r := make([]model.ChannelModel, len(wire))
	for i, w := range wire {
		r[i] = channelModelFromWire(w)
	}
	return r, nil
}

func decodeGraphs(raw json.RawMessage) (map[string]*Graph, error) {
	var wire map[string]*graphWire
	if err := decodeRuntimeJSON(raw, &wire); err != nil {
		return nil, err
	}
	r := make(map[string]*Graph, len(wire))
	for id, w := range wire {
		if w == nil {
			continue
		}
		g := &Graph{Revision: w.Revision, Routes: w.Routes}
		if w.RevisionState != nil {
			v := w.RevisionState.Record
			v.CapabilitySpecJSON = w.RevisionState.CapabilitySpecJSON
			v.DefaultOptionsJSON = w.RevisionState.DefaultOptionsJSON
			g.Revision = &v
		}
		for _, m := range w.Models {
			g.ChannelModels = append(g.ChannelModels, channelModelFromWire(m))
		}
		r[id] = g
	}
	return r, nil
}
