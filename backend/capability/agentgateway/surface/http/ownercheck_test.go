package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/agentgateway"
	identityapi "bashart/backend/capability/identity/api"
)

func doOwnerCheck(gw *Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	gw.OwnerCheckHandler().ServeHTTP(rec, req)
	return rec
}

func ownerCheckRequest(t *testing.T, method, body string, headers map[string]string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(method, OwnerCheckPath, strings.NewReader(body))
	req.Header.Set(ContractVersionHeader, ContractVersion)
	req.Header.Set("Authorization", "Bearer "+testPlatformToken)
	for name, value := range headers {
		if value == "" {
			req.Header.Del(name)
			continue
		}
		req.Header.Set(name, value)
	}
	return req
}

func TestOwnerCheck_ReportsLiveActiveStatus(t *testing.T) {
	owners := &fakeOwnerIdentity{result: identityapi.Principal{UserID: "alice", Status: "active"}}
	gw := newTestGateway(t, gatewayTestOptions{nodeURL: "http://node.internal:4310", owner: owners})

	req := ownerCheckRequest(t, http.MethodPost, `{"owner_user_id":"alice"}`, nil)
	rec := doOwnerCheck(gw, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Active bool   `json:"active"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !body.Active || body.Status != "active" {
		t.Fatalf("response = %+v, want active=true status=active", body)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
	calls := owners.recordedCalls()
	if len(calls) != 1 || calls[0] != "alice" {
		t.Fatalf("identity lookups = %v, want [alice]", calls)
	}
}

func TestOwnerCheck_MapsIdentityStates(t *testing.T) {
	cases := []struct {
		name        string
		identity    *fakeOwnerIdentity
		wantStatus  int
		wantCode    string
		wantRetry   bool
		wantLookups int
	}{
		{
			name:        "active",
			identity:    &fakeOwnerIdentity{result: identityapi.Principal{UserID: "alice", Status: "active"}},
			wantStatus:  http.StatusOK,
			wantLookups: 1,
		},
		{
			name:        "inactive account denied by identity",
			identity:    &fakeOwnerIdentity{err: fmt.Errorf("%w: account status suspended", identityapi.ErrDenied)},
			wantStatus:  http.StatusForbidden,
			wantCode:    "owner_inactive",
			wantLookups: 1,
		},
		{
			name:        "inactive principal status",
			identity:    &fakeOwnerIdentity{result: identityapi.Principal{UserID: "alice", Status: "suspended"}},
			wantStatus:  http.StatusForbidden,
			wantCode:    "owner_inactive",
			wantLookups: 1,
		},
		{
			name:        "missing account",
			identity:    &fakeOwnerIdentity{err: fmt.Errorf("%w: account not found", identityapi.ErrUnauthenticated)},
			wantStatus:  http.StatusNotFound,
			wantCode:    "not_found",
			wantLookups: 1,
		},
		{
			name:        "identity resolves a different account",
			identity:    &fakeOwnerIdentity{result: identityapi.Principal{UserID: "mallory", Status: "active"}},
			wantStatus:  http.StatusNotFound,
			wantCode:    "not_found",
			wantLookups: 1,
		},
		{
			name:        "identity unavailable",
			identity:    &fakeOwnerIdentity{err: fmt.Errorf("%w: identity store down", identityapi.ErrUnavailable)},
			wantStatus:  http.StatusServiceUnavailable,
			wantCode:    "unavailable",
			wantRetry:   true,
			wantLookups: 1,
		},
		{
			name:        "identity unexpected error",
			identity:    &fakeOwnerIdentity{err: errors.New("identity store down")},
			wantStatus:  http.StatusServiceUnavailable,
			wantCode:    "unavailable",
			wantRetry:   true,
			wantLookups: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gw := newTestGateway(t, gatewayTestOptions{nodeURL: "http://node.internal:4310", owner: tc.identity})
			rec := doOwnerCheck(gw, ownerCheckRequest(t, http.MethodPost, `{"owner_user_id":"alice"}`, nil))
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body = %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantCode == "" {
				var body struct {
					Active bool   `json:"active"`
					Status string `json:"status"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
					t.Fatalf("decode response: %v", err)
				}
				if !body.Active || body.Status != "active" {
					t.Fatalf("response = %+v", body)
				}
			} else {
				env := decodePlatformError(t, rec.Body.Bytes())
				if env.Error.Code != tc.wantCode {
					t.Fatalf("error code = %q, want %q", env.Error.Code, tc.wantCode)
				}
				if env.Error.Retryable != tc.wantRetry {
					t.Fatalf("retryable = %v, want %v", env.Error.Retryable, tc.wantRetry)
				}
			}
			if got := tc.identity.callCount(); got != tc.wantLookups {
				t.Fatalf("identity lookups = %d, want %d", got, tc.wantLookups)
			}
		})
	}
}

