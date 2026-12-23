package http

// Administrator assets runtime-policy HTTP contract: GET/PUT on
// /assets/admin/policy and POST on /assets/admin/policy/reset, mirroring the
// storagequota policy surface. The tests pin the wire shape, the CAS conflict
// and validation mapping, the 401/403 admin gate and the forwarded actor.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/assets/api"
	assetspolicy "bashart/backend/capability/assets/policy"
)

func policyIntPtr(v int) *int { return &v }

// TestAdminPolicy_RequiresAdmin proves authentication precedes authorization on
// every policy route: anonymous is 401, a signed-in non-administrator is 403,
// and neither reaches the capability.
func TestAdminPolicy_RequiresAdmin(t *testing.T) {
	routes := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/assets/admin/policy", ""},
		{http.MethodPut, "/assets/admin/policy", `{"policy":{},"expected_revision":0}`},
		{http.MethodPost, "/assets/admin/policy/reset", `{"expected_revision":0}`},
	}
	for _, route := range routes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			services := &fakeAdminServices{}
			handler := newAdminHandler(t, services)

			// No caller identity: 401 before the admin check.
			var req *http.Request
			if route.body == "" {
				req = httptest.NewRequest(route.method, route.path, nil)
			} else {
				req = httptest.NewRequest(route.method, route.path, strings.NewReader(route.body))
			}
			rec := httptest.NewRecorder()
			handler.ServeAdminHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("unauthenticated status = %d, want 401", rec.Code)
			}
			if code := errorCode(t, rec); code != "assets.unauthenticated" {
				t.Fatalf("unauthenticated code = %q, want assets.unauthenticated", code)
			}

			// A caller without the administrator role: 403.
			if route.body == "" {
				req = httptest.NewRequest(route.method, route.path, nil)
			} else {
				req = httptest.NewRequest(route.method, route.path, strings.NewReader(route.body))
			}
			req.Header.Set("X-User-ID", "u1")
			rec = httptest.NewRecorder()
			handler.ServeAdminHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("non-admin status = %d, want 403", rec.Code)
			}
			if code := errorCode(t, rec); code != "assets.forbidden" {
				t.Fatalf("non-admin code = %q, want assets.forbidden", code)
			}
			if services.lastSave.actor != "" || services.lastReset.actor != "" {
				t.Fatalf("rejected request reached the capability: save=%+v reset=%+v", services.lastSave, services.lastReset)
			}
		})
	}
}

// TestAdminPolicy_GetDefaultAndExisting covers both the absent-row default
// (revision 0, never 404) and a stored row projected with its revision.
func TestAdminPolicy_GetDefaultAndExisting(t *testing.T) {
	t.Run("missing row returns defaults at revision 0", func(t *testing.T) {
		services := &fakeAdminServices{policy: assetspolicy.DefaultPolicy(), policyRev: 0}
		handler := newAdminHandler(t, services)

		req := adminRequest(http.MethodGet, "/assets/admin/policy", nil)
		rec := httptest.NewRecorder()
		handler.ServeAdminHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Policy   map[string]any `json:"policy"`
			Revision int64          `json:"revision"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if body.Revision != 0 {
			t.Fatalf("revision = %d, want 0", body.Revision)
		}
		// The default document is complete: every leaf is present.
		want := map[string]float64{
			"transfer_timeout_seconds":        float64(api.DefaultTransferTimeoutSeconds),
			"access_url_ttl_seconds":          float64(api.DefaultAccessURLTTLSeconds),
			"provider_access_url_ttl_seconds": float64(api.DefaultProviderAccessURLTTLSeconds),
			"non_seekable_buffer_mb":          float64(api.DefaultNonSeekableBufferMB),
			"error_body_kb":                   float64(api.DefaultErrorBodyKB),
			"recycle_bin_retention_days":      float64(api.DefaultRecycleBinRetentionDays),
		}
		for key, value := range want {
			got, ok := body.Policy[key]
			if !ok {
				t.Fatalf("policy missing %q: %+v", key, body.Policy)
			}
			if got.(float64) != value {
				t.Fatalf("policy[%q] = %v, want %v", key, got, value)
			}
		}
	})

	t.Run("stored row projects values and revision", func(t *testing.T) {
		stored := api.AssetsPolicy{
			TransferTimeoutSeconds:      60,
			AccessURLTTLSeconds:         3600,
			ProviderAccessURLTTLSeconds: 7200,
			NonSeekableBufferMB:         32,
			ErrorBodyKB:                 4,
			RecycleBinRetentionDays:     policyIntPtr(0),
		}
		services := &fakeAdminServices{policy: stored, policyRev: 3}
		handler := newAdminHandler(t, services)

		req := adminRequest(http.MethodGet, "/assets/admin/policy", nil)
		rec := httptest.NewRecorder()
		handler.ServeAdminHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Policy   api.AssetsPolicy `json:"policy"`
			Revision int64            `json:"revision"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if body.Revision != 3 {
			t.Fatalf("revision = %d, want 3", body.Revision)
		}
		if body.Policy.TransferTimeoutSeconds != 60 || body.Policy.AccessURLTTLSeconds != 3600 ||
			body.Policy.ProviderAccessURLTTLSeconds != 7200 || body.Policy.NonSeekableBufferMB != 32 ||
			body.Policy.ErrorBodyKB != 4 {
			t.Fatalf("policy = %+v", body.Policy)
		}
		// An explicit zero retention is preserved, not replaced by the default.
		if body.Policy.RecycleBinRetentionDays == nil || *body.Policy.RecycleBinRetentionDays != 0 {
			t.Fatalf("recycle_bin_retention_days = %v, want explicit 0", body.Policy.RecycleBinRetentionDays)
		}
	})
}

