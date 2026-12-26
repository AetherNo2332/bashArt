package access

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

type fakeResources struct {
	rows map[string]api.Resource
	err  error
}

func (f *fakeResources) Resource(_ context.Context, userID, resourceID string) (api.Resource, error) {
	if f.err != nil {
		return api.Resource{}, f.err
	}
	row, ok := f.rows[resourceID]
	if !ok || row.UserID != userID {
		return api.Resource{}, api.ErrNotFound
	}
	return row, nil
}

// fakeResolver returns a legacy backend with no object handle: the access
// invariant keeps the existing current-default setting fallback. Tests that
// exercise a bound backend inject a resolver returning its own driver instead.
type fakeResolver struct {
	backend api.LocationBackend
	err     error
}

func (f *fakeResolver) Resolve(_ context.Context, _ api.Resource) (api.LocationBackend, error) {
	return f.backend, f.err
}

// nonNilExpiry dereferences a signed URL's non-nil expiry. The legacy
// direct-link fallback returns ExpiresAt nil and must not reach this helper.
func nonNilExpiry(t *testing.T, u api.ResolvedURL) time.Time {
	t.Helper()
	if u.ExpiresAt == nil {
		t.Fatalf("expected a non-nil expiry timestamp, got nil (permanent direct link)")
	}
	return *u.ExpiresAt
}

type level struct {
	bucket, endpoint, cdn string
	ok                    bool
	err                   error
}

type fakeSettings struct {
	storage, system level
}

func (f *fakeSettings) StorageSetting(_ context.Context, _ string) (string, string, string, bool, error) {
	return f.storage.bucket, f.storage.endpoint, f.storage.cdn, f.storage.ok, f.storage.err
}

func (f *fakeSettings) System(_ context.Context) (string, string, string, bool, error) {
	return f.system.bucket, f.system.endpoint, f.system.cdn, f.system.ok, f.system.err
}

func sealKey() []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	return key
}

// fixedTTL is a lifetime resolver that answers the same value on every call: the
// tests that exercise the signing window pin the lifetime instead of reading the
// assets policy.
func fixedTTL(ttl time.Duration) func(context.Context) time.Duration {
	return func(context.Context) time.Duration { return ttl }
}

