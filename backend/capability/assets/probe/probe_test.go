package probe

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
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
	return newProbeWith(t, lease, &fakeProbeRows{}, &fakeProbeObjects{files: map[string][]byte{}}, now, Limits{
		Timeout: 20 * time.Second, MaxDimension: 16384, MaxMoovSize: 128 << 20,
		MaxImageBytes: 32 << 20, RemoteHeadBytes: 8 << 20,
	})
}

func newProbeWith(t *testing.T, lease *fakeLease, rows *fakeProbeRows, objects *fakeProbeObjects, now time.Time, limits Limits) *T {
	t.Helper()
	inner, err := New(Deps{
		Lease:   lease,
		Rows:    rows,
		Objects: objects,
		Now:     func() time.Time { return now },
		Limits:  limits,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inner
}

type fakeProbeRows struct {
	mu        sync.Mutex
	rows      []api.Resource
	updated   []api.Resource
	listErr   error
	updateErr error
}

func (f *fakeProbeRows) ListProbeCandidates(_ context.Context, afterID string, limit int) ([]api.Resource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []api.Resource
	for _, row := range f.rows {
		if row.ID <= afterID || !row.ProbedAt.IsZero() || row.ObjectKey == "" || (row.Kind != "video" && row.Kind != "image") {
			continue
		}
		out = append(out, row)
		if limit > 0 && len(out) == limit {
			break
		}
	}
	return out, nil
}

func (f *fakeProbeRows) UpdateResourceProbe(_ context.Context, row api.Resource) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updateErr != nil {
		return f.updateErr
	}
	for i := range f.rows {
		if f.rows[i].ID == row.ID {
			f.rows[i] = row
			f.updated = append(f.updated, row)
			return nil
		}
	}
	return api.ErrNotFound
}

type fakeProbeObjects struct {
	mu         sync.Mutex
	files      map[string][]byte
	readCalls  int
	headLimits []int64
	returned   []int
}

func (f *fakeProbeObjects) Read(_ context.Context, path string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readCalls++
	data, ok := f.files[path]
	if !ok {
		return nil, api.ErrNotFound
	}
	return data, nil
}

func (f *fakeProbeObjects) ReadHead(_ context.Context, path string, limit int64) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if limit <= 0 {
		return nil, api.ErrInvalidInput
	}
	data, ok := f.files[path]
	if !ok {
		return nil, api.ErrNotFound
	}
	if int64(len(data)) > limit {
		data = data[:limit]
	}
	f.headLimits = append(f.headLimits, limit)
	f.returned = append(f.returned, len(data))
	return data, nil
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

// The backfill must really read candidates, probe the stored bytes and write the
// verdict back: a row whose codec/width/needs-transcode columns are still empty
// gets them from its own bytes, and a second sweep finds nothing left.
func TestBackfill_ProbesRowsAndUpdatesThem(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	rows := &fakeProbeRows{rows: []api.Resource{
		{ID: "r1", UserID: "u1", Kind: "video", ObjectKey: "v1", StorageLocation: "local"},
		{ID: "r2", UserID: "u1", Kind: "image", ObjectKey: "img1", StorageLocation: "local"},
	}}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 64, 48))); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	objects := &fakeProbeObjects{files: map[string][]byte{"v1": minimalMP4("hvc1"), "img1": pngBuf.Bytes()}}
	inner := newProbeWith(t, &fakeLease{acquired: true}, rows, objects, now, Limits{
		Timeout: 20 * time.Second, MaxDimension: 16384, MaxMoovSize: 128 << 20,
		MaxImageBytes: 32 << 20, RemoteHeadBytes: 8 << 20,
	})

	scanned, err := inner.Backfill(context.Background(), "instance-a")
	if err != nil || scanned != 2 {
		t.Fatalf("backfill = %d, %v; want 2 rows updated", scanned, err)
	}
	if len(rows.updated) != 2 {
		t.Fatalf("updated = %d, want 2", len(rows.updated))
	}
	video, imageRow := rows.rows[0], rows.rows[1]
	if video.VideoCodec != "hvc1" || video.Width != 640 || video.Height != 480 || !video.NeedsTranscode || video.ProbedAt.IsZero() {
		t.Fatalf("video row = %+v", video)
	}
	if video.FastStart != true || video.DurationMillis != 5000 {
		t.Fatalf("video flags = %+v", video)
	}
	if imageRow.Container != "image:png" || imageRow.Width != 64 || imageRow.Height != 48 || imageRow.ProbedAt.IsZero() {
		t.Fatalf("image row = %+v", imageRow)
	}
	// A second sweep has no unprobed candidate left and must not touch the rows.
	if again, err := inner.Backfill(context.Background(), "instance-a"); err != nil || again != 0 {
		t.Fatalf("second backfill = %d, %v; want 0", again, err)
	}
	// Another instance holding the lease skips the sweep entirely.
	rows.rows = append(rows.rows, api.Resource{ID: "r3", UserID: "u1", Kind: "video", ObjectKey: "v1"})
	other := newProbeWith(t, &fakeLease{acquired: false}, rows, objects, now, Limits{})
	if scanned, err := other.Backfill(context.Background(), "instance-b"); err != nil || scanned != 0 {
		t.Fatalf("lease held elsewhere = %d, %v", scanned, err)
	}
}