// TestAdminPolicy_PutValidationConflictAndSuccess pins the PUT wire contract:
// invalid document is 400, stale CAS is 409, and a successful save forwards
// the admin actor plus expected_revision and projects the new revision.
func TestAdminPolicy_PutValidationConflictAndSuccess(t *testing.T) {
	t.Run("invalid policy is 400", func(t *testing.T) {
		services := &fakeAdminServices{
			saveErr: fmt.Errorf("%w: transfer_timeout_seconds must be in [10, 3600]", api.ErrInvalidPolicy),
		}
		handler := newAdminHandler(t, services)
		body := `{"policy":{"transfer_timeout_seconds":5,"access_url_ttl_seconds":14400,"provider_access_url_ttl_seconds":14400,"non_seekable_buffer_mb":64,"error_body_kb":1,"recycle_bin_retention_days":30},"expected_revision":3}`
		req := adminRequest(http.MethodPut, "/assets/admin/policy", []byte(body))
		rec := httptest.NewRecorder()
		handler.ServeAdminHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "assets.invalid_policy" {
			t.Fatalf("code = %q, want assets.invalid_policy", code)
		}
	})

	t.Run("stale CAS is 409", func(t *testing.T) {
		services := &fakeAdminServices{saveErr: api.ErrRevisionConflict}
		handler := newAdminHandler(t, services)
		body := `{"policy":{"transfer_timeout_seconds":60,"access_url_ttl_seconds":3600,"provider_access_url_ttl_seconds":7200,"non_seekable_buffer_mb":32,"error_body_kb":4,"recycle_bin_retention_days":7},"expected_revision":2}`
		req := adminRequest(http.MethodPut, "/assets/admin/policy", []byte(body))
		rec := httptest.NewRecorder()
		handler.ServeAdminHTTP(rec, req)
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409 (body %s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "assets.revision_conflict" {
			t.Fatalf("code = %q, want assets.revision_conflict", code)
		}
	})

	t.Run("success returns stored policy and new revision", func(t *testing.T) {
		saved := api.AssetsPolicy{
			TransferTimeoutSeconds:      60,
			AccessURLTTLSeconds:         3600,
			ProviderAccessURLTTLSeconds: 7200,
			NonSeekableBufferMB:         32,
			ErrorBodyKB:                 4,
			RecycleBinRetentionDays:     policyIntPtr(7),
		}
		services := &fakeAdminServices{policy: saved, saveRev: 4}
		handler := newAdminHandler(t, services)
		body := `{"policy":{"transfer_timeout_seconds":60,"access_url_ttl_seconds":3600,"provider_access_url_ttl_seconds":7200,"non_seekable_buffer_mb":32,"error_body_kb":4,"recycle_bin_retention_days":7},"expected_revision":3}`
		req := adminRequest(http.MethodPut, "/assets/admin/policy", []byte(body))
		rec := httptest.NewRecorder()
		handler.ServeAdminHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
		}
		if services.lastSave.actor != "admin" || services.lastSave.expected != 3 {
			t.Fatalf("last save = %+v", services.lastSave)
		}
		if services.lastSave.policy.TransferTimeoutSeconds != 60 || services.lastSave.policy.ErrorBodyKB != 4 ||
			services.lastSave.policy.RecycleBinRetentionDays == nil || *services.lastSave.policy.RecycleBinRetentionDays != 7 {
			t.Fatalf("forwarded policy = %+v", services.lastSave.policy)
		}
		var resp struct {
			Policy   api.AssetsPolicy `json:"policy"`
			Revision int64            `json:"revision"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if resp.Revision != 4 {
			t.Fatalf("revision = %d, want 4", resp.Revision)
		}
		if resp.Policy.TransferTimeoutSeconds != 60 || resp.Policy.RecycleBinRetentionDays == nil ||
			*resp.Policy.RecycleBinRetentionDays != 7 {
			t.Fatalf("response policy = %+v", resp.Policy)
		}
	})

	t.Run("malformed body is 400 before the capability", func(t *testing.T) {
		services := &fakeAdminServices{}
		handler := newAdminHandler(t, services)
		for _, raw := range []string{"{", `{"policy":{},"expected_revision":0} {}`, `{"policy":{},"expected_revision":0,"extra":1}`} {
			req := adminRequest(http.MethodPut, "/assets/admin/policy", []byte(raw))
			rec := httptest.NewRecorder()
			handler.ServeAdminHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("body %s: status = %d, want 400", raw, rec.Code)
			}
			if code := errorCode(t, rec); code != "assets.invalid_request" {
				t.Fatalf("body %s: code = %q, want assets.invalid_request", raw, code)
			}
		}
		if services.lastSave.actor != "" {
			t.Fatalf("malformed body reached SavePolicy: %+v", services.lastSave)
		}
	})
}

// TestAdminPolicy_Reset covers the reset endpoint: stale CAS 409, explicit
// expected_revision, omitted body defaulting to 0, actor forwarding and the
// default document projected back.
func TestAdminPolicy_Reset(t *testing.T) {
	t.Run("stale CAS is 409", func(t *testing.T) {
		services := &fakeAdminServices{resetErr: api.ErrRevisionConflict}
		handler := newAdminHandler(t, services)
		req := adminRequest(http.MethodPost, "/assets/admin/policy/reset", []byte(`{"expected_revision":2}`))
		rec := httptest.NewRecorder()
		handler.ServeAdminHTTP(rec, req)
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want 409 (body %s)", rec.Code, rec.Body.String())
		}
		if code := errorCode(t, rec); code != "assets.revision_conflict" {
			t.Fatalf("code = %q, want assets.revision_conflict", code)
		}
		if services.lastReset.actor != "admin" || services.lastReset.expected != 2 {
			t.Fatalf("last reset = %+v", services.lastReset)
		}
	})

	t.Run("explicit expected revision restores defaults", func(t *testing.T) {
		services := &fakeAdminServices{policy: assetspolicy.DefaultPolicy(), resetRev: 5}
		handler := newAdminHandler(t, services)
		req := adminRequest(http.MethodPost, "/assets/admin/policy/reset", []byte(`{"expected_revision":2}`))
		rec := httptest.NewRecorder()
		handler.ServeAdminHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
		}
		if services.lastReset.actor != "admin" || services.lastReset.expected != 2 {
			t.Fatalf("last reset = %+v", services.lastReset)
		}
		var resp struct {
			Policy   api.AssetsPolicy `json:"policy"`
			Revision int64            `json:"revision"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if resp.Revision != 5 {
			t.Fatalf("revision = %d, want 5", resp.Revision)
		}
		if resp.Policy.TransferTimeoutSeconds != api.DefaultTransferTimeoutSeconds ||
			resp.Policy.AccessURLTTLSeconds != api.DefaultAccessURLTTLSeconds ||
			resp.Policy.ProviderAccessURLTTLSeconds != api.DefaultProviderAccessURLTTLSeconds ||
			resp.Policy.NonSeekableBufferMB != api.DefaultNonSeekableBufferMB ||
			resp.Policy.ErrorBodyKB != api.DefaultErrorBodyKB ||
			resp.Policy.RecycleBinRetentionDays == nil ||
			*resp.Policy.RecycleBinRetentionDays != api.DefaultRecycleBinRetentionDays {
			t.Fatalf("default policy = %+v", resp.Policy)
		}
	})

	t.Run("omitted body defaults expected_revision to 0", func(t *testing.T) {
		services := &fakeAdminServices{policy: assetspolicy.DefaultPolicy(), resetRev: 1}
		handler := newAdminHandler(t, services)
		req := adminRequest(http.MethodPost, "/assets/admin/policy/reset", nil)
		rec := httptest.NewRecorder()
		handler.ServeAdminHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
		}
		if services.lastReset.actor != "admin" || services.lastReset.expected != 0 {
			t.Fatalf("last reset = %+v", services.lastReset)
		}
	})

	t.Run("malformed body is 400", func(t *testing.T) {
		services := &fakeAdminServices{}
		handler := newAdminHandler(t, services)
		req := adminRequest(http.MethodPost, "/assets/admin/policy/reset", []byte(`{"expected_revision":`))
		rec := httptest.NewRecorder()
		handler.ServeAdminHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
		if services.lastReset.actor != "" {
			t.Fatalf("malformed body reached ResetPolicy: %+v", services.lastReset)
		}
	})
}

