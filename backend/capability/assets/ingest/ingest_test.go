package ingest

import (
	"context"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/ingest/internal"
)

// fakeStore is a zero-IO implementation of every ingest port, including the
// injected storagequota admission port the write paths call before moving bytes.
type fakeStore struct {
	mu           sync.Mutex
	sessions     map[string]api.ChunkState
	resources    map[string]api.Resource
	reservations map[string]api.Reservation
	used         map[string]int64
	quotaErr     error
	insertErr    error
	putErr       error
	deleteCalls  []string

	activePlacement api.LocationPlacement
	hasPlacement    bool
	placementErr    error
}

// ActivePlatformLocation is the narrow location resolver the ingest path binds
// new resources through.
func (f *fakeStore) ActivePlatformLocation(_ context.Context) (api.LocationPlacement, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.placementErr != nil {
		return api.LocationPlacement{}, false, f.placementErr
	}
	return f.activePlacement, f.hasPlacement, nil
}

func key(userID, uploadKey string) string { return userID + "|" + uploadKey }

// Status reports the in-memory quota read model the fake tracks for one user.
func (f *fakeStore) Status(_ context.Context, userID string) (api.QuotaStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var reserved int64
	for _, res := range f.reservations {
		if res.UserID == userID {
			reserved += res.Size
		}
	}
	return api.QuotaStatus{UserID: userID, UsedBytes: f.used[userID], ReservedBytes: reserved}, nil
}

// ReserveUpload records one reservation idempotently on (user_id, upload_key).
func (f *fakeStore) ReserveUpload(_ context.Context, req api.UploadReserveRequest) (api.Reservation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.quotaErr != nil {
		return api.Reservation{}, f.quotaErr
	}
	key := key(req.UserID, req.UploadKey)
	if existing, ok := f.reservations[key]; ok {
		return existing, nil
	}
	if f.reservations == nil {
		f.reservations = map[string]api.Reservation{}
	}
	res := api.Reservation{
		ID:        "res-" + req.UploadKey,
		UserID:    req.UserID,
		UploadKey: req.UploadKey,
		Size:      req.SizeBytes,
		Day:       "2026-12-14",
		ExpiresAt: time.Now().Add(time.Hour),
	}
	f.reservations[key] = res
	return res, nil
}

// CommitUpload consumes the reservation and adds sizeBytes to the used counter.
func (f *fakeStore) CommitUpload(_ context.Context, userID, uploadKey string, sizeBytes int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.reservations, key(userID, uploadKey))
	if f.used == nil {
		f.used = map[string]int64{}
	}
	f.used[userID] += sizeBytes
	return nil
}

// ReleaseUpload drops the reservation of one upload identity; absent is a no-op.
func (f *fakeStore) ReleaseUpload(_ context.Context, userID, uploadKey string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.reservations, key(userID, uploadKey))
	return nil
}

func (f *fakeStore) Session(_ context.Context, userID, uploadKey string) (api.ChunkState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.sessions[key(userID, uploadKey)]
	if !ok {
		return api.ChunkState{}, api.ErrNotFound
	}
	return s, nil
}

func (f *fakeStore) InsertSession(_ context.Context, s api.ChunkState) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.insertErr != nil {
		return f.insertErr
	}
	if f.sessions == nil {
		f.sessions = map[string]api.ChunkState{}
	}
	if _, exists := f.sessions[key(s.UserID, s.UploadKey)]; exists {
		return errors.New("unique violation")
	}
	f.sessions[key(s.UserID, s.UploadKey)] = s
	return nil
}

func (f *fakeStore) UpdateSessionParts(_ context.Context, sessionID string, parts []int32, partSizes map[int32]int64, received int64, status string, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, s := range f.sessions {
		if s.SessionID != sessionID {
			continue
		}
		s.Parts = append([]int32{}, parts...)
		s.PartSizes = clonePartSizes(partSizes)
		s.ReceivedBytes = received
		s.Status = status
		s.ExpiresAt = now.Add(90 * time.Minute)
		f.sessions[k] = s
		return nil
	}
	return api.ErrNotFound
}

func clonePartSizes(sizes map[int32]int64) map[int32]int64 {
	if sizes == nil {
		return nil
	}
	out := make(map[int32]int64, len(sizes))
	for index, size := range sizes {
		out[index] = size
	}
	return out
}

func (f *fakeStore) ActiveSessionCount(_ context.Context, userID string, now time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := 0
	for _, s := range f.sessions {
		if s.UserID == userID && s.ExpiresAt.After(now) {
			count++
		}
	}
	return count, nil
}