func TestOwnerCheck_PlatformAuthIsServiceOnly(t *testing.T) {
	validDelegation := testDelegationToken(t, "alice", "login-session-1", testNow, testNow.Add(time.Hour))
	expiredDelegation := testDelegationToken(t, "alice", "login-session-1", testNow.Add(-2*time.Hour), testNow.Add(-time.Hour))
	forgedDelegation, err := agentgateway.SignDelegation([]byte("another-key"), DelegationClaims{
		Sub: "alice", Iat: testNow.Unix(), Exp: testNow.Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("sign forged delegation: %v", err)
	}
	serviceOnly := func() map[string]string {
		return map[string]string{
			ContractVersionHeader: ContractVersion,
			"Authorization":       "Bearer " + testPlatformToken,
		}
	}

	cases := []struct {
		name        string
		headers     map[string]string
		body        string
		wantStatus  int
		wantCode    string
		wantLookups int
	}{
		{
			name:       "missing contract version",
			headers:    map[string]string{"Authorization": "Bearer " + testPlatformToken},
			body:       `{"owner_user_id":"alice"}`,
			wantStatus: http.StatusUpgradeRequired, wantCode: "contract_version_unsupported",
		},
		{
			name: "wrong contract version",
			headers: map[string]string{
				ContractVersionHeader: "2", "Authorization": "Bearer " + testPlatformToken,
			},
			body:       `{"owner_user_id":"alice"}`,
			wantStatus: http.StatusUpgradeRequired, wantCode: "contract_version_unsupported",
		},
		{
			name:       "missing service token",
			headers:    map[string]string{ContractVersionHeader: ContractVersion},
			body:       `{"owner_user_id":"alice"}`,
			wantStatus: http.StatusUnauthorized, wantCode: "unauthorized",
		},
		{
			name: "wrong service token",
			headers: map[string]string{
				ContractVersionHeader: ContractVersion, "Authorization": "Bearer wrong-service-token",
			},
			body:       `{"owner_user_id":"alice"}`,
			wantStatus: http.StatusUnauthorized, wantCode: "unauthorized",
		},
		{
			name: "cookie is not a service credential",
			headers: map[string]string{
				ContractVersionHeader: ContractVersion, "Cookie": "bashart_session=owner-session",
			},
			body:       `{"owner_user_id":"alice"}`,
			wantStatus: http.StatusUnauthorized, wantCode: "unauthorized",
		},
		{
			name: "service token only is allowed", headers: serviceOnly(),
			body: `{"owner_user_id":"alice"}`, wantStatus: http.StatusOK, wantLookups: 1,
		},
		{
			name: "service token with valid delegation", headers: func() map[string]string {
				h := serviceOnly()
				h[DelegationHeader] = validDelegation
				return h
			}(),
			body: `{"owner_user_id":"alice"}`, wantStatus: http.StatusOK, wantLookups: 1,
		},
		{
			name: "service token with forged delegation", headers: func() map[string]string {
				h := serviceOnly()
				h[DelegationHeader] = forgedDelegation
				return h
			}(),
			body: `{"owner_user_id":"alice"}`, wantStatus: http.StatusUnauthorized, wantCode: "unauthorized",
		},
		{
			name: "service token with expired delegation", headers: func() map[string]string {
				h := serviceOnly()
				h[DelegationHeader] = expiredDelegation
				return h
			}(),
			body: `{"owner_user_id":"alice"}`, wantStatus: http.StatusUnauthorized, wantCode: "unauthorized",
		},
		{
			name: "delegation subject must match body owner", headers: func() map[string]string {
				h := serviceOnly()
				h[DelegationHeader] = validDelegation
				return h
			}(),
			body: `{"owner_user_id":"bob"}`, wantStatus: http.StatusForbidden, wantCode: "forbidden",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			owners := &fakeOwnerIdentity{result: identityapi.Principal{UserID: "alice", Status: "active"}}
			gw := newTestGateway(t, gatewayTestOptions{nodeURL: "http://node.internal:4310", owner: owners})
			req := httptest.NewRequest(http.MethodPost, OwnerCheckPath, strings.NewReader(tc.body))
			for name, value := range tc.headers {
				req.Header.Set(name, value)
			}
			rec := doOwnerCheck(gw, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body = %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.wantCode != "" {
				env := decodePlatformError(t, rec.Body.Bytes())
				if env.Error.Code != tc.wantCode {
					t.Fatalf("error code = %q, want %q (body %s)", env.Error.Code, tc.wantCode, rec.Body.String())
				}
			}
			if got := owners.callCount(); got != tc.wantLookups {
				t.Fatalf("identity lookups = %d, want %d", got, tc.wantLookups)
			}
		})
	}
}

func TestOwnerCheck_RejectsBadRequestAndMethod(t *testing.T) {
	cases := []struct {
		name       string
		method     string
		body       string
		wantStatus int
		wantCode   string
	}{
		{name: "non-post method", method: http.MethodGet, body: "", wantStatus: http.StatusMethodNotAllowed, wantCode: "invalid"},
		{name: "invalid json", method: http.MethodPost, body: `{`, wantStatus: http.StatusBadRequest, wantCode: "invalid"},
		{name: "missing owner", method: http.MethodPost, body: `{}`, wantStatus: http.StatusBadRequest, wantCode: "invalid"},
		{name: "blank owner", method: http.MethodPost, body: `{"owner_user_id":"   "}`, wantStatus: http.StatusBadRequest, wantCode: "invalid"},
		{name: "padded owner", method: http.MethodPost, body: `{"owner_user_id":" alice "}`, wantStatus: http.StatusBadRequest, wantCode: "invalid"},
		{name: "non-string owner", method: http.MethodPost, body: `{"owner_user_id":123}`, wantStatus: http.StatusBadRequest, wantCode: "invalid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			owners := &fakeOwnerIdentity{result: identityapi.Principal{UserID: "alice", Status: "active"}}
			gw := newTestGateway(t, gatewayTestOptions{nodeURL: "http://node.internal:4310", owner: owners})
			req := ownerCheckRequest(t, tc.method, tc.body, nil)
			rec := doOwnerCheck(gw, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body = %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			env := decodePlatformError(t, rec.Body.Bytes())
			if env.Error.Code != tc.wantCode {
				t.Fatalf("error code = %q, want %q", env.Error.Code, tc.wantCode)
			}
			if tc.method != http.MethodPost {
				if got := rec.Header().Get("Allow"); got != http.MethodPost {
					t.Errorf("Allow = %q, want POST", got)
				}
			}
			if got := owners.callCount(); got != 0 {
				t.Fatalf("identity was looked up %d times for a rejected request", got)
			}
		})
	}

	t.Run("auth is checked before method", func(t *testing.T) {
		owners := &fakeOwnerIdentity{result: identityapi.Principal{UserID: "alice", Status: "active"}}
		gw := newTestGateway(t, gatewayTestOptions{nodeURL: "http://node.internal:4310", owner: owners})
		req := httptest.NewRequest(http.MethodGet, OwnerCheckPath, nil)
		req.Header.Set(ContractVersionHeader, ContractVersion)
		rec := doOwnerCheck(gw, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401; body = %s", rec.Code, rec.Body.String())
		}
		if got := owners.callCount(); got != 0 {
			t.Fatalf("identity was looked up %d times for an unauthenticated request", got)
		}
	})
}
