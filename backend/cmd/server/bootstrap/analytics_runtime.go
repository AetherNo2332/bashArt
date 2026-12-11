package bootstrap

import (
	"bytes"
	"encoding/json"

	"yingce/backend/internal/analytics"
	analyticsadapters "yingce/backend/internal/analytics/adapters"
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/analyticsstore"
)

// analyticsMedia resolves the resource service at call time because analytics
// is composed before the resource runtime.
type analyticsMedia = analyticsadapters.Media

// analyticsStoreLogFilter keeps the composition-level filter contract visible
// while the conversion itself lives with the store.
func analyticsStoreLogFilter(filter analytics.LogFilter) repository.APICallLogFilter {
	return analyticsstore.LogFilter(filter)
}

func analyticsSemantics() analytics.ApplicationSemantics {
	return analytics.ApplicationSemantics{
		CreditCost: billing.BillingCreditCost,
		FailureDetails: func(raw json.RawMessage) (string, string) {
			var payload map[string]any
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.UseNumber()
			if err := decoder.Decode(&payload); err != nil {
				return "", ""
			}
			return generation.FailureDetails(payload)
		},
		UserFacingError: func(status int, body string) string {
			return generation.UserFacingErrorMessage(generation.HTTPError{StatusCode: status, Body: body})
		},
	}
}

func newAnalyticsRuntime(repo *repository.Repository, svc *Host) (*analytics.Application, error) {
	if repo == nil || svc == nil {
		return nil, analytics.ErrUnavailable
	}
	store := analyticsstore.New(repo)
	media := analyticsadapters.NewMedia(func() *resource.Service { return svc.ResourceService })
	return analytics.NewApplication(analytics.ApplicationDeps{Overview: store, Logs: store, Pricing: store, Activity: store, Media: media, RequireAdmin: channeladmin.RequireAdmin, Semantics: analyticsSemantics()})
}
