package agentgateway

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	identityapi "bashart/backend/capability/identity/api"
)

// TestGateway_ForwardsSessionsRoutesToNodeWithSignedDelegation pins the four
// Sessions routes added for the panel: the gateway stays a pure forwarder, it
// does not add a Go-side session store or write path. The trusted user and
// freshly signed delegation reach Node, the private path/query/body are kept
// byte-for-byte, and the public client's credentials are stripped.
func TestGateway_ForwardsSessionsRoutesToNodeWithSignedDelegation(t *testing.T) {
	cases := []struct {
		name     string
		method   string
		target   string
		body     string
		path     string
		rawQuery string
	}{
		{
			name:     "list",
			method:   http.MethodGet,
			target:   "/agent/sessions?scope_type=asset&scope_id=asset-1&cursor=opaque%2Bcursor&limit=20",
			path:     "/agent/sessions",
			rawQuery: "scope_type=asset&scope_id=asset-1&cursor=opaque%2Bcursor&limit=20",
		},
		{
			name:   "get",
			method: http.MethodGet,
			target: "/agent/sessions/sess_1",
			path:   "/agent/sessions/sess_1",
		},
		{
			name:     "history",
			method:   http.MethodGet,
			target:   "/agent/sessions/sess_1/history?cursor=next&limit=5",
			path:     "/agent/sessions/sess_1/history",
			rawQuery: "cursor=next&limit=5",
		},
		{
			name:   "rename",
			method: http.MethodPatch,
			target: "/agent/sessions/sess_1",
			body:   `{"title":"Renamed session"}`,
			path:   "/agent/sessions/sess_1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var (
				mu    sync.Mutex
				got   recordedHTTPRequest
				calls int
			)
			node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				mu.Lock()
				calls++
				got = recordedHTTPRequest{
					method: r.Method, path: r.URL.Path, rawQuery: r.URL.RawQuery,
					header: r.Header.Clone(), body: body,
				}
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, `{"ok":true}`)
			}))
			defer node.Close()

			gw := newTestGateway(t, gatewayTestOptions{nodeURL: node.URL})
			req := httptest.NewRequest(tc.method, tc.target, strings.NewReader(tc.body))
			req.Header.Set("Authorization", "Bearer client-session-token")
			req.Header.Set("Cookie", "bashart_session=client-cookie-secret")
			req.Header.Set("Content-Type", "application/json")
			// A client must not be able to choose the Node owner or forge trust headers.
			req.Header.Set(UserIDHeader, "mallory")
			req.Header.Set(DelegationHeader, "forged.delegation.token")
			rec := doGateway(gw, req)

			mu.Lock()
			observed, observedCalls := got, calls
			mu.Unlock()
			if observedCalls != 1 {
				t.Fatalf("node received %d requests, want 1", observedCalls)
			}
			if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"ok":true}` {
				t.Fatalf("public response = %d %q", rec.Code, rec.Body.String())
			}
			if observed.method != tc.method || observed.path != tc.path || observed.rawQuery != tc.rawQuery {
				t.Fatalf("forwarded target = %s %s?%s, want %s %s?%s",
					observed.method, observed.path, observed.rawQuery, tc.method, tc.path, tc.rawQuery)
			}
			if string(observed.body) != tc.body {
				t.Fatalf("forwarded body = %q, want %q", observed.body, tc.body)
			}
			if got := observed.header.Get(ContractVersionHeader); got != ContractVersion {
				t.Errorf("%s = %q, want %q", ContractVersionHeader, got, ContractVersion)
			}
			if got := observed.header.Get(UserIDHeader); got != "alice" {
				t.Errorf("%s = %q, want alice", UserIDHeader, got)
			}
			claims, err := nodeCheckTrustedRequest(observed, []byte(testDelegationKey), testNow, DefaultClockSkew)
			if err != nil {
				t.Fatalf("node contract check rejected the forwarded request: %v", err)
			}
			if claims.Sub != "alice" || claims.Aud != DelegationAudience || claims.Scope != DelegationScope {
				t.Fatalf("unexpected delegation claims: %+v", claims)
			}
			for _, name := range []string{"Authorization", "Cookie"} {
				if values := observed.header.Values(name); len(values) != 0 {
					t.Errorf("client credential %s reached node with values %q", name, values)
				}
			}
		})
	}
}

func TestGateway_SessionsRoutesRequireAuthenticatedPrincipal(t *testing.T) {
	called := false
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer node.Close()
	gw := newTestGateway(t, gatewayTestOptions{
		nodeURL: node.URL,
		resolve: func(*http.Request) (identityapi.Principal, error) {
			return identityapi.Principal{}, errors.New("no login session")
		},
	})

	for _, target := range []string{
		"/agent/sessions",
		"/agent/sessions/sess_1",
		"/agent/sessions/sess_1/history",
	} {
		rec := doGateway(gw, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s: status = %d, want 401", target, rec.Code)
		}
		if reason := publicErrorReason(t, rec.Body.Bytes()); reason != "unauthenticated" {
			t.Fatalf("%s: error = %q, want unauthenticated", target, reason)
		}
	}
	if called {
		t.Fatal("unauthenticated Sessions request reached the Node worker")
	}
}
