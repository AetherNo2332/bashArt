// axis: channeladmin.calllog | root: T

package calllog

import (
	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/channeladmin/calllog/internal"
)

// Deps is intentionally empty. Redaction is a pure function.
type Deps struct{}

// T sanitizes call logs before persistence.
type T struct {
	inner *internal.T
}

// New builds the redactor.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// Sanitize validates and removes credentials, cookies and URL query strings.
func (t *T) Sanitize(log api.ApiCallLog) (api.ApiCallLog, error) {
	return t.inner.Sanitize(log)
}

// Summary redacts one free-form upstream error summary.
func (t *T) Summary(raw string) string { return t.inner.Summary(raw) }
