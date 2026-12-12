package app

import (
	"yingce/backend/internal/audit"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
)

type AdminUserDetail = channeladmin.AdminUserDetail
type AdminTaskPage = channeladmin.AdminTaskPage
type AdminAuditPage = channeladmin.AdminAuditPage

func (s *Service) appendAdminAudit(actor *model.User, action string, targetType string, targetID string, summary string, metadata any) error {
	return s.channelAdmin().AppendAdminAudit(actor, action, targetType, targetID, summary, metadata)
}

func newAdminAuditEvent(actor *model.User, action string, targetType string, targetID string, summary string, metadata any) (*model.AdminAuditEvent, error) {
	return channeladmin.NewAdminAuditEvent(actor, action, targetType, targetID, summary, metadata)
}

func (s *Service) appendAuditEvent(event audit.Event) error {
	return s.channelAdmin().AppendAuditEvent(event)
}

func (s *Service) AdminUserDetail(actor *model.User, userID string) (*AdminUserDetail, error) {
	return s.channelAdmin().AdminUserDetail(actor, userID)
}

func (s *Service) AdminUserLedger(actor *model.User, userID string, entryType string, page int, limit int) (*WalletSummary, error) {
	summary, err := s.channelAdmin().AdminUserLedger(actor, userID, entryType, page, limit)
	if err != nil {
		return nil, err
	}
	return &WalletSummary{
		Account: summary.Account,
		Entries: summary.Entries,
		Total:   summary.Total,
		Page:    summary.Page,
		Limit:   summary.Limit,
	}, nil
}

func (s *Service) AdminUserTasks(actor *model.User, userID string, page int, limit int) (*AdminTaskPage, error) {
	return s.channelAdmin().AdminUserTasks(actor, userID, page, limit)
}

func (s *Service) AdminUserAuditEvents(actor *model.User, userID string, page int, limit int) (*AdminAuditPage, error) {
	return s.channelAdmin().AdminUserAuditEvents(actor, userID, page, limit)
}