func newAccess(t *testing.T, res *fakeResources, set *fakeSettings, now time.Time) *T {
	t.Helper()
	inner, err := New(Deps{
		Resources:      res,
		Resolver:       &fakeResolver{backend: api.LocationBackend{Legacy: true}},
		StorageSetting: set.StorageSetting,
		System:         set.System,
		Now:            func() time.Time { return now },
		SealKey:        sealKey(),
		TTL:            fixedTTL(time.Hour),
		Divisor:        4,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inner
}

func TestNew_RequiresPortsAndA32ByteKey(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("empty Deps accepted")
	}
	set := &fakeSettings{}
	if _, err := New(Deps{
		Resources:      &fakeResources{},
		StorageSetting: set.StorageSetting,
		System:         set.System,
		Now:            time.Now,
		SealKey:        []byte("short"),
	}); err == nil {
		t.Fatal("short seal key accepted")
	}
	if _, err := New(Deps{
		Resources: &fakeResources{},
		Now:       time.Now,
		SealKey:   sealKey(),
	}); err == nil {
		t.Fatal("missing setting lookups accepted")
	}
	if _, err := New(Deps{
		Resources:      &fakeResources{},
		StorageSetting: set.StorageSetting,
		System:         set.System,
		Now:            time.Now,
		SealKey:        sealKey(),
	}); err == nil {
		t.Fatal("missing location resolver accepted")
	}
}

func TestSign_IsStableInsideOneWindowAndChangesAcrossWindows(t *testing.T) {
	windowStart := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1"},
	}}
	set := &fakeSettings{system: level{bucket: "b", endpoint: "https://oss.example.com", cdn: "https://cdn.example.com", ok: true}}
	ctx := context.Background()

	first := newAccess(t, res, set, windowStart)
	a, err := first.Sign(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	// One second later is still the same window (ttl/4 = 15 minutes).
	later := newAccess(t, res, set, windowStart.Add(time.Second))
	b, err := later.Sign(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if a.URL != b.URL {
		t.Fatalf("URL changed inside one window:\n%s\n%s", a.URL, b.URL)
	}
	// The legacy fallback level carries no explicit CDN auth mode yet, so its
	// configured CDN base is not treated as a fronted CDN; the endpoint wins.
	if !strings.HasPrefix(a.URL, "https://oss.example.com/b/objects/u1/k1?d=") {
		t.Fatalf("url = %s", a.URL)
	}

	nextWindow := newAccess(t, res, set, windowStart.Add(15*time.Minute))
	c, err := nextWindow.Sign(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if c.URL == a.URL {
		t.Fatal("URL did not change across signing windows")
	}
	if got := nonNilExpiry(t, c); !got.Equal(windowStart.Add(15*time.Minute + time.Hour)) {
		t.Fatalf("expiry = %v", got)
	}
}

// The browser read URL and the provider read URL are two audiences with two
// lifetimes: Sign follows the access resolver, SignForProvider the provider
// resolver, and both keep the ttl/divisor signing window.
func TestSign_AudienceLifetimesComeFromTheirOwnResolver(t *testing.T) {
	windowStart := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1"},
	}}
	set := &fakeSettings{system: level{bucket: "b", endpoint: "https://oss.example.com", ok: true}}
	inner, err := New(Deps{
		Resources:      res,
		Resolver:       &fakeResolver{backend: api.LocationBackend{Legacy: true}},
		StorageSetting: set.StorageSetting,
		System:         set.System,
		Now:            func() time.Time { return windowStart },
		SealKey:        sealKey(),
		TTL:            fixedTTL(time.Hour),
		ProviderTTL:    fixedTTL(2 * time.Hour),
		Divisor:        4,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	ctx := context.Background()
	browser, err := inner.Sign(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	provider, err := inner.SignForProvider(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("sign for provider: %v", err)
	}
	if got := nonNilExpiry(t, browser); !got.Equal(windowStart.Add(time.Hour)) {
		t.Fatalf("browser expiry = %v, want the access lifetime", got)
	}
	if got := nonNilExpiry(t, provider); !got.Equal(windowStart.Add(2 * time.Hour)) {
		t.Fatalf("provider expiry = %v, want the provider lifetime", got)
	}
	if browser.URL == provider.URL {
		t.Fatal("both audiences share one signed URL despite different lifetimes")
	}
}

// An unwired lifetime resolver keeps the assets policy defaults taken from api,
// never a third hand-written caliber.
func TestSign_UnwiredLifetimesKeepThePolicyDefaults(t *testing.T) {
	windowStart := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1"},
	}}
	set := &fakeSettings{system: level{bucket: "b", endpoint: "https://oss.example.com", ok: true}}
	inner, err := New(Deps{
		Resources:      res,
		Resolver:       &fakeResolver{backend: api.LocationBackend{Legacy: true}},
		StorageSetting: set.StorageSetting,
		System:         set.System,
		Now:            func() time.Time { return windowStart },
		SealKey:        sealKey(),
		Divisor:        4,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	ctx := context.Background()
	browser, err := inner.Sign(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	provider, err := inner.SignForProvider(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("sign for provider: %v", err)
	}
	wantBrowser := windowStart.Add(time.Duration(api.DefaultAccessURLTTLSeconds) * time.Second)
	if got := nonNilExpiry(t, browser); !got.Equal(wantBrowser) {
		t.Fatalf("browser expiry = %v, want %v", got, wantBrowser)
	}
	wantProvider := windowStart.Add(time.Duration(api.DefaultProviderAccessURLTTLSeconds) * time.Second)
	if got := nonNilExpiry(t, provider); !got.Equal(wantProvider) {
		t.Fatalf("provider expiry = %v, want %v", got, wantProvider)
	}
}

// A resolver that answers a non-positive lifetime (the shape of a failed policy
// read surfaced as zero) keeps the default instead of minting an already
// expired URL.
func TestSign_NonPositiveLifetimeFallsBackToTheDefault(t *testing.T) {
	windowStart := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1"},
	}}
	set := &fakeSettings{system: level{bucket: "b", endpoint: "https://oss.example.com", ok: true}}
	inner, err := New(Deps{
		Resources:      res,
		Resolver:       &fakeResolver{backend: api.LocationBackend{Legacy: true}},
		StorageSetting: set.StorageSetting,
		System:         set.System,
		Now:            func() time.Time { return windowStart },
		SealKey:        sealKey(),
		TTL:            fixedTTL(0),
		ProviderTTL:    fixedTTL(-time.Second),
		Divisor:        4,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	ctx := context.Background()
	browser, err := inner.Sign(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	provider, err := inner.SignForProvider(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("sign for provider: %v", err)
	}
	if got := nonNilExpiry(t, browser); !got.Equal(windowStart.Add(time.Duration(api.DefaultAccessURLTTLSeconds) * time.Second)) {
		t.Fatalf("browser expiry = %v, want the access default", got)
	}
	if got := nonNilExpiry(t, provider); !got.Equal(windowStart.Add(time.Duration(api.DefaultProviderAccessURLTTLSeconds) * time.Second)) {
		t.Fatalf("provider expiry = %v, want the provider default", got)
	}
}

func TestSign_RejectsForeignResource(t *testing.T) {
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "owner", ObjectKey: "objects/owner/k1"},
	}}
	set := &fakeSettings{system: level{bucket: "b", endpoint: "https://oss", ok: true}}
	inner := newAccess(t, res, set, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	_, err := inner.Sign(context.Background(), "intruder", "r1", "file")
	if !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestSign_ClearsCDNWhenLevelsDisagree(t *testing.T) {
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1"},
	}}
	set := &fakeSettings{
		storage: level{bucket: "b1", endpoint: "https://oss-1", cdn: "https://cdn-1", ok: true},
		system:  level{bucket: "b2", endpoint: "https://oss-2", cdn: "https://cdn-2", ok: true},
	}
	inner := newAccess(t, res, set, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	got, err := inner.Sign(context.Background(), "u1", "r1", "file")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if strings.Contains(got.URL, "cdn-1") {
		t.Fatalf("inconsistent location kept a CDN base: %s", got.URL)
	}
	if !strings.HasPrefix(got.URL, "https://oss-1/b1/objects/u1/k1?d=") {
		t.Fatalf("url = %s", got.URL)
	}
}

func TestSealAndOpen_RoundTripAndTamper(t *testing.T) {
	inner := newAccess(t, &fakeResources{}, &fakeSettings{}, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	want := Descriptor{ResourceID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1", Mode: "file", ExpiresAt: time.Unix(1_800_000_000, 0).UTC()}
	token, err := inner.Seal(want)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	again, err := inner.Seal(want)
	if err != nil {
		t.Fatalf("seal twice: %v", err)
	}
	if token != again {
		t.Fatal("seal is not deterministic")
	}
	got, err := inner.Open(token)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if got.ResourceID != want.ResourceID || got.ObjectKey != want.ObjectKey || !got.ExpiresAt.Equal(want.ExpiresAt) {
		t.Fatalf("round trip = %+v", got)
	}
	tampered := token[:len(token)-1] + flip(token[len(token)-1])
	if _, err := inner.Open(tampered); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("tampered token accepted: %v", err)
	}
}

func flip(b byte) string {
	if b == 'A' {
		return "B"
	}
	return "A"
}

func TestSign_RejectsUnknownModeAndMissingPlayback(t *testing.T) {
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1"},
	}}
	set := &fakeSettings{system: level{bucket: "b", endpoint: "https://oss", ok: true}}
	inner := newAccess(t, res, set, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	ctx := context.Background()
	if _, err := inner.Sign(ctx, "u1", "r1", "raw"); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("unknown mode accepted: %v", err)
	}
	if _, err := inner.Sign(ctx, "u1", "r1", "playback"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing playback object accepted: %v", err)
	}
}

// D12: Slice 1 has no user storage-history source, so the second level is
// deleted. The fallback that remains is StorageSetting -> System; this replaces
// the planned three-level test.
func TestStorageLookup_TwoLevels(t *testing.T) {
	windowStart := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1"},
	}}
	ctx := context.Background()

	// Level 1 (the storage setting) wins over the system default.
	both := &fakeSettings{
		storage: level{bucket: "b1", endpoint: "https://oss-1.example.com", cdn: "https://cdn-1.example.com", ok: true},
		system:  level{bucket: "b2", endpoint: "https://oss-2.example.com", cdn: "https://cdn-2.example.com", ok: true},
	}
	first := newAccess(t, res, both, windowStart)
	got, err := first.Sign(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("sign with storage setting: %v", err)
	}
	// The two configured levels disagree about the location, so the CDN base of
	// the storage setting is cleared and its endpoint/bucket wins.
	if !strings.HasPrefix(got.URL, "https://oss-1.example.com/b1/objects/u1/k1?d=") {
		t.Fatalf("storage setting not preferred: %s", got.URL)
	}

	// Level 1 absent: the system default is the fallback.
	systemOnly := &fakeSettings{
		system: level{bucket: "b2", endpoint: "https://oss-2.example.com", cdn: "https://cdn-2.example.com", ok: true},
	}
	second := newAccess(t, res, systemOnly, windowStart)
	got, err = second.Sign(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("sign with system setting: %v", err)
	}
	if !strings.HasPrefix(got.URL, "https://oss-2.example.com/b2/objects/u1/k1?d=") {
		t.Fatalf("system level not used: %s", got.URL)
	}

	// No level configured at all: fail closed with ErrNotFound.
	none := newAccess(t, res, &fakeSettings{}, windowStart)
	if _, err := none.Sign(ctx, "u1", "r1", "file"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("no storage level configured: want ErrNotFound, got %v", err)
	}
}

