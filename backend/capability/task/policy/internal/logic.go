// Package internal holds the task runtime-policy's pure defaults, validation,
// normalization and evaluation rules. It has no IO, no state and no sibling
// capability import: every result is a function of the policy document and the
// task type passed in.
package internal

import (
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/task/api"
)

// DefaultPolicy returns the built-in fail-safe policy used when no policy row
// is configured, the load fails, or a leaf is absent or out of range. The
// values mirror the legacy runtime_policy task-group defaults: worker
// concurrency 8, active task limit 5, image/text/audio 8 minutes, video 60
// minutes and default 10 minutes.
func DefaultPolicy() api.TaskPolicy {
	return api.TaskPolicy{
		WorkerConcurrency:     api.DefaultWorkerConcurrency,
		ActiveTaskLimit:       api.DefaultActiveTaskLimit,
		ImageTimeoutMinutes:   api.DefaultImageTimeoutMinutes,
		TextTimeoutMinutes:    api.DefaultTextTimeoutMinutes,
		AudioTimeoutMinutes:   api.DefaultAudioTimeoutMinutes,
		VideoTimeoutMinutes:   api.DefaultVideoTimeoutMinutes,
		DefaultTimeoutMinutes: api.DefaultDefaultTimeoutMinutes,
	}
}

// Normalize fills absent (zero), negative or over-ceiling leaves from the
// built-in defaults, and lifts a sub-floor video timeout to the 5 minute safety
// floor. Read-side normalization is deliberately forgiving and never rejects a
// document; persistence validation runs in Validate.
func Normalize(policy api.TaskPolicy) api.TaskPolicy {
	out := policy
	out.WorkerConcurrency = normalizedInt(out.WorkerConcurrency, api.MinWorkerConcurrency, api.MaxWorkerConcurrency, api.DefaultWorkerConcurrency)
	out.ActiveTaskLimit = normalizedInt(out.ActiveTaskLimit, api.MinActiveTaskLimit, api.MaxActiveTaskLimit, api.DefaultActiveTaskLimit)
	out.ImageTimeoutMinutes = normalizedInt(out.ImageTimeoutMinutes, api.MinTimeoutMinutes, api.MaxTimeoutMinutes, api.DefaultImageTimeoutMinutes)
	out.TextTimeoutMinutes = normalizedInt(out.TextTimeoutMinutes, api.MinTimeoutMinutes, api.MaxTimeoutMinutes, api.DefaultTextTimeoutMinutes)
	out.AudioTimeoutMinutes = normalizedInt(out.AudioTimeoutMinutes, api.MinTimeoutMinutes, api.MaxTimeoutMinutes, api.DefaultAudioTimeoutMinutes)
	out.VideoTimeoutMinutes = normalizedVideoTimeout(out.VideoTimeoutMinutes)
	out.DefaultTimeoutMinutes = normalizedInt(out.DefaultTimeoutMinutes, api.MinTimeoutMinutes, api.MaxTimeoutMinutes, api.DefaultDefaultTimeoutMinutes)
	return out
}

func normalizedInt(value, min, max, fallback int) int {
	if value <= 0 || value < min || value > max {
		return fallback
	}
	return value
}

// normalizedVideoTimeout keeps a configured video bound but never lets it fall
// below the 5 minute safety floor; an absent or over-ceiling value falls back
// to the built-in default.
func normalizedVideoTimeout(value int) int {
	if value <= 0 || value > api.MaxTimeoutMinutes {
		return api.DefaultVideoTimeoutMinutes
	}
	if value < api.MinVideoTimeoutMinutes {
		return api.MinVideoTimeoutMinutes
	}
	return value
}

