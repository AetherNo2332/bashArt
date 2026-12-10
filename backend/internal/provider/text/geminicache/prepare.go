package geminicache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

type cacheIdentity struct {
	user, key, credential string
	stable                map[string]any
}

func cacheIdentityFor(ctx context.Context, config Config, w *requestWire) (cacheIdentity, bool, error) {
	if strings.TrimSpace(config.InterfaceType) != OfficialInterface {
		return cacheIdentity{}, false, nil
	}
	if w.body == nil {
		return cacheIdentity{}, false, errors.New("Gemini Agent 请求体必须是 JSON 对象")
	}
	stable, raw, ok, err := geminiStableAgentPrefix(w.body)
	if err != nil || !ok {
		return cacheIdentity{}, false, err
	}
	if estimateGeminiCacheTokens(raw) < geminiAgentCacheMinimumTokens(config.Model) {
		return cacheIdentity{}, false, nil
	}
	metadata, _, ok := generation.ExecutionFromContext(ctx)
	if !ok || strings.TrimSpace(metadata.UserID) == "" {
		return cacheIdentity{}, false, nil
	}
	key, credential, err := geminiAgentCacheKey(config, metadata.UserID, stable)
	return cacheIdentity{metadata.UserID, key, credential, stable}, err == nil, err
}

// Prepare leaves the caller's request untouched. force still rechecks under
// both locks so another request's freshly rebuilt cache is never removed.
func (s *Runtime) Prepare(ctx context.Context, config Config, raw json.RawMessage, force bool, ops Operations) (json.RawMessage, bool, error) {
	original := append(json.RawMessage(nil), raw...)
	if strings.TrimSpace(config.InterfaceType) != OfficialInterface {
		return original, false, nil
	}
	w, err := decodeRequest(original)
	if err != nil {
		return original, false, err
	}
	identity, eligible, err := cacheIdentityFor(ctx, config, w)
	if err != nil || !eligible {
		return original, false, err
	}
	if s == nil || ops.Create == nil || ops.Delete == nil {
		return original, false, ErrUnavailable
	}
	if !force {
		name, err := s.usableName(ctx, identity)
		if err != nil {
			return original, false, err
		}
		if name != "" {
			out, err := w.cached(name)
			return out, err == nil, err
		}
	}
	lockCtx, cancel := context.WithTimeout(ctx, lockTimeout)
	defer cancel()
	release, ok := s.acquire(lockCtx, identity.key)
	if !ok {
		warn(ops, "lock_unavailable", nil)
		return original, false, nil
	}
	defer release()
	name, err := s.getOrCreate(ctx, config, identity, ops)
	if err != nil {
		return original, false, err
	}
	out, err := w.cached(name)
	if err != nil {
		return original, false, err
	}
	return out, true, nil
}
func warn(ops Operations, phase string, err error) {
	if ops.Warn != nil {
		ops.Warn(phase, err)
	}
}
func (s *Runtime) lookup(ctx context.Context, id cacheIdentity) (*model.CloudAgentGeminiCache, error) {
	cache, err := s.store.Find(ctx, id.user, id.key)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取 Gemini 缓存失败：%w", err)
	}
	return cache, nil
}

func (s *Runtime) usableName(ctx context.Context, id cacheIdentity) (string, error) {
	cache, err := s.lookup(ctx, id)
	if err != nil {
		return "", err
	}
	if geminiCacheUsable(cache) {
		return cache.ResourceName, nil
	}
	return "", nil
}
