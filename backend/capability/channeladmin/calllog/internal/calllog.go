package internal

import (
	"fmt"
	"strings"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/foundation/redact"
)

// Deps is the empty dependency statement.
type Deps struct{}

// T is the stateless redactor.
type T struct{}

// New builds the redactor.
func New(deps Deps) (*T, error) { return &T{}, nil }

// Sanitize validates and scrubs one call log.
func (t *T) Sanitize(log api.ApiCallLog) (api.ApiCallLog, error) {
	if strings.TrimSpace(log.Status) == "" {
		return api.ApiCallLog{}, fmt.Errorf("%w: status is required", api.ErrInvalidCallLog)
	}
	if log.HTTPStatus < 0 || log.HTTPStatus > 599 || log.LatencyMS < 0 {
		return api.ApiCallLog{}, fmt.Errorf("%w: invalid HTTP status or latency", api.ErrInvalidCallLog)
	}
	log.Status = strings.TrimSpace(log.Status)
	log.ErrorSummary = t.Summary(log.ErrorSummary)
	return log, nil
}

// Summary removes secrets and URL query strings, then bounds the result.
func (t *T) Summary(raw string) string {
	raw = redact.Text(strings.TrimSpace(raw))
	if len(raw) > 4096 {
		raw = raw[:4096]
	}
	return raw
}