// A media failure is recorded on the row so the backfill does not retry the
// same corrupt bytes on every sweep.
func TestBackfill_RecordsDecodeFailureWithoutRetrying(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	rows := &fakeProbeRows{rows: []api.Resource{
		{ID: "r1", UserID: "u1", Kind: "video", ObjectKey: "bad", StorageLocation: "local"},
	}}
	objects := &fakeProbeObjects{files: map[string][]byte{"bad": []byte("not media bytes at all")}}
	inner := newProbeWith(t, &fakeLease{acquired: true}, rows, objects, now, Limits{})
	scanned, err := inner.Backfill(context.Background(), "instance-a")
	if err != nil || scanned != 0 {
		t.Fatalf("backfill = %d, %v; want 0 updated", scanned, err)
	}
	if len(rows.updated) != 1 || rows.updated[0].ProbeError == "" || rows.updated[0].ProbedAt.IsZero() {
		t.Fatalf("failure not recorded: %+v", rows.updated)
	}
	if again, err := inner.Backfill(context.Background(), "instance-a"); err != nil || again != 0 {
		t.Fatalf("second backfill = %d, %v; want 0", again, err)
	}
	if len(rows.updated) != 1 {
		t.Fatalf("corrupt row was retried: %d updates", len(rows.updated))
	}
}

// A read failure (storage temporarily unavailable) leaves the row unprobed so a
// later sweep can retry it.
func TestBackfill_LeavesAnUnreadableRowForARetry(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	rows := &fakeProbeRows{rows: []api.Resource{
		{ID: "r1", UserID: "u1", Kind: "video", ObjectKey: "missing", StorageLocation: "local"},
	}}
	inner := newProbeWith(t, &fakeLease{acquired: true}, rows, &fakeProbeObjects{files: map[string][]byte{}}, now, Limits{})
	if scanned, err := inner.Backfill(context.Background(), "instance-a"); err != nil || scanned != 0 {
		t.Fatalf("backfill = %d, %v; want 0", scanned, err)
	}
	if len(rows.updated) != 0 || !rows.rows[0].ProbedAt.IsZero() {
		t.Fatalf("unreadable row was stamped probed: %+v", rows.rows[0])
	}
}

// An object-storage row is probed from its head only: the faststart moov inside
// the head is enough, while the trailing mdat is never handed to the parser.
func TestBackfill_UsesTheRemoteHeadForObjectStorageRows(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	mp4 := minimalMP4("avc1")
	headLimit := int64(len(mp4) - 16) // covers ftyp+moov, cuts the trailing mdat
	rows := &fakeProbeRows{rows: []api.Resource{
		{ID: "r1", UserID: "u1", Kind: "video", ObjectKey: "remote", StorageLocation: "object_storage"},
	}}
	objects := &fakeProbeObjects{files: map[string][]byte{"remote": mp4}}
	inner := newProbeWith(t, &fakeLease{acquired: true}, rows, objects, now, Limits{
		Timeout: 20 * time.Second, MaxDimension: 16384, MaxMoovSize: 128 << 20,
		MaxImageBytes: 32 << 20, RemoteHeadBytes: headLimit,
	})
	scanned, err := inner.Backfill(context.Background(), "instance-a")
	if err != nil || scanned != 1 {
		t.Fatalf("backfill = %d, %v; want 1", scanned, err)
	}
	if got := rows.rows[0]; got.Width != 640 || got.Height != 480 || got.VideoCodec != "avc1" || !got.FastStart {
		t.Fatalf("remote head row = %+v", got)
	}
}

