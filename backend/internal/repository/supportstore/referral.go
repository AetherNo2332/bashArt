package supportstore

import (
	"yingce/backend/internal/model"
	"yingce/backend/internal/referral"
)

func (s *Store) SystemSetting(key string) (*model.SystemSetting, error) {
	v0, err := s.Repository.SystemSetting(key)
	return v0, MapReferralError(err)
}

func (s *Store) SaveSystemSetting(row *model.SystemSetting) error {
	return MapReferralError(s.Repository.SaveSystemSetting(row))
}

func (s *Store) User(id string) (*model.User, error) {
	v0, err := s.Repository.User(id)
	return v0, MapReferralError(err)
}

func (s *Store) ReferralProfileByUser(id string) (*model.ReferralProfile, error) {
	v0, err := s.Repository.ReferralProfileByUser(id)
	return v0, MapReferralError(err)
}

func (s *Store) ReferralProfileByCode(code string) (*model.ReferralProfile, error) {
	v0, err := s.Repository.ReferralProfileByCode(code)
	return v0, MapReferralError(err)
}

func (s *Store) CreateReferralProfile(row *model.ReferralProfile) (*model.ReferralProfile, error) {
	v0, err := s.Repository.CreateReferralProfile(row)
	return v0, MapReferralError(err)
}

func (s *Store) CreateReferralBinding(row *model.ReferralBinding) (bool, error) {
	v0, err := s.Repository.CreateReferralBinding(row)
	return v0, MapReferralError(err)
}

func (s *Store) ReferralBindingByInvitee(id string) (*model.ReferralBinding, error) {
	v0, err := s.Repository.ReferralBindingByInvitee(id)
	return v0, MapReferralError(err)
}

func (s *Store) GrantReferralCommission(row *model.ReferralCommission, note string) (bool, error) {
	v0, err := s.Repository.GrantReferralCommission(row, note)
	return v0, MapReferralError(err)
}

func (s *Store) ReferralStats(id string) (referral.Stats, error) {
	row, err := s.Repository.ReferralStats(id)
	return referral.Stats{InviteeCount: row.InviteeCount, PaidInviteeCount: row.PaidInviteeCount, CommissionCount: row.CommissionCount, OrderAmountFen: row.OrderAmountFen, CommissionMicrocredits: row.CommissionMicrocredits}, MapReferralError(err)
}

func (s *Store) ReferralInvitees(id string, limit, offset int) ([]referral.InviteeRow, int64, error) {
	rows, total, err := s.Repository.ReferralInvitees(id, limit, offset)
	if err != nil {
		return nil, 0, MapReferralError(err)
	}
	result := make([]referral.InviteeRow, 0, len(rows))
	for _, row := range rows {
		result = append(result, referral.InviteeRow{UserID: row.UserID, Username: row.Username, DisplayName: row.DisplayName, CreatedAt: row.CreatedAt})
	}
	return result, total, nil
}

func (s *Store) ReferralCommissions(id string, limit, offset int) ([]referral.CommissionRow, int64, error) {
	rows, total, err := s.Repository.ReferralCommissions(id, limit, offset)
	if err != nil {
		return nil, 0, MapReferralError(err)
	}
	result := make([]referral.CommissionRow, 0, len(rows))
	for _, row := range rows {
		result = append(result, referral.CommissionRow{ReferralCommission: row.ReferralCommission, InviterUsername: row.InviterUsername, InviterDisplayName: row.InviterDisplayName, InviteeUsername: row.InviteeUsername, InviteeDisplayName: row.InviteeDisplayName})
	}
	return result, total, nil
}