// DeleteSession removes one chunk session row.
func (f *fakeStore) DeleteSession(_ context.Context, sessionID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteCalls = append(f.deleteCalls, sessionID)
	for k, s := range f.sessions {
		if s.SessionID == sessionID {
			delete(f.sessions, k)
			return nil
		}
	}
	return nil
}

// CommitResource inserts the resource row. The used-counter move and
// reservation consumption follow through the quota port, not this row fake.
func (f *fakeStore) CommitResource(_ context.Context, r api.Resource, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.insertErr != nil {
		return f.insertErr
	}
	if f.resources == nil {
		f.resources = map[string]api.Resource{}
	}
	if _, exists := f.resources[key(r.UserID, r.UploadKey)]; exists {
		return errors.New("unique violation")
	}
	f.resources[key(r.UserID, r.UploadKey)] = r
	return nil
}

func (f *fakeStore) ResourceByUploadKey(_ context.Context, userID, uploadKey string) (api.Resource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.resources[key(userID, uploadKey)]
	if !ok {
		return api.Resource{}, api.ErrNotFound
	}
	return r, nil
}

// fakeObjects records stored parts and joins.
type fakeObjects struct {
	mu      sync.Mutex
	parts   map[string][]byte
	joins   []string
	deletes []string
	err     error
}

func (f *fakeObjects) Put(_ context.Context, k string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	if f.parts == nil {
		f.parts = map[string][]byte{}
	}
	f.parts[k] = append([]byte{}, data...)
	return nil
}

func (f *fakeObjects) Join(_ context.Context, dest string, partKeys []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.joins = append(f.joins, dest)
	return nil
}

func (f *fakeObjects) Delete(_ context.Context, k string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletes = append(f.deletes, k)
	delete(f.parts, k)
	return nil
}

func newIngest(t *testing.T, store *fakeStore, objects *fakeObjects, now time.Time) *T {
	t.Helper()
	var seq int
	var mu sync.Mutex
	inner, err := New(Deps{
		Sessions:  store,
		Active:    store,
		Objects:   objects,
		Resources: store,
		Locations: store,
		Quota:     store,
		Now:       func() time.Time { return now },
		NewID: func() (string, error) {
			mu.Lock()
			defer mu.Unlock()
			seq++
			return "id-" + string(rune('0'+seq)), nil
		},
		ChunkSize:  8 << 20,
		Tolerance:  64 << 10,
		SessionTTL: 90 * time.Minute,
		MaxActive:  32,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inner
}

func TestNew_RequiresEveryPort(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("empty Deps accepted")
	}
}

func TestUploadChunk_ReusesTheSessionOfTheSameUploadKey(t *testing.T) {
	store := &fakeStore{}
	objects := &fakeObjects{}
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	inner := newIngest(t, store, objects, now)
	ctx := context.Background()

	first, err := inner.UploadChunk(ctx, api.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: 8 << 20, Data: make([]byte, 8<<20)})
	if err != nil {
		t.Fatalf("first chunk: %v", err)
	}
	second, err := inner.UploadChunk(ctx, api.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: 8 << 20, Data: make([]byte, 8<<20)})
	if err != nil {
		t.Fatalf("second chunk: %v", err)
	}
	if first.SessionID != second.SessionID {
		t.Fatalf("session recreated: %q vs %q", first.SessionID, second.SessionID)
	}
	if len(store.sessions) != 1 {
		t.Fatalf("sessions = %d, want 1", len(store.sessions))
	}
	if len(second.Parts) != 1 {
		t.Fatalf("parts = %v, want one merged part", second.Parts)
	}
}

func TestUploadChunk_RejectsChunkOutsideTolerance(t *testing.T) {
	store := &fakeStore{}
	inner := newIngest(t, store, &fakeObjects{}, time.Now())
	ctx := context.Background()
	total := int64(16 << 20)
	// First chunk is not the last one: it must be a full chunk within tolerance.
	_, err := inner.UploadChunk(ctx, api.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Data: make([]byte, 4<<20)})
	if !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
	// A full chunk plus more than 64 KiB is refused too.
	_, err = inner.UploadChunk(ctx, api.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Data: make([]byte, (8<<20)+(65<<10))})
	if !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
	if len(store.sessions) != 0 {
		t.Fatalf("session opened for an invalid chunk")
	}
}

