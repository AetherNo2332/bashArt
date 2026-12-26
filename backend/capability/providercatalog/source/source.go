// axis: catalog-source | root: T
// Package source is the static catalog parser and pricing invariant of
// capability/providercatalog. It never performs IO: assembly injects the
// outbound catalog fetcher through api/deps.go.
package source

import (
	"errors"
	"strings"
	"time"

	"bashart/backend/capability/providercatalog/api"
	"bashart/backend/capability/providercatalog/source/internal"
	"bashart/backend/foundation/outbound"
)

// Deps is the parser's local dependency statement.
type Deps struct {
	// LogoBase is an optional https base used to resolve relative logo paths.
	LogoBase string
}

// T is the immutable catalog parser. It is safe for concurrent use.
type T struct {
	logoBase string
}

// New validates the optional logo base and returns a parser.
func New(deps Deps) (*T, error) {
	base := strings.TrimSpace(deps.LogoBase)
	if base != "" {
		u, err := outbound.CheckURL(base, outbound.Policy{})
		if err != nil || u.Scheme != "https" || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Hostname() == "" {
			return nil, errors.New("providercatalog/source: LogoBase must be an https URL without credentials, query or fragment")
		}
		base = strings.TrimRight(u.String(), "/")
	}
	return &T{logoBase: base}, nil
}

// Parse decodes, validates and price-converts a static JSON catalog.
func (t *T) Parse(body []byte) (*api.CatalogSnapshot, []string, error) {
	return internal.Parse(body, t.logoBase)
}

// Active filters providers inside their promotion window at now.
func (t *T) Active(snapshot *api.CatalogSnapshot, now time.Time) []api.Provider {
	if snapshot == nil {
		return []api.Provider{}
	}
	return internal.Active(snapshot.Providers, now)
}

// FindActive resolves one provider by id inside its promotion window.
func (t *T) FindActive(snapshot *api.CatalogSnapshot, id string, now time.Time) (api.Provider, bool) {
	return internal.FindActive(snapshot, id, now)
}

// MarkupBasisPoints validates a markup percentage and converts it to basis points.
func (t *T) MarkupBasisPoints(percent float64) (int64, error) {
	return internal.MarkupBasisPoints(percent)
}

// ApplyMarkup computes the sale prices for a cost tuple using basis points and
// fails closed when a marked-up leg overflows int64.
func (t *T) ApplyMarkup(cost api.CostMicrocredits, basisPoints int64) (api.CostMicrocredits, error) {
	return internal.ApplyMarkup(cost, basisPoints)
}

// CostOf extracts the cost microcredit tuple of one wire price tier.
func (t *T) CostOf(tier api.PriceTier) api.CostMicrocredits {
	return api.CostMicrocredits{
		Unit:       tier.CostUnitMicrocredits,
		Input:      tier.CostInputMicrocredits,
		Output:     tier.CostOutputMicrocredits,
		Cached:     tier.CostCachedMicrocredits,
		CacheWrite: tier.CostCacheWriteMicrocredits,
	}
}
