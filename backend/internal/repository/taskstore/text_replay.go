package taskstore

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/provider/text"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
)

// TextReplayStore implements taskapp.ReplayStore on top of one repository
// handle and maps persistence sentinels to task application errors.
type TextReplayStore struct{ repo *repository.Repository }

var _ taskapp.ReplayStore = TextReplayStore{}

// NewTextReplayStore returns a store over repo, which must be non-nil.
func NewTextReplayStore(repo *repository.Repository) TextReplayStore {
	return TextReplayStore{repo: repo}
}

func replayStoreError(err error) error {
	if err == nil {
		return nil
	}
	for _, pair := range [][2]error{
		{gorm.ErrRecordNotFound, taskapp.ErrReplayNotFound},
		{repository.ErrTextReplayQuotaExceeded, taskapp.ErrReplayQuota},
		{repository.ErrTextReplayClosed, taskapp.ErrReplayClosed},
		{platform.ErrReadCacheBusy, taskapp.ErrReplayCacheBusy},
	} {
		if errors.Is(err, pair[0]) {
			return WrapError(err, pair[1])
		}
	}
	return err
}

func (s TextReplayStore) TaskForUser(ctx context.Context, user, id string) (*model.Task, error) {
	row, err := s.repo.WithContext(ctx).TaskForUser(user, id)
	return row, replayStoreError(err)
}
func (s TextReplayStore) AppendTextDelta(ctx context.Context, user, id, content string, expires time.Time, limits taskapp.ReplayLimits) (*model.TaskTextDelta, error) {
	row, err := s.repo.WithContext(ctx).AppendTaskTextDelta(user, id, content, expires, repository.TextReplayLimits{MaxTaskBytes: limits.MaxTaskBytes, MaxUserBytes: limits.MaxUserBytes, MaxTaskEvents: limits.MaxTaskEvents})
	return row, replayStoreError(err)
}
func (s TextReplayStore) CompleteReplay(ctx context.Context, user, id, result string, now time.Time) (bool, error) {
	ok, err := s.repo.WithContext(ctx).CompleteTextReplayTask(user, id, result, now)
	return ok, replayStoreError(err)
}
func (s TextReplayStore) CompactTextDeltas(ctx context.Context, id string, expires time.Time, keep bool) error {
	return replayStoreError(s.repo.WithContext(ctx).CompactTaskTextDeltas(id, expires, keep))
}
func (s TextReplayStore) CleanupTextDeltas(ctx context.Context, now time.Time) (int64, error) {
	count, err := s.repo.WithContext(ctx).CleanupTaskTextDeltas(now)
	return count, replayStoreError(err)
}
func (s TextReplayStore) TextReplayStats(ctx context.Context) (taskapp.ReplayStats, error) {
	stats, err := s.repo.WithContext(ctx).TextReplayStats()
	return taskapp.ReplayStats(stats), replayStoreError(err)
}
func (s TextReplayStore) ReplaySnapshot(ctx context.Context, user, id string) (text.ReplaySnapshot, error) {
	row, err := s.TaskForUser(ctx, user, id)
	if err != nil {
		return text.ReplaySnapshot{}, err
	}
	return text.ReplaySnapshot{Status: string(row.Status), Stage: row.Stage, Progress: row.Progress, Error: row.Error, TextDraft: row.TextDraft, ResultJSON: row.ResultJSON}, nil
}
func (s TextReplayStore) ReplayDeltas(ctx context.Context, user, id string, after int64, limit int) ([]text.ReplayDelta, error) {
	rows, err := s.repo.WithContext(ctx).TaskTextDeltas(user, id, after, limit)
	if err != nil || rows == nil {
		return nil, replayStoreError(err)
	}
	out := make([]text.ReplayDelta, 0, len(rows))
	for _, d := range rows {
		out = append(out, text.ReplayDelta{ID: d.ID, UserID: d.UserID, TaskID: d.TaskID, Sequence: d.Sequence, Content: d.Content, ByteCount: d.ByteCount, CreatedAt: d.CreatedAt, ExpiresAt: d.ExpiresAt})
	}
	return out, nil
}

// TextReplayCache adapts platform.BoundedReadCache to taskapp.ReplayCache.
// Copies of the value share the wrapped cache pointer.
type TextReplayCache struct {
	cache *platform.BoundedReadCache[taskapp.ReplayCacheKey, *taskapp.TextReplayResult]
}

// NewTextReplayCache returns the single bounded read cache owned by one replay
// service: 256 entries, 8 MiB, 8 in-flight loads and a 750ms TTL.
func NewTextReplayCache() TextReplayCache {
	return TextReplayCache{cache: platform.NewBoundedReadCache[taskapp.ReplayCacheKey, *taskapp.TextReplayResult](256, 8<<20, 8, 750*time.Millisecond)}
}

func (c TextReplayCache) Get(ctx context.Context, key taskapp.ReplayCacheKey, load func(context.Context) (*taskapp.TextReplayResult, int, error)) (*taskapp.TextReplayResult, error) {
	value, err := c.cache.Get(ctx, key, load)
	return value, replayStoreError(err)
}
func (c TextReplayCache) ClearAndCount() int { return c.cache.ClearAndCount() }
