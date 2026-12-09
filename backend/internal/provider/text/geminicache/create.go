package geminicache

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

func (s *Runtime) getOrCreate(ctx context.Context, config Config, id cacheIdentity, ops Operations) (string, error) {
	cache, err := s.lookup(ctx, id)
	if err != nil {
		return "", err
	}
	if geminiCacheUsable(cache) {
		return cache.ResourceName, nil
	}
	// Preserve the original reread before expiry cleanup and CAS replacement.
	cache, err = s.lookup(ctx, id)
	if err != nil {
		return "", err
	}
	if cache != nil {
		s.deleteRemote(ctx, cache.ResourceName, ops)
		deleted, err := s.store.DeleteIfResourceMatches(ctx, id.user, id.key, cache.ResourceName)
		if err != nil {
			return "", fmt.Errorf("清理过期 Gemini 缓存记录失败：%w", err)
		}
		if !deleted {
			latest, lookupErr := s.lookup(ctx, id)
			if lookupErr == nil && geminiCacheUsable(latest) {
				return latest.ResourceName, nil
			}
		}
	}
	return s.create(ctx, config, id, ops)
}
func (s *Runtime) create(ctx context.Context, config Config, id cacheIdentity, ops Operations) (string, error) {
	body := map[string]any{"model": "models/" + canonicalGeminiModelName(config.Model), "ttl": cacheTTL}
	for key, value := range id.stable {
		body[key] = value
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	createCtx, cancel := context.WithTimeout(generation.WithExecutionRequestKind(ctx, "cache-create"), createTimeout)
	defer cancel()
	response, err := ops.Create(createCtx, raw)
	if err != nil {
		return "", fmt.Errorf("创建 Gemini 官方 Prompt Cache 失败：%w", err)
	}
	name := strings.TrimSpace(response.Name)
	if err := ValidateResourceName(name); err != nil {
		return "", err
	}
	expires, err := time.Parse(time.RFC3339, strings.TrimSpace(response.ExpireTime))
	if err != nil {
		s.deleteRemote(ctx, name, ops)
		return "", fmt.Errorf("Gemini 官方 Prompt Cache 过期时间无效：%w", err)
	}
	row := &model.CloudAgentGeminiCache{ID: "gcache_" + id.key, UserID: id.user, CacheKey: id.key, BaseURL: strings.TrimRight(strings.TrimSpace(config.BaseURL), "/"), Model: canonicalGeminiModelName(config.Model), CredentialHash: id.credential, ResourceName: name, ExpireTime: expires}
	if err := s.store.Upsert(ctx, row); err != nil {
		s.deleteRemote(ctx, name, ops)
		return "", fmt.Errorf("保存 Gemini 官方 Prompt Cache 失败：%w", err)
	}
	return name, nil
}
func (s *Runtime) deleteRemote(ctx context.Context, name string, ops Operations) {
	if strings.TrimSpace(name) == "" {
		return
	}
	deleteCtx, cancel := context.WithTimeout(generation.WithExecutionRequestKind(ctx, "cache-delete"), deleteTimeout)
	defer cancel()
	if err := ops.Delete(deleteCtx, name); err != nil {
		warn(ops, "remote_cleanup", err)
	}
}
