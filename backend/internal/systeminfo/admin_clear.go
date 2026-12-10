package systeminfo

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *AdminService) ClearAdminRuntimeCache(ctx context.Context, actor *model.User, request AdminCacheClearRequest) (*AdminCacheClearResult, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	if strings.TrimSpace(request.Scope) != "runtime" {
		return nil, kernel.BadAuthRequest("仅支持清理运行时缓存")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	result := &AdminCacheClearResult{Scope: "runtime", ClearedAt: time.Now(), Groups: make([]AdminCacheClearGroupResult, 0, len(cacheDefinitions))}
	groups, err := s.deps.Coordinator.ClearRuntime(ctx)
	if err != nil {
		return nil, err
	}
	result.Groups = append(result.Groups, groups...)
	for _, group := range groups {
		result.DeletedKeys += group.DeletedKeys
	}
	result.MemoryEntries = s.deps.Host.ClearAdminMemoryCaches()
	raw, err := json.Marshal(struct {
		DeletedKeys   int64 `json:"deletedKeys"`
		MemoryEntries int   `json:"memoryEntries"`
	}{result.DeletedKeys, result.MemoryEntries})
	if err != nil {
		return nil, err
	}
	if err := s.deps.Audit.AppendAdminAudit(actor, "system.runtime_cache.clear", "system", "runtime-cache", "清理安全运行时缓存", raw); err != nil {
		return nil, err
	}
	return result, nil
}
