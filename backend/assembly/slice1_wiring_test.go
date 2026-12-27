package assembly_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/assembly"
	"bashart/backend/capability/assets"
	assetsapi "bashart/backend/capability/assets/api"
	assetscontract "bashart/backend/capability/assets/api/contracttest"
	"bashart/backend/capability/audit"
	auditapi "bashart/backend/capability/audit/api"
	"bashart/backend/capability/audit/api/contracttest"
	auditstore "bashart/backend/capability/audit/store"
	"bashart/backend/capability/billing"
	billingapi "bashart/backend/capability/billing/api"
	billingcontract "bashart/backend/capability/billing/api/contracttest"
	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	identitycontract "bashart/backend/capability/identity/api/contracttest"
	"bashart/backend/capability/payment"
	paymentapi "bashart/backend/capability/payment/api"
	paymentcontract "bashart/backend/capability/payment/api/contracttest"
	"bashart/backend/capability/policysettings"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	policysettingscontract "bashart/backend/capability/policysettings/api/contracttest"
	"bashart/backend/foundation/outbound"
	"bashart/backend/foundation/sqldb"
)

// brokenConnector stands in for a deployment with no SQL driver linked: the pool
// exists, but every connection attempt fails.
type brokenConnector struct{}

func (brokenConnector) Connect(context.Context) (driver.Conn, error) {
	return nil, errors.New("no sql driver linked in this binary")
}

func (brokenConnector) Driver() driver.Driver { return brokenDriver{} }

type brokenDriver struct{}

func (brokenDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("no sql driver linked in this binary")
}

// zeroDB is a pool whose connections always fail: the composition root must still
// assemble, and any call that needs the store must fail closed instead of panicking.
func zeroDB() *sql.DB { return sql.OpenDB(brokenConnector{}) }

// memKV is a zero-IO assembly.KV: two graphs sharing one instance behave as two
// instances over one Redis.
type memKV struct {
	mu     sync.Mutex
	counts map[string]int64
	values map[string]string
}

func newMemKV() *memKV {
	return &memKV{counts: map[string]int64{}, values: map[string]string{}}
}

func (m *memKV) Incr(_ context.Context, key string, delta int64, _ time.Duration) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.counts[key] += delta
	return m.counts[key], nil
}

func (m *memKV) Remember(_ context.Context, key string, _ time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.values[key]; ok {
		return false, nil
	}
	m.values[key] = "1"
	return true, nil
}

func (m *memKV) Lease(_ context.Context, key string, _ time.Duration) (func() error, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.values[key]; ok {
		return nil, false, nil
	}
	m.values[key] = "lease"
	return func() error {
		m.mu.Lock()
		defer m.mu.Unlock()
		delete(m.values, key)
		return nil
	}, true, nil
}

func (m *memKV) Get(_ context.Context, key string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.values[key]
	return v, ok, nil
}

func (m *memKV) Put(_ context.Context, key, value string, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.values[key] = value
	return nil
}

func (m *memKV) Delete(_ context.Context, keys ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, k := range keys {
		delete(m.values, k)
	}
	return nil
}

func (m *memKV) Publish(_ context.Context, _, _ string) error { return nil }

// memObjects implements both assetsapi.Objects and assetsapi.Local.
type memObjects struct {
	mu    sync.Mutex
	blobs map[string][]byte
}

func newMemObjects() *memObjects { return &memObjects{blobs: map[string][]byte{}} }

func (m *memObjects) Put(_ context.Context, key string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.blobs[key] = append([]byte(nil), data...)
	return nil
}

func (m *memObjects) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.blobs, key)
	return nil
}

func (m *memObjects) Join(_ context.Context, destKey string, partKeys []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var joined []byte
	for _, part := range partKeys {
		body, ok := m.blobs[part]
		if !ok {
			return errors.New("missing part")
		}
		joined = append(joined, body...)
	}
	m.blobs[destKey] = joined
	return nil
}

func (m *memObjects) FreeBytes(_ context.Context, _ string) (int64, error) { return 1 << 40, nil }

func (m *memObjects) Read(_ context.Context, path string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	body, ok := m.blobs[path]
	if !ok {
		return nil, errors.New("missing object")
	}
	return body, nil
}

func (m *memObjects) ReadHead(_ context.Context, path string, limit int64) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if limit <= 0 {
		return nil, errors.New("invalid read limit")
	}
	body, ok := m.blobs[path]
	if !ok {
		return nil, errors.New("missing object")
	}
	if int64(len(body)) > limit {
		body = body[:limit]
	}
	return body, nil
}

