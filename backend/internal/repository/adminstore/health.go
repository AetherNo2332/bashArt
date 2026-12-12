package adminstore

import (
	"encoding/json"
	"time"

	"yingce/backend/internal/channeladmin/health"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

var _ health.Store = (*Store)(nil)
var _ health.ChannelModelReader = (*Store)(nil)

func (s *Store) SystemChannels(include bool) ([]health.Channel, error) {
	rows, err := s.Repository.SystemChannels(include)
	if err != nil {
		return nil, err
	}
	out := make([]health.Channel, len(rows))
	for i, row := range rows {
		out[i] = health.Channel{ID: row.ID, Name: row.Name, Enabled: row.Enabled}
	}
	return out, nil
}

func (s *Store) AdminModelHealthLogs(from, to time.Time, ids []string, limit int) ([]model.ApiCallLog, error) {
	return s.Repository.AdminModelHealthLogs(repository.PublicModelAvailabilityFilter{From: from, To: to, ChannelIDs: ids}, limit)
}

func (s *Store) ModelState(channel, id string) (health.ModelState, error) {
	if _, err := s.Repository.AdminSystemChannel(channel); err != nil {
		return health.ModelState{}, err
	}
	v, err := s.Repository.ChannelModelByID(channel, id)
	if err != nil {
		return health.ModelState{}, err
	}
	return health.ModelState{ID: v.ID, ModelKey: v.ModelKey, Enabled: v.Enabled, Protocol: string(v.Protocol), Capability: v.Capability}, nil
}

// ChannelModelJSON returns the authenticated channel-model projection; the
// health capability owns the JSON shape, this store owns the repository read.
func (s *Store) ChannelModelJSON(channel, id string) (json.RawMessage, error) {
	v, err := s.Repository.ChannelModelByID(channel, id)
	if err != nil {
		return nil, err
	}
	return health.ChannelModelJSON(*v)
}