func TestUploadChunk_EnforcesLiveSessionCap(t *testing.T) {
	store := &fakeStore{}
	objects := &fakeObjects{}
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	inner := newIngest(t, store, objects, now)
	ctx := context.Background()
	for i := 0; i < 32; i++ {
		uploadKey := "k" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		if _, err := inner.UploadChunk(ctx, api.ChunkRequest{UserID: "u1", UploadKey: uploadKey, TotalSize: 8 << 20, Data: make([]byte, 8<<20)}); err != nil {
			t.Fatalf("session %d: %v", i, err)
		}
	}
	_, err := inner.UploadChunk(ctx, api.ChunkRequest{UserID: "u1", UploadKey: "overflow", TotalSize: 8 << 20, Data: make([]byte, 8<<20)})
	if !errors.Is(err, api.ErrTooManySessions) {
		t.Fatalf("want ErrTooManySessions, got %v", err)
	}
}

func TestUploadChunk_CleansExpiredSessionAndReopensSameKey(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	old := api.ChunkState{
		SessionID: "s-old", UserID: "u1", UploadKey: "k1", TotalSize: 8 << 20, ChunkSize: 8 << 20,
		Status: "open", Parts: []int32{0}, ReceivedBytes: 8 << 20,
		ExpiresAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	store := &fakeStore{sessions: map[string]api.ChunkState{key("u1", "k1"): old}}
	objects := &fakeObjects{parts: map[string][]byte{internal.PartKey("s-old", 0): []byte("old bytes")}}
	inner := newIngest(t, store, objects, now)
	state, err := inner.UploadChunk(context.Background(), api.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: 8 << 20, Index: 0, Data: make([]byte, 8<<20)})
	if err != nil {
		t.Fatalf("expired key could not be reopened: %v", err)
	}
	if state.SessionID == old.SessionID || state.SessionID == "" {
		t.Fatalf("session was not reopened: %+v", state)
	}
	if len(store.sessions) != 1 {
		t.Fatalf("sessions = %d, want only the reopened one", len(store.sessions))
	}
	if len(store.deleteCalls) != 1 || store.deleteCalls[0] != "s-old" {
		t.Fatalf("expired session row not deleted: %v", store.deleteCalls)
	}
	if _, still := objects.parts[internal.PartKey("s-old", 0)]; still {
		t.Fatal("expired session's part object survived")
	}
	if len(objects.deletes) != 1 || objects.deletes[0] != internal.PartKey("s-old", 0) {
		t.Fatalf("part deletes = %v, want the expired session's part", objects.deletes)
	}
	if _, ok := objects.parts[internal.PartKey(state.SessionID, 0)]; !ok {
		t.Fatalf("new chunk not stored: %v", objects.parts)
	}
}

// TestAdmissionFailure_RefusesBeforeWriting: when the injected storagequota port
// refuses the reservation, the write is surfaced and no session, resource or
// object lands. The quota rule itself lives in storagequota; this only pins the
// fail-closed call site.
func TestAdmissionFailure_RefusesBeforeWriting(t *testing.T) {
	store := &fakeStore{quotaErr: api.ErrQuotaUnavailable}
	objects := &fakeObjects{}
	inner := newIngest(t, store, objects, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	ctx := context.Background()
	_, err := inner.UploadChunk(ctx, api.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: 8 << 20, Data: make([]byte, 8<<20)})
	if !errors.Is(err, api.ErrQuotaUnavailable) {
		t.Fatalf("want ErrQuotaUnavailable, got %v", err)
	}
	if len(store.sessions) != 0 || len(store.resources) != 0 || len(objects.parts) != 0 {
		t.Fatalf("refused write landed state: sessions=%d resources=%d parts=%d",
			len(store.sessions), len(store.resources), len(objects.parts))
	}
}

