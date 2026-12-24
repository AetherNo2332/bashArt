package internal

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"bashart/backend/capability/audit/api"
	"bashart/backend/foundation/redact"
)

// maxTextRunes bounds the explanatory free text of one audit row (summary and
// reason). A rune is one user-visible character: truncation never splits one.
const maxTextRunes = 500

// Prepare normalises and validates one entry before it is persisted.
func Prepare(entry api.Entry, now time.Time, id string, scrub func(map[string]string) map[string]string) (api.Entry, error) {
	entry.ActorUserID = strings.TrimSpace(entry.ActorUserID)
	entry.Action = strings.TrimSpace(entry.Action)
	entry.TargetType = strings.TrimSpace(entry.TargetType)
	entry.TargetID = strings.TrimSpace(entry.TargetID)
	entry.Summary = strings.TrimSpace(entry.Summary)
	entry.Reason = strings.TrimSpace(entry.Reason)
	entry.RequestID = strings.TrimSpace(entry.RequestID)
	entry.TraceID = strings.TrimSpace(entry.TraceID)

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
	case len(entry.RequestID) > 128:
		return api.Entry{}, fmt.Errorf("%w: request_id is longer than 128 characters", api.ErrInvalidEntry)
	case len(entry.TraceID) > 128:
		return api.Entry{}, fmt.Errorf("%w: trace_id is longer than 128 characters", api.ErrInvalidEntry)
	}

	if id == "" {
		return api.Entry{}, fmt.Errorf("%w: id generator returned an empty id", api.ErrInvalidEntry)
	}
	// Free text is redacted first: a token pasted into a summary or reason must
	// not survive even when the entry is then cut to length.
	entry.Summary = truncateRunes(redact.Text(entry.Summary), maxTextRunes)
	entry.Reason = truncateRunes(redact.Text(entry.Reason), maxTextRunes)
	entry.ID = id
	// A governance action with no upstream correlation still has one stable
	// identity: its own freshly minted entry id. RequestID defaults to that id
	// and TraceID to the RequestID, so every row can be traced without a second
	// id generator in the caller.
	if entry.RequestID == "" {
		entry.RequestID = id
	}
	if entry.TraceID == "" {
		entry.TraceID = entry.RequestID
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = now.UTC()
	} else {
		entry.CreatedAt = entry.CreatedAt.UTC()
	}
	entry.Metadata = redactMetadata(entry.Metadata, scrub)
	return entry, nil
}

// truncateRunes cuts s to at most limit valid UTF-8 code points without ever
// splitting a multi-byte character.
func truncateRunes(s string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(s) <= limit {
		return s
	}
	n := 0
	for i := range s {
		if n == limit {
			return s[:i]
		}
		n++
	}
	return s
}

// NormalizeFilter applies the one pagination rule of the capability.
func NormalizeFilter(filter api.Filter) (api.Filter, error) {
	filter.ActorUserID = strings.TrimSpace(filter.ActorUserID)
	filter.Action = strings.TrimSpace(filter.Action)
	filter.TargetType = strings.TrimSpace(filter.TargetType)
	filter.TargetID = strings.TrimSpace(filter.TargetID)
	filter.Method = strings.TrimSpace(filter.Method)
	filter.Keyword = strings.TrimSpace(filter.Keyword)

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

// redactMetadata scrubs sensitive keys. A nil redactor falls back to
// foundation/redact.Scrub: an audit row must never contain a token, even when
// the caller forgets to inject one. There is exactly one sensitive-key rule in
// the repository; audit does not keep a second list.
func redactMetadata(in map[string]string, scrub func(map[string]string) map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	if scrub != nil {
		out := scrub(in)
		if out == nil {
			return nil
		}
		return out
	}
	return redact.Scrub(in)
}
