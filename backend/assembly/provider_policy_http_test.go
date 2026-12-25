package assembly_test

// The provider outbound policy document is reachable through exactly one
// administrator surface: GET /provider/admin/policy, PUT under CAS and a reset
// route. These run over the real composition root, so a missing mount or a
// missing port would fail here instead of shipping a dead endpoint.

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestPlatform_ProviderPolicyAdminRoutes(t *testing.T) {
	g := newPlatformTestGraph(t)

	if rec := g.request(http.MethodGet, "/provider/admin/policy", g.user.Token, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin provider policy read = %d, want 403", rec.Code)
	}

	type policyBody struct {
		Policy struct {
			UpstreamRequestTimeoutSeconds int `json:"upstream_request_timeout_seconds"`
		} `json:"policy"`
		Revision int64 `json:"revision"`
	}
	rec := g.request(http.MethodGet, "/provider/admin/policy", g.admin.Token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("admin provider policy read = %d %s", rec.Code, rec.Body.String())
	}
	var read policyBody
	if err := json.Unmarshal(rec.Body.Bytes(), &read); err != nil {
		t.Fatalf("decode provider policy: %v", err)
	}
	// An absent row is the built-in default at revision 0, never a 404.
	if read.Policy.UpstreamRequestTimeoutSeconds != 300 || read.Revision != 0 {
		t.Fatalf("default provider policy = %+v, want 300s at revision 0", read)
	}

	rec = g.request(http.MethodPut, "/provider/admin/policy", g.admin.Token,
		`{"policy":{"upstream_request_timeout_seconds":120},"expected_revision":0}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("provider policy save = %d %s", rec.Code, rec.Body.String())
	}
	var saved policyBody
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatalf("decode saved provider policy: %v", err)
	}
	if saved.Policy.UpstreamRequestTimeoutSeconds != 120 || saved.Revision != 1 {
		t.Fatalf("saved provider policy = %+v, want 120s at revision 1", saved)
	}

	// A stale revision is a CAS conflict, not a silent overwrite.
	if rec := g.request(http.MethodPut, "/provider/admin/policy", g.admin.Token,
		`{"policy":{"upstream_request_timeout_seconds":60},"expected_revision":0}`); rec.Code != http.StatusConflict {
		t.Fatalf("stale provider policy save = %d %s, want 409", rec.Code, rec.Body.String())
	}

	rec = g.request(http.MethodPost, "/provider/admin/policy/reset", g.admin.Token, `{"expected_revision":1}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("provider policy reset = %d %s", rec.Code, rec.Body.String())
	}
	var reset policyBody
	if err := json.Unmarshal(rec.Body.Bytes(), &reset); err != nil {
		t.Fatalf("decode reset provider policy: %v", err)
	}
	if reset.Policy.UpstreamRequestTimeoutSeconds != 300 || reset.Revision != 2 {
		t.Fatalf("reset provider policy = %+v, want the default at revision 2", reset)
	}

	// The surface is exact-path: no subtree is served.
	if rec := g.request(http.MethodGet, "/provider/admin/policy/extra", g.admin.Token, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown provider route = %d, want 404", rec.Code)
	}
}
