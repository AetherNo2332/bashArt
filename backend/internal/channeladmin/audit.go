package channeladmin

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"yingce/backend/internal/audit"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/redact"
)

func (s *Service) AppendAdminAudit(actor *model.User, action string, targetType string, targetID string, summary string, metadata any) error {
	event, err := NewAdminAuditEvent(actor, action, targetType, targetID, summary, metadata)
	if err != nil {
		return err
	}
	return s.repo.AppendAdminAudit(event)
}

func NewAdminAuditEvent(actor *model.User, action string, targetType string, targetID string, summary string, metadata any) (*model.AdminAuditEvent, error) {
	if actor == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	encoded := ""
	if metadata != nil {
		data, err := json.Marshal(metadata)
		if err != nil {
			return nil, err
		}
		encoded = redact.BodyString("application/json", data)
	}
	return &model.AdminAuditEvent{
		ID: kernel.NewID(), ActorUserID: actor.ID, Action: strings.TrimSpace(action), TargetType: strings.TrimSpace(targetType),
		TargetID: strings.TrimSpace(targetID), Summary: truncateRunes(redact.Text(strings.TrimSpace(summary)), 500), MetadataJSON: encoded, CreatedAt: time.Now(),
	}, nil
}

func (s *Service) AppendAuditEvent(event audit.Event) error {
	return audit.WithAudit(context.Background(), s.repo, event)
}

func (s *Service) AdminUserDetail(actor *model.User, userID string) (*AdminUserDetail, error) {
	if err := RequireAdmin(actor); err != nil {
		return nil, err
	}
	user, err := s.repo.User(strings.TrimSpace(userID))
	if err != nil {
		return nil, err
	}
	account, err := s.repo.CreditAccount(user.ID)
	if err != nil {
		return nil, err
	}
	counts, err := s.repo.AdminUserCounts(user.ID)
	if err != nil {
		return nil, err
	}
	usage, err := s.repo.UserStorageUsage(user.ID)
	if err != nil {
		return nil, err
	}
	storedFileBytes, err := s.repo.UserStoredFileBytes(user.ID)
	if err != nil {
		return nil, err
	}
	dailyUploadBytes, err := s.repo.DailyUploadBytes(user.ID, time.Now().UTC().Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	if s.deps.RuntimePolicy == nil || s.deps.StorageUsage == nil {
		return nil, kernel.NewAppError(500, "管理端运行时依赖未配置")
	}
	policy, err := s.deps.RuntimePolicy()
	if err != nil {
		return nil, err
	}
	capacity, err := s.deps.StorageUsage(user.ID, time.Now(), false)
	if err != nil {
		return nil, err
	}
	return &AdminUserDetail{
		User: *user, Account: *account, Counts: counts, StorageUsage: usage,
		StoredFileBytes: storedFileBytes, DailyUploadBytes: dailyUploadBytes, Quota: policy.Resource,
		StorageCapacity: *capacity,
	}, nil
}

func (s *Service) AdminUserLedger(actor *model.User, userID string, entryType string, page int, limit int) (*WalletSummary, error) {
	if err := RequireAdmin(actor); err != nil {
		return nil, err
	}
	if _, err := s.repo.User(userID); err != nil {
		return nil, err
	}
	page, limit = normalizeAdminPage(page, limit)
	account, err := s.repo.CreditAccount(userID)
	if err != nil {
		return nil, err
	}
	entries, total, err := s.repo.CreditLedger(userID, entryType, limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	if s.deps.SanitizeTaskNote != nil {
		for index := range entries {
			if strings.TrimSpace(entries[index].Note) != "" {
				entries[index].Note = s.deps.SanitizeTaskNote(entries[index].Note)
			}
		}
	}
	return &WalletSummary{Account: *account, Entries: entries, Total: total, Page: page, Limit: limit}, nil
}

func (s *Service) AdminUserTasks(actor *model.User, userID string, page int, limit int) (*AdminTaskPage, error) {
	if err := RequireAdmin(actor); err != nil {
		return nil, err
	}
	if _, err := s.repo.User(userID); err != nil {
		return nil, err
	}
	page, limit = normalizeAdminPage(page, limit)
	tasks, total, err := s.repo.AdminUserTasks(userID, limit, (page-1)*limit)
	return &AdminTaskPage{Tasks: tasks, Total: total, Page: page, Limit: limit}, err
}

func (s *Service) AdminUserAuditEvents(actor *model.User, userID string, page int, limit int) (*AdminAuditPage, error) {
	if err := RequireAdmin(actor); err != nil {
		return nil, err
	}
	if _, err := s.repo.User(userID); err != nil {
		return nil, err
	}
	page, limit = normalizeAdminPage(page, limit)
	events, total, err := s.repo.AdminAuditEvents("user", userID, limit, (page-1)*limit)
	return &AdminAuditPage{Events: events, Total: total, Page: page, Limit: limit}, err
}

func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}