// TestAdminPolicy_MethodNotAllowed pins the per-route method contract and the
// Allow header.
func TestAdminPolicy_MethodNotAllowed(t *testing.T) {
	handler := newAdminHandler(t, &fakeAdminServices{})
	cases := []struct {
		method string
		path   string
		allow  string
	}{
		{http.MethodPost, "/assets/admin/policy", "GET, PUT"},
		{http.MethodDelete, "/assets/admin/policy", "GET, PUT"},
		{http.MethodGet, "/assets/admin/policy/reset", "POST"},
		{http.MethodPut, "/assets/admin/policy/reset", "POST"},
	}
	for _, tc := range cases {
		req := adminRequest(tc.method, tc.path, nil)
		rec := httptest.NewRecorder()
		handler.ServeAdminHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s: status = %d, want 405", tc.method, tc.path, rec.Code)
		}
		if allow := rec.Header().Get("Allow"); allow != tc.allow {
			t.Fatalf("%s %s: Allow = %q, want %q", tc.method, tc.path, allow, tc.allow)
		}
		if code := errorCode(t, rec); code != "assets.method" {
			t.Fatalf("%s %s: code = %q, want assets.method", tc.method, tc.path, code)
		}
	}
}

// TestAdminPolicy_UnwiredFailsClosed proves a nil policy port answers 503
// instead of fabricating a document.
func TestAdminPolicy_UnwiredFailsClosed(t *testing.T) {
	services := &fakeAdminServices{}
	handler := newAdminHandler(t, services)
	handler.policy = nil

	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/assets/admin/policy"},
		{http.MethodPut, "/assets/admin/policy"},
		{http.MethodPost, "/assets/admin/policy/reset"},
	} {
		var body []byte
		if tc.method != http.MethodGet {
			body = []byte(`{"expected_revision":0}`)
		}
		req := adminRequest(tc.method, tc.path, body)
		rec := httptest.NewRecorder()
		handler.ServeAdminHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s %s: status = %d, want 503", tc.method, tc.path, rec.Code)
		}
		if code := errorCode(t, rec); code != "assets.unavailable" {
			t.Fatalf("%s %s: code = %q, want assets.unavailable", tc.method, tc.path, code)
		}
	}
}