// TestProbe_ReadIsBounded: the backfill never calls the whole-object Read. It
// asks Objects.ReadHead for at most a per-kind budget: a local video is capped at
// MaxVideoReadBytes, an object-storage video at RemoteHeadBytes, an image at
// MaxImageBytes+1. An image above the ceiling is rejected without reading the
// rest of the file, and the bytes handed to the probe never exceed the limit.
func TestProbe_ReadIsBounded(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	const (
		imageCap  = int64(256)
		remoteCap = int64(512)
		videoCap  = int64(2048)
	)
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	// An oversized image: ReadHead must return only imageCap+1 bytes of it.
	oversized := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, make([]byte, 4096)...)
	// Videos whose on-disk size is far above the read budget.
	videoBytes := append(minimalMP4("avc1"), make([]byte, 8192)...)
	rows := &fakeProbeRows{rows: []api.Resource{
		{ID: "r-local-video", UserID: "u1", Kind: "video", ObjectKey: "lv", StorageLocation: "local"},
		{ID: "r-remote-video", UserID: "u1", Kind: "video", ObjectKey: "rv", StorageLocation: "object_storage"},
		{ID: "r-image", UserID: "u1", Kind: "image", ObjectKey: "img", StorageLocation: "local"},
		{ID: "r-big-image", UserID: "u1", Kind: "image", ObjectKey: "big", StorageLocation: "local"},
	}}
	objects := &fakeProbeObjects{files: map[string][]byte{
		"lv":  videoBytes,
		"rv":  videoBytes,
		"img": pngBuf.Bytes(),
		"big": oversized,
	}}
	inner := newProbeWith(t, &fakeLease{acquired: true}, rows, objects, now, Limits{
		Timeout: 20 * time.Second, MaxDimension: 16384, MaxMoovSize: 128 << 20,
		MaxImageBytes: imageCap, RemoteHeadBytes: remoteCap, MaxVideoReadBytes: videoCap,
	})
	scanned, err := inner.Backfill(context.Background(), "instance-a")
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if scanned != 3 {
		t.Fatalf("updated rows = %d, want 3 (two videos + small image; oversized image is an error)", scanned)
	}
	// The whole-object Read port must never be used by the probe backfill.
	if objects.readCalls != 0 {
		t.Fatalf("backfill called the whole-object Read %d time(s)", objects.readCalls)
	}
	wantLimits := []int64{videoCap, remoteCap, imageCap + 1, imageCap + 1}
	if len(objects.headLimits) != len(wantLimits) {
		t.Fatalf("ReadHead calls = %v, want limits %v", objects.headLimits, wantLimits)
	}
	for i, want := range wantLimits {
		if objects.headLimits[i] != want {
			t.Fatalf("ReadHead call %d limit = %d, want %d (all limits %v)", i, objects.headLimits[i], want, objects.headLimits)
		}
		if objects.returned[i] > int(want) {
			t.Fatalf("ReadHead call %d returned %d bytes, exceeding its limit %d", i, objects.returned[i], want)
		}
	}
	// The oversized image read only imageCap+1 bytes of its 4 KiB payload and was
	// recorded as a probe error, not silently accepted.
	if objects.returned[3] != int(imageCap+1) || objects.returned[3] >= len(oversized) {
		t.Fatalf("oversized image read %d of %d bytes, want a bounded %d", objects.returned[3], len(oversized), imageCap+1)
	}
	last := rows.rows[3]
	if last.ProbeError == "" || last.ProbedAt.IsZero() {
		t.Fatalf("oversized image was not recorded as a probe error: %+v", last)
	}
	// The bounded heads of the local/remote videos were still enough to probe.
	if got := rows.rows[0]; got.Width != 640 || got.VideoCodec != "avc1" {
		t.Fatalf("local video head not probed: %+v", got)
	}
	if got := rows.rows[1]; got.Width != 640 || got.VideoCodec != "avc1" {
		t.Fatalf("remote video head not probed: %+v", got)
	}
}

// isNotFound relies on errors.Is only: the classified sentinel matches through
// fmt/errors.Join wrapping, while nil and unrelated errors do not match.
func TestIsNotFound_MatchesTheSentinelThroughWrapping(t *testing.T) {
	if isNotFound(nil) {
		t.Fatal("nil reported not found")
	}
	if !isNotFound(api.ErrNotFound) {
		t.Fatal("the bare sentinel was not recognized")
	}
	if !isNotFound(fmt.Errorf("probe: read row: %w", api.ErrNotFound)) {
		t.Fatal("a wrapped sentinel was not recognized")
	}
	if !isNotFound(errors.Join(api.ErrNotFound, errors.New("detail"))) {
		t.Fatal("a joined sentinel was not recognized")
	}
	if isNotFound(errors.New("not found")) {
		t.Fatal("an unrelated error was reported not found")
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
