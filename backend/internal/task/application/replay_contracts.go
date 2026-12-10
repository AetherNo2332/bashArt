package application

import (
	"context"
	"errors"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider/text"
)

const (
	ReplayMaxEventBytes       = 64 << 10
	ReplayMaxTaskBytes        = 2 << 20
	ReplayMaxUserBytes        = 64 << 20
	ReplayMaxTaskEvents int64 = 4096
)

var (
	ErrReplayUnavailable = errors.New("text replay dependencies unavailable")
	ErrReplayNotFound    = errors.New("text replay task not found")
	ErrReplayQuota       = errors.New("text replay quota exceeded")
	ErrReplayClosed      = errors.New("text replay closed")
	ErrReplayCacheBusy   = errors.New("text replay cache busy")
)

type TextReplayResult struct {
	Deltas    []model.TaskTextDelta `json:"deltas"`
	TextDraft string                `json:"textDraft,omitempty"`
	FinalText string                `json:"finalText,omitempty"`
	Complete  bool                  `json:"complete"`
	Status    model.TaskStatus      `json:"status"`
	Stage     string                `json:"stage,omitempty"`
	Progress  int                   `json:"progress"`
	Error     string                `json:"error,omitempty"`
}
type ReplayLimits struct{ MaxTaskBytes, MaxUserBytes, MaxTaskEvents int64 }
type ReplayStats struct {
	EventCount int64      `json:"eventCount"`
	TaskCount  int64      `json:"taskCount"`
	ByteCount  int64      `json:"byteCount"`
	OldestAt   *time.Time `json:"oldestAt,omitempty"`
}
type ReplayStore interface {
	TaskForUser(context.Context, string, string) (*model.Task, error)
	AppendTextDelta(context.Context, string, string, string, time.Time, ReplayLimits) (*model.TaskTextDelta, error)
	CompleteReplay(context.Context, string, string, string, time.Time) (bool, error)
	CompactTextDeltas(context.Context, string, time.Time, bool) error
	CleanupTextDeltas(context.Context, time.Time) (int64, error)
	TextReplayStats(context.Context) (ReplayStats, error)
	text.ReplayStore
}
type ReplayCacheKey struct {
	UserID, TaskID string
	After          int64
}
type ReplayCache interface {
	Get(context.Context, ReplayCacheKey, func(context.Context) (*TextReplayResult, int, error)) (*TextReplayResult, error)
	ClearAndCount() int
}
type ReplayEffects struct {
	RequireAdmin func(*model.User) error
	Log          func(string, string, string, string, string) error
	RunLoop      func(func(context.Context)) bool
}
type ReplayDependencies struct {
	Store   ReplayStore
	Cache   ReplayCache
	Effects ReplayEffects
}
