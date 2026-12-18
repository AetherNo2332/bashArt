package access

import (
	"context"
	"errors"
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

func newAccess(t *testing.T, res *fakeResources, set *fakeSettings, now time.Time) *T {
	t.Helper()
	inner, err := New(Deps{
		Resources:      res,
		StorageSetting: set.StorageSetting,
		System:         set.System,
		Now:            func() time.Time { return now },
		SealKey:        sealKey(),
		TTL:            time.Hour,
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
	if !strings.HasPrefix(a.URL, "https://cdn.example.com/objects/u1/k1?d=") {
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
	if !c.ExpiresAt.Equal(windowStart.Add(15*time.Minute + time.Hour)) {
		t.Fatalf("expiry = %v", c.ExpiresAt)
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
	if !strings.HasPrefix(got.URL, "https://cdn-2.example.com/objects/u1/k1?d=") {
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
		StorageSetting: storage,
		System:         system,
		Now:            func() time.Time { return windowStart },
		SealKey:        sealKey(),
		TTL:            time.Hour,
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
