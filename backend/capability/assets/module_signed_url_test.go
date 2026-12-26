package assets

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/api/contracttest"
)

// signedURLPolicyStore is the persistence slice the signed-URL tests inject: it
// serves one document/revision, or a load failure, exactly like the assembled
// adapter's two outcomes. A pointer store lets a test change the document
// between two sign calls.
type signedURLPolicyStore struct {
	doc api.AssetsPolicy
	rev int64
	err error
}

func (s *signedURLPolicyStore) Load(context.Context) (api.AssetsPolicy, int64, error) {
	if s.err != nil {
		return api.AssetsPolicy{}, 0, s.err
	}
	return s.doc, s.rev, nil
}

func (s *signedURLPolicyStore) Save(context.Context, string, api.AssetsPolicy, int64) (int64, error) {
	return 0, api.ErrStoreUnavailable
}

func (s *signedURLPolicyStore) Reset(context.Context, string, int64) (int64, error) {
	return 0, api.ErrStoreUnavailable
}

// signedURLModule builds the real capability over the contract fake with the
// given policy store (nil keeps the store unwired) and one resource owned by u1.
// The fake clock sits on an hour boundary so a signing window truncation is
// exact.
func signedURLModule(t *testing.T, store *signedURLPolicyStore) (*Module, *contracttest.Fake) {
	t.Helper()
	fake, deps := contracttest.NewFake()
	if store != nil {
		deps.Policy = store
	}
	fake.Resources["u1|k1"] = api.Resource{ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1", UploadKey: "k1"}
	module, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	return module, fake
}

// nonNilExpiry dereferences a signed URL's non-nil expiry; the legacy direct-link
// fallback returns ExpiresAt nil and must not reach this helper.
func nonNilExpiry(t *testing.T, u api.ResolvedURL) time.Time {
	t.Helper()
	if u.ExpiresAt == nil {
		t.Fatalf("expected a non-nil expiry timestamp, got nil (permanent direct link)")
	}
	return *u.ExpiresAt
}

// The two signed-URL audiences follow their own policy leaf, and the document is
// read on every sign call: a policy edit applies to the next URL without a new
// module.
func TestResolveURL_LifetimesFollowThePolicyAtCallTime(t *testing.T) {
	store := &signedURLPolicyStore{
		doc: api.AssetsPolicy{AccessURLTTLSeconds: 3600, ProviderAccessURLTTLSeconds: 7200},
		rev: 3,
	}
	module, fake := signedURLModule(t, store)
	ctx := context.Background()
	now := fake.NowTime

	browser, err := module.ResolveURL(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("resolve url: %v", err)
	}
	if got := nonNilExpiry(t, browser); !got.Equal(now.Add(time.Hour)) {
		t.Fatalf("browser expiry = %v, want %v (access_url_ttl_seconds)", got, now.Add(time.Hour))
	}
	provider, err := module.ResolveProviderURL(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("resolve provider url: %v", err)
	}
	if got := nonNilExpiry(t, provider); !got.Equal(now.Add(2 * time.Hour)) {
		t.Fatalf("provider expiry = %v, want %v (provider_access_url_ttl_seconds)", got, now.Add(2*time.Hour))
	}
	if browser.URL == provider.URL {
		t.Fatal("both audiences share one signed URL despite different lifetimes")
	}

	// A subsequent administrator edit is honoured by the next call.
	store.doc.AccessURLTTLSeconds = 7200
	store.doc.ProviderAccessURLTTLSeconds = 3600
	store.rev = 4
	if browser, err = module.ResolveURL(ctx, "u1", "r1", "file"); err != nil {
		t.Fatalf("resolve url after edit: %v", err)
	}
	if got := nonNilExpiry(t, browser); !got.Equal(now.Add(2 * time.Hour)) {
		t.Fatalf("browser expiry after edit = %v, want %v", got, now.Add(2*time.Hour))
	}
	if provider, err = module.ResolveProviderURL(ctx, "u1", "r1", "file"); err != nil {
		t.Fatalf("resolve provider url after edit: %v", err)
	}
	if got := nonNilExpiry(t, provider); !got.Equal(now.Add(time.Hour)) {
		t.Fatalf("provider expiry after edit = %v, want %v", got, now.Add(time.Hour))
	}
}

// Without an injected policy store the capability serves the built-in default
// document (4 h), and the signing window stays ttl/4: URLs of one window are
// byte-identical and a later window moves the expiry by exactly one window.
func TestResolveURL_DefaultLifetimeKeepsTheQuarterWindow(t *testing.T) {
	module, fake := signedURLModule(t, nil)
	ctx := context.Background()
	base := fake.NowTime

	first, err := module.ResolveURL(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("resolve url: %v", err)
	}
	if got := nonNilExpiry(t, first); !got.Equal(base.Add(4 * time.Hour)) {
		t.Fatalf("expiry = %v, want the %ds default", got, api.DefaultAccessURLTTLSeconds)
	}
	provider, err := module.ResolveProviderURL(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("resolve provider url: %v", err)
	}
	if got := nonNilExpiry(t, provider); !got.Equal(base.Add(time.Duration(api.DefaultProviderAccessURLTTLSeconds) * time.Second)) {
		t.Fatalf("provider expiry = %v, want the %ds default", got, api.DefaultProviderAccessURLTTLSeconds)
	}

	// Inside the 1 h window (ttl/4 = 1 h) the descriptor, and thus the URL and
	// its expiry, do not move. A window equal to the whole 4 h TTL would keep
	// the same expiry here, so the next block pins the ratio.
	fake.NowTime = base.Add(59 * time.Minute)
	inside, err := module.ResolveURL(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("resolve url inside the window: %v", err)
	}
	if inside.URL != first.URL || !nonNilExpiry(t, inside).Equal(nonNilExpiry(t, first)) {
		t.Fatalf("URL moved inside one signing window:\n%s\n%s", first.URL, inside.URL)
	}

	// One window later the expiry moves by exactly that window: window = ttl/4.
	fake.NowTime = base.Add(time.Hour)
	next, err := module.ResolveURL(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("resolve url in the next window: %v", err)
	}
	if next.URL == first.URL {
		t.Fatal("URL did not change across signing windows")
	}
	if got := nonNilExpiry(t, next); !got.Equal(base.Add(5 * time.Hour)) {
		t.Fatalf("next expiry = %v, want %v (one window past the previous expiry)", got, base.Add(5*time.Hour))
	}
}

// A policy store that fails to load keeps the built-in default caliber rather
// than failing the read (fail-open): a signed URL must never depend on the
// policy store being reachable.
func TestResolveURL_FallsBackToDefaultWhenThePolicyLoadFails(t *testing.T) {
	module, fake := signedURLModule(t, &signedURLPolicyStore{err: errors.New("settings store down")})
	ctx := context.Background()
	now := fake.NowTime

	browser, err := module.ResolveURL(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("resolve url: %v", err)
	}
	if got := nonNilExpiry(t, browser); !got.Equal(now.Add(time.Duration(api.DefaultAccessURLTTLSeconds) * time.Second)) {
		t.Fatalf("browser expiry = %v, want %v", got, now.Add(time.Duration(api.DefaultAccessURLTTLSeconds)*time.Second))
	}
	provider, err := module.ResolveProviderURL(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("resolve provider url: %v", err)
	}
	if got := nonNilExpiry(t, provider); !got.Equal(now.Add(time.Duration(api.DefaultProviderAccessURLTTLSeconds) * time.Second)) {
		t.Fatalf("provider expiry = %v, want %v", got, now.Add(time.Duration(api.DefaultProviderAccessURLTTLSeconds)*time.Second))
	}
}
