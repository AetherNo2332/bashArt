package adminstore

import (
	"yingce/backend/internal/auth/loginadmin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

var _ loginadmin.Store = (*Store)(nil)

func (s *Store) LoginLogs(f loginadmin.Filter, limit, offset int) ([]model.LoginLog, int64, error) {
	return s.Repository.LoginLogs(repository.LoginLogFilter{Keyword: f.Keyword, Event: f.Event, Method: f.Method, Result: f.Result, IP: f.IP, From: f.From, To: f.To}, limit, offset)
}

func (s *Store) LoginLog(id string) (*model.LoginLog, error) {
	v, err := s.Repository.LoginLog(id)
	return v, mapNotFound(err, loginadmin.ErrNotFound)
}
