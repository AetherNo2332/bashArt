package sessionevent

import (
	"encoding/json"
	"errors"
	"reflect"
	"yingce/backend/internal/model"
)

var ErrUnavailable = errors.New("Agent event journal store is not configured")

type Store interface {
	CloudAgentEventRecords(userID, runID string, since, limit int) ([]model.CloudAgentEventRecord, error)
	CloudAgentEventRecordsBefore(userID, runID string, before, limit int) ([]model.CloudAgentEventRecord, error)
	CloudAgentEventRecordCount(userID, runID string) (int64, error)
}
type Service struct {
	Store Store
	Log   func(string, ...any)
}

func (s *Service) available() bool {
	if s == nil || s.Store == nil {
		return false
	}
	v := reflect.ValueOf(s.Store)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return !v.IsNil()
	default:
		return true
	}
}
func (s *Service) log(format string, args ...any) {
	if s.Log != nil {
		s.Log(format, args...)
	}
}
func (s *Service) Page(userID, runID string, pending []Event[json.RawMessage], base, since, limit, defaultLimit int, fromStart bool) ([]Event[json.RawMessage], error) {
	return Page(s, userID, runID, pending, base, since, limit, defaultLimit, fromStart, FromRecord, func(event Event[json.RawMessage]) int { return event.Seq })
}

// Page preserves pending objects; only durable records pass through decode.
func Page[T any](s *Service, userID, runID string, pending []T, base, since, limit, defaultLimit int, fromStart bool, decode func(model.CloudAgentEventRecord) T, sequence func(T) int) ([]T, error) {
	if !s.available() || decode == nil || sequence == nil {
		return nil, ErrUnavailable
	}
	if since > 0 || fromStart {
		return delta(s, userID, runID, pending, since, limit, decode, sequence), nil
	}
	if limit <= 0 {
		limit = defaultLimit
	}
	if len(pending) >= limit {
		return append([]T(nil), pending[len(pending)-limit:]...), nil
	}
	if base == 0 {
		return append([]T(nil), pending...), nil
	}
	rows, err := s.Store.CloudAgentEventRecordsBefore(userID, runID, base+1, limit-len(pending))
	if err != nil {
		s.log("agent event page %s: %v", runID, err)
		return append([]T(nil), pending...), nil
	}
	events := make([]T, 0, len(rows)+len(pending))
	for _, row := range rows {
		events = append(events, decode(row))
	}
	return append(events, pending...), nil
}
func delta[T any](s *Service, userID, runID string, pending []T, since, limit int, decode func(model.CloudAgentEventRecord) T, sequence func(T) int) []T {
	pageLimit := DeltaLimit
	if limit > 0 && limit < pageLimit {
		pageLimit = limit
	}
	rows, err := s.Store.CloudAgentEventRecords(userID, runID, since, pageLimit)
	if err != nil {
		s.log("agent event delta %s: %v", runID, err)
		rows = nil
	}
	events := make([]T, 0, pageLimit)
	for _, row := range rows {
		events = append(events, decode(row))
	}
	if len(events) == pageLimit {
		return events
	}
	last := since
	if len(rows) > 0 {
		last = rows[len(rows)-1].Sequence
	}
	for _, event := range pending {
		if sequence(event) > last {
			events = append(events, event)
			if len(events) == pageLimit {
				break
			}
		}
	}
	if len(events) > 0 {
		return events
	}
	filtered := make([]T, 0, len(pending))
	for _, event := range pending {
		if sequence(event) > since {
			filtered = append(filtered, event)
			if len(filtered) == pageLimit {
				break
			}
		}
	}
	return filtered
}
func (s *Service) Count(userID, runID string, base, pending, rowCount int) (int, error) {
	if !s.available() {
		return 0, ErrUnavailable
	}
	stored, err := s.Store.CloudAgentEventRecordCount(userID, runID)
	if err != nil {
		s.log("agent event count %s: %v", runID, err)
		stored = 0
	}
	return max(int(stored), base+pending, rowCount), nil
}
