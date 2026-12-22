package assets

// Self-check probe behaviour tests: the local backend reports skipped instead of
// a remote round-trip verdict, the sliding-window rate limit maps to ErrInvalidInput,
// a backing-store failure carries its classified reason, and the ok / read-back
// mismatch verdicts keep their stable reason tokens.

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/api/contracttest"
)

type probeObjects struct {
	local       bool
	verifyErr   error
	verifyOK    bool
	reason      string
	verifyCalls int
}

func (p *probeObjects) Put(context.Context, string, []byte) error { return nil }
func (p *probeObjects) Read(context.Context, string) ([]byte, error) { return nil, nil }
func (p *probeObjects) Delete(context.Context, string) error          { return nil }
func (p *probeObjects) Join(context.Context, string, []string) error { return nil }
func (p *probeObjects) ReadHead(context.Context, string, int64) ([]byte, error) {
	return nil, nil
}
func (p *probeObjects) Verify(_ context.Context, _ string, sample []byte) (bool, string, int64, error) {
	p.verifyCalls++
	if p.verifyErr != nil {
		return false, "", 0, p.verifyErr
	}
	return p.verifyOK, "probe-digest", int64(len(sample)), nil
}

// Optional marker methods the capability duck-types without importing the driver.
func (p *probeObjects) IsLocalBackend() bool          { return p.local }
func (p *probeObjects) ClassifyReason(error) string  { return p.reason }

type probeKV struct {
	counts map[string]int64
	force  int64 // non-zero: every Incr returns this count
	err    error
}

func (k *probeKV) Incr(_ context.Context, key string, delta int64, _ time.Duration) (int64, error) {
	if k.err != nil {
		return 0, k.err
	}
	if k.force != 0 {
		return k.force, nil
	}
	k.counts[key] += delta
	return k.counts[key], nil
}
func (k *probeKV) Get(_ context.Context, key string) (int64, bool, error) {
	v, ok := k.counts[key]
	return v, ok, nil
}
func (k *probeKV) Del(_ context.Context, _ ...string) error { return nil }

func newProbeModule(t *testing.T, objects *probeObjects, kv *probeKV) *Module {
	t.Helper()
	_, deps := contracttest.NewFake()
	m, err := New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	m.objects = objects
	m.kv = kv
	return m
}

func TestProbe_LocalBackendReportsSkipped(t *testing.T) {
	ctx := context.Background()
	objects := &probeObjects{local: true}
	kv := &probeKV{counts: map[string]int64{}}
	m := newProbeModule(t, objects, kv)

	result, err := m.TestPlatformStorage(ctx)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if result.OK {
		t.Fatalf("local probe = OK, want skipped verdict")
	}
	if result.Reason != api.StorageProbeSkipped {
		t.Fatalf("reason = %q, want %q", result.Reason, api.StorageProbeSkipped)
	}
	if result.Message == "" {
		t.Fatal("skipped probe must carry a human-readable message")
	}
	if objects.verifyCalls != 0 {
		t.Fatalf("local probe ran Verify %d times, want 0", objects.verifyCalls)
	}
}

func TestProbe_RateLimitedMapsToInvalidInput(t *testing.T) {
	ctx := context.Background()
	objects := &probeObjects{verifyOK: true}
	// The seventh call in the window is over the 6-per-minute limit.
	kv := &probeKV{counts: map[string]int64{}, force: 7}
	m := newProbeModule(t, objects, kv)

	_, err := m.TestPlatformStorage(ctx)
	if !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("err = %v, want ErrInvalidInput", err)
	}
	if objects.verifyCalls != 0 {
		t.Fatalf("rate-limited probe ran Verify %d times, want 0", objects.verifyCalls)
	}
}

func TestProbe_FailureCarriesClassifiedReason(t *testing.T) {
	ctx := context.Background()
	objects := &probeObjects{
		verifyErr: errors.New("AccessDenied: invalid key"),
		reason:    api.StorageProbeCredentialsInvalid,
	}
	kv := &probeKV{counts: map[string]int64{}}
	m := newProbeModule(t, objects, kv)

	_, err := m.TestPlatformStorage(ctx)
	if !errors.Is(err, api.ErrStorageConnectionFailed) {
		t.Fatalf("err = %v, want ErrStorageConnectionFailed", err)
	}
	if !contains(err.Error(), api.StorageProbeCredentialsInvalid) {
		t.Fatalf("error %q does not carry reason %q", err.Error(), api.StorageProbeCredentialsInvalid)
	}
}

func TestProbe_VerifyOkAndMismatchVerdicts(t *testing.T) {
	ctx := context.Background()

	okObjects := &probeObjects{verifyOK: true}
	okKV := &probeKV{counts: map[string]int64{}}
	ok := newProbeModule(t, okObjects, okKV)
	result, err := ok.TestPlatformStorage(ctx)
	if err != nil {
		t.Fatalf("ok probe: %v", err)
	}
	if !result.OK || result.Reason != api.StorageProbeOK || result.Digest == "" || result.Bytes <= 0 {
		t.Fatalf("ok verdict = %+v", result)
	}

	mismatchObjects := &probeObjects{verifyOK: false}
	mismatchKV := &probeKV{counts: map[string]int64{}}
	mismatch := newProbeModule(t, mismatchObjects, mismatchKV)
	mismatchResult, err := mismatch.TestPlatformStorage(ctx)
	if err != nil {
		t.Fatalf("mismatch probe: %v", err)
	}
	if mismatchResult.OK || mismatchResult.Reason != api.StorageProbeReadBackMismatch || mismatchResult.Message == "" {
		t.Fatalf("mismatch verdict = %+v", mismatchResult)
	}
}
