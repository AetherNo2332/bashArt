package adminstore

import (
	"time"

	"yingce/backend/internal/channeladmin/accounts"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

var _ accounts.Store = (*Store)(nil)

func (s *Store) UserCreditTotals(ids []string) ([]accounts.CreditTotal, error) {
	rows, err := s.Repository.UserCreditTotals(ids)
	if err != nil {
		return nil, err
	}
	out := make([]accounts.CreditTotal, 0, len(rows))
	for id, total := range rows {
		out = append(out, accounts.CreditTotal{UserID: id, RechargedMicrocredits: total.RechargedMicrocredits, ConsumedMicrocredits: total.ConsumedMicrocredits})
	}
	return out, nil
}

func (s *Store) ChannelModelReferences(ids []string) ([]accounts.ChannelReference, error) {
	rows, err := s.Repository.ChannelModelReferences(ids)
	if err != nil {
		return nil, err
	}
	out := make([]accounts.ChannelReference, 0, len(rows))
	for _, row := range rows {
		out = append(out, accounts.ChannelReference{ChannelID: row.ChannelID, ModelKey: row.ModelKey, DisplayName: row.DisplayName, Enabled: row.Enabled})
	}
	return out, nil
}

func (s *Store) UserByUsername(id string) (*model.User, error) {
	v, err := s.Repository.UserByUsername(id)
	return v, mapNotFound(err, accounts.ErrNotFound)
}

func (s *Store) UserByEmail(id string) (*model.User, error) {
	v, err := s.Repository.UserByEmail(id)
	return v, mapNotFound(err, accounts.ErrNotFound)
}

func (s *Store) CreateUser(v *model.User) error { return s.Repository.Create(v) }
func (s *Store) SaveUser(v *model.User) error   { return s.Repository.Save(v) }

func (s *Store) BulkDisableUsers(actor string, ids []string, events []model.AdminAuditEvent, now time.Time) ([]model.User, error) {
	rows, err := s.Repository.BulkDisableUsers(actor, ids, events, now)
	return rows, mapBoundary(err, []boundaryPair{
		{repository.ErrBulkUserNotFound, accounts.ErrBulkUserNotFound},
		{repository.ErrBulkCurrentAdmin, accounts.ErrBulkCurrentAdmin},
		{repository.ErrBulkLastActiveAdmin, accounts.ErrBulkLastActiveAdmin},
	})
}
