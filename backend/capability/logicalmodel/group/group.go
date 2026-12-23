// axis: logicalmodel.group | root: T

package group

import (
	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/capability/logicalmodel/group/internal"
)

// Deps is empty: group arithmetic is deterministic and pure.
type Deps struct{}

// T validates groups and computes multiplier/currency rules.
type T struct {
	inner *internal.T
}

// New builds the pure calculator.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// Validate checks the ratio bound, currency rates and override list.
func (t *T) Validate(group api.UserGroup) ([]api.GroupOverride, error) {
	return t.inner.Validate(group)
}

// Multiplier returns the effective combined basis-point multiplier.
func (t *T) Multiplier(group api.UserGroup, modelKeys ...string) (int64, error) {
	return t.inner.Multiplier(group, modelKeys...)
}

// ConvertPrice converts a microcredit price by group multiplier and currency.
func (t *T) ConvertPrice(group api.UserGroup, priceMicrocredits int64, currency string, modelKeys ...string) (int64, error) {
	return t.inner.ConvertPrice(group, priceMicrocredits, currency, modelKeys...)
}
