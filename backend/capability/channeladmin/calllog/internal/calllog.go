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
	if op := strings.TrimSpace(string(log.Operation)); op != "" && !isKnownOperationValue(op) {
		return api.ApiCallLog{}, fmt.Errorf("%w: unknown operation %q", api.ErrInvalidCallLog, op)
	}
	log.Status = strings.TrimSpace(log.Status)
	log.Operation = api.CallLogOperation(strings.TrimSpace(string(log.Operation)))
	log.ErrorSummary = t.Summary(log.ErrorSummary)
	return log, nil
}

// isKnownOperationValue reports whether op is one of the persisted call-log
// operations. The vocabulary constants in api/operations.go are the single
// source; this switch only references those constants, it does not carry a
// second value list.
func isKnownOperationValue(op string) bool {
	switch op {
	case string(api.OperationCreate), string(api.OperationPoll), string(api.OperationAgent), string(api.OperationText):
		return true
	}
	return false
}

// Summary removes secrets and URL query strings, then bounds the result.
func (t *T) Summary(raw string) string {
	raw = redact.Text(strings.TrimSpace(raw))
	if len(raw) > 4096 {
		raw = raw[:4096]
	}
	return raw
}