func TestRegister_IsIdempotentOnUploadKey(t *testing.T) {
	store := &fakeStore{}
	inner := newIngest(t, store, &fakeObjects{}, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	ctx := context.Background()
	req := api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 100, Mode: "direct"}
	first, err := inner.Register(ctx, req, nil)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	second, err := inner.Register(ctx, req, nil)
	if err != nil {
		t.Fatalf("second register: %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("duplicate resource: %q vs %q", first.ID, second.ID)
	}
	if len(store.resources) != 1 {
		t.Fatalf("resources = %d", len(store.resources))
	}
}

func TestRegister_RejectsUnknownMode(t *testing.T) {
	inner := newIngest(t, &fakeStore{}, &fakeObjects{}, time.Now())
	_, err := inner.Register(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1, Mode: "magic"}, nil)
	if !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestPartsAreSortedAndDeduplicatedAfterMerge(t *testing.T) {
	parts, sizes, received := internal.MergePart([]int32{3, 1}, map[int32]int64{1: 60, 3: 40}, 100, 2, 50)
	if received != 150 {
		t.Fatalf("received = %d", received)
	}
	if !sort.SliceIsSorted(parts, func(i, j int) bool { return parts[i] < parts[j] }) {
		t.Fatalf("parts not sorted: %v", parts)
	}
	again, againSizes, againBytes := internal.MergePart(parts, sizes, received, 2, 50)
	if againBytes != received {
		t.Fatalf("replayed part counted twice: %d -> %d", received, againBytes)
	}
	if len(again) != len(parts) {
		t.Fatalf("replayed part changed the set: %v", again)
	}
	// Re-uploading part 2 with 20 bytes replaces its 50: the total drops.
	shorter, _, shorterBytes := internal.MergePart(again, againSizes, againBytes, 2, 20)
	if shorterBytes != 120 || len(shorter) != 3 {
		t.Fatalf("shorter re-upload = %v %d, want 3 parts / 120 bytes", shorter, shorterBytes)
	}
}

func TestCompleteChunk_RequiresEveryPart(t *testing.T) {
	store := &fakeStore{sessions: map[string]api.ChunkState{
		key("u1", "k1"): {SessionID: "s1", UserID: "u1", UploadKey: "k1", TotalSize: 16 << 20, ChunkSize: 8 << 20, Status: "open", Parts: []int32{0}, ReceivedBytes: 16 << 20, ExpiresAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
	}}
	objects := &fakeObjects{}
	inner := newIngest(t, store, objects, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	_, err := inner.CompleteChunk(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 16 << 20})
	if !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
	if len(objects.joins) != 0 {
		t.Fatal("joined an incomplete upload")
	}
}

func TestCompleteChunk_RejectsIncompleteBytes(t *testing.T) {
	// Every part index is present, but the bytes received are one short of the
	// total size: the upload must be refused before Join or registration.
	store := &fakeStore{sessions: map[string]api.ChunkState{
		key("u1", "k1"): {SessionID: "s1", UserID: "u1", UploadKey: "k1", TotalSize: 16 << 20, ChunkSize: 8 << 20, Status: "open", Parts: []int32{0, 1}, ReceivedBytes: (8 << 20) + 1, ExpiresAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
	}}
	objects := &fakeObjects{}
	inner := newIngest(t, store, objects, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	_, err := inner.CompleteChunk(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 16 << 20})
	if !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
	if len(objects.joins) != 0 {
		t.Fatal("joined an upload whose received bytes did not reach total_size")
	}
	if len(store.resources) != 0 {
		t.Fatalf("incomplete upload was registered: resources=%d", len(store.resources))
	}
}

func TestCompleteChunk_RejectsZeroTotalSize(t *testing.T) {
	store := &fakeStore{sessions: map[string]api.ChunkState{
		key("u1", "k1"): {SessionID: "s1", UserID: "u1", UploadKey: "k1", TotalSize: 0, ChunkSize: 8 << 20, Status: "open", ExpiresAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
	}}
	objects := &fakeObjects{}
	inner := newIngest(t, store, objects, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	// A zero total size on the request is refused outright.
	if _, err := inner.CompleteChunk(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 0}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("zero request total_size: want ErrInvalidInput, got %v", err)
	}
	// A legacy session row with total_size = 0 is refused even when the request
	// names a positive size: the session is not a valid zero-byte upload.
	if _, err := inner.CompleteChunk(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 16 << 20}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("zero session total_size: want ErrInvalidInput, got %v", err)
	}
	if len(objects.joins) != 0 || len(store.resources) != 0 {
		t.Fatalf("zero-size upload was not refused: joins=%v resources=%d", objects.joins, len(store.resources))
	}
}

func TestCompleteChunk_JoinsInOrderAndRegistersOnce(t *testing.T) {
	store := &fakeStore{sessions: map[string]api.ChunkState{
		key("u1", "k1"): {SessionID: "s1", UserID: "u1", UploadKey: "k1", TotalSize: 16 << 20, ChunkSize: 8 << 20, Status: "open", Parts: []int32{1, 0}, ReceivedBytes: 16 << 20, ExpiresAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
	}}
	objects := &fakeObjects{}
	inner := newIngest(t, store, objects, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	resource, err := inner.CompleteChunk(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 16 << 20})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if resource.IngestMode != "chunk" || resource.StoredBytes != 16<<20 {
		t.Fatalf("resource = %+v", resource)
	}
	if len(objects.joins) != 1 || objects.joins[0] != "objects/u1/k1" {
		t.Fatalf("joins = %v", objects.joins)
	}
	got := store.sessions[key("u1", "k1")]
	if got.Status != "complete" {
		t.Fatalf("session status = %q", got.Status)
	}
	if fakeUsed := store.used["u1"]; fakeUsed != 16<<20 {
		t.Fatalf("usage = %d", fakeUsed)
	}
	// The per-part chunk objects are cleaned once the joined object exists.
	if len(objects.deletes) != 2 || objects.deletes[0] != internal.PartKey("s1", 1) || objects.deletes[1] != internal.PartKey("s1", 0) {
		t.Fatalf("part deletes = %v, want both parts of s1", objects.deletes)
	}
}

func TestUploadChunk_ReuploadReplacesThePartLength(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	store := &fakeStore{}
	objects := &fakeObjects{}
	inner := newIngest(t, store, objects, now)
	ctx := context.Background()
	total := int64(16 << 20)
	for _, index := range []int32{0, 1} {
		if _, err := inner.UploadChunk(ctx, api.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Index: index, Data: make([]byte, 8<<20)}); err != nil {
			t.Fatalf("chunk %d: %v", index, err)
		}
	}
	state, err := inner.UploadChunk(ctx, api.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Index: 1, Data: make([]byte, 1)})
	if err != nil {
		t.Fatalf("short re-upload: %v", err)
	}
	if state.ReceivedBytes != (8<<20)+1 || state.PartSizes[1] != 1 {
		t.Fatalf("after short re-upload: received=%d sizes=%v, want %d / part1=1", state.ReceivedBytes, state.PartSizes, (8<<20)+1)
	}
	if _, err := inner.CompleteChunk(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: total}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("complete after short re-upload: want ErrInvalidInput, got %v", err)
	}
	if len(objects.joins) != 0 {
		t.Fatal("joined an upload whose re-uploaded part no longer covers total_size")
	}
	if _, err := inner.UploadChunk(ctx, api.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: total, Index: 1, Data: make([]byte, 8<<20)}); err != nil {
		t.Fatalf("full re-upload: %v", err)
	}
	state, err = store.Session(ctx, "u1", "k1")
	if err != nil || state.ReceivedBytes != total {
		t.Fatalf("after full re-upload: received=%d, %v; want %d", state.ReceivedBytes, err, total)
	}
	if _, err := inner.CompleteChunk(ctx, api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: total}); err != nil {
		t.Fatalf("complete after restoring the part: %v", err)
	}
}

