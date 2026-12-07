package app

import (
	"context"
	"sync"

	"yingce/backend/internal/ecommerceknowledge"
	"yingce/backend/internal/model"
)

// ecommerceKnowledgeSyncLock keeps one explicit admin sync at a time. The
// importer itself lives in ecommerceknowledge; this method only sequences the
// database writes and the disabled-source policy.
var ecommerceKnowledgeSyncLock sync.Mutex

// SyncEcommerceKnowledge is an explicit admin operation. It never runs in a user request.
func (s *Service) SyncEcommerceKnowledge(ctx context.Context, actor *model.User) (map[string]any, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	if !ecommerceKnowledgeSyncLock.TryLock() {
		return nil, BadAuthRequest("知识同步正在进行，请稍后再试")
	}
	defer ecommerceKnowledgeSyncLock.Unlock()
	currentSources, err := s.repo.EcommerceKnowledgeSources()
	if err != nil {
		return nil, err
	}
	disabled := make(map[string]bool, len(currentSources))
	for _, source := range currentSources {
		disabled[source.ID] = source.Status == "disabled"
	}
	imported, duplicates, failed := 0, 0, make([]string, 0)
	for _, spec := range ecommerceknowledge.SourceSpecs {
		if disabled["src-"+spec.ID] {
			continue
		}
		version := ecommerceknowledge.SourceImportVersion(spec)
		count, reused, err := s.reuseEcommerceKnowledgeSource(spec, version, currentSources)
		if err != nil {
			return nil, err
		}
		if reused {
			duplicates += count
			continue
		}
		source, verified, err := s.prepareEcommerceKnowledgeSource(ctx, spec, version, currentSources)
		if err != nil {
			return nil, err
		}
		if !verified {
			failed = append(failed, spec.Repository)
			continue
		}
		result, err := s.importEcommerceKnowledgeDocuments(ctx, spec, source)
		if err != nil {
			return nil, err
		}
		imported += result.imported
		duplicates += result.duplicates
		failed = append(failed, result.failed...)
	}
	return map[string]any{"imported": imported, "duplicates": duplicates, "failed": failed}, nil
}
