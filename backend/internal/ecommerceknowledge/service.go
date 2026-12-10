package ecommerceknowledge

import (
	"context"
	"strings"
	"sync"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// Store is the narrow persistence port of the knowledge administration
// service. internal/repository imports the agent package, so domain packages
// declare their own ports instead of importing the repository.
type Store interface {
	EcommerceKnowledgeSources() ([]model.EcommerceKnowledgeSource, error)
	EcommerceKnowledgeCounts() (int64, int64, error)
	EcommerceKnowledgeStatusCounts() (map[string]int64, error)
	EcommerceKnowledgeCoverage() (map[string]int64, int64, error)
	EcommerceKnowledgeDomainCoverage() (map[string]int64, error)
	EcommerceKnowledgeEntryPage(keyword, status string, page, limit int) ([]model.EcommerceKnowledgeEntry, int64, error)
	ReviewEcommerceKnowledgeEntry(id, status string) error
	EcommerceKnowledgeSource(id string) (*model.EcommerceKnowledgeSource, error)
	SetEcommerceKnowledgeSourceStatus(id, status string) error
	EcommerceKnowledgeSourceEntryCount(sourceID, commit string) (int64, error)
	UpsertEcommerceKnowledgeSource(source *model.EcommerceKnowledgeSource) error
	UpsertEcommerceKnowledgeEntry(entry *model.EcommerceKnowledgeEntry) error
	InsertEcommerceKnowledgeEntries(entries []model.EcommerceKnowledgeEntry) (int64, error)
	InsertEcommerceKnowledgeSources(sources []model.EcommerceKnowledgeSource) (int64, error)
	EcommerceKnowledgeEntryExists(hash string) (bool, error)
	SystemSettingOptional(key string) (*model.SystemSetting, error)
	SaveSystemSetting(setting *model.SystemSetting) error
}

// TxRunner runs fn inside one database transaction, handing it the scoped
// store. The host owns the transaction implementation.
type TxRunner func(fn func(tx Store) error) error

// AdminGate is the host-side administrator check. The knowledge service never
// interprets roles itself: the caller owns identity and authorization.
type AdminGate func(user *model.User) error

// Service owns the ecommerce knowledge administration surface: statistics,
// review, source switches, bundle installation and explicit source
// synchronization. Pure parsing and selection rules stay in this package; the
// store owns persistence.
type Service struct {
	repo  Store
	admin AdminGate
	tx    TxRunner
}

// NewService builds the knowledge administration service. A nil repository or
// gate fails closed on every write path.
func NewService(repo Store, admin AdminGate, tx TxRunner) *Service {
	return &Service{repo: repo, admin: admin, tx: tx}
}

func (s *Service) requireAdmin(actor *model.User) error {
	if s == nil || s.repo == nil {
		return kernel.NewAppError(503, "电商知识服务不可用")
	}
	if s.admin == nil {
		return kernel.Forbidden("没有管理员权限")
	}
	return s.admin(actor)
}

// Stats reports source, entry, review, coverage and duplicate counters.
func (s *Service) Stats() (map[string]any, error) {
	if s == nil || s.repo == nil {
		return nil, kernel.NewAppError(503, "电商知识服务不可用")
	}
	sources, err := s.repo.EcommerceKnowledgeSources()
	if err != nil {
		return nil, err
	}
	total, approved, err := s.repo.EcommerceKnowledgeCounts()
	if err != nil {
		return nil, err
	}
	statuses, err := s.repo.EcommerceKnowledgeStatusCounts()
	if err != nil {
		return nil, err
	}
	coverage, expired, err := s.repo.EcommerceKnowledgeCoverage()
	if err != nil {
		return nil, err
	}
	domainCoverage, err := s.repo.EcommerceKnowledgeDomainCoverage()
	if err != nil {
		return nil, err
	}
	var lastSyncDuplicates int64
	for _, source := range sources {
		lastSyncDuplicates += source.LastDuplicateCount
	}
	return map[string]any{"sourceCount": len(sources), "entryCount": total, "approvedCount": approved, "pendingCount": statuses["pending"], "rejectedCount": statuses["rejected"], "expiredCount": expired, "categoryCoverage": coverage, "domainCoverage": domainCoverage, "lastSyncDuplicateCount": lastSyncDuplicates, "sources": sources}, nil
}

// EntryPage lists knowledge entries for administrators.
func (s *Service) EntryPage(actor *model.User, keyword, status string, page, limit int) (map[string]any, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	if page < 1 || limit < 1 || limit > 100 {
		return nil, kernel.BadAuthRequest("知识分页参数无效")
	}
	entries, total, err := s.repo.EcommerceKnowledgeEntryPage(normalizeKeyword(keyword), normalizeKeyword(status), page, limit)
	if err != nil {
		return nil, err
	}
	return map[string]any{"entries": entries, "total": total, "page": page, "limit": limit}, nil
}

// ReviewEntry applies one administrator review decision.
func (s *Service) ReviewEntry(actor *model.User, id, status string) error {
	if err := s.requireAdmin(actor); err != nil {
		return err
	}
	if status != "approved" && status != "rejected" && status != "pending" {
		return kernel.BadAuthRequest("审核状态无效")
	}
	return s.repo.ReviewEcommerceKnowledgeEntry(id, status)
}

// SetSourceEnabled switches one knowledge source. Disabling keeps the stored
// entries but blocks them from retrieval; enabling restores the last known
// readiness instead of pretending the source was freshly synced.
func (s *Service) SetSourceEnabled(actor *model.User, id string, enabled bool) error {
	if err := s.requireAdmin(actor); err != nil {
		return err
	}
	source, err := s.repo.EcommerceKnowledgeSource(id)
	if err != nil {
		return kernel.NotFound("知识源不存在")
	}
	status := "disabled"
	if enabled {
		status = "stale"
		if source.LastSyncedAt != nil {
			status = "ready"
		}
	}
	return s.repo.SetEcommerceKnowledgeSourceStatus(id, status)
}

// knowledgeSyncLock keeps one explicit admin sync at a time. The importer
// itself lives in this package; the service only sequences the database writes
// and the disabled-source policy.
var knowledgeSyncLock sync.Mutex

// Sync is an explicit administrator operation. It never runs in a user request.
func (s *Service) Sync(ctx context.Context, actor *model.User) (map[string]any, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	if !knowledgeSyncLock.TryLock() {
		return nil, kernel.BadAuthRequest("知识同步正在进行，请稍后再试")
	}
	defer knowledgeSyncLock.Unlock()
	currentSources, err := s.repo.EcommerceKnowledgeSources()
	if err != nil {
		return nil, err
	}
	disabled := make(map[string]bool, len(currentSources))
	for _, source := range currentSources {
		disabled[source.ID] = source.Status == "disabled"
	}
	imported, duplicates, failed := 0, 0, make([]string, 0)
	for _, spec := range SourceSpecs {
		if disabled["src-"+spec.ID] {
			continue
		}
		version := SourceImportVersion(spec)
		count, reused, err := s.reuseSource(spec, version, currentSources)
		if err != nil {
			return nil, err
		}
		if reused {
			duplicates += count
			continue
		}
		source, verified, err := s.prepareSource(ctx, spec, version, currentSources)
		if err != nil {
			return nil, err
		}
		if !verified {
			failed = append(failed, spec.Repository)
			continue
		}
		result, err := s.importDocuments(ctx, spec, source)
		if err != nil {
			return nil, err
		}
		imported += result.imported
		duplicates += result.duplicates
		failed = append(failed, result.failed...)
	}
	return map[string]any{"imported": imported, "duplicates": duplicates, "failed": failed}, nil
}

func normalizeKeyword(value string) string {
	return strings.TrimSpace(value)
}
