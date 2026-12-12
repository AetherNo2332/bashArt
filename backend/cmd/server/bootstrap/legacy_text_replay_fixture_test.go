package bootstrap

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"testing"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/provider/text"
	"yingce/backend/internal/repository"
	replay "yingce/backend/internal/task/application"
)

type step16TestReplayStore struct{ repo *repository.Repository }

var _ replay.ReplayStore = step16TestReplayStore{}

type step16TestReplayError struct{ cause, semantic error }

func (e step16TestReplayError) Error() string        { return e.cause.Error() }
func (e step16TestReplayError) Unwrap() error        { return e.cause }
func (e step16TestReplayError) Is(target error) bool { return target == e.semantic }
func step16TestReplayStoreError(err error) error {
	if err == nil {
		return nil
	}
	pairs := []struct{ from, to error }{{gorm.ErrRecordNotFound, replay.ErrReplayNotFound}, {repository.ErrTextReplayQuotaExceeded, replay.ErrReplayQuota}, {repository.ErrTextReplayClosed, replay.ErrReplayClosed}, {platform.ErrReadCacheBusy, replay.ErrReplayCacheBusy}}
	for _, pair := range pairs {
		if errors.Is(err, pair.from) {
			return step16TestReplayError{err, pair.to}
		}
	}
	return err
}
func (s step16TestReplayStore) TaskForUser(ctx context.Context, user, id string) (*model.Task, error) {
	row, err := s.repo.WithContext(ctx).TaskForUser(user, id)
	return row, step16TestReplayStoreError(err)
}
func (s step16TestReplayStore) AppendTextDelta(ctx context.Context, user, id, content string, expires time.Time, limits replay.ReplayLimits) (*model.TaskTextDelta, error) {
	row, err := s.repo.WithContext(ctx).AppendTaskTextDelta(user, id, content, expires, repository.TextReplayLimits{MaxTaskBytes: limits.MaxTaskBytes, MaxUserBytes: limits.MaxUserBytes, MaxTaskEvents: limits.MaxTaskEvents})
	return row, step16TestReplayStoreError(err)
}
func (s step16TestReplayStore) CompleteReplay(ctx context.Context, user, id, result string, now time.Time) (bool, error) {
	ok, err := s.repo.WithContext(ctx).CompleteTextReplayTask(user, id, result, now)
	return ok, step16TestReplayStoreError(err)
}
func (s step16TestReplayStore) CompactTextDeltas(ctx context.Context, id string, expires time.Time, keep bool) error {
	return step16TestReplayStoreError(s.repo.WithContext(ctx).CompactTaskTextDeltas(id, expires, keep))
}
func (s step16TestReplayStore) CleanupTextDeltas(ctx context.Context, now time.Time) (int64, error) {
	count, err := s.repo.WithContext(ctx).CleanupTaskTextDeltas(now)
	return count, step16TestReplayStoreError(err)
}
func (s step16TestReplayStore) TextReplayStats(ctx context.Context) (replay.ReplayStats, error) {
	stats, err := s.repo.WithContext(ctx).TextReplayStats()
	return replay.ReplayStats(stats), step16TestReplayStoreError(err)
}
func (s step16TestReplayStore) ReplaySnapshot(ctx context.Context, user, id string) (text.ReplaySnapshot, error) {
	row, err := s.TaskForUser(ctx, user, id)
	if err != nil {
		return text.ReplaySnapshot{}, err
	}
	return text.ReplaySnapshot{Status: string(row.Status), Stage: row.Stage, Progress: row.Progress, Error: row.Error, TextDraft: row.TextDraft, ResultJSON: row.ResultJSON}, nil
}
func (s step16TestReplayStore) ReplayDeltas(ctx context.Context, user, id string, after int64, limit int) ([]text.ReplayDelta, error) {
	rows, err := s.repo.WithContext(ctx).TaskTextDeltas(user, id, after, limit)
	if err != nil || rows == nil {
		return nil, step16TestReplayStoreError(err)
	}
	out := make([]text.ReplayDelta, 0, len(rows))
	for _, d := range rows {
		out = append(out, text.ReplayDelta{ID: d.ID, UserID: d.UserID, TaskID: d.TaskID, Sequence: d.Sequence, Content: d.Content, ByteCount: d.ByteCount, CreatedAt: d.CreatedAt, ExpiresAt: d.ExpiresAt})
	}
	return out, nil
}

type step16TestReplayCache struct {
	cache *platform.BoundedReadCache[replay.ReplayCacheKey, *replay.TextReplayResult]
}

func (c step16TestReplayCache) Get(ctx context.Context, key replay.ReplayCacheKey, load func(context.Context) (*replay.TextReplayResult, int, error)) (*replay.TextReplayResult, error) {
	value, err := c.cache.Get(ctx, key, load)
	return value, step16TestReplayStoreError(err)
}
func (c step16TestReplayCache) ClearAndCount() int { return c.cache.ClearAndCount() }
func newStep16TestTextReplay(repo *repository.Repository, effects replay.ReplayEffects) (*replay.ReplayService, error) {
	if repo == nil {
		return nil, replay.ErrReplayUnavailable
	}
	cache := platform.NewBoundedReadCache[replay.ReplayCacheKey, *replay.TextReplayResult](256, 8<<20, 8, 750*time.Millisecond)
	return replay.NewReplayService(replay.ReplayDependencies{Store: step16TestReplayStore{repo}, Cache: step16TestReplayCache{cache}, Effects: effects})
}

func attachTextReplayTestRuntime(t *testing.T, svc *Host) {
	t.Helper()
	domain, err := newStep16TestTextReplay(svc.repo, replay.ReplayEffects{RequireAdmin: svc.RequireAdmin, Log: svc.ProjectLog, RunLoop: svc.Process.GoLoop})
	if err != nil {
		t.Fatal(err)
	}
	svc.TextReplayApplication = domain
}
