package probe

import (
	"context"
	"encoding/binary"
	"errors"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

type fakeLease struct {
	mu       sync.Mutex
	acquired bool
	err      error
	attempts []string
}

func (f *fakeLease) TryAcquire(_ context.Context, key, owner string, _ time.Duration) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.attempts = append(f.attempts, key+"/"+owner)
	return f.acquired, f.err
}

func newProbe(t *testing.T, lease *fakeLease, now time.Time) *T {
	t.Helper()
	inner, err := New(Deps{
		Lease:  lease,
		Now:    func() time.Time { return now },
		Limits: Limits{Timeout: 20 * time.Second, MaxDimension: 16384, MaxMoovSize: 128 << 20},
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inner
}

func TestNew_RequiresLeaseAndClock(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("empty Deps accepted")
	}
	if _, err := New(Deps{Lease: &fakeLease{}}); err == nil {
		t.Fatal("missing clock accepted")
	}
}

func TestProbe_UsesTheInjectedLimits(t *testing.T) {
	inner := newProbe(t, &fakeLease{}, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	info, err := inner.Probe(minimalMP4("avc1"))
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if info.VideoCodec != "avc1" || info.NeedsTranscode {
		t.Fatalf("info = %+v", info)
	}
	info, err = inner.Probe(minimalMP4("hvc1"))
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if !info.NeedsTranscode {
		t.Fatalf("hevc not flagged for transcode: %+v", info)
	}
	if _, err := inner.Probe([]byte("nope")); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

// The backfill contract: without the distributed lease nothing is scanned.
func TestBackfill_SkipsWhenTheLeaseIsHeldElsewhere(t *testing.T) {
	lease := &fakeLease{acquired: false}
	inner := newProbe(t, lease, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	scanned, err := inner.Backfill(context.Background(), "instance-b")
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if scanned != 0 {
		t.Fatalf("scanned %d rows without the lease", scanned)
	}
	if len(lease.attempts) != 1 || lease.attempts[0] != "assets:backfill:probe/instance-b" {
		t.Fatalf("lease attempts = %v", lease.attempts)
	}
}

func TestBackfill_AcquiresTheLeaseAndStillDoesNotLoopInSlice1(t *testing.T) {
	lease := &fakeLease{acquired: true}
	inner := newProbe(t, lease, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	scanned, err := inner.Backfill(context.Background(), "instance-a")
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if scanned != 0 {
		t.Fatalf("slice 1 must not run the loop, scanned %d", scanned)
	}
	if len(lease.attempts) != 1 {
		t.Fatalf("lease attempts = %v", lease.attempts)
	}
}

func TestBackfill_WrapsLeaseFailure(t *testing.T) {
	lease := &fakeLease{err: errors.New("redis down")}
	inner := newProbe(t, lease, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	if _, err := inner.Backfill(context.Background(), "instance-a"); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("want ErrStoreUnavailable, got %v", err)
	}
}

func TestBackfill_RequiresOwner(t *testing.T) {
	inner := newProbe(t, &fakeLease{}, time.Now())
	if _, err := inner.Backfill(context.Background(), ""); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

// minimalMP4 builds ftyp + moov(mvhd, trak(tkhd, mdia(hdlr, minf(stbl(stsd)))))
// + mdat with the given video sample-entry type.
func minimalMP4(videoCodec string) []byte {
	u16 := func(v uint16) []byte { b := make([]byte, 2); binary.BigEndian.PutUint16(b, v); return b }
	u32 := func(v uint32) []byte { b := make([]byte, 4); binary.BigEndian.PutUint32(b, v); return b }
	box := func(typ string, parts ...[]byte) []byte {
		var body []byte
		for _, p := range parts {
			body = append(body, p...)
		}
		out := make([]byte, 8, 8+len(body))
		binary.BigEndian.PutUint32(out[:4], uint32(8+len(body)))
		copy(out[4:8], typ)
		return append(out, body...)
	}
	mvhd := make([]byte, 100)
	binary.BigEndian.PutUint32(mvhd[12:16], 1000)
	binary.BigEndian.PutUint32(mvhd[16:20], 5000)
	tkhd := make([]byte, 84)
	binary.BigEndian.PutUint32(tkhd[76:80], uint32(640)<<16)
	binary.BigEndian.PutUint32(tkhd[80:84], uint32(480)<<16)
	hdlr := make([]byte, 12)
	copy(hdlr[8:12], "vide")
	entryPayload := make([]byte, 78)
	copy(entryPayload[24:26], u16(640))
	copy(entryPayload[26:28], u16(480))
	stsdBody := append([]byte{0, 0, 0, 0}, u32(1)...)
	stsdBody = append(stsdBody, box(videoCodec, entryPayload)...)
	moov := box("moov",
		box("mvhd", mvhd),
		box("trak", box("tkhd", tkhd), box("mdia", box("hdlr", hdlr), box("minf", box("stbl", box("stsd", stsdBody))))),
	)
	out := box("ftyp", []byte("isom"), u32(0), []byte("isom"))
	out = append(out, moov...)
	return append(out, box("mdat", make([]byte, 32))...)
}
