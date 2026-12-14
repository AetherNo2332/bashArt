package internal

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/audit/api"
)

// Prepare normalises and validates one entry before it is persisted.
func Prepare(entry api.Entry, now time.Time, id string, redact func(map[string]string) map[string]string) (api.Entry, error) {
	entry.ActorUserID = strings.TrimSpace(entry.ActorUserID)
	entry.Action = strings.TrimSpace(entry.Action)
	entry.TargetType = strings.TrimSpace(entry.TargetType)
	entry.TargetID = strings.TrimSpace(entry.TargetID)
	entry.Summary = strings.TrimSpace(entry.Summary)

	switch {
	case entry.ActorUserID == "":
		return api.Entry{}, fmt.Errorf("%w: actor_user_id is required", api.ErrInvalidEntry)
	case entry.Action == "":
		return api.Entry{}, fmt.Errorf("%w: action is required", api.ErrInvalidEntry)
	case entry.TargetType == "":
		return api.Entry{}, fmt.Errorf("%w: target_type is required", api.ErrInvalidEntry)
	case len(entry.Action) > 128:
		return api.Entry{}, fmt.Errorf("%w: action is longer than 128 characters", api.ErrInvalidEntry)
	case len(entry.TargetType) > 64:
		return api.Entry{}, fmt.Errorf("%w: target_type is longer than 64 characters", api.ErrInvalidEntry)
	case len(entry.TargetID) > 128:
		return api.Entry{}, fmt.Errorf("%w: target_id is longer than 128 characters", api.ErrInvalidEntry)
	case len(entry.Summary) > 512:
		return api.Entry{}, fmt.Errorf("%w: summary is longer than 512 characters", api.ErrInvalidEntry)
	}

	if id == "" {
		return api.Entry{}, fmt.Errorf("%w: id generator returned an empty id", api.ErrInvalidEntry)
	}
	entry.ID = id
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = now.UTC()
	} else {
		entry.CreatedAt = entry.CreatedAt.UTC()
	}
	entry.Metadata = redactMetadata(entry.Metadata, redact)
	return entry, nil
}

// NormalizeFilter applies the one pagination rule of the capability.
func NormalizeFilter(filter api.Filter) (api.Filter, error) {
	filter.ActorUserID = strings.TrimSpace(filter.ActorUserID)
	filter.Action = strings.TrimSpace(filter.Action)
	filter.TargetType = strings.TrimSpace(filter.TargetType)
	filter.TargetID = strings.TrimSpace(filter.TargetID)

	switch {
	case filter.Limit < 0:
		return api.Filter{}, fmt.Errorf("%w: limit must be >= 0", api.ErrLimitOutOfRange)
	case filter.Limit == 0:
		filter.Limit = api.DefaultPageLimit
	case filter.Limit > api.MaxPageLimit:
		return api.Filter{}, fmt.Errorf("%w: limit must be <= %d", api.ErrLimitOutOfRange, api.MaxPageLimit)
	}
	if filter.Offset < 0 {
		return api.Filter{}, fmt.Errorf("%w: offset must be >= 0", api.ErrLimitOutOfRange)
	}
	return filter, nil
}

// StoreError wraps a persistence failure in the capability's own sentinel so
// callers never need to know the SQL driver's error strings.
func StoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrStoreUnavailable) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}

// redactMetadata scrubs sensitive keys. A nil redactor falls back to the
// built-in rule: an audit row must never contain a token, even when the caller
// forgets to inject one.
func redactMetadata(in map[string]string, redact func(map[string]string) map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	if redact != nil {
		out := redact(in)
		if out == nil {
			return nil
		}
		return out
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		if isSensitive(k) {
			out[k] = "[REDACTED]"
			continue
		}
		out[k] = v
	}
	return out
}

func isSensitive(key string) bool {
	k := strings.ToLower(key)
	switch k {
	case "token", "access_token", "refresh_token", "password", "secret",
		"authorization", "cookie", "api_key", "url", "dsn":
		return true
	}
	return strings.Contains(k, "token") || strings.Contains(k, "secret") || strings.Contains(k, "password")
}