// Validate checks every leaf range before a policy is persisted. A zero leaf
// is treated as absent and filled from the built-in default on save; a
// negative, over-ceiling or below-floor leaf is rejected. Every failure wraps
// api.ErrInvalidPolicy so the transport maps it to 400.
func Validate(policy api.TaskPolicy) error {
	if err := validateLeaf("worker_concurrency", policy.WorkerConcurrency, api.MinWorkerConcurrency, api.MaxWorkerConcurrency); err != nil {
		return err
	}
	if err := validateLeaf("active_task_limit", policy.ActiveTaskLimit, api.MinActiveTaskLimit, api.MaxActiveTaskLimit); err != nil {
		return err
	}
	if err := validateLeaf("image_timeout_minutes", policy.ImageTimeoutMinutes, api.MinTimeoutMinutes, api.MaxTimeoutMinutes); err != nil {
		return err
	}
	if err := validateLeaf("text_timeout_minutes", policy.TextTimeoutMinutes, api.MinTimeoutMinutes, api.MaxTimeoutMinutes); err != nil {
		return err
	}
	if err := validateLeaf("audio_timeout_minutes", policy.AudioTimeoutMinutes, api.MinTimeoutMinutes, api.MaxTimeoutMinutes); err != nil {
		return err
	}
	// Video carries a 5 minute safety floor: 1..4 minutes is rejected rather
	// than persisted as a bound the worker would silently lift.
	if err := validateLeaf("video_timeout_minutes", policy.VideoTimeoutMinutes, api.MinVideoTimeoutMinutes, api.MaxTimeoutMinutes); err != nil {
		return err
	}
	return validateLeaf("default_timeout_minutes", policy.DefaultTimeoutMinutes, api.MinTimeoutMinutes, api.MaxTimeoutMinutes)
}

func validateLeaf(field string, value, min, max int) error {
	if value == 0 {
		return nil
	}
	if value < min || value > max {
		return fmt.Errorf("%w: %s must be 0 (absent) or in [%d, %d]", api.ErrInvalidPolicy, field, min, max)
	}
	return nil
}

// WorkerConcurrency resolves the effective worker claim-loop concurrency. An
// absent or out-of-range value falls back to the built-in default.
func WorkerConcurrency(policy api.TaskPolicy) int {
	return normalizedInt(policy.WorkerConcurrency, api.MinWorkerConcurrency, api.MaxWorkerConcurrency, api.DefaultWorkerConcurrency)
}

// ActiveTaskLimit resolves the per-account queued plus running task ceiling.
// An absent or out-of-range value falls back to the built-in default.
func ActiveTaskLimit(policy api.TaskPolicy) int {
	return normalizedInt(policy.ActiveTaskLimit, api.MinActiveTaskLimit, api.MaxActiveTaskLimit, api.DefaultActiveTaskLimit)
}

// ExecutionTimeout selects one task's execution wall clock by task type. The
// classification matches the legacy worker policy: video (canvas_video... or
// video_...) with a 5 minute safety floor, then image, audio, text, and the
// default bound for every other task type. Absent or out-of-range leaves fall
// back to the built-in defaults.
func ExecutionTimeout(policy api.TaskPolicy, taskType string) time.Duration {
	switch {
	case hasTaskPrefix(taskType, "video"):
		minutes := policy.VideoTimeoutMinutes
		if minutes <= 0 || minutes > api.MaxTimeoutMinutes {
			minutes = api.DefaultVideoTimeoutMinutes
		}
		if minutes < api.MinVideoTimeoutMinutes {
			minutes = api.MinVideoTimeoutMinutes
		}
		return time.Duration(minutes) * time.Minute
	case hasTaskPrefix(taskType, "image"):
		return timeoutOf(policy.ImageTimeoutMinutes, api.DefaultImageTimeoutMinutes)
	case hasTaskPrefix(taskType, "audio"):
		return timeoutOf(policy.AudioTimeoutMinutes, api.DefaultAudioTimeoutMinutes)
	case hasTaskPrefix(taskType, "text"):
		return timeoutOf(policy.TextTimeoutMinutes, api.DefaultTextTimeoutMinutes)
	default:
		return timeoutOf(policy.DefaultTimeoutMinutes, api.DefaultDefaultTimeoutMinutes)
	}
}

func timeoutOf(value, fallback int) time.Duration {
	minutes := normalizedInt(value, api.MinTimeoutMinutes, api.MaxTimeoutMinutes, fallback)
	return time.Duration(minutes) * time.Minute
}

// hasTaskPrefix matches the legacy task-type prefixes: the current canvas_*
// names and the generic <kind>_ names.
func hasTaskPrefix(taskType, kind string) bool {
	normalized := strings.ToLower(strings.TrimSpace(taskType))
	return strings.HasPrefix(normalized, "canvas_"+kind) || strings.HasPrefix(normalized, kind+"_")
}