// The storage profile lookup is not a user lookup. StorageSetting takes a
// storage profile id (assembly prefixes "storage.setting.<id>"); Slice 1 has no
// per-user history and no profile selection, so resolve must query the empty
// id rather than the caller's user id, and the system default is what applies.
func TestSign_StorageProfileLookupIsNotKeyedByUserID(t *testing.T) {
	windowStart := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1"},
	}}
	lookups := 0
	gotID := "unset"
	storage := func(_ context.Context, id string) (string, string, string, bool, error) {
		lookups++
		gotID = id
		if id == "u1" {
			// A profile named like the user must never be chosen implicitly.
			return "user-profile", "https://oss-profile.example.com", "", true, nil
		}
		return "", "", "", false, nil
	}
	system := func(_ context.Context) (string, string, string, bool, error) {
		return "system-bucket", "https://oss-system.example.com", "", true, nil
	}
	inner, err := New(Deps{
		Resources:      res,
		Resolver:       &fakeResolver{backend: api.LocationBackend{Legacy: true}},
		StorageSetting: storage,
		System:         system,
		Now:            func() time.Time { return windowStart },
		SealKey:        sealKey(),
		TTL:            fixedTTL(time.Hour),
		Divisor:        4,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	got, err := inner.Sign(context.Background(), "u1", "r1", "file")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if lookups != 1 || gotID != "" {
		t.Fatalf("storage profile lookup id = %q after %d lookups, want one lookup with the empty id (never the user id)", gotID, lookups)
	}
	if !strings.HasPrefix(got.URL, "https://oss-system.example.com/system-bucket/objects/u1/k1?d=") {
		t.Fatalf("url = %s, want the system default", got.URL)
	}
}

// boundObjects is the non-nil object handle the access resolver returns for a
// bound snapshot; Sign only carries its placement facts, it never calls the
// handle from the access invariant.
type boundObjects struct{}

func (boundObjects) Put(context.Context, string, []byte) error    { return nil }
func (boundObjects) Read(context.Context, string) ([]byte, error) { return nil, nil }
func (boundObjects) Delete(context.Context, string) error         { return nil }
func (boundObjects) Join(context.Context, string, []string) error { return nil }
func (boundObjects) ReadHead(context.Context, string, int64) ([]byte, error) {
	return nil, nil
}
func (boundObjects) Verify(context.Context, string, []byte) (bool, string, int64, error) {
	return false, "", 0, nil
}
func (boundObjects) ReadStream(_ context.Context, _ string, start, length int64) (io.ReadCloser, int64, error) {
	lastStreamStart, lastStreamLength = start, length
	return io.NopCloser(strings.NewReader("stream-bytes")), 13, nil
}

var lastStreamStart, lastStreamLength int64

// A resource bound to location A signs through A's own placement facts; the
// current-default setting lookup is not consulted for its coordinates.
func TestSign_BoundBackendSignsWithItsOwnPlacement(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1", StorageLocation: "object_storage", StorageLocID: "loc-a"},
	}}
	set := &fakeSettings{}
	inner, err := New(Deps{
		Resources: res,
		Resolver: &fakeResolver{backend: api.LocationBackend{
			Objects:     boundObjects{},
			Bucket:      "media-a",
			Endpoint:    "https://oss-a.example.com",
			CDNBaseURL:  "https://cdn-a.example.com",
			CDNAuthMode: "public",
		}},
		StorageSetting: set.StorageSetting,
		System:         set.System,
		Now:            func() time.Time { return now },
		SealKey:        sealKey(),
		TTL:            fixedTTL(time.Hour),
		Divisor:        4,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	got, err := inner.Sign(context.Background(), "u1", "r1", "file")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if !strings.HasPrefix(got.URL, "https://cdn-a.example.com/objects/u1/r1?d=") {
		t.Fatalf("url = %s, want the bound placement with its CDN", got.URL)
	}
}

// A legacy unbound resource that keeps a permanent public URL recorded on its
// facts row returns that stored direct link for both audiences, mirroring the
// old site's `publicUrl || signed/proxied URL` order. The link carries no
// signing token and no expiry (ExpiresAt stays nil, not a zero time).
func TestSign_LegacyPublicURLIsTheDirectLinkFallback(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1", PublicURL: "https://cdn.example.com/permanent/r1"},
	}}
	// The system default is configured but must not be consulted for the direct
	// link: the stored public URL wins over the current-default signed proxy.
	set := &fakeSettings{system: level{bucket: "b", endpoint: "https://oss.example.com", ok: true}}
	inner := newAccess(t, res, set, now)
	ctx := context.Background()

	browser, err := inner.Sign(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if browser.URL != "https://cdn.example.com/permanent/r1" {
		t.Fatalf("browser URL = %q, want the stored public link", browser.URL)
	}
	if strings.Contains(browser.URL, "?d=") {
		t.Fatalf("direct link must not carry a signing token: %s", browser.URL)
	}
	if browser.ExpiresAt != nil {
		t.Fatalf("direct link expiry = %v, want nil (permanent)", *browser.ExpiresAt)
	}

	provider, err := inner.SignForProvider(ctx, "u1", "r1", "file")
	if err != nil {
		t.Fatalf("sign for provider: %v", err)
	}
	if provider.URL != "https://cdn.example.com/permanent/r1" {
		t.Fatalf("provider URL = %q, want the stored public link", provider.URL)
	}
	if provider.ExpiresAt != nil {
		t.Fatalf("provider direct link expiry = %v, want nil (permanent)", *provider.ExpiresAt)
	}
}