func TestUploadChunk_RejectsReuploadOfLegacyUnsizedPart(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	store := &fakeStore{sessions: map[string]api.ChunkState{
		key("u1", "k1"): {SessionID: "s1", UserID: "u1", UploadKey: "k1", TotalSize: 8 << 20, ChunkSize: 8 << 20, Status: "open", Parts: []int32{0}, ReceivedBytes: 8 << 20, ExpiresAt: now.Add(time.Hour)},
	}}
	inner := newIngest(t, store, &fakeObjects{}, now)
	if _, err := inner.UploadChunk(context.Background(), api.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: 8 << 20, Index: 0, Data: make([]byte, 1)}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("re-upload of a part with no recorded size: want ErrInvalidInput, got %v", err)
	}
}

// TestRegister_BindsActivePlatformLocation records the active platform snapshot
// on the new resource row: location id plus the snapshot's non-secret placement
// facts (provider/bucket/public URL).
func TestRegister_BindsActivePlatformLocation(t *testing.T) {
	store := &fakeStore{
		activePlacement: api.LocationPlacement{
			LocationID: "loc-1", Provider: "oss-cn", Bucket: "media", PublicBaseURL: "https://cdn.cn",
		},
		hasPlacement: true,
	}
	inner := newIngest(t, store, &fakeObjects{}, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	resource, err := inner.Register(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 100, Mode: "direct"}, nil)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if resource.StorageLocID != "loc-1" || resource.Provider != "oss-cn" ||
		resource.Bucket != "media" || resource.PublicURL != "https://cdn.cn" {
		t.Fatalf("bound resource = %+v", resource)
	}
}

// TestRegister_LeavesResourceUnboundWhenNoActiveLocation keeps the legacy read
// path's empty binding: with no active location the row stays unbound and the
// unknown placement facts are left empty rather than fabricated.
func TestRegister_LeavesResourceUnboundWhenNoActiveLocation(t *testing.T) {
	store := &fakeStore{}
	inner := newIngest(t, store, &fakeObjects{}, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	resource, err := inner.Register(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 100, Mode: "direct"}, nil)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if resource.StorageLocID != "" || resource.Provider != "" || resource.Bucket != "" || resource.PublicURL != "" {
		t.Fatalf("unbound resource still carries placement facts: %+v", resource)
	}
}
