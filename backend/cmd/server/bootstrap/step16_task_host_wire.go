package bootstrap

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"yingce/backend/internal/logicalmodel"
)

func decodeStep16TaskWire(raw json.RawMessage, target any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(target); err != nil {
		return err
	}
	if err := d.Decode(new(json.RawMessage)); err != io.EOF {
		if err == nil {
			return errors.New("JSON contains trailing data")
		}
		return err
	}
	return nil
}
func step16EncodeRouted(r *logicalmodel.RoutedModel) (json.RawMessage, error) {
	if r == nil {
		return nil, nil
	}
	channel, err := step16EncodeChannelModel(r.ChannelModel)
	if err != nil {
		return nil, err
	}
	var cm logicalmodel.StateChannelWire
	if err := decodeStep16TaskWire(channel, &cm); err != nil {
		return nil, err
	}
	w := logicalmodel.StateRoutedWire{Record: *r, Logical: logicalmodel.StateLogicalWire{Record: r.LogicalModel, RevisionSequence: r.LogicalModel.RevisionSequence, LegacyModelIDsJSON: r.LogicalModel.LegacyModelIDsJSON, ArchivedAt: r.LogicalModel.ArchivedAt}, Revision: logicalmodel.StateRevisionWire{Record: r.Revision, CapabilitySpecJSON: r.Revision.CapabilitySpecJSON, DefaultOptionsJSON: r.Revision.DefaultOptionsJSON}, Channel: cm}
	if t := r.PriceTier; t != nil {
		w.PriceTier = &logicalmodel.StateTierWire{Record: *t, SelectorJSON: t.SelectorJSON, Cost: t.CostPricing, Deleted: t.DeletedAt.Valid, DeletedAt: t.DeletedAt.Time}
	}
	return json.Marshal(w)
}
