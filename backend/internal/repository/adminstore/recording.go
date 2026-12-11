package adminstore

import (
	"yingce/backend/internal/analytics/recording"
	"yingce/backend/internal/model"
)

var _ recording.Store = (*Store)(nil)

func (s *Store) AsyncMediaAPICallRoot(log model.ApiCallLog) (*model.ApiCallLog, error) {
	v, err := s.Repository.AsyncMediaAPICallRoot(log)
	return v, mapNotFound(err, recording.ErrNotFound)
}

func (s *Store) SaveLog(v *model.ApiCallLog) error { return s.Repository.Save(v) }