// A bound backend always wins over the recorded public URL: its own placement
// facts produce the signed URL, and the frozen facts direct link is not leaked.
func TestSign_BoundBackendIgnoresRecordedPublicURL(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1", StorageLocID: "loc-a",
			PublicURL: "https://cdn.example.com/legacy/r1"},
	}}
	inner, err := New(Deps{
		Resources: res,
		Resolver: &fakeResolver{backend: api.LocationBackend{
			Objects:     boundObjects{},
			Bucket:      "media-a",
			Endpoint:    "https://oss-a.example.com",
			CDNBaseURL:  "https://cdn-a.example.com",
			CDNAuthMode: "public",
		}},
		StorageSetting: func(context.Context, string) (string, string, string, bool, error) {
			return "", "", "", false, nil
		},
		System: func(context.Context) (string, string, string, bool, error) {
			return "", "", "", false, nil
		},
		Now:     func() time.Time { return now },
		SealKey: sealKey(),
		TTL:     fixedTTL(time.Hour),
		Divisor: 4,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	got, err := inner.Sign(context.Background(), "u1", "r1", "file")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if strings.Contains(got.URL, "legacy/r1") {
		t.Fatalf("bound signed URL leaked the recorded public link: %s", got.URL)
	}
	if !strings.HasPrefix(got.URL, "https://cdn-a.example.com/objects/u1/r1?d=") {
		t.Fatalf("url = %s, want the bound placement with its CDN", got.URL)
	}
}

// A legacy resource with no recorded public URL keeps the existing Storage
// Setting -> System fallback; an empty facts URL must not short-circuit to a
// fabricated link.
func TestSign_LegacyWithoutPublicURLKeepsSystemFallback(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1"},
	}}
	set := &fakeSettings{system: level{bucket: "b", endpoint: "https://oss.example.com", ok: true}}
	inner := newAccess(t, res, set, now)
	got, err := inner.Sign(context.Background(), "u1", "r1", "file")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if !strings.HasPrefix(got.URL, "https://oss.example.com/b/objects/u1/r1?d=") {
		t.Fatalf("url = %s, want the system fallback", got.URL)
	}
}