func (m *memObjects) Remove(_ context.Context, path string) error {
	return m.Delete(context.Background(), path)
}

// Verify runs the write → read-back → delete round-trip probe over the in-memory
// blobs and reports the verdict.
func (m *memObjects) Verify(_ context.Context, key string, sample []byte) (bool, string, int64, error) {
	digest := sha256.Sum256(sample)
	hexDigest := hex.EncodeToString(digest[:])
	size := int64(len(sample))
	m.mu.Lock()
	defer m.mu.Unlock()
	m.blobs[key] = append([]byte(nil), sample...)
	readBack, ok := m.blobs[key]
	ok = ok && bytes.Equal(readBack, sample)
	delete(m.blobs, key)
	return ok, hexDigest, size, nil
}

// testOutbound is the injected egress. identity.New only stores it, so tests that
// never reach the network still exercise the real hardened client type.
func testOutbound(t *testing.T) *outbound.Client {
	t.Helper()
	client, err := outbound.New(outbound.Deps{})
	if err != nil {
		t.Fatalf("outbound: %v", err)
	}
	return client
}

func testDeps(t *testing.T) assembly.Slice1Deps {
	t.Helper()
	objects := newMemObjects()
	return assembly.Slice1Deps{
		DB:             zeroDB(),
		KV:             newMemKV(),
		SkipPolicySeed: true,
		Now:            func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) },
		NewID: func() (string, error) {
			return "00000000-0000-7000-8000-000000000001", nil
		},
		Assets:  assembly.AssetsDeps{Objects: objects, Local: objects, SealKey: bytes.Repeat([]byte("s"), 32)},
		Billing: assembly.BillingDeps{Provider: "test-provider"},
		Identity: assembly.IdentityDeps{
			Providers: []identityapi.OAuthProvider{{
				Name:         "example-oidc",
				AuthorizeURL: "https://id.example.com/authorize",
				TokenURL:     "https://id.example.com/token",
				UserInfoURL:  "https://id.example.com/userinfo",
				RedirectURL:  "https://app.example.com/callback",
				ClientID:     "client-id",
				ClientSecret: "client-secret",
				Scopes:       "openid profile email",
			}},
			Scopes:    []string{"user", "asset", "audit", "settings", "canvas"},
			GrantKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
			Outbound:  testOutbound(t),
		},
	}
}

// TestSlice1_AssemblesWithoutAnyGlobalHost is the point of the composition root:
// four capabilities are constructed from explicit values, with no init(), no
// package-level singleton and no Host object.
func TestSlice1_AssemblesWithoutAnyGlobalHost(t *testing.T) {
	graph, err := assembly.BuildSlice1(testDeps(t))
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if graph.Audit == nil || graph.Policy == nil || graph.Identity == nil || graph.Billing == nil || graph.Assets == nil || graph.Canvas == nil || graph.Routes == nil {
		t.Fatalf("incomplete graph: %+v", graph)
	}
	rec := httptest.NewRecorder()
	graph.Routes.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz = %d", rec.Code)
	}
}

