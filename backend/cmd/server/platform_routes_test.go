package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"yingce/backend/internal/platform"
)

func assertPlatformPolicyRoutes(t *testing.T, runtime *platform.Service, call func(string, string, string, string, int) *httptest.ResponseRecorder) {
	t.Helper()
	policy, err := runtime.RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	features, err := runtime.FeatureAvailability()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/admin/settings/runtime-policy", "/api/admin/settings/features"} {
		call(http.MethodGet, path, "", "", http.StatusUnauthorized)
		call(http.MethodGet, path, "", "user", http.StatusForbidden)
		call(http.MethodGet, path, "", "admin", http.StatusOK)
	}
	updated := policy
	updated.Task.ActiveTaskLimit++
	body, err := json.Marshal(updated)
	if err != nil {
		t.Fatal(err)
	}
	call(http.MethodPut, "/api/admin/settings/runtime-policy", string(body), "user", http.StatusForbidden)
	call(http.MethodPut, "/api/admin/settings/runtime-policy", string(body), "admin", http.StatusOK)
	effective, err := runtime.RuntimePolicy()
	if err != nil || effective.Task.ActiveTaskLimit != updated.Task.ActiveTaskLimit {
		t.Fatalf("HTTP update must invalidate background policy cache: policy=%+v error=%v", effective.Task, err)
	}
	call(http.MethodDelete, "/api/admin/settings/runtime-policy", "", "admin", http.StatusOK)
	effective, err = runtime.RuntimePolicy()
	if err != nil || effective.Task.ActiveTaskLimit != platform.DefaultRuntimePolicy().Task.ActiveTaskLimit {
		t.Fatalf("HTTP reset must invalidate background policy cache: policy=%+v error=%v", effective.Task, err)
	}
	updatedFeatures := features.FeatureAvailability
	updatedFeatures.ShortDramaEnabled = !updatedFeatures.ShortDramaEnabled
	body, err = json.Marshal(updatedFeatures)
	if err != nil {
		t.Fatal(err)
	}
	call(http.MethodPatch, "/api/admin/settings/features", string(body), "user", http.StatusForbidden)
	call(http.MethodPatch, "/api/admin/settings/features", string(body), "admin", http.StatusOK)
	effectiveFeatures, err := runtime.FeatureAvailability()
	if err != nil || effectiveFeatures.ShortDramaEnabled != updatedFeatures.ShortDramaEnabled {
		t.Fatalf("HTTP feature update must invalidate background cache: features=%+v error=%v", effectiveFeatures, err)
	}
	body, err = json.Marshal(features.FeatureAvailability)
	if err != nil {
		t.Fatal(err)
	}
	call(http.MethodPatch, "/api/admin/settings/features", string(body), "admin", http.StatusOK)
}