// A location that cannot be resolved fails the sign call with the classified
// error; it never silently falls back to the current provider's coordinates.
func TestSign_FailsClosedWhenLocationResolutionFails(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1", StorageLocation: "object_storage", StorageLocID: "loc-a"},
	}}
	set := &fakeSettings{}
	inner, err := New(Deps{
		Resources:      res,
		Resolver:       &fakeResolver{err: api.ErrLocationUnavailable},
		StorageSetting: set.StorageSetting,
		System:         set.System,
		Now:            func() time.Time { return now },
		SealKey:        sealKey(),
		TTL:            fixedTTL(time.Hour),
		Divisor:        4,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := inner.Sign(context.Background(), "u1", "r1", "file"); !errors.Is(err, api.ErrLocationUnavailable) {
		t.Fatalf("sign = %v, want ErrLocationUnavailable", err)
	}
}

// plainObjects implements the Objects port without the streaming extension; a
// backend like this must fail closed on ReadStream instead of loading the
// whole object into memory.
type plainObjects struct{}

func (plainObjects) Put(context.Context, string, []byte) error    { return nil }
func (plainObjects) Read(context.Context, string) ([]byte, error) { return nil, nil }
func (plainObjects) Delete(context.Context, string) error         { return nil }
func (plainObjects) Join(context.Context, string, []string) error { return nil }
func (plainObjects) ReadHead(context.Context, string, int64) ([]byte, error) {
	return nil, nil
}
func (plainObjects) Verify(context.Context, string, []byte) (bool, string, int64, error) {
	return false, "", 0, nil
}

func TestReadStream_OpensBackendStream(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1", StorageLocation: "object_storage", StorageLocID: "loc-a"},
	}}
	inner, err := New(Deps{
		Resources: res,
		Resolver:  &fakeResolver{backend: api.LocationBackend{Objects: boundObjects{}, CDNAuthMode: "public"}},
		StorageSetting: func(context.Context, string) (string, string, string, bool, error) {
			return "", "", "", false, nil
		},
		System: func(context.Context) (string, string, string, bool, error) {
			return "", "", "", false, nil
		},
		Now:     func() time.Time { return now },
		SealKey: sealKey(),
		TTL:     fixedTTL(time.Hour),
		Divisor: 4,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	handle, err := inner.ReadStream(context.Background(), "u1", "r1", "file")
	if err != nil {
		t.Fatalf("read stream: %v", err)
	}
	defer handle.ReadCloser.Close()
	if handle.Size != 13 {
		t.Fatalf("size = %d", handle.Size)
	}
	body, err := io.ReadAll(handle.ReadCloser)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if string(body) != "stream-bytes" {
		t.Fatalf("body = %q", body)
	}
}

func TestReadStreamRange_ForwardsResolvedBounds(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1", StorageLocation: "object_storage", StorageLocID: "loc-a"},
	}}
	inner, err := New(Deps{
		Resources: res,
		Resolver:  &fakeResolver{backend: api.LocationBackend{Objects: boundObjects{}, CDNAuthMode: "public"}},
		StorageSetting: func(context.Context, string) (string, string, string, bool, error) {
			return "", "", "", false, nil
		},
		System: func(context.Context) (string, string, string, bool, error) {
			return "", "", "", false, nil
		},
		Now:     func() time.Time { return now },
		SealKey: sealKey(),
		TTL:     fixedTTL(time.Hour),
		Divisor: 4,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	handle, err := inner.ReadStreamRange(context.Background(), "u1", "r1", "file", 20, 100)
	if err != nil {
		t.Fatalf("read stream range: %v", err)
	}
	defer handle.ReadCloser.Close()
	if lastStreamStart != 20 || lastStreamLength != 100 {
		t.Fatalf("stream bounds = (%d, %d), want (20, 100)", lastStreamStart, lastStreamLength)
	}
}

func TestReadStream_FailsClosedWhenBackendCannotStream(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/r1", StorageLocation: "object_storage", StorageLocID: "loc-a"},
	}}
	inner, err := New(Deps{
		Resources: res,
		Resolver:  &fakeResolver{backend: api.LocationBackend{Objects: plainObjects{}}},
		StorageSetting: func(context.Context, string) (string, string, string, bool, error) {
			return "", "", "", false, nil
		},
		System: func(context.Context) (string, string, string, bool, error) {
			return "", "", "", false, nil
		},
		Now:     func() time.Time { return now },
		SealKey: sealKey(),
		TTL:     fixedTTL(time.Hour),
		Divisor: 4,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := inner.ReadStream(context.Background(), "u1", "r1", "file"); !errors.Is(err, api.ErrLocationUnavailable) {
		t.Fatalf("read stream = %v, want ErrLocationUnavailable", err)
	}
}

func TestSign_RequireCDNRefusesOriginFallback(t *testing.T) {
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1", StorageLocation: "object_storage", StorageLocID: "loc-a"},
	}}
	inner, err := New(Deps{
		Resources: res,
		Resolver: &fakeResolver{backend: api.LocationBackend{
			Objects: boundObjects{}, Endpoint: "https://oss.example.com", RequireCDN: true,
		}},
		StorageSetting: func(context.Context, string) (string, string, string, bool, error) {
			return "", "", "", false, nil
		},
		System: func(context.Context) (string, string, string, bool, error) {
			return "", "", "", false, nil
		},
		Now:     time.Now,
		SealKey: sealKey(),
		TTL:     fixedTTL(time.Hour),
		Divisor: 4,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := inner.Sign(context.Background(), "u1", "r1", "file"); !errors.Is(err, api.ErrLocationUnavailable) {
		t.Fatalf("sign = %v, want ErrLocationUnavailable", err)
	}
}

func TestSign_QiniuModeRejectedOnOtherProvider(t *testing.T) {
	res := &fakeResources{rows: map[string]api.Resource{
		"r1": {ID: "r1", UserID: "u1", ObjectKey: "objects/u1/k1"},
	}}
	inner, err := New(Deps{
		Resources: res,
		Resolver: &fakeResolver{backend: api.LocationBackend{
			Objects: boundObjects{}, Provider: "aliyun", CDNBaseURL: "https://cdn.example.com", CDNAuthMode: "qiniu",
		}},
		StorageSetting: func(context.Context, string) (string, string, string, bool, error) {
			return "", "", "", false, nil
		},
		System: func(context.Context) (string, string, string, bool, error) {
			return "", "", "", false, nil
		},
		Now:     time.Now,
		SealKey: sealKey(),
		TTL:     fixedTTL(time.Hour),
		Divisor: 4,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := inner.Sign(context.Background(), "u1", "r1", "file"); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("sign = %v, want ErrInvalidInput", err)
	}
}