func TestSlice1_WiringFailsClosedOnMissingPorts(t *testing.T) {
	cases := []struct {
		name    string
		mut     func(*assembly.Slice1Deps)
		wantErr string
	}{
		{"no database", func(d *assembly.Slice1Deps) { d.DB = nil }, "Slice1Deps.DB is required"},
		{"no kv", func(d *assembly.Slice1Deps) { d.KV = nil }, "Slice1Deps.KV is required"},
		{"no objects", func(d *assembly.Slice1Deps) { d.Assets.Objects = nil }, "AssetsDeps.Objects and AssetsDeps.Local are required"},
		{"no local", func(d *assembly.Slice1Deps) { d.Assets.Local = nil }, "AssetsDeps.Objects and AssetsDeps.Local are required"},
		{"no outbound", func(d *assembly.Slice1Deps) { d.Identity.Outbound = nil }, "IdentityDeps.Outbound is required"},
		{"no providers", func(d *assembly.Slice1Deps) { d.Identity.Providers = nil }, "IdentityDeps.Providers must contain at least one provider"},
		// The provider name is operational config, not a capability default:
		// payment.New refuses an empty one, so BuildSlice1 must fail at wiring
		// time instead of at the first checkout.
		{"no billing provider", func(d *assembly.Slice1Deps) { d.Billing.Provider = "" }, "Deps.Provider is required"},
	}
	for _, tc := range cases {
		deps := testDeps(t)
		tc.mut(&deps)
		_, err := assembly.BuildSlice1(deps)
		if err == nil {
			t.Errorf("%s: build succeeded", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("%s: error = %q, want it to contain %q", tc.name, err.Error(), tc.wantErr)
		}
	}
}

// TestSlice1_RoutesFailClosedWhenStoresAreUnavailable proves the wiring is honest:
// the admin surfaces reject a request before touching a dead pool, and the
// assets guard refuses an unauthenticated write at the identity boundary.
func TestSlice1_RoutesFailClosedWhenStoresAreUnavailable(t *testing.T) {
	graph, err := assembly.BuildSlice1(testDeps(t))
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	cases := []struct {
		name   string
		method string
		path   string
		body   string
		want   int
	}{
		{"audit append unauthenticated", http.MethodPost, "/admin/audit",
			`{"actor_user_id":"admin","action":"user.suspend","target_type":"user"}`, http.StatusForbidden},
		{"settings read unauthenticated", http.MethodGet, "/admin/settings?key=auto_refund_enabled", "", http.StatusForbidden},
		// The write guard resolves the caller first: without a session it refuses at
		// the identity boundary (401) before it ever reaches the dead quota store.
		{"assets write unauthenticated", http.MethodPost, "/assets/upload", "", http.StatusUnauthorized},
		{"assets read", http.MethodGet, "/assets/upload", "", http.StatusNotFound},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		graph.Routes.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, bytes.NewReader([]byte(tc.body))))
		if rec.Code != tc.want {
			t.Errorf("%s: status = %d, want %d (body=%s)", tc.name, rec.Code, tc.want, rec.Body.String())
		}
	}
}

// TestSlice1_BillingRoutesAreMountedBehindAuth proves BuildSlice1 mounts the
// billing HTTP surface under /billing/ and that the auth boundary refuses
// anonymous callers before the dead pool is touched. The gateway callback stays
// public: with no credential it still reaches the fail-closed gateway.
func TestSlice1_BillingRoutesAreMountedBehindAuth(t *testing.T) {
	graph, err := assembly.BuildSlice1(testDeps(t))
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	cases := []struct {
		name   string
		method string
		path   string
		body   string
		want   int
	}{
		{"ledger anonymous", http.MethodGet, "/billing/ledger", "", http.StatusUnauthorized},
		{"ledger delete anonymous", http.MethodDelete, "/billing/ledger?user_id=u1", "", http.StatusUnauthorized},
		{"ledger cross-user anonymous", http.MethodGet, "/billing/ledger?user_id=victim", "", http.StatusUnauthorized},
		{"order reserve anonymous", http.MethodPost, "/billing/orders",
			`{"action":"reserve","user_id":"victim","capability":"text","idempotency_key":"k1","microcredits":1}`, http.StatusUnauthorized},
		{"order admin action anonymous", http.MethodPost, "/billing/orders",
			`{"action":"refund","order_id":"o1","microcredits":1}`, http.StatusUnauthorized},
		{"admin ledger anonymous", http.MethodGet, "/billing/admin/ledger", "", http.StatusForbidden},
		{"admin redeem batches anonymous", http.MethodGet, "/billing/admin/redeem-batches", "", http.StatusForbidden},
		{"admin redeem codes anonymous", http.MethodGet, "/billing/admin/redeem-batches/b1/codes", "", http.StatusForbidden},
		{"reconciliation run export anonymous", http.MethodGet, "/payment/admin/reconciliations/export.csv", "", http.StatusForbidden},
		{"orders anonymous", http.MethodGet, "/payment/admin/orders", "", http.StatusForbidden},
		{"reconciliation run anonymous", http.MethodPost, "/payment/admin/reconciliations",
			`{"day":"2026-12-15"}`, http.StatusForbidden},
		{"order query anonymous", http.MethodPost, "/payment/admin/orders/order-1/query", "", http.StatusForbidden},
		{"order close anonymous", http.MethodPost, "/payment/admin/orders/order-1/close", "", http.StatusForbidden},
		// No credential and no signature headers: the request is not refused by
		// auth, it reaches the unconfigured gateway and reports its 503.
		{"notify is public", http.MethodPost, "/payment/notify?provider_order_id=provider-1", `{"paid":true}`, http.StatusServiceUnavailable},
		{"legacy notify route is gone", http.MethodPost, "/billing/pay/notify?provider_order_id=provider-1", `{"paid":true}`, http.StatusNotFound},
		{"legacy export route is gone", http.MethodGet, "/billing/recon/export?day=2026-12-15", "", http.StatusNotFound},
		{"legacy payment day export route is gone", http.MethodGet, "/payment/admin/reconciliations/export?day=2026-12-15", "", http.StatusNotFound},
		{"unknown billing route", http.MethodGet, "/billing/nope", "", http.StatusNotFound},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		graph.Routes.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if rec.Code != tc.want {
			t.Errorf("%s: status = %d, want %d (body=%s)", tc.name, rec.Code, tc.want, rec.Body.String())
		}
	}
}

