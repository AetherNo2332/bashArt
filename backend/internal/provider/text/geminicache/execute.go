package geminicache

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"yingce/backend/internal/generation"
)

func isGeminiCachedContentNotFound(err error, resourceName string) bool {
	var httpErr generation.HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != 404 {
		return false
	}
	resourceName = strings.ToLower(strings.TrimSpace(resourceName))
	body := strings.ToLower(httpErr.Body)
	if resourceName == "" || !strings.Contains(body, resourceName) {
		return false
	}
	var payload struct {
		Error struct {
			Status string `json:"status"`
			Code   int    `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(httpErr.Body), &payload) == nil && payload.Error.Code != 0 && payload.Error.Code != 404 {
		return false
	}
	return payload.Error.Status == "" || strings.EqualFold(payload.Error.Status, "NOT_FOUND")
}

func (s *Runtime) Invalidate(ctx context.Context, config Config, raw json.RawMessage, expected string, ops Operations) error {
	w, err := decodeRequest(raw)
	if err != nil {
		return err
	}
	id, eligible, err := cacheIdentityFor(ctx, config, w)
	if err != nil || !eligible {
		return err
	}
	if s == nil || ops.Delete == nil {
		return ErrUnavailable
	}
	lockCtx, cancel := context.WithTimeout(ctx, lockTimeout)
	defer cancel()
	release, ok := s.acquire(lockCtx, id.key)
	if !ok {
		return nil
	}
	defer release()
	cache, err := s.lookup(ctx, id)
	if err != nil || cache == nil {
		return err
	}
	if strings.TrimSpace(expected) != "" && cache.ResourceName != expected {
		return nil
	}
	s.deleteRemote(ctx, cache.ResourceName, ops)
	_, err = s.store.DeleteIfResourceMatches(ctx, id.user, id.key, cache.ResourceName)
	return err
}
func (s *Runtime) Execute(ctx context.Context, config Config, raw json.RawMessage, ops Operations) ([]byte, error) {
	if ops.Execute == nil {
		return nil, ErrUnavailable
	}
	original := append(json.RawMessage(nil), raw...)
	if !json.Valid(original) {
		return nil, errors.New("复制 Gemini Agent 请求体失败：无效 JSON")
	}
	prepared, used, err := s.Prepare(ctx, config, original, false, ops)
	if err != nil {
		warn(ops, "unavailable", err)
		prepared = original
		used = false
	}
	body, err := ops.Execute(ctx, prepared)
	name := cachedName(prepared)
	if err == nil || config.InterfaceType != OfficialInterface || !used || name == "" || !isGeminiCachedContentNotFound(err, name) {
		return body, err
	}
	if invalidErr := s.Invalidate(ctx, config, original, name, ops); invalidErr != nil {
		warn(ops, "invalidation", invalidErr)
	}
	rebuilt, _, prepareErr := s.Prepare(ctx, config, original, true, ops)
	if prepareErr != nil {
		warn(ops, "rebuild", prepareErr)
		rebuilt = original
	}
	// Exactly one recovery execution, even when it fails with another cache 404.
	return ops.Execute(ctx, rebuilt)
}
