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

// fakeStore is a zero-IO implementation of every ingest port.
type fakeStore struct {
	mu         sync.Mutex
	sessions   map[string]api.ChunkState
	resources  map[string]api.Resource
	usageCalls int
	usageBytes int64
	insertErr  error
	putErr     error
}

func key(userID, uploadKey string) string { return userID + "|" + uploadKey }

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

func (f *fakeStore) UpdateSessionParts(_ context.Context, sessionID string, parts []int32, received int64, status string, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, s := range f.sessions {
		if s.SessionID != sessionID {
			continue
		}
		s.Parts = append([]int32{}, parts...)
		s.ReceivedBytes = received
		s.Status = status
		s.ExpiresAt = now.Add(90 * time.Minute)
		f.sessions[k] = s
		return nil
	}
	return api.ErrNotFound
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

func (f *fakeStore) InsertResource(_ context.Context, r api.Resource) error {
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

func (f *fakeStore) CommitUsage(_ context.Context, _ string, size int64, _ time.Time) (time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.usageCalls++
	f.usageBytes += size
	return time.Time{}, nil
}

// fakeObjects records stored parts and joins.
type fakeObjects struct {
	mu    sync.Mutex
	parts map[string][]byte
	joins []string
	err   error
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

func newIngest(t *testing.T, store *fakeStore, objects *fakeObjects, now time.Time) *T {
	t.Helper()
	var seq int
	var mu sync.Mutex
	inner, err := New(Deps{
		Sessions:  store,
		Active:    store,
		Objects:   objects,
		Resources: store,
		Usage:     store,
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

func TestUploadChunk_RejectsExpiredSession(t *testing.T) {
	store := &fakeStore{sessions: map[string]api.ChunkState{
		key("u1", "k1"): {SessionID: "s1", UserID: "u1", UploadKey: "k1", TotalSize: 8 << 20, ChunkSize: 8 << 20, Status: "open", ExpiresAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
	}}
	inner := newIngest(t, store, &fakeObjects{}, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	_, err := inner.UploadChunk(context.Background(), api.ChunkRequest{UserID: "u1", UploadKey: "k1", TotalSize: 8 << 20, Data: make([]byte, 8<<20)})
	if !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestCompleteChunk_RequiresEveryPart(t *testing.T) {
	store := &fakeStore{sessions: map[string]api.ChunkState{
		key("u1", "k1"): {SessionID: "s1", UserID: "u1", UploadKey: "k1", TotalSize: 16 << 20, ChunkSize: 8 << 20, Status: "open", Parts: []int32{0}, ExpiresAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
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
	if store.usageBytes != 16<<20 {
		t.Fatalf("usage = %d", store.usageBytes)
	}
}

func TestRegister_IsIdempotentOnUploadKey(t *testing.T) {
	store := &fakeStore{}
	inner := newIngest(t, store, &fakeObjects{}, time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC))
	ctx := context.Background()
	req := api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 100, Mode: "direct"}
	first, err := inner.Register(ctx, req)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	second, err := inner.Register(ctx, req)
	if err != nil {
		t.Fatalf("second register: %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("duplicate resource: %q vs %q", first.ID, second.ID)
	}
	if store.usageCalls != 1 {
		t.Fatalf("usage committed %d times", store.usageCalls)
	}
}

func TestRegister_RejectsUnknownMode(t *testing.T) {
	inner := newIngest(t, &fakeStore{}, &fakeObjects{}, time.Now())
	_, err := inner.Register(context.Background(), api.UploadRequest{UserID: "u1", UploadKey: "k1", TotalSize: 1, Mode: "magic"})
	if !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestPartsAreSortedAndDeduplicatedAfterMerge(t *testing.T) {
	parts, received := internal.MergePart([]int32{3, 1}, 100, 2, 50)
	if received != 150 {
		t.Fatalf("received = %d", received)
	}
	if !sort.SliceIsSorted(parts, func(i, j int) bool { return parts[i] < parts[j] }) {
		t.Fatalf("parts not sorted: %v", parts)
	}
	again, againBytes := internal.MergePart(parts, received, 2, 50)
	if againBytes != received {
		t.Fatalf("replayed part counted twice: %d -> %d", received, againBytes)
	}
	if len(again) != len(parts) {
		t.Fatalf("replayed part changed the set: %v", again)
	}
}