// TestSlice1_AdminSurfacesRejectSpoofedActorHeader proves X-Actor-Id is not a
// credential: the admin surfaces resolve the live session through identity, so a
// header naming an administrator without a session is still refused.
func TestSlice1_AdminSurfacesRejectSpoofedActorHeader(t *testing.T) {
	graph, err := assembly.BuildSlice1(testDeps(t))
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	cases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"audit read", http.MethodGet, "/admin/audit", ""},
		{"audit append", http.MethodPost, "/admin/audit", `{"action":"user.suspend","target_type":"user"}`},
		{"settings read", http.MethodGet, "/admin/settings?key=auto_refund_enabled", ""},
		{"settings write", http.MethodPut, "/admin/settings/auto_refund_enabled", `true`},
		{"billing admin ledger", http.MethodGet, "/billing/admin/ledger", ""},
		{"billing admin redeem batches", http.MethodGet, "/billing/admin/redeem-batches", ""},
		{"billing admin redeem codes", http.MethodGet, "/billing/admin/redeem-batches/b1/codes", ""},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("X-Actor-Id", "admin")
		rec := httptest.NewRecorder()
		graph.Routes.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: status = %d, want 403 (body=%s)", tc.name, rec.Code, rec.Body.String())
		}
	}
}

// TestSlice1_ContractSuitesRunThroughTheCompositionRoot is the consumer-side
// proof: every capability's contract suite runs against a module constructed the
// same way assembly constructs it.
func TestSlice1_ContractSuitesRunThroughTheCompositionRoot(t *testing.T) {
	t.Run("audit", func(t *testing.T) {
		contracttest.Run(t, func(deps auditapi.Deps) (auditapi.Recorder, error) {
			return audit.New(deps)
		})
	})
	t.Run("policysettings", func(t *testing.T) {
		policysettingscontract.Run(t, func(deps policysettingsapi.Deps) (policysettingsapi.Store, error) {
			return policysettings.New(deps)
		})
	})
	t.Run("identity", func(t *testing.T) {
		identitycontract.Run(t, func(deps identityapi.Deps) (identitycontract.Bundle, error) {
			module, err := identity.New(deps)
			if err != nil {
				return identitycontract.Bundle{}, err
			}
			return identitycontract.Bundle{
				Accounts:   module,
				Principals: module,
				Authorizer: module,
				Grants:     module,
			}, nil
		})
	})
	t.Run("billing", func(t *testing.T) {
		billingcontract.Run(t, func(deps billingapi.Deps) (*billing.Module, error) {
			return billing.New(deps)
		})
	})
	t.Run("payment", func(t *testing.T) {
		paymentcontract.Run(t, func(deps paymentapi.Deps) (*payment.Module, error) {
			return payment.New(deps)
		})
	})
	t.Run("assets", func(t *testing.T) {
		assetscontract.Run(t, func(deps assetsapi.Deps) (assetscontract.Domain, error) {
			return assets.New(deps)
		})
	})
}

// TestSlice1_AuditStoreAdapterKeepsPortShape guards the seam between the SQL
// adapter and the capability port: a signature drift here breaks assembly, so the
// test asserts it explicitly.
func TestSlice1_AuditStoreAdapterKeepsPortShape(t *testing.T) {
	handle, err := sqldb.Open(zeroDB(), "postgres")
	if err != nil {
		t.Fatalf("sqldb handle: %v", err)
	}
	store, err := auditstore.New(auditstore.Deps{DB: handle})
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	if _, _, err := store.Page(context.Background(), auditapi.Filter{Limit: 1}); err == nil {
		t.Fatal("closed pool reported a successful page")
	}
}
