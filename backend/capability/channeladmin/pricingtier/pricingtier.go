// axis: channeladmin.pricingtier | root: T

package pricingtier

import (
	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/channeladmin/pricingtier/internal"
)

// Deps is intentionally empty: tier matching is a deterministic pure rule.
type Deps struct{}

// T implements canonical selector encoding and deterministic tier selection.
type T struct {
	inner *internal.T
}

// New validates the (empty) dependency statement.
func New(deps Deps) (*T, error) {
	inner, err := internal.New(internal.Deps{})
	if err != nil {
		return nil, err
	}
	return &T{inner: inner}, nil
}

// Normalize returns the canonical JSON selector key.
func (t *T) Normalize(selector api.PriceTierSelector) (string, error) {
	return t.inner.Normalize(selector)
}

// Validate rejects impossible prices and selector shapes.
func (t *T) Validate(tier api.PriceTier) error { return t.inner.Validate(tier) }

// Select finds the active tier with the highest price version for a selector.
func (t *T) Select(tiers []api.PriceTier, selector api.PriceTierSelector) (api.PriceTier, error) {
	return t.inner.Select(tiers, selector)
}
