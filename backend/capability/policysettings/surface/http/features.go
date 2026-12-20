package http

import (
	"errors"
	"net/http"

	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/policy"
)

// featuresRoute is the public mount point of the availability projection.
const featuresRoute = "/features"

// FeaturesDeps is the public surface's dependency statement. Unlike the admin
// handler it has no Authorize: the projection exposes only public-safe
// availability booleans, never an actor or a secret-bearing setting.
type FeaturesDeps struct {
	Store  api.Store
	Policy *policy.Policy
}

// FeaturesHandler serves the public availability projection.
type FeaturesHandler struct {
	store  api.Store
	policy *policy.Policy
}

// NewFeaturesHandler validates the ports.
func NewFeaturesHandler(deps FeaturesDeps) (*FeaturesHandler, error) {
	if deps.Store == nil {
		return nil, errors.New("policysettings/http: FeaturesDeps.Store is required")
	}
	if deps.Policy == nil {
		return nil, errors.New("policysettings/http: FeaturesDeps.Policy is required")
	}
	return &FeaturesHandler{store: deps.Store, policy: deps.Policy}, nil
}

// ServeHTTP routes GET /features. Every other verb is rejected; the endpoint
// is read-only.
func (h *FeaturesHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeError(w, http.StatusMethodNotAllowed, "policysettings.method", "method not allowed")
		return
	}
	ctx := r.Context()

	setting, ok, err := h.store.Get(ctx, api.KeyFeatureAvailability)
	if err != nil {
		writeClassified(w, err)
		return
	}
	if !ok {
		// No configured row: project the seed defaults so the public surface
		// still sees a coherent switch set, marked as not configured.
		defaults, err := h.policy.DecodeFeatureAvailability(h.policy.DefaultFeatureAvailability())
		if err != nil {
			writeClassified(w, err)
			return
		}
		writeJSON(w, http.StatusOK, featuresBody(false, h.policy.Project(defaults)))
		return
	}
	features, err := h.policy.DecodeFeatureAvailability(setting.Value)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, featuresBody(true, h.policy.Project(features)))
}

// featuresBody is the public wire projection: configured flag plus the
// public-safe availability booleans.
func featuresBody(configured bool, features policy.PublicFeatures) map[string]any {
	return map[string]any{
		"configured": configured,
		"features":   features,
	}
}

// FeaturesRoute exposes the mount point for the composition root.
func FeaturesRoute() string { return featuresRoute }

// Compile-time guard: the handler satisfies http.Handler.
var _ http.Handler = (*FeaturesHandler)(nil)
