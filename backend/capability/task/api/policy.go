// axis: task.api.policy | root: TaskPolicy

package api

import "context"

// KeyTaskPolicy is the single task-owned policy document key. It replaces the
// legacy policysettings keys task.max_concurrency and
// task.execution_timeout_seconds and carries the task runtime policy as one
// JSON document: worker concurrency, the per-account active task ceiling and
// the per-type execution timeouts.
const KeyTaskPolicy = "task.policy"

// Bounds and built-in defaults of the task policy document. They mirror the
// legacy runtime_policy task-group defaults so an unpinned deployment behaves
// as before: worker concurrency 8, active task limit 5, per-type timeouts
// image/text/audio 8 minutes, video 60 minutes (never below 5 minutes) and
// default 10 minutes.
const (
	DefaultWorkerConcurrency = 8
	MinWorkerConcurrency     = 1
	MaxWorkerConcurrency     = 999

	DefaultActiveTaskLimit = 5
	MinActiveTaskLimit     = 1
	MaxActiveTaskLimit     = 999

	DefaultImageTimeoutMinutes   = 8
	DefaultTextTimeoutMinutes    = 8
	DefaultAudioTimeoutMinutes   = 8
	DefaultVideoTimeoutMinutes   = 60
	DefaultDefaultTimeoutMinutes = 10
	MinTimeoutMinutes            = 1
	MaxTimeoutMinutes            = 9999
	MinVideoTimeoutMinutes       = 5
)

// TaskPolicy is the task runtime policy document stored under KeyTaskPolicy.
// Every leaf is an integer and zero means "absent": WorkerConcurrency bounds
// the worker claim-loop pool (1..999, default 8), ActiveTaskLimit bounds one
// account's queued plus running tasks (1..999, default 5), and the per-type
// timeouts are execution wall-clock bounds in minutes (1..9999; video 5..9999
// with a 5 minute safety floor, default 60); DefaultTimeoutMinutes is the
// fallback for task types without a dedicated bound (default 10). A zero leaf
// passes validation as absent and is filled from the built-in default when the
// document is read or saved; a negative or over-ceiling leaf is rejected before
// anything is persisted.
type TaskPolicy struct {
	WorkerConcurrency     int `json:"worker_concurrency"`
	ActiveTaskLimit       int `json:"active_task_limit"`
	ImageTimeoutMinutes   int `json:"image_timeout_minutes"`
	TextTimeoutMinutes    int `json:"text_timeout_minutes"`
	AudioTimeoutMinutes   int `json:"audio_timeout_minutes"`
	VideoTimeoutMinutes   int `json:"video_timeout_minutes"`
	DefaultTimeoutMinutes int `json:"default_timeout_minutes"`
}

// PolicyAdmin owns the administrator read/write path for the task runtime
// policy document. Reads return the normalized policy plus its revision;
// writes are CAS: a stale expected revision is a conflict, an out-of-range
// document is ErrInvalidPolicy.
type PolicyAdmin interface {
	// GetTaskPolicy reads the current policy document and its revision.
	GetTaskPolicy(ctx context.Context) (TaskPolicy, int64, error)
	// SaveTaskPolicy validates, normalizes and persists one policy document
	// under CAS, returning the new revision.
	SaveTaskPolicy(ctx context.Context, actorID string, policy TaskPolicy, expectedRevision int64) (int64, error)
	// ResetTaskPolicy restores the built-in default policy under CAS, returning
	// the new revision.
	ResetTaskPolicy(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}
